package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestLocalSale(t *testing.T) {
	if os.Getenv("TS_SALE_QA") == "" {
		t.Skip("requires disposable local New API and PostgreSQL")
	}
	t.Setenv("SUB2API_URL", "http://sub2api:8080")
	t.Setenv("SUB2API_ADMIN_JWT", os.Getenv("TS_TEST_LOCAL_SUB_JWT"))
	t.Setenv("NEW_API_URL", "http://ts-sale-qa:3000")
	t.Setenv("NEW_API_USER_ID", "1")
	t.Setenv("SUB2API_OAUTH_GROUP_ID", "2")
	t.Setenv("TS_AUTO_PROVISION", "false")
	autoCL := os.Getenv("TS_DIRECT_CL") == "1"
	if autoCL {
		t.Setenv("TS_SERVICE_INITIAL_BALANCE", "0.05")
	} else {
		t.Setenv("TS_SERVICE_INITIAL_BALANCE", "0")
	}
	db, err := sql.Open("postgres", os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = migrate(db); err != nil {
		t.Fatal(err)
	}
	if err = bootstrap(db, "test@example.test", "dummy-test-pass"); err != nil {
		t.Fatal(err)
	}
	a := app{db, "https://test.example", true}
	h := a.handler()
	var cookie *http.Cookie
	call := func(path, body string) *httptest.ResponseRecorder {
		method := "POST"
		if body == "" {
			method = "GET"
		}
		r := httptest.NewRequest(method, "/api/"+path, strings.NewReader(body))
		if cookie != nil {
			r.AddCookie(cookie)
		}
		r.Header.Set("Origin", a.origin)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code >= 300 {
			t.Fatalf("%s %d %s", path, w.Code, w.Body.String())
		}
		return w
	}
	admin := call("login", `{"Email":"test@example.test","Password":"dummy-test-pass"}`).Result().Cookies()[0]
	const login = `{"Email":"supplier@example.test","Password":"supplier-test-pass"}`
	call("register", login)
	member := call("login", login).Result().Cookies()[0]
	cookie = member
	call("supplier", `{"Name":"demo","Description":"test"}`)
	cookie = admin
	var pending []supplier
	if err = json.Unmarshal(call("suppliers", "").Body.Bytes(), &pending); err != nil || len(pending) != 1 {
		t.Fatal("supplier application missing")
	}
	owner := pending[0].ID
	call("suppliers", fmt.Sprintf(`{"ID":%d,"Revision":1,"Status":"approved"}`, owner))
	if autoCL {
		call("cl-policy", `{"AutoAdmit":true}`)
	}
	cookie = member
	id := time.Now().Unix()
	if _, err = db.Exec(fmt.Sprintf("ALTER SEQUENCE supplier_resources_id_seq RESTART WITH %d", id)); err != nil {
		t.Fatal(err)
	}
	if autoCL {
		call("center/manual", fmt.Sprintf(`{"Name":"saleqa-%d","Provider":"openai","Credentials":{"api_key":"dummy-%d"},"Sale":{"Enabled":true,"Models":"gpt-4o","Ratio":1.25}}`, id, id))
	} else {
		call("sales", `{"Provider":"openai","Models":"gpt-4o","Enabled":true,"Ratio":1.25}`)
		call("center/manual", fmt.Sprintf(`{"Name":"saleqa-%d","Provider":"openai","Credentials":{"api_key":"dummy-%d"}}`, id, id))
	}
	ctx := context.Background()
	deleted := false
	defer func() {
		var account, group, user, channel int64
		if db.QueryRow("select upstream_id,group_id,coalesce(service_user_id,0),coalesce(channel_id,0) from supplier_resources where id=$1", id).Scan(&account, &group, &user, &channel) != nil {
			return
		}
		t.Log("QA identifiers", id, account, group, user, channel)
		if !deleted {
			if err := sub2apiRequest(ctx, "DELETE", fmt.Sprintf("accounts/%d", account), nil); err != nil {
				t.Error("cleanup account")
			}
		}
		if user > 0 {
			if err := sub2apiRequest(ctx, "DELETE", fmt.Sprintf("users/%d", user), nil); err != nil {
				t.Error("cleanup user")
			}
		}
		if group > 2 {
			if err := sub2apiRequest(ctx, "DELETE", fmt.Sprintf("groups/%d", group), nil); err != nil {
				t.Error("cleanup group")
			}
		}
	}()
	read := func() sale {
		var response struct{ Accounts []sale }
		if json.Unmarshal(call("sales", "").Body.Bytes(), &response) != nil || len(response.Accounts) != 1 {
			t.Fatal("sales read")
		}
		return response.Accounts[0]
	}
	workerCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); a.saleWorker(workerCtx) }()
	defer func() { cancel(); <-done }()
	awaitSync := func(listed bool) {
		deadline := time.Now().Add(45 * time.Second)
		for {
			v := read()
			if v.Phase == "synced" && v.Listed == listed {
				t.Log(v)
				return
			}
			if v.Issue != "" || time.Now().After(deadline) {
				t.Fatal("worker sync failed", v)
			}
			// The normal process runs a monitor continuously. In this isolated
			// test it is not running; allow the actual upstream channel cache
			// to settle and exercise the same reconciliation path.
			if listed && v.Phase == "synced" && v.Channel > 0 {
				_ = a.checkNode(id)
				time.Sleep(time.Second)
			} else {
				time.Sleep(200 * time.Millisecond)
			}
		}
	}
	checkBuyer := func(expected float64) {
		t.Helper()
		var groups map[string]struct{ Ratio float64 }
		if e := newAPIRequest(ctx, "GET", "user/self/groups", nil, &groups); e != nil {
			t.Fatal(e)
		}
		if _, ok := groups["default"]; !ok {
			t.Fatal("default group disappeared")
		}
		entry, found := groups[saleGroup(owner, id)]
		if found != (expected != 0) || entry.Ratio != expected {
			t.Fatalf("buyer visibility=%v price=%v want=%v", found, entry.Ratio, expected)
		}
		t.Log("buyer price", expected)
	}
	if autoCL {
		awaitSync(true)
		if !read().Approved || read().Applied != 1.25 {
			t.Fatal("automatic listing failed")
		}
		t.Log("automatic CL listed without manual approval or balance update")
	} else {
		awaitSync(false)
		checkBuyer(0)
		if read().Applied != 1.25 {
			t.Fatal("price not applied")
		}
		cookie = admin
		call("pool", fmt.Sprintf(`{"ID":%d,"Enabled":true}`, id))
		cookie = member
		if v := read(); v.Listed || v.Health != "Sub2API 服务用户余额不足" {
			t.Fatal("zero balance was not gated", v)
		}
		var service int64
		if err = db.QueryRow("SELECT service_user_id FROM supplier_resources WHERE id=$1", id).Scan(&service); err != nil {
			t.Fatal(err)
		}
		if err = sub2apiRequest(ctx, "POST", fmt.Sprintf("users/%d/balance", service), map[string]any{"balance": 0.01, "operation": "set", "notes": "disposable QA account"}); err != nil {
			t.Fatal("QA service balance setup", err)
		}
		if err = a.checkNode(id); err != nil {
			t.Fatal(err)
		}
		t.Log(read())
		if !read().Listed {
			t.Fatal("listing not available")
		}
	}
	checkBuyer(1.25)
	if os.Getenv("TS_STEP_QA") == "1" {
		for _, step := range []string{"group", "identity", "key", "channel", "price"} {
			path := fmt.Sprintf("sales/%d/%s", id, step)
			var v saleStepView
			if json.Unmarshal(call(path, "").Body.Bytes(), &v) != nil || v.State != "verified" {
				t.Fatalf("native step %s not verified: %+v", step, v)
			}
		}
		call(fmt.Sprintf("sales/%d/group", id), `{"Description":"local native group QA"}`)
		call(fmt.Sprintf("sales/%d/identity", id), `{"Description":"local service QA","Concurrency":1}`)
		for _, step := range []string{"group", "identity"} {
			var v saleStepView
			if json.Unmarshal(call(fmt.Sprintf("sales/%d/%s", id, step), "").Body.Bytes(), &v) != nil || v.Description == nil || !strings.Contains(*v.Description, "QA") {
				t.Fatal("native save readback", step)
			}
		}
		call("sales", fmt.Sprintf(`{"ID":%d,"Provider":"openai","Models":"gpt-4o,gpt-test","Ratio":1.25,"Enabled":true}`, id))
		awaitSync(true)
		var channelView saleStepView
		json.Unmarshal(call(fmt.Sprintf("sales/%d/channel", id), "").Body.Bytes(), &channelView)
		if channelView.State != "verified" || !strings.Contains(fmt.Sprint(channelView.Fields), "gpt-4o,gpt-test") {
			t.Fatal("native model list not updated", channelView)
		}
		call("sales", fmt.Sprintf(`{"ID":%d,"Provider":"openai","Models":"gpt-4o","Ratio":1.25,"Enabled":true}`, id))
		awaitSync(true)
		t.Log("native group/service fields saved, key read without secret, mapped channel model patch verified")
	}
	if os.Getenv("TS_RELAY_QA") == "1" {
		var upstream int64
		if err := db.QueryRow("SELECT upstream_id FROM supplier_resources WHERE id=$1", id).Scan(&upstream); err != nil {
			t.Fatal(err)
		}
		if err := sub2apiRequest(ctx, "PUT", fmt.Sprintf("accounts/%d", upstream), map[string]any{"credentials": map[string]string{"api_key": "dummy-test-only", "base_url": "http://ts-qa-model:8080"}}); err != nil {
			t.Fatal("configure QA model", err)
		}
		checkRelay(t, ctx, saleGroup(owner, id), read().Channel, 1.25)
	}
	resource := fmt.Sprintf(`{"ID":%d}`, id)
	call("center/pause", resource)
	checkBuyer(0)
	if read().Listed {
		t.Fatal("paused account still listed")
	}
	call("center/enable", resource)
	checkBuyer(1.25)
	// Simulate an administrator changing this test group's price outside TokenShop.
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = setSalePrice(ctx, tx, owner, id, 1.5); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = a.checkNode(id); err != nil {
		t.Fatal(err)
	}
	v := read()
	if v.Listed || !strings.Contains(v.Health, "倍率不一致") {
		t.Fatal("price drift was not gated", v)
	}
	var remote struct{ Status int }
	if !poolAPI(ctx, false, fmt.Sprintf("/api/channel/%d", v.Channel), 0, &remote) || remote.Status != 2 {
		t.Fatal("price drift left channel active")
	}
	checkBuyer(0)
	t.Log("external pricing gate verified")
	for _, flag := range []bool{true, false} {
		call("sales", fmt.Sprintf(`{"ID":%d,"Models":"gpt-4o","Enabled":%t,"Ratio":0.85}`, id, flag))
		awaitSync(flag)
		if flag {
			checkBuyer(0.85)
			if os.Getenv("TS_RELAY_QA") == "1" {
				checkRelay(t, ctx, saleGroup(owner, id), read().Channel, 0.85)
			}
		} else {
			checkBuyer(0)
		}
		v := read()
		t.Log(v)
		if v.Applied != 0.85 || v.Listed != flag || v.Phase != "synced" {
			t.Fatal("repricing or stop failed")
		}
	}
	call("sales", fmt.Sprintf(`{"ID":%d,"Models":"gpt-4o","Enabled":true,"Ratio":0.85}`, id))
	awaitSync(true)
	checkBuyer(0.85)
	call("center/delete", resource)
	deleted = true
	checkBuyer(0)
	if !poolAPI(ctx, false, fmt.Sprintf("/api/channel/%d", v.Channel), 0, &remote) || remote.Status != 2 {
		t.Fatal("deleted account channel still active")
	}
	t.Log("pause, resume and deletion verified")
}

