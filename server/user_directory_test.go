package main

import (
	"context"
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

func TestDirectoryPreservesCompleteSnapshot(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("test database required")
	}
	db, e := sql.Open("postgres", dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	schema := "directory_" + hex.EncodeToString(random(8))
	if _, e = db.Exec("CREATE SCHEMA " + schema); e != nil {
		t.Fatal(e)
	}
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	scoped, e := sql.Open("postgres", dsn+" search_path="+schema)
	if e != nil {
		t.Fatal(e)
	}
	defer scoped.Close()
	if e = migrate(scoped); e != nil {
		t.Fatal(e)
	}
	failSnapshot := false
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/user/" || r.Header.Get("Authorization") != "Bearer test-admin" || r.Header.Get("New-Api-User") != "1" {
			w.WriteHeader(403)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if failSnapshot {
			fmt.Fprint(w, `{"success":true,"data":{"page":1,"page_size":100,"total":2,"items":[{"id":2,"username":"partial","status":1}]}}`)
			return
		}
		fmt.Fprint(w, `{"success":true,"data":{"page":1,"page_size":100,"total":1,"items":[{"id":1,"username":"original","status":1,"password":"do-not-copy","access_token":"do-not-copy"}]}}`)
	}))
	defer upstream.Close()
	t.Setenv("NEW_API_URL", upstream.URL)
	t.Setenv("NEW_API_USER_ID", "1")
	t.Setenv("NEW_API_ACCESS_TOKEN", "test-admin")
	a := app{scoped, "http://127.0.0.1:5173", false}
	if e = a.syncDirectory(context.Background()); e != nil {
		t.Fatal(e)
	}
	failSnapshot = true
	if e = a.syncDirectory(context.Background()); e == nil {
		t.Fatal("partial snapshot accepted")
	}
	var n int
	var name, msg string
	if e = scoped.QueryRow("SELECT count(*),min(username) FROM newapi_directory WHERE seen").Scan(&n, &name); e != nil || n != 1 || name != "original" {
		t.Fatal("snapshot overwritten", n, name, e)
	}
	if e = scoped.QueryRow("SELECT last_error FROM newapi_directory_sync WHERE singleton AND last_success IS NOT NULL").Scan(&msg); e != nil || msg == "" {
		t.Fatal("missing failure status", e)
	}
}
func TestSharedBrowserRequiresSameHostAndOptIn(t *testing.T) {
	t.Setenv("SSO_CLIENT_ID", "tokenshop")
	t.Setenv("SSO_CLIENT_SECRET", "01234567890123456789012345678901")
	t.Setenv("SSO_REDIRECT_URI", "http://127.0.0.1:13000/oauth/tokenshop")
	a := app{nil, "http://127.0.0.1:5173", false}
	if a.sharedBrowser() {
		t.Fatal("shared cookies not opted in")
	}
	t.Setenv("SSO_SHARED_BROWSER", "1")
	if !a.sharedBrowser() {
		t.Fatal("same loopback host rejected")
	}
	t.Setenv("SSO_REDIRECT_URI", "https://new.example/oauth/tokenshop")
	a.origin = "https://shop.example"
	a.secure = true
	if a.sharedBrowser() {
		t.Fatal("cross-host cookie bridge enabled")
	}
	t.Setenv("SSO_REDIRECT_URI", "http://new.example/oauth/tokenshop")
	if ssoConfigured() {
		t.Fatal("non-loopback HTTP OAuth allowed")
	}
}

