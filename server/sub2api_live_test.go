package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"testing"
	"time"
)

// Local-only opt-in test. Creates disposable accounts with dummy keys and
// deletes them after checking the unique owner-prefixed name.
func TestLocalSub2API(t *testing.T) {
	if os.Getenv("TS_TEST_LOCAL_SUB_JWT") == "" {
		t.Skip("requires a local Sub2API test instance")
	}
	testIdentity(t, true)
}
func checkSub2API(t *testing.T, db *sql.DB, call func(string, string) (int, string)) {
	t.Setenv("SUB2API_URL", "http://sub2api:8080")
	t.Setenv("SUB2API_ADMIN_JWT", os.Getenv("TS_TEST_LOCAL_SUB_JWT"))
	t.Setenv("SUB2API_ADMIN_API_KEY", "")
	t.Setenv("TS_AUTO_PROVISION", "false")
	t.Setenv("SUB2API_OAUTH_GROUP_ID", "2")
	status, body := call("gemini-capabilities", "{}")
	var caps struct{ AIStudio *bool }
	if status != 200 || json.Unmarshal([]byte(body), &caps) != nil || caps.AIStudio == nil {
		t.Fatal("Gemini capabilities unavailable", status)
	}
	t.Log("Gemini AI Studio OAuth enabled:", *caps.AIStudio)
	// Keep authorization URL generation, creation, readback and deletion real.
	// Replace only the provider code exchange; this suite never signs in.
	upstream, _ := url.Parse("http://sub2api:8080")
	proxy := httputil.NewSingleHostReverseProxy(upstream)
	testServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/admin/accounts/exchange-code", "/api/v1/admin/accounts/exchange-setup-token-code", "/api/v1/admin/openai/exchange-code", "/api/v1/admin/gemini/oauth/exchange-code", "/api/v1/admin/grok/oauth/exchange-code", "/api/v1/admin/antigravity/oauth/exchange-code":
			var payload map[string]string
			if json.NewDecoder(r.Body).Decode(&payload) != nil || payload["session_id"] == "" || payload["code"] != "dummy-code" {
				http.Error(w, "invalid test exchange", 400)
				return
			}
			creds := map[string]any{"access_token": "test-only-" + nonce(), "expires_at": time.Now().Add(time.Hour).Unix()}
			if method := payload["oauth_type"]; method != "" {
				creds["oauth_type"] = method
			}
			json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": creds})
		default:
			proxy.ServeHTTP(w, r)
		}
	}))
	defer testServer.Close()
	t.Setenv("SUB2API_URL", testServer.URL)
	for _, c := range [][2]string{{"openai", "oauth"}, {"anthropic", "oauth"}, {"anthropic", "setup-token"}, {"gemini", "google_one"}, {"gemini", "code_assist"}, {"grok", "oauth"}, {"antigravity", "oauth"}} {
		p, method := c[0], c[1]
		name := "test-" + p + "-" + nonce()[:10]
		data, _ := json.Marshal(map[string]string{"Name": name, "Provider": p, "AuthMethod": method})
		status, body := call("start", string(data))
		var reply struct{ URL string }
		json.Unmarshal([]byte(body), &reply)
		u, e := url.Parse(reply.URL)
		if status != 200 || e != nil || u.Scheme != "https" || u.Query().Get("state") == "" {
			t.Errorf("%s %s start %d", p, method, status)
			continue
		}
		cb, _ := json.Marshal(map[string]any{"Provider": p, "State": u.Query().Get("state"), "Code": "dummy-code", "Settings": accountSettings{Concurrency: 10, Priority: 1, AutoPauseOnExpiry: true}})
		status, _ = call("finish", string(cb))
		var id int64
		err := db.QueryRow("SELECT upstream_id FROM supplier_resources WHERE name=$1", name).Scan(&id)
		if status != 204 || err != nil {
			t.Errorf("%s %s finish %d", p, method, status)
		}
		if id > 0 {
			kind := "oauth"
			if method == "setup-token" {
				kind = method
			}
			verifyAccount(t, id, name, p, method, kind)
		}
	}
	if os.Getenv("TS_TEST_OAUTH_ONLY") == "1" {
		return
	}
	for p, modes := range routesByChannel {
		for mode := range modes {
			checkKey(t, p, mode, call)
		}
		if _, err := db.Exec("DELETE FROM attempts WHERE subject LIKE 'manual-account:%'"); err != nil {
			t.Fatal(err)
		}
	}
	// Reset only the ephemeral schema's per-supplier test window.
	if _, err := db.Exec("DELETE FROM attempts WHERE subject LIKE 'manual-account:%'"); err != nil {
		t.Fatal(err)
	}
	for p := range singleEndpoints {
		checkKey(t, p, "api_key", call)
	}
}
func checkKey(t *testing.T, p, mode string, call func(string, string) (int, string)) {
	name := "test-" + p + "-" + nonce()[:10]
	req, _ := json.Marshal(map[string]any{"Name": name, "Provider": p, "Credentials": map[string]string{"account_mode": mode, "api_key": "dummy-test-only-" + nonce()}, "Settings": accountSettings{Concurrency: 10, Priority: 1, AutoPauseOnExpiry: true}})
	status, body := call("manual", string(req))
	if status != 200 {
		t.Errorf("%s create %d %s", p, status, body)
		return
	}
	var created struct{ ID int64 }
	if json.Unmarshal([]byte(body), &created) != nil || created.ID <= 0 {
		t.Fatal("missing id")
	}
	verifyAccount(t, created.ID, name, p, mode, "apikey")
}
func verifyAccount(t *testing.T, id int64, name, p, mode, kind string) {
	path := fmt.Sprintf("accounts/%d", id)
	reqGet, _ := http.NewRequest("GET", "http://sub2api:8080/api/v1/admin/"+path, nil)
	reqGet.Header.Set("Authorization", "Bearer "+os.Getenv("TS_TEST_LOCAL_SUB_JWT"))
	res, err := http.DefaultClient.Do(reqGet)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var result struct {
		Data struct{ Name, Platform, Status, Type string }
	}
	if json.NewDecoder(res.Body).Decode(&result) != nil || result.Data.Name != "ts-2-"+name {
		t.Errorf("could not verify test ownership: %s %d", p, id)
		return
	}
	if err := sub2apiRequest(context.Background(), "DELETE", path, nil); err != nil {
		t.Error("cleanup", p, id)
	}
	if result.Data.Status != "inactive" || result.Data.Platform != p || result.Data.Type != kind {
		t.Error("unexpected state", p, result.Data.Status, result.Data.Platform, result.Data.Type)
		return
	}
	t.Log(p, mode, "created and verified inactive")
}