func checkRelay(t *testing.T, ctx context.Context, group string, channel int64, ratio float64) {
	t.Helper()
	name := "qa-" + nonce()[:12]
	if e := newAPIRequest(ctx, "POST", "token/", map[string]any{"name": name, "group": group, "unlimited_quota": true, "expired_time": time.Now().Add(time.Minute * 5).Unix()}, nil); e != nil {
		t.Fatal("create test token", e)
	}
	var list struct {
		Items []struct {
			ID          int64
			Name, Group string
		}
	}
	if e := newAPIRequest(ctx, "GET", "token/?p=1&page_size=20", nil, &list); e != nil {
		t.Fatal("list tokens", e)
	}
	var id int64
	for _, item := range list.Items {
		if item.Name == name && item.Group == group {
			id = item.ID
		}
	}
	if id <= 0 {
		t.Fatal("missing buyer token")
	}
	path := fmt.Sprintf("token/%d", id)
	defer func() {
		if e := newAPIRequest(ctx, "DELETE", path, nil, nil); e != nil {
			t.Error("token cleanup", e)
		}
	}()
	var token struct{ Key string }
	if e := newAPIRequest(ctx, "POST", path+"/key", map[string]string{}, &token); e != nil || token.Key == "" {
		t.Fatal("token key", e)
	}
	req, _ := http.NewRequestWithContext(ctx, "POST", "http://ts-sale-qa:3000/v1/chat/completions", strings.NewReader(`{"model":"gpt-4o","messages":[{"role":"user","content":"sample"}]}`))
	req.Header.Set("Authorization", "Bearer sk-"+token.Key)
	req.Header.Set("Content-Type", "application/json")
	resp, e := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if e != nil {
		t.Fatal(e)
	}
	defer resp.Body.Close()
	var out struct {
		Choices []struct{ Message struct{ Content string } }
		Error   struct {
			Code any
			Type string
		}
	}
	if json.NewDecoder(resp.Body).Decode(&out) != nil || len(out.Choices) != 1 || out.Choices[0].Message.Content != "test-result" {
		t.Fatal("relay failed", resp.StatusCode, out.Error)
	}
	for i := 0; i < 15; i++ {
		var logs struct {
			Items []struct {
				Channel int64
				Quota   int
				Token   string `json:"token_name"`
				Other   string
			}
		}
		if e := newAPIRequest(ctx, "GET", "log/?p=1&page_size=10", nil, &logs); e != nil {
			t.Fatal(e)
		}
		for _, row := range logs.Items {
			if row.Token != name || row.Channel != channel {
				continue
			}
			var details struct {
				Ratio float64 `json:"group_ratio"`
			}
			if json.Unmarshal([]byte(row.Other), &details) != nil || details.Ratio != ratio || row.Quota <= 0 {
				t.Fatal("billing mismatch", details.Ratio, row.Quota)
			}
			// The disposable image ships with gpt-4o at 1.25 units per
			// input token and 5 units per output token, rounded half up.
			expected := int((1000*1.25+100*5)*ratio + 0.5)
			if row.Quota != expected {
				t.Fatalf("group %.2f charged %d, expected %d", ratio, row.Quota, expected)
			}
			t.Log("verified relay and billing", channel, ratio, row.Quota)
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatal("no matching charge")
}