func TestDeletedNewAPIAccountsAreArchived(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("isolated database required")
	}
	db, e := sql.Open("postgres", dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	schema := "deleted_" + hex.EncodeToString(random(8))
	if _, e = db.Exec("CREATE SCHEMA " + schema); e != nil {
		t.Fatal(e)
	}
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	scoped, e := sql.Open("postgres", dsn+" search_path="+schema)
	if e != nil {
		t.Fatal(e)
	}
	defer scoped.Close()
	if e = migrate(scoped); e != nil {
		t.Fatal(e)
	}
	t.Setenv("AUTH_MODE", "newapi")
	t.Setenv("AUTH_GATEWAY_ORIGIN", "https://new.example.test")
	t.Setenv("AUTH_GATEWAY_IDENTITY_ORIGIN", "https://new.example.test")
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := scoped.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO users(id,email,password_hash,role_id) VALUES (1,'root@example.test',$1,2),(2,'soft@example.test',$1,1),(3,'hard@example.test',$1,1),(4,'active@example.test',$1,1),(5,'snake@example.test',$1,1),(6,'local@example.test',$1,1)", []byte{1})
	for id, up := range map[int64]int64{2: 102, 3: 103, 4: 104, 5: 105} {
		exec("INSERT INTO newapi_links(issuer,newapi_id,user_id,oauth_bound) VALUES($1,$2,$3,true)", federationIssuer(), up, id)
		exec("INSERT INTO newapi_directory(id,username,email,status,seen,upstream_role) VALUES($1,$2,'',1,true,1)", up, fmt.Sprint(up))
		exec("INSERT INTO sessions(digest,user_id,expires,auth_source) VALUES($1,$2,now()+interval '1 hour','newapi')", digest(fmt.Sprint(id)), id)
		exec("INSERT INTO suppliers(user_id,name,description,status) VALUES($1,$2,'historical','pending')", id, fmt.Sprint(id))
	}
	exec("INSERT INTO sessions(digest,user_id,expires,auth_source) VALUES($1,1,now()+interval '1 hour','local')", digest("admin"))
	exec("INSERT INTO sessions(digest,user_id,expires,auth_source) VALUES($1,2,now()+interval '1 hour','local')", digest("old-local"))
	exec("INSERT INTO supplier_resources(id,owner_id,name,group_id,status) VALUES(1,2,'history',1,'paused')")
	exec("INSERT INTO supplier_earnings(event_id,owner_id,resource_id,amount,status,earned_at) VALUES('preserved',2,1,8.8,'settled',now())")
	complete := false
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		total := 4
		if complete {
			total = 3
		}
		fmt.Fprintf(w, `{"success":true,"data":{"page":1,"page_size":100,"total":%d,"items":[{"id":102,"username":"soft","status":1,"role":1,"DeletedAt":"2026-12-27T19:10:00Z"},{"id":104,"username":"active","status":1,"role":1,"DeletedAt":null},{"id":105,"username":"snake","status":1,"role":1,"deleted_at":"2026-12-27T19:11:00Z"}]}}`, total)
	}))
	defer upstream.Close()
	t.Setenv("NEW_API_URL", upstream.URL)
	t.Setenv("NEW_API_USER_ID", "1")
	t.Setenv("NEW_API_ACCESS_TOKEN", "qa-only")
	a := app{scoped, "https://shop.example.test", true}
	if e = a.syncDirectory(context.Background()); e == nil {
		t.Fatal("incomplete snapshot accepted")
	}
	var enabled bool
	if e = scoped.QueryRow("SELECT enabled FROM users WHERE id=2").Scan(&enabled); e != nil || !enabled {
		t.Fatal("partial snapshot archived user", e)
	}
	complete = true
	if e = a.syncDirectory(context.Background()); e != nil {
		t.Fatal(e)
	}
	for _, id := range []int{2, 3, 5} {
		var n int
		if e = scoped.QueryRow("SELECT enabled FROM users WHERE id=$1", id).Scan(&enabled); e != nil || enabled {
			t.Fatal("removed user not archived", id, e)
		}
		if e = scoped.QueryRow("SELECT count(*) FROM sessions WHERE user_id=$1", id).Scan(&n); e != nil || n != 0 {
			t.Fatal("removed user session retained", id, e)
		}
	}
	request := func(method, path, body, cookie string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, a.origin+path, strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: "ts_session", Value: cookie})
		if method == "POST" {
			r.Header.Set("Origin", a.origin)
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, r)
		return w
	}
	if w := request("GET", "/api/me", "", "2"); w.Code != 401 {
		t.Fatal("deleted session usable", w.Code)
	}
	if w := request("GET", "/api/me", "", "4"); w.Code != 200 {
		t.Fatal("active session affected", w.Code)
	}
	var users []User
	w := request("GET", "/api/users", "", "admin")
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &users) != nil {
		t.Fatal("account list failed", w.Code, w.Body.String())
	}
	if len(users) != 3 {
		t.Fatal("active account list contains removed users", users)
	}
	var suppliers []supplier
	w = request("GET", "/api/suppliers", "", "admin")
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &suppliers) != nil || len(suppliers) != 1 || suppliers[0].ID != 4 {
		t.Fatal("removed supplier still in review", w.Code, w.Body.String())
	}
	if w = request("POST", "/api/suppliers", `{"ID":2,"Revision":1,"Status":"approved","Reason":""}`, "admin"); w.Code != 409 {
		t.Fatal("stale review accepted", w.Code, w.Body.String())
	}
	if w = request("POST", "/api/users", `{"ID":2,"RoleID":1,"Enabled":true}`, "admin"); w.Code != 409 {
		t.Fatal("removed account re-enabled", w.Code, w.Body.String())
	}
	var amount string
	if e = scoped.QueryRow("SELECT amount::text FROM supplier_earnings WHERE event_id='preserved'").Scan(&amount); e != nil || amount != "8.800000" {
		t.Fatal("earnings changed", e, amount)
	}
	if e = a.syncDirectory(context.Background()); e != nil {
		t.Fatal("repeat sync failed", e)
	}
}
