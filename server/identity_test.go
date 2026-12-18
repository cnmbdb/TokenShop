package main

import (
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// Use a fresh namespace for every run. Never migrate the default database schema.
func TestIdentity(t *testing.T) {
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
		if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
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
	call(memberCookie, "integrations/new-api", "{}", 403)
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
	review(3, "approved", "", 204)
	call(memberCookie, "suppliers", "", 403)
	apply(4, 409)
	review(4, "suspended", "check", 204)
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
	assign := func(enabled bool) {
		call(admin, "users", fmt.Sprintf(`{"ID":%d,"RoleID":4,"Enabled":%t}`, id, enabled), 204)
	}
	assign(true)
	call(memberCookie, "me", "", 401)
	staff := login(credentials)
	call(staff, "users", "", 200)
	call(staff, "users", "{}", 403)
	call(admin, "roles", `{"ID":4,"Delete":true}`, 409)
	call(admin, "roles", `{"ID":4,"Name":"Reader","Permissions":["verify.read"]}`, 204)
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
