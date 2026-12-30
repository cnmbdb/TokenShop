package main

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

// Use a fresh namespace for every run. Never migrate the default database schema.
func TestIdentity(t *testing.T) { testIdentity(t, false) }
func testIdentity(t *testing.T, live bool) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to a dedicated PostgreSQL test DSN (keyword format)")
	}
	db, e := sql.Open("postgres", dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	schema := "test_" + hex.EncodeToString(random(8))
	if _, e = db.Exec("CREATE SCHEMA " + schema); e != nil {
		t.Fatal(e)
	}
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	scoped, e := sql.Open("postgres", dsn+" search_path="+schema)
	if e != nil {
		t.Fatal(e)
	}
	defer scoped.Close()
	for i := 0; i < 2; i++ {
		if e = migrate(scoped); e != nil {
			t.Fatal(e)
		}
	}
	if e = bootstrap(scoped, "owner@example.test", "owner-test-pass"); e != nil {
		t.Fatal(e)
	}
	if bootstrap(scoped, "other@example.test", "owner-test-pass") == nil {
		t.Fatal("bootstrap repeated")
	}
	a := app{scoped, "https://test.example", true}
	h := a.handler()
	call := func(cookie *http.Cookie, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req := httptest.NewRequest(method, "/api/"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if path != "bad-origin" {
			req.Header.Set("Origin", a.origin)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s got %d want %d: %s", path, w.Code, want, w.Body.String())
		}
		return w
	}
	login := func(body string) *http.Cookie {
		c := call(nil, "login", body, 204).Result().Cookies()[0]
		if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
			t.Fatal("cookie flags")
		}
		return c
	}
	const credentials = `{"Email":"Member@example.test","Password":"member-test-pass"}`
	call(nil, "bad-origin", "{}", 403)
	call(nil, "users", "", 401)
	call(nil, "register", `{"Email":"x@example.test","Password":"member-test-pass","RoleID":2}`, 400)
	call(nil, "register", credentials, 201)
	call(nil, "register", strings.ToLower(credentials), 409)
	memberCookie := login(credentials)
	for _, path := range []string{"users", "roles", "audit", "demo/verify?scenario=normal"} {
		call(memberCookie, path, "", 403)
	}
	call(memberCookie, "provisioning", "", 403)
	call(memberCookie, "integrations/new-api", "{}", 403)
	call(nil, "sale-connections", "", 401)
	call(memberCookie, "sale-connections", "", 403)
	call(memberCookie, "users", `{"ID":2,"RoleID":2,"Enabled":true}`, 403)
	admin := login(`{"Email":"owner@example.test","Password":"owner-test-pass"}`)
	call(memberCookie, "suppliers", "", 403)
	call(memberCookie, "suppliers", "{}", 403)
	call(memberCookie, "supplier", `{"ID":1,"Name":"A","Description":"B"}`, 400)
	apply := func(rev, want int) {
		call(memberCookie, "supplier", fmt.Sprintf(`{"Name":"A","Description":"B","Revision":%d}`, rev), want)
	}
	apply(0, 204)
	apply(0, 409)
	if call(admin, "supplier", "", 200).Body.String() != "[]\n" {
		t.Fatal("supplier data leaked")
	}
	var entries []supplier
	if err := json.Unmarshal(call(admin, "suppliers", "", 200).Body.Bytes(), &entries); err != nil || len(entries) != 1 {
		t.Fatal("missing application")
	}
	review := func(rev int, status, reason string, want int) {
		call(admin, "suppliers", fmt.Sprintf(`{"ID":%d,"Revision":%d,"Status":"%s","Reason":"%s"}`, entries[0].ID, rev, status, reason), want)
	}
	review(1, "rejected", "", 400)
	review(1, "rejected", "missing information", 204)
	apply(2, 204)
	review(1, "approved", "", 409)
	call(memberCookie, "center", "", 403)
	review(3, "approved", "", 204)
	if !live {
		t.Run("SupplierConnectionStatus", func(t *testing.T) {
			mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/admin/groups/all":
					if r.Header.Get("x-api-key") != "sub-mock-key" {
						t.Error("missing service authentication")
					}
					fmt.Fprint(w, `{"code":0,"data":[]}`)
				case "/api/channel/":
					if r.Header.Get("Authorization") != "Bearer new-mock-key" || r.Header.Get("New-Api-User") != "7" {
						t.Error("missing New API authentication")
					}
					fmt.Fprint(w, `{"success":true,"data":{"items":[],"total":0}}`)
				default:
					t.Error("unexpected endpoint")
					w.WriteHeader(404)
				}
			}))
			defer mock.Close()
			t.Setenv("SUB2API_URL", mock.URL)
			t.Setenv("SUB2API_ADMIN_API_KEY", "sub-mock-key")
			t.Setenv("NEW_API_URL", mock.URL)
			t.Setenv("NEW_API_USER_ID", "7")
			t.Setenv("NEW_API_ACCESS_TOKEN", "new-mock-key")
			body := call(memberCookie, "sale-connections", "", 200).Body.String()
			if strings.Count(body, "已连接") != 2 || strings.Contains(body, "mock-key") || strings.Contains(body, mock.URL) {
				t.Fatal("invalid sanitized connection status")
			}
		})
	}
	if live {
		checkSub2API(t, scoped, func(action, body string) (int, string) {
			req := httptest.NewRequest("POST", "/api/center/"+action, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", a.origin)
			req.AddCookie(memberCookie)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			return w.Code, w.Body.String()
		})
		return
	}
	// Keep the mock scoped to this test so live upstream checks still use their real configuration.
	t.Run("GeminiCapabilities", func(t *testing.T) {
		t.Setenv("TS_AUTO_PROVISION", "false")
		t.Setenv("SUB2API_ADMIN_API_KEY", "test-key")
		for _, enabled := range []bool{false, true} {
			mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/admin/gemini/oauth/capabilities" || r.Method != "GET" || r.Header.Get("x-api-key") != "test-key" {
					t.Error("invalid capabilities request")
				}
				fmt.Fprintf(w, `{"code":0,"data":{"ai_studio_oauth_enabled":%t,"private":"hidden"}}`, enabled)
			}))
			t.Setenv("SUB2API_URL", mock.URL)
			body := call(memberCookie, "center/gemini-capabilities", "{}", 200).Body.String()
			mock.Close()
			if !strings.Contains(body, fmt.Sprintf(`"aiStudio":%t`, enabled)) || strings.Contains(body, "hidden") {
				t.Fatal("unexpected capabilities")
			}
		}
	})
	t.Run("ResourceOAuth", func(t *testing.T) {
		t.Setenv("TS_AUTO_PROVISION", "false")
		mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("x-api-key") != "test-key" {
				t.Error("missing key")
			}
			switch r.URL.Path {
			case "/api/v1/admin/accounts/51":
				if r.Method != "PUT" {
					t.Error("expected PUT")
				}
				fmt.Fprint(w, `{"code":0}`)
			case "/api/v1/admin/openai/generate-auth-url":
				io.WriteString(w, `{"code":0,"data":{"auth_url":"https://auth.openai.com/oauth/authorize?state=nonce&redirect_uri=http%3A%2F%2Flocalhost%3A1455%2Fauth%2Fcallback","session_id":"private"}}`)
			case "/api/v1/admin/openai/create-from-oauth":
				var input struct {
					Session string  `json:"session_id"`
					Group   []int64 `json:"group_ids"`
					State   string
				}
				if json.NewDecoder(r.Body).Decode(&input) != nil || input.Session != "private" || len(input.Group) != 1 || input.Group[0] != 77 || input.State != "nonce" {
					t.Error("wrong binding")
				}
				fmt.Fprint(w, `{"code":0,"data":{"id":51,"platform":"openai","credentials":{"token":"hidden"}}}`)
			default:
				t.Error("unexpected path")
			}
		}))
		defer mock.Close()
		t.Setenv("SUB2API_URL", mock.URL)
		t.Setenv("SUB2API_ADMIN_API_KEY", "test-key")
		t.Setenv("SUB2API_OAUTH_GROUP_ID", "77")
		start := call(memberCookie, "center/start", `{"Name":"source"}`, 200)
		if strings.Contains(start.Body.String(), "private") {
			t.Fatal("leak")
		}
		var submitted struct {
			ResourceID int64 `json:"resource_id"`
		}
		if err := json.Unmarshal(start.Body.Bytes(), &submitted); err != nil || submitted.ResourceID <= 0 {
			t.Fatal("missing progress resource ID", err)
		}
		var pending struct{ Accounts []sale }
		if err := json.Unmarshal(call(memberCookie, "sales", "", 200).Body.Bytes(), &pending); err != nil || len(pending.Accounts) != 1 || pending.Accounts[0].ID != submitted.ResourceID || pending.Accounts[0].ResourceStatus != "pending" || pending.Accounts[0].Stage != "authorization" || pending.Accounts[0].AccountBound || pending.Accounts[0].GroupReady || pending.Accounts[0].KeyReady || pending.Accounts[0].Channel != 0 {
			t.Fatalf("pending progress is not authoritative: %+v %v", pending, err)
		}
		callback := `{"Code":"code","State":"nonce"}`
		call(login(credentials), "center/finish", callback, 204)
		call(memberCookie, "center/finish", callback, 409)
		var bound struct{ Accounts []sale }
		if err := json.Unmarshal(call(memberCookie, "sales", "", 200).Body.Bytes(), &bound); err != nil || len(bound.Accounts) != 1 || bound.Accounts[0].ID != submitted.ResourceID || !bound.Accounts[0].AccountBound || bound.Accounts[0].ResourceStatus != "paused" || bound.Accounts[0].GroupReady || bound.Accounts[0].KeyReady || bound.Accounts[0].Listed {
			t.Fatalf("bind-only progress is incorrect: %+v %v", bound, err)
		}
		call(memberCookie, "center/enable", `{"ID":1}`, 204)
		call(memberCookie, "center/pause", `{"ID":1}`, 204)
		_, err := scoped.Exec(`INSERT INTO supplier_earnings SELECT 'first',owner_id,id,1.230001,'pending',now() FROM supplier_resources UNION ALL SELECT 'refund',owner_id,id,-0.03,'settled',now()-interval '1 day' FROM supplier_resources`)
		if err != nil {
			t.Fatal(err)
		}
		var v summary
		if err = json.Unmarshal(call(memberCookie, "center", "", 200).Body.Bytes(), &v); err != nil || v.Today != "1.230001" || v.Yesterday != "-0.030000" || v.Total != "1.200001" || len(v.Accounts) != 1 || v.Accounts[0].Status != "paused" {
			t.Fatalf("unexpected: %+v %v", v, err)
		}
	})

	for i, provider := range []string{"anthropic", "gemini"} {
		t.Run(provider, func(t *testing.T) {
			id := 100 + i
			var challenge string
			mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.URL.Path, "/api/v1/admin") && r.Header.Get("x-api-key") != "sub-secret" {
					t.Error("sub auth")
				}
				var input map[string]any
				if r.Header.Get("Content-Type") == "application/json" {
					json.NewDecoder(r.Body).Decode(&input)
				}
				switch r.URL.Path {
				case "/token":
					verifier := r.FormValue("code_verifier")
					if input != nil {
						verifier, _ = input["code_verifier"].(string)
					}
					if verifier == "" || base64.RawURLEncoding.EncodeToString(digest(verifier)) != challenge {
						t.Error("PKCE mismatch")
					}
					fmt.Fprint(w, `{"access_token":"access","refresh_token":"refresh","expires_in":3600}`)
				case "/api/v1/admin/groups":
					if input["is_exclusive"] != true || input["platform"] != provider {
						t.Error("group")
					}
					fmt.Fprintf(w, `{"code":0,"data":{"id":%d,"platform":"%s","is_exclusive":true}}`, id, provider)
				case "/api/v1/admin/accounts":
					if input["platform"] != provider || fmt.Sprint(input["group_ids"]) != fmt.Sprintf("[%d]", id) {
						t.Error("account")
					}
					fmt.Fprintf(w, `{"code":0,"data":{"id":%d,"platform":"%s"}}`, id, provider)
				case "/api/v1/admin/users":
					if fmt.Sprint(input["allowed_groups"]) != fmt.Sprintf("[%d]", id) {
						t.Error("permissions")
					}
					fmt.Fprintf(w, `{"code":0,"data":{"id":%d}}`, id)
				case "/api/v1/auth/login":
					fmt.Fprint(w, `{"data":{"access_token":"service"}}`)
				case "/api/v1/keys":
					if r.Header.Get("Authorization") != "Bearer service" {
						t.Error("service key")
					}
					fmt.Fprintf(w, `{"data":{"id":%d,"group_id":%d,"key":"routing-key"}}`, id, id)
				case "/api/channel/":
					ch := input["channel"].(map[string]any)
					if ch["key"] != "routing-key" || ch["status"] != float64(2) || ch["type"] != float64(providers[provider].Channel) || r.Header.Get("New-Api-User") != "1" {
						t.Error("channel")
					}
					fmt.Fprintf(w, `{"success":true,"data":{"id":%d}}`, id)
				default:
					t.Error("unexpected route")
				}
			}))
			defer mock.Close()
			original := providers[provider]
			spec := original
			spec.Token = mock.URL + "/token"
			providers[provider] = spec
			defer func() { providers[provider] = original }()
			t.Setenv("TS_AUTO_PROVISION", "true")
			for _, k := range []string{"CLIENT_ID", "CLIENT_SECRET", "MODELS"} {
				t.Setenv("TS_"+strings.ToUpper(provider)+"_"+k, "test")
			}
			t.Setenv("SUB2API_URL", mock.URL)
			t.Setenv("SUB2API_ADMIN_API_KEY", "sub-secret")
			t.Setenv("NEW_API_URL", mock.URL)
			t.Setenv("NEW_API_ACCESS_TOKEN", "new-secret")
			t.Setenv("NEW_API_USER_ID", "1")
			var start struct {
				URL        string
				ResourceID int64 `json:"resource_id"`
			}
			json.Unmarshal(call(memberCookie, "center/start", fmt.Sprintf(`{"Name":"demo","Provider":"%s"}`, provider), 200).Body.Bytes(), &start)
			link, _ := url.Parse(start.URL)
			challenge = link.Query().Get("code_challenge")
			cb := fmt.Sprintf(`{"State":"%s","Code":"example"}`, link.Query().Get("state"))
			call(memberCookie, "center/finish", cb, 204)
			call(memberCookie, "center/finish", cb, 409)
			var progress struct{ Accounts []sale }
			if err := json.Unmarshal(call(memberCookie, "sales", "", 200).Body.Bytes(), &progress); err != nil {
				t.Fatal(err)
			}
			found := false
			for _, item := range progress.Accounts {
				if item.ID == start.ResourceID {
					found = item.Stage == "ready" && item.AccountBound && item.GroupReady && item.IdentityReady && item.KeyReady && item.Channel == int64(id) && !item.Listed
				}
			}
			if !found {
				t.Fatal("automatic route progress missing after provisioning")
			}
			var count int
			if err := scoped.QueryRow("SELECT count(*) FROM supplier_resources WHERE provider=$1 AND group_id=$2 AND channel_id=$2 AND status='paused' AND upstream_session IS NULL", provider, id).Scan(&count); err != nil || count != 1 {
				t.Fatal("binding missing", err)
			}
		})
	}
	call(memberCookie, "suppliers", "", 403)
	apply(4, 409)
	var mappings []map[string]any
	if json.Unmarshal(call(admin, "provisioning", "", 200).Body.Bytes(), &mappings) != nil || len(mappings) != 2 {
		t.Fatal("expected two automatic bindings")
	}
	call(memberCookie, "pool", "", 403)
	call(memberCookie, "pool/dispatch", "{}", 403)
	t.Run("pool", func(t *testing.T) {
		var nodes []node
		if e := json.Unmarshal(call(admin, "pool", "", 200).Body.Bytes(), &nodes); e != nil || len(nodes) != 2 {
			t.Fatalf("nodes %v %v", nodes, e)
		}
		for _, v := range nodes {
			if v.OwnerName != "A" || v.OwnerUsername != "" {
				t.Fatalf("supplier alias not returned: %+v", v)
			}
		}
		// Only the exact linked directory identity can supply a fallback name.
		owner := nodes[0].Owner
		if _, e := scoped.Exec("INSERT INTO newapi_directory(id,username,email,status,seen) VALUES(98765,'native-member','private@example.test',1,true)"); e != nil {
			t.Fatal(e)
		}
		if _, e := scoped.Exec("INSERT INTO newapi_links(issuer,newapi_id,user_id,oauth_bound) VALUES($1,98765,$2,true)", directoryIssuer(), owner); e != nil {
			t.Fatal(e)
		}
		if _, e := scoped.Exec("UPDATE suppliers SET name=' ' WHERE user_id=$1", owner); e != nil {
			t.Fatal(e)
		}
		reply := call(admin, "pool", "", 200).Body.Bytes()
		var fallback []node
		if json.Unmarshal(reply, &fallback) != nil || len(fallback) != 2 || strings.Contains(string(reply), "private@example.test") {
			t.Fatal("invalid supplier identity list")
		}
		for _, v := range fallback {
			if v.OwnerName != "native-member" || v.OwnerUsername != "native-member" {
				t.Fatalf("username fallback: %+v", v)
			}
		}
		if _, e := scoped.Exec("UPDATE suppliers SET name='A' WHERE user_id=$1", owner); e != nil {
			t.Fatal(e)
		}
		if _, e := scoped.Exec("DELETE FROM newapi_links WHERE newapi_id=98765"); e != nil {
			t.Fatal(e)
		}
		if _, e := scoped.Exec("DELETE FROM newapi_directory WHERE id=98765"); e != nil {
			t.Fatal(e)
		}
		var remote *httptest.Server
		var statuses [2]atomic.Int32
		var cooling atomic.Bool
		for i := range statuses {
			statuses[i].Store(2)
		}
		remote = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for i, v := range nodes {
				switch r.URL.Path {
				case fmt.Sprintf("/api/v1/admin/accounts/%d", v.Account):
					if r.Header.Get("x-api-key") != "sub" {
						t.Error("sub credentials")
					}
					fmt.Fprintf(w, `{"code":0,"data":{"id":%d,"platform":"%s","status":"active","schedulable":%t,"group_ids":[%d]}}`, v.Account, v.Provider, !cooling.Load(), v.Group)
					return
				case fmt.Sprintf("/api/channel/%d", v.Channel):
					fmt.Fprintf(w, `{"success":true,"data":{"id":%d,"type":%d,"name":"tokenshop-%d-%d","group":"ts_%d_%d","models":"demo","status":%d,"base_url":"%s"}}`, v.Channel, providers[v.Provider].Channel, v.Owner, v.ID, v.Owner, v.ID, statuses[i].Load(), remote.URL)
					return
				case fmt.Sprintf("/api/channel/%d/status", v.Channel):
					var input struct{ Status int32 }
					if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer test" || json.NewDecoder(r.Body).Decode(&input) != nil {
						t.Error("status")
					}
					statuses[i].Store(input.Status)
					fmt.Fprint(w, `{"success":true,"data":true}`)
					return
				}
			}
			t.Error("unexpected route")
		}))
		defer remote.Close()
		t.Setenv("SUB2API_URL", remote.URL)
		t.Setenv("SUB2API_ADMIN_API_KEY", "sub")
		t.Setenv("NEW_API_URL", remote.URL)
		t.Setenv("NEW_API_ACCESS_TOKEN", "test")
		for i, v := range nodes {
			call(memberCookie, "center/enable", fmt.Sprintf(`{"ID":%d}`, v.ID), 204)
			if statuses[i].Load() != 2 {
				t.Fatal("admitted too early")
			}
			call(admin, "pool", fmt.Sprintf(`{"ID":%d,"Enabled":true}`, v.ID), 204)
			if statuses[i].Load() != 1 {
				t.Fatal("failed to enable")
			}
		}
		pick := func(key string, want int) int64 {
			w := call(admin, "pool/dispatch", fmt.Sprintf(`{"Model":"demo","Request":"request-%s"}`, key), want)
			var d assignment
			json.Unmarshal(w.Body.Bytes(), &d)
			return d.Resource
		}
		first := pick("a", 200)
		if first == 0 || pick("a", 200) != first {
			t.Fatal("replay")
		}
		second := pick("b", 200)
		if first == second {
			t.Fatal("busy account selected")
		}
		pick("c", 409)
		for _, key := range []string{"a", "b"} {
			call(admin, "pool/dispatch", fmt.Sprintf(`{"Release":true,"Request":"request-%s"}`, key), 204)
		}
		pick("a", 409)
		if pick("d", 200) != first {
			t.Fatal("round robin")
		}
		cooling.Store(true)
		for i, v := range nodes {
			call(admin, "pool", fmt.Sprintf(`{"ID":%d}`, v.ID), 204)
			if statuses[i].Load() != 2 {
				t.Fatal("health gate")
			}
		}
		pick("e", 409)
		cooling.Store(false)
		v := nodes[0]
		call(admin, "pool", fmt.Sprintf(`{"ID":%d}`, v.ID), 204)
		call(memberCookie, "center/pause", fmt.Sprintf(`{"ID":%d}`, v.ID), 204)
		if statuses[0].Load() != 2 {
			t.Fatal("supplier pause")
		}
	})
	t.Run("APIKeyChannels", func(t *testing.T) {
		t.Setenv("TS_AUTO_PROVISION", "false")
		t.Setenv("SUB2API_ADMIN_API_KEY", "test-key")
		var catalog summary
		if err := json.Unmarshal(call(memberCookie, "center", "", 200).Body.Bytes(), &catalog); err != nil || len(catalog.Routes) != 8 {
			t.Fatal("channel catalog missing")
		}
		for i, c := range []struct{ platform, mode, protocol, url string }{
			{"kimi", "coding", "anthropic", "https://api.kimi.com/coding"},
			{"zhipu", "coding", "chat_completions", "https://open.bigmodel.cn/api/coding/paas/v4"},
			{"deepseek", "payg", "adaptive", "https://api.deepseek.com"},
			{"minimax", "payg", "responses", "https://api.minimaxi.com/v1"},
			{"command_code", "api_key", "adaptive", "https://api.commandcode.ai/provider/v1"},
			{"cline", "api_key", "adaptive", "https://api.cline.bot/api/v1"},
			{"opencode_go", "zen", "adaptive", "https://opencode.ai/zen/v1"},
			{"ollama_cloud", "ollama_credits", "responses", "https://ollama.com/v1"},
			{"typesafe", "api_key", "adaptive", "https://api.typesafe.ai"},
		} {
			id := 700 + i
			remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				json.NewDecoder(r.Body).Decode(&body)
				switch strings.TrimPrefix(r.URL.Path, "/api/v1/admin/") {
				case "accounts/models/sync-upstream-preview":
					if body["base_url"] != c.url || body["platform"] != c.platform {
						t.Error("preview routing", c.platform)
					}
					fmt.Fprint(w, `{"code":0,"data":{"models":["sample"]}}`)
				case "accounts":
					creds, _ := body["credentials"].(map[string]any)
					if body["platform"] != c.platform || body["type"] != "apikey" || creds["base_url"] != c.url || creds["api_key"] != "demo-secret" {
						t.Error("key routing", c.platform)
					}
					fmt.Fprintf(w, `{"code":0,"data":{"id":%d,"platform":"%s"}}`, id, c.platform)
				case fmt.Sprintf("accounts/%d", id):
					if r.Method != "PUT" || body["status"] != "inactive" {
						t.Error("pause")
					}
				default:
					t.Error("unexpected path")
				}
			}))
			defer remote.Close()
			t.Setenv("SUB2API_URL", remote.URL)
			req := fmt.Sprintf(`{"Name":"demo","Provider":"%s","Credentials":{"api_key":"demo-secret","account_mode":"%s","api_protocol":"%s","base_url":"https://invalid.example"}}`, c.platform, c.mode, c.protocol)
			if !strings.Contains(call(memberCookie, "center/models", req, 200).Body.String(), "sample") {
				t.Fatal("preview missing")
			}
			if strings.Contains(call(memberCookie, "center/manual", req, 200).Body.String(), "demo-secret") {
				t.Fatal("secret in response")
			}
		}
	})
	t.Run("NativeAccountFlows", func(t *testing.T) {
		// Earlier subtests use the same supplier. Start this batch with a fresh test window.
		if _, err := scoped.Exec("DELETE FROM attempts WHERE subject LIKE 'oauth:%'"); err != nil {
			t.Fatal(err)
		}
		t.Setenv("SUB2API_OAUTH_GROUP_ID", "77")
		t.Setenv("TS_AUTO_PROVISION", "false")
		t.Setenv("SUB2API_ADMIN_API_KEY", "test-key")
		for i, c := range []struct{ provider, method, host string }{
			{"openai", "oauth", "auth.openai.com"}, {"anthropic", "setup-token", "claude.com"}, {"anthropic", "oauth", "claude.com"},
			{"gemini", "google_one", "accounts.google.com"}, {"gemini", "code_assist", "accounts.google.com"},
			{"gemini", "ai_studio", "accounts.google.com"}, {"antigravity", "oauth", "accounts.google.com"}, {"grok", "oauth", "auth.x.ai"},
		} {
			id := 500 + i
			nonce := fmt.Sprintf("test-%d", id)
			remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				json.NewDecoder(r.Body).Decode(&body)
				switch strings.TrimPrefix(r.URL.Path, "/api/v1/admin/") {
				case "openai/generate-auth-url":
					fmt.Fprintf(w, `{"code":0,"data":{"auth_url":"https://auth.openai.com/auth?state=%s&redirect_uri=http%%3A%%2F%%2Flocalhost%%3A1455%%2Fauth%%2Fcallback","session_id":"sid"}}`, nonce)
				case nativePath(c.provider, c.method, false):
					fmt.Fprintf(w, `{"code":0,"data":{"auth_url":"https://%s/auth?state=%s","session_id":"sid"}}`, c.host, nonce)
				case "openai/exchange-code", nativePath(c.provider, c.method, true):
					if body["session_id"] != "sid" || body["code"] != "test-code" || c.provider != "anthropic" && body["state"] != nonce || c.provider == "gemini" && body["oauth_type"] != c.method {
						t.Error("exchange binding")
					}
					fmt.Fprint(w, `{"code":0,"data":{"access_token":"fake","expires_at":12345}}`)
				case "accounts":
					creds, _ := body["credentials"].(map[string]any)
					if body["concurrency"] != float64(7) || body["priority"] != float64(3) || body["notes"] != "demo" || body["auto_pause_on_expired"] != true {
						t.Error("scheduling options lost")
					}
					if body["platform"] != c.provider || creds["access_token"] != "fake" || fmt.Sprint(creds["model_mapping"]) != "map[demo:target]" || (body["type"] == "setup-token") != (c.method == "setup-token") {
						t.Error("create payload")
					}
					fmt.Fprintf(w, `{"code":0,"data":{"id":%d,"platform":"%s"}}`, id, c.provider)
				case fmt.Sprintf("accounts/%d", id):
					if r.Method != "PUT" || body["status"] != "inactive" {
						t.Error("pause")
					}
				default:
					t.Error("unexpected route")
				}
			}))
			defer remote.Close()
			t.Setenv("SUB2API_URL", remote.URL)
			call(memberCookie, "center/start", fmt.Sprintf(`{"Name":"sample","Provider":"%s","AuthMethod":"%s"}`, c.provider, c.method), 200)
			finish := fmt.Sprintf(`{"Code":"test-code","State":"%s","Settings":{"Concurrency":7,"Priority":3,"Remark":"demo","AutoPauseOnExpiry":true},"ModelMapping":{"demo":"target"}}`, nonce)
			call(memberCookie, "center/finish", finish, 204)
			call(memberCookie, "center/finish", finish, 409)
			var ok bool
			if err := scoped.QueryRow("SELECT EXISTS(SELECT FROM supplier_resources WHERE upstream_id=$1 AND status='paused' AND upstream_session IS NULL)", id).Scan(&ok); err != nil || !ok {
				t.Fatal("missing completed account")
			}
		}
	})
	t.Run("RetryInitialPause", func(t *testing.T) {
		t.Setenv("TS_AUTO_PROVISION", "false")
		t.Setenv("SUB2API_ADMIN_API_KEY", "test-key")
		var creates, pauses atomic.Int32
		remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/admin/accounts":
				creates.Add(1)
				fmt.Fprint(w, `{"code":0,"data":{"id":901,"platform":"kimi"}}`)
			case "/api/v1/admin/accounts/901":
				if r.Method != "PUT" {
					t.Error("unexpected method")
				}
				if pauses.Add(1) == 1 {
					http.Error(w, "timeout", 504)
					return
				}
				fmt.Fprint(w, `{"code":0}`)
			default:
				t.Error("unexpected request")
			}
		}))
		defer remote.Close()
		t.Setenv("SUB2API_URL", remote.URL)
		if got := call(memberCookie, "center/manual", `{"Name":"retry","Provider":"kimi","Credentials":{"api_key":"demo"}}`, 502).Header().Get("X-Account-Submission"); got != "review" {
			t.Fatal("missing non-replayable response marker")
		}
		var id int64
		if err := scoped.QueryRow("SELECT id FROM supplier_resources WHERE upstream_id=901 AND stage='pause' AND status='checking'").Scan(&id); err != nil {
			t.Fatal(err)
		}
		body := fmt.Sprintf(`{"ID":%d}`, id)
		call(memberCookie, "center/enable", body, 409)
		call(memberCookie, "center/retry-pause", body, 204)
		call(memberCookie, "center/retry-pause", body, 409)
		var status string
		if err := scoped.QueryRow("SELECT status FROM supplier_resources WHERE id=$1 AND stage='ready'", id).Scan(&status); err != nil || status != "paused" || creates.Load() != 1 || pauses.Load() != 2 {
			t.Fatal("pause retry failed")
		}
	})
	t.Run("SaleRecovery", func(t *testing.T) {
		for _, fixture := range []struct {
			stage, age, want string
			channel          int64
		}{
			{"ready", "10 minutes", "queued", 5010}, {"channel", "10 minutes", "review", 5011}, {"channel", "1 minute", "provisioning", 5012},
		} {
			var id int64
			err := scoped.QueryRow(`INSERT INTO supplier_resources(owner_id,name,group_id,status,upstream_id,service_user_id,key_id,channel_id,automatic,stage)
 VALUES(2,'recovery',$1,'paused',$1,$1,$1,$1,true,$2) RETURNING id`, fixture.channel, fixture.stage).Scan(&id)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = scoped.Exec(`INSERT INTO sale_listings(resource_id,owner_id,enabled,models,ratio,phase,updated_at) VALUES($1,2,true,'demo',1,'provisioning',now()-$2::interval)`, id, fixture.age); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 2; i++ {
				if err = a.recoverSales(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
			var phase string
			if err = scoped.QueryRow("SELECT phase FROM sale_listings WHERE resource_id=$1", id).Scan(&phase); err != nil || phase != fixture.want {
				t.Fatal(phase, err)
			}
		}
	})
	t.Run("SaleOwnerIsolation", func(t *testing.T) {
		call(nil, "sales", "", 401)
		call(memberCookie, "cl-policy", "", 403)
		call(memberCookie, "cl-policy", `{"AutoAdmit":true}`, 403)
		call(admin, "cl-policy", `{"AutoAdmit":true}`, 204)
		if !strings.Contains(call(admin, "cl-policy", "", 200).Body.String(), `"AutoAdmit":true`) {
			t.Fatal("auto-admit policy not saved")
		}
		call(admin, "sales", "", 403)
		if _, err := scoped.Exec(`INSERT INTO suppliers(user_id,name,description,status) VALUES(1,'other supplier','test','approved')`); err != nil {
			t.Fatal(err)
		}
		var rid int64
		if err := scoped.QueryRow(`INSERT INTO supplier_resources(owner_id,name,group_id,status,stage) VALUES(1,'private-sale',0,'paused','ready') RETURNING id`).Scan(&rid); err != nil {
			t.Fatal(err)
		}
		// Step routes are scoped to the authenticated resource owner, not supplied
		// upstream IDs. No other member can read or mutate this binding.
		stepPath := fmt.Sprintf("sales/%d/group", rid)
		call(nil, stepPath, "", 401)
		call(memberCookie, stepPath, "", 404)
		call(memberCookie, stepPath, `{"Description":"unauthorized"}`, 404)
		call(admin, stepPath, "", 200)
		call(admin, stepPath, `{"Description":"unbound"}`, 409)
		call(admin, fmt.Sprintf("sales/%d/health", rid), "{}", 409)
		call(admin, fmt.Sprintf("sales/%d/identity", rid), `{"Balance":100000}`, 400)
		call(admin, "sales", `{"Provider":"openai","Models":"owner-model","Ratio":1.25,"Enabled":true}`, 204)
		call(memberCookie, "sales", `{"Provider":"openai","Models":"member-model","Ratio":0.85,"Enabled":true}`, 204)
		for _, choice := range []struct {
			raw     any
			enabled bool
			models  string
		}{
			{nil, true, "member-model"}, {`{"Enabled":false}`, false, ""}, {`{"Enabled":true,"Models":"override","Ratio":1.1}`, true, "override"},
		} {
			var resource int64
			if err := scoped.QueryRow(`INSERT INTO supplier_resources(owner_id,name,group_id,status,stage,sale_choice) VALUES(2,'policy-test',0,'checking','pause',$1) RETURNING id`, choice.raw).Scan(&resource); err != nil {
				t.Fatal(err)
			}
			if _, err := scoped.Exec("UPDATE supplier_resources SET status='paused',stage='ready' WHERE id=$1", resource); err != nil {
				t.Fatal(err)
			}
			var admitted bool
			var models string
			if err := scoped.QueryRow("SELECT pool_enabled,coalesce(s.models,'') FROM supplier_resources r LEFT JOIN sale_listings s ON r.id=s.resource_id WHERE r.id=$1", resource).Scan(&admitted, &models); err != nil || admitted != choice.enabled || models != choice.models {
				t.Fatal("policy mismatch", admitted, models, err)
			}
		}
		call(admin, "cl-policy", `{"AutoAdmit":false}`, 204)
		call(admin, "sales", fmt.Sprintf(`{"ID":%d,"Models":"private-model","Ratio":1.25,"Enabled":true}`, rid), 204)
		call(memberCookie, "sales", fmt.Sprintf(`{"ID":%d,"Models":"member-model","Ratio":0.01,"Enabled":false}`, rid), 409)
		memberData := call(memberCookie, "sales", "", 200).Body.String()
		if strings.Contains(memberData, "private-sale") || strings.Contains(memberData, "owner-model") || strings.Contains(memberData, "private-model") || !strings.Contains(memberData, "member-model") {
			t.Fatal("supplier data isolation failed")
		}
		var view struct{ Defaults, Accounts []sale }
		if err := json.Unmarshal(call(admin, "sales", "", 200).Body.Bytes(), &view); err != nil || len(view.Defaults) != 1 || view.Defaults[0].Models != "owner-model" || len(view.Accounts) != 1 || view.Accounts[0].ID != rid || view.Accounts[0].Ratio != 1.25 || !view.Accounts[0].Enabled {
			t.Fatal("other supplier changed owner pricing")
		}
		for _, bad := range []string{
			`{"Provider":"openai","Models":"a","Ratio":0}`,
			`{"Provider":"openai","Models":"a","Ratio":101}`,
			`{"Provider":"openai","Models":"a","Ratio":1,"Owner":1}`,
			`{"Provider":"openai","Models":"a","Ratio":1,"Channel":900,"Listed":true}`,
		} {
			call(memberCookie, "sales", bad, 400)
		}
	})
	t.Run("MemberSelfService", func(t *testing.T) {
		var own, foreign int64
		for owner, dst := range map[int64]*int64{2: &own, 1: &foreign} {
			if err := scoped.QueryRow("INSERT INTO supplier_resources(owner_id,name,provider,group_id,status,stage,upstream_id) VALUES($1,'member-config','openai',77,'paused','ready',$2) RETURNING id", owner, 8000+owner).Scan(dst); err != nil {
				t.Fatal(err)
			}
		}
		current := map[string]any{"id": 8002, "platform": "openai", "concurrency": 10, "priority": 1, "notes": "old", "auto_pause_on_expired": true, "name": "ts-2-member-config", "type": "oauth", "credentials": map[string]any{"api_key": "NEVER_EXPOSE", "model_mapping": map[string]string{"gpt-old": "gpt-old"}}, "group_ids": []int{77}}
		var calls, updates int
		mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			if r.Header.Get("x-api-key") != "test-key" {
				t.Error("wrong auth")
			}
			switch r.URL.Path {
			case "/api/v1/admin/accounts/8002/models":
				json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": []map[string]string{{"id": "gpt-native"}}})
				return
			case "/api/v1/admin/accounts/8002/models/sync-upstream":
				if r.Method != "POST" {
					t.Error("wrong sync method")
				}
				json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"models": []string{"gpt-live"}}})
				return
			case "/api/v1/admin/accounts/bulk-update":
				if r.Method != "POST" {
					t.Error("wrong update method")
				}
				var input struct {
					AccountIDs  []int64 `json:"account_ids"`
					Credentials map[string]any
				}
				if json.NewDecoder(r.Body).Decode(&input) != nil || len(input.AccountIDs) != 1 || input.AccountIDs[0] != 8002 {
					t.Error("wrong bulk target")
				}
				for k, v := range input.Credentials {
					if k != "model_mapping" && k != "intercept_warmup_requests" {
						t.Errorf("unsafe credential field %s", k)
					}
					current["credentials"].(map[string]any)[k] = v
				}
				json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"success": 1, "failed": 0, "success_ids": []int64{8002}}})
				return
			case "/api/v1/admin/accounts/8002":
			default:
				t.Error("wrong upstream account")
			}
			if r.Method == "PUT" {
				updates++
				var input map[string]any
				if json.NewDecoder(r.Body).Decode(&input) != nil {
					t.Error("bad payload")
				}
				for k, v := range input {
					switch k {
					case "name", "concurrency", "priority", "notes", "auto_pause_on_expired", "expires_at", "load_factor":
						current[k] = v
						if k == "load_factor" && v == float64(0) {
							delete(current, k)
						}
					default:
						t.Errorf("unsafe field %s", k)
					}
				}
			}
			json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": current})
		}))
		defer mock.Close()
		t.Setenv("SUB2API_URL", mock.URL)
		t.Setenv("SUB2API_ADMIN_API_KEY", "test-key")
		get := func(id int64) string { return fmt.Sprintf(`{"ID":%d}`, id) }
		call(nil, "center/account-settings", get(own), 401)
		call(memberCookie, "center/account-settings", get(foreign), 409)
		call(memberCookie, "center/update-settings", fmt.Sprintf(`{"ID":%d,"Settings":{"Concurrency":2}}`, foreign), 409)
		if calls != 0 {
			t.Fatal("foreign account reached upstream")
		}
		response := call(memberCookie, "center/account-settings", get(own), 200).Body.String()
		if strings.Contains(response, "NEVER_EXPOSE") || strings.Contains(response, "group_ids") || !strings.Contains(response, `"Concurrency":10`) {
			t.Fatal("bad settings projection", response)
		}
		call(memberCookie, "center/account-models", get(foreign), 409)
		call(memberCookie, "center/account-sync-models", get(foreign), 409)
		if !strings.Contains(call(memberCookie, "center/account-models", get(own), 200).Body.String(), "gpt-native") {
			t.Fatal("native model list missing")
		}
		if !strings.Contains(call(memberCookie, "center/account-sync-models", get(own), 200).Body.String(), "gpt-live") {
			t.Fatal("live model list missing")
		}
		call(memberCookie, "center/update-settings", fmt.Sprintf(`{"ID":%d,"Settings":{"Concurrency":10,"Priority":1,"ProxyID":1}}`, own), 400)
		call(memberCookie, "center/update-settings", fmt.Sprintf(`{"ID":%d,"Settings":{"Concurrency":101,"Priority":1}}`, own), 400)
		if updates != 0 {
			t.Fatal("invalid settings reached upstream")
		}
		body := fmt.Sprintf(`{"ID":%d,"Settings":{"Concurrency":5,"Priority":2,"LoadFactor":3,"Remark":"member","AutoPauseOnExpiry":true}}`, own)
		response = call(memberCookie, "center/update-settings", body, 200).Body.String()
		if updates != 1 || !strings.Contains(response, `"Concurrency":5`) || !strings.Contains(response, `"LoadFactor":3`) {
			t.Fatal("settings not verified", response)
		}
		body2 := fmt.Sprintf(`{"ID":%d,"Settings":{"Name":"renamed","Concurrency":5,"Priority":2,"ClearLoadFactor":true,"Remark":"native","ClearExpiry":true,"AutoPauseOnExpiry":true,"ModelMapping":{"gpt-request":"gpt-live"},"InterceptWarmup":true}}`, own)
		response = call(memberCookie, "center/update-settings", body2, 200).Body.String()
		if !strings.Contains(response, "gpt-live") || !strings.Contains(response, "ts-2-renamed") || strings.Contains(response, "NEVER_EXPOSE") {
			t.Fatal("model editor not verified", response)
		}
		if current["credentials"].(map[string]any)["api_key"] != "NEVER_EXPOSE" {
			t.Fatal("credential overwritten")
		}
		body3 := fmt.Sprintf(`{"ID":%d,"Settings":{"Concurrency":5,"Priority":2,"Remark":"native","AutoPauseOnExpiry":true,"ModelMapping":{}}}`, own)
		call(memberCookie, "center/update-settings", body3, 200)
		if len(current["credentials"].(map[string]any)["model_mapping"].(map[string]any)) != 0 {
			t.Fatal("clear mapping failed")
		}
		call(admin, "cl-policy", `{"AutoAdmit":true}`, 204)
		call(memberCookie, "sales", fmt.Sprintf(`{"ID":%d,"Models":"gpt-test","Ratio":1,"Enabled":true}`, own), 204)
		var admitted bool
		if err := scoped.QueryRow("SELECT pool_enabled FROM supplier_resources WHERE id=$1", own).Scan(&admitted); err != nil || !admitted {
			t.Fatal("first-time admission", err)
		}
		call(memberCookie, "center/update-settings", body, 409)
		if _, err := scoped.Exec("UPDATE sale_listings SET phase='synced' WHERE resource_id=$1", own); err != nil {
			t.Fatal(err)
		}
		if _, err := scoped.Exec("UPDATE supplier_resources SET pool_enabled=false WHERE id=$1", own); err != nil {
			t.Fatal(err)
		}
		call(memberCookie, "sales", fmt.Sprintf(`{"ID":%d,"Models":"gpt-test","Ratio":1.2,"Enabled":true}`, own), 204)
		if err := scoped.QueryRow("SELECT pool_enabled FROM supplier_resources WHERE id=$1", own).Scan(&admitted); err != nil || admitted {
			t.Fatal("existing admin decision overridden", err)
		}
		call(admin, "cl-policy", `{"AutoAdmit":false}`, 204)
	})
	review(4, "suspended", "check", 204)
	call(memberCookie, "sales", "", 403)
	call(memberCookie, "sales", `{"Provider":"openai","Models":"a","Ratio":1}`, 403)
	call(memberCookie, "center/enable", `{"ID":1}`, 403)
	apply(5, 409)
	review(5, "approved", "", 204)
	var count int
	if err := scoped.QueryRow("select count(*) from supplier_history").Scan(&count); err != nil || count != 6 {
		t.Fatal("history mismatch")
	}
	call(admin, "users", `{"ID":1,"RoleID":1,"Enabled":false}`, 403)
	call(admin, "roles", `{"ID":2,"Name":"bad","Permissions":["users.read"]}`, 403)
	call(admin, "roles", `{"Name":"bad","Permissions":["roles.manage"]}`, 400)
	call(admin, "roles", `{"Name":"Review","Permissions":["users.read"]}`, 204)
	var list []User
	if e = json.Unmarshal(call(admin, "users", "", 200).Body.Bytes(), &list); e != nil {
		t.Fatal(e)
	}
	id := list[0].ID
	var reviewRoleID int64
	if e := scoped.QueryRow("SELECT id FROM roles WHERE name='Review'").Scan(&reviewRoleID); e != nil {
		t.Fatal(e)
	}
	assign := func(enabled bool) {
		call(admin, "users", fmt.Sprintf(`{"ID":%d,"RoleID":%d,"Enabled":%t}`, id, reviewRoleID, enabled), 204)
	}
	assign(true)
	call(memberCookie, "me", "", 401)
	staff := login(credentials)
	call(staff, "users", "", 200)
	call(staff, "users", "{}", 403)
	call(admin, "roles", fmt.Sprintf(`{"ID":%d,"Delete":true}`, reviewRoleID), 409)
	call(admin, "roles", fmt.Sprintf(`{"ID":%d,"Name":"Reader","Permissions":["verify.read"]}`, reviewRoleID), 204)
	call(staff, "users", "", 401)
	staff = login(credentials)
	call(staff, "users", "", 403)
	call(staff, "demo/verify?scenario=normal", "", 200)
	assign(false)
	call(staff, "me", "", 401)
	call(nil, "login", credentials, 401)
	assign(true)
	staff = login(credentials)
	other := login(credentials)
	call(staff, "password", `{"Current":"member-test-pass","Password":"changed-test-pass"}`, 204)
	call(other, "me", "", 401)
	call(staff, "me", "", 401)
	call(nil, "login", credentials, 401)
	staff = login(strings.Replace(credentials, "member-test-pass", "changed-test-pass", 1))
	call(admin, "users", fmt.Sprintf(`{"ID":%d,"Revoke":true}`, id), 204)
	call(staff, "me", "", 401)
	call(memberCookie, "integrations/sub2api", "{}", 401)
	if os.Getenv("TEST_LIVE_UPSTREAMS") == "1" {
		for _, name := range []string{"sub2api", "new-api"} {
			var result struct{ Status string }
			resp := call(admin, "integrations/"+name, "{}", 200)
			if json.Unmarshal(resp.Body.Bytes(), &result) != nil || result.Status != "已连接" {
				t.Fatalf("%s: %s", name, result.Status)
			}
			t.Log(name, result.Status)
		}
	}
	call(admin, "audit", "", 200)
	call(admin, "logout", "{}", 204)
	call(admin, "me", "", 401)
}
