package main

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestFederatedClientPreservesMembers(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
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
	if e = migrate(scoped); e != nil {
		t.Fatal(e)
	}
	if e = bootstrap(scoped, "root@example.test", "root-example-password"); e != nil {
		t.Fatal(e)
	}
	var oldID int64
	if e = scoped.QueryRow("INSERT INTO users(email,password_hash) VALUES($1,$2) RETURNING id", "old@example.test", hashPassword("old-long-password")).Scan(&oldID); e != nil {
		t.Fatal(e)
	}
	if _, e = scoped.Exec("INSERT INTO suppliers(user_id,name,description,status) VALUES($1,'Existing supplier','existing data','approved')", oldID); e != nil {
		t.Fatal(e)
	}
	var resourceID int64
	if e = scoped.QueryRow("INSERT INTO supplier_resources(owner_id,name,group_id,status) VALUES($1,'existing-gpt',1,'active') RETURNING id", oldID).Scan(&resourceID); e != nil {
		t.Fatal(e)
	}
	if _, e = scoped.Exec("INSERT INTO supplier_earnings(event_id,owner_id,resource_id,amount,status,earned_at) VALUES('existing',$1,$2,12.34,'settled',now())", oldID, resourceID); e != nil {
		t.Fatal(e)
	}
	nativeUser := newAPIBrowserUser{ID: 101, Username: "legacy", Email: "old@example.test", Status: 1, Role: 1}
	native := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/user/auth/refresh" {
			http.SetCookie(w, &http.Cookie{Name: "new_api_refresh", Value: "new-native", HttpOnly: true, Secure: true, Path: "/api/user/auth"})
			respond(w, map[string]any{"success": true, "data": map[string]any{"access_token": "never-transmitted", "user": nativeUser}})
			return
		}
		if r.URL.Path == "/api/user/" {
			respond(w, map[string]any{"success": true, "data": map[string]any{"items": []newAPIBrowserUser{nativeUser, {ID: 101, Username: "legacy", Email: "old@example.test", Status: 1, Role: 1}}, "total": 2, "page": 1, "page_size": 100}})
			return
		}
		if r.URL.Path == "/api/user/101" {
			respond(w, map[string]any{"success": true, "data": nativeUser})
			return
		}
		http.NotFound(w, r)
	}))
	defer native.Close()
	origin := "https://new.example.test"
	const shop = "https://shop.example.test"
	secret := strings.Repeat("z", 40)
	g, e := newAuthGateway(origin, native.URL, "shop", secret, shop+"/api/federated/callback")
	if e != nil {
		t.Fatal(e)
	}
	internalGateway := httptest.NewServer(g)
	defer internalGateway.Close()
	t.Setenv("AUTH_MODE", "newapi")
	t.Setenv("AUTH_LOCAL_ADMIN", "1")
	t.Setenv("AUTH_GATEWAY_ORIGIN", origin)
	t.Setenv("AUTH_GATEWAY_INTERNAL_URL", internalGateway.URL)
	t.Setenv("AUTH_GATEWAY_CLIENT_ID", "shop")
	t.Setenv("AUTH_GATEWAY_CLIENT_SECRET", secret)
	t.Setenv("NEW_API_URL", native.URL)
	t.Setenv("NEW_API_USER_ID", "1")
	t.Setenv("NEW_API_ACCESS_TOKEN", "qa-only")
	a := app{scoped, shop, true}
	h := a.handler()
	request := func(method, path, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, shop+path, strings.NewReader(body))
		if method == "POST" {
			r.Header.Set("Origin", shop)
			r.Header.Set("Content-Type", "application/json")
		}
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := request("POST", "/api/register", `{"Email":"forbidden@example.test","Password":"test-long-pass"}`); w.Code != 403 {
		t.Fatal("local registration still enabled", w.Code)
	}
	if w := request("POST", "/api/login", `{"Email":"old@example.test","Password":"old-long-password"}`); w.Code != 403 {
		t.Fatal("local login still enabled", w.Code)
	}
	if w := request("POST", "/api/federated/admin-login", `{"Email":"old@example.test","Password":"old-long-password"}`); w.Code != 401 {
		t.Fatal("normal member used emergency login", w.Code)
	}
	admin := request("POST", "/api/federated/admin-login", `{"Email":"root@example.test","Password":"root-example-password"}`)
	if admin.Code != 204 {
		t.Fatal("admin fallback", admin.Code, admin.Body.String())
	}
	adminCookie := admin.Result().Cookies()[0]
	flow := func(local ...*http.Cookie) (string, *http.Cookie) {
		start := request("GET", "/api/federated/start", "")
		destination := start.Header().Get("Location")
		if len(local) > 0 {
			start = request("POST", "/api/federated/link", "{}", local...)
			var payload struct{ URL string }
			if start.Code != 200 || json.Unmarshal(start.Body.Bytes(), &payload) != nil {
				t.Fatal("link start", start.Code, start.Body.String())
			}
			destination = payload.URL
		}
		if len(local) == 0 && start.Code != 303 {
			t.Fatal("start", start.Code, start.Body.String())
		}
		var clientCookie *http.Cookie
		for _, c := range start.Result().Cookies() {
			if c.Name == "__Host-"+federatedFlowCookie {
				clientCookie = c
			}
		}
		if clientCookie == nil {
			t.Fatal("missing client flow")
		}
		gw := func(method, path, body string, c ...*http.Cookie) *httptest.ResponseRecorder {
			r := httptest.NewRequest(method, path, strings.NewReader(body))
			for _, v := range c {
				r.AddCookie(v)
			}
			if method == "POST" {
				r.Header.Set("Origin", origin)
				r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			}
			w := httptest.NewRecorder()
			g.ServeHTTP(w, r)
			return w
		}
		auth := gw("GET", destination, "")
		if auth.Code != 303 {
			t.Fatal("gateway authorize", auth.Code)
		}
		flowCookie := auth.Result().Cookies()[0]
		nativeCookie := &http.Cookie{Name: "new_api_refresh", Value: "dev-native"}
		r := httptest.NewRequest("GET", origin, nil)
		r.AddCookie(flowCookie)
		f, ok := g.browserFlow(r)
		if !ok {
			t.Fatal("no gateway flow")
		}
		complete := gw("POST", origin+gatewayPrefix+"continue", url.Values{"csrf": {f.csrf}}.Encode(), flowCookie, nativeCookie)
		if complete.Code != 303 {
			t.Fatal("gateway callback", complete.Code, complete.Body.String())
		}
		loc, e := url.Parse(complete.Header().Get("Location"))
		if e != nil {
			t.Fatal(e)
		}
		return loc.RequestURI(), clientCookie
	}
	p, cookie := flow()
	bad := request("GET", p, "")
	if !strings.Contains(bad.Header().Get("Location"), "auth_error=") {
		t.Fatal("callback without browser state")
	}
	collision := request("GET", p, "", cookie)
	if !strings.Contains(collision.Header().Get("Location"), "auth_error=") {
		t.Fatal("unsafe email auto-link")
	}
	var count int
	if e = scoped.QueryRow("SELECT count(*) FROM users").Scan(&count); e != nil || count != 2 {
		t.Fatal("email collision created new user")
	}
	link := request("POST", "/api/newapi-directory/link", `{"NewAPIID":101,"UserID":`+strconv.FormatInt(oldID, 10)+`}`, adminCookie)
	if link.Code != 204 {
		t.Fatal("explicit migration", link.Code, link.Body.String())
	}
	p, cookie = flow()
	good := request("GET", p, "", cookie)
	if good.Code != 303 || good.Header().Get("Location") != "/" {
		t.Fatal("login", good.Code, good.Header().Get("Location"), good.Body.String())
	}
	var session *http.Cookie
	for _, c := range good.Result().Cookies() {
		if c.Name == "ts_session" {
			session = c
		}
	}
	if session == nil {
		t.Fatal("no app session")
	}
	me := request("GET", "/api/me", "", session)
	var user User
	if me.Code != 200 || json.Unmarshal(me.Body.Bytes(), &user) != nil || user.ID != oldID || user.RoleID != member {
		t.Fatal("did not preserve existing user", me.Code, me.Body.String())
	}
	replay := request("GET", p, "", cookie)
	if replay.Header().Get("Location") == "/" {
		t.Fatal("client callback replay")
	}
	var amount string
	var saved int64
	if e = scoped.QueryRow("SELECT owner_id,amount::text FROM supplier_earnings WHERE event_id='existing'").Scan(&saved, &amount); e != nil || saved != oldID || amount != "12.340000" {
		t.Fatal("business data changed")
	}
	// A public-domain move must not create another member or lose ownership.
	originalOrigin := origin
	t.Setenv("AUTH_GATEWAY_IDENTITY_ORIGIN", originalOrigin)
	origin = "https://moved.example.test"
	t.Setenv("AUTH_GATEWAY_ORIGIN", origin)
	g, e = newAuthGateway(origin, native.URL, "shop", secret, shop+"/api/federated/callback")
	if e != nil {
		t.Fatal(e)
	}
	movedGateway := httptest.NewServer(g)
	defer movedGateway.Close()
	t.Setenv("AUTH_GATEWAY_INTERNAL_URL", movedGateway.URL)
	p, cookie = flow()
	good = request("GET", p, "", cookie)
	if good.Header().Get("Location") != "/" {
		t.Fatal("login after domain move", good.Header().Get("Location"))
	}
	for _, c := range good.Result().Cookies() {
		if c.Name == "ts_session" {
			session = c
		}
	}
	me = request("GET", "/api/me", "", session)
	if me.Code != 200 || json.Unmarshal(me.Body.Bytes(), &user) != nil || user.ID != oldID {
		t.Fatal("domain move lost original member", me.Code, me.Body.String())
	}
	nativeUser = newAPIBrowserUser{ID: 102, Username: "new", Email: "different@example.test", Status: 1, Role: 100}
	p, cookie = flow()
	good = request("GET", p, "", cookie)
	if good.Header().Get("Location") != "/" {
		t.Fatal("new user login failed", good.Header().Get("Location"))
	}
	for _, c := range good.Result().Cookies() {
		if c.Name == "ts_session" {
			session = c
		}
	}
	me = request("GET", "/api/me", "", session)
	if json.Unmarshal(me.Body.Bytes(), &user) != nil || user.ID == oldID || user.RoleID != root {
		t.Fatal("verified New API Root did not gain root access", me.Code)
	}
	if w := request("GET", "/api/roles", "", session); w.Code != 200 {
		t.Fatal("root configuration backend unavailable", w.Code)
	}
	if w := request("GET", "/api/roles", "", adminCookie); w.Code != 200 {
		t.Fatal("separate emergency root should still work", w.Code)
	}
	// The same immutable New API identity is demoted without losing ownership.
	nativeUser.Role = 10
	p, cookie = flow()
	good = request("GET", p, "", cookie)
	var adminSession *http.Cookie
	for _, c := range good.Result().Cookies() {
		if c.Name == "ts_session" {
			adminSession = c
		}
	}
	if adminSession == nil {
		t.Fatal("missing administrator session")
	}
	if w := request("GET", "/api/roles", "", session); w.Code != 401 {
		t.Fatal("old root session survived role change", w.Code)
	}
	me = request("GET", "/api/me", "", adminSession)
	var adminUser User
	if json.Unmarshal(me.Body.Bytes(), &adminUser) != nil || adminUser.ID != user.ID || adminUser.Role != federatedAdminRoleName || adminUser.RoleID == root {
		t.Fatal("administrator identity/role mismatch", me.Code, me.Body.String())
	}
	if w := request("GET", "/api/extensions/newapi-navigation", "", adminSession); w.Code != 200 {
		t.Fatal("admin cannot configure extensions", w.Code)
	}
	if w := request("GET", "/api/roles", "", adminSession); w.Code != 403 {
		t.Fatal("admin gained root-only permissions", w.Code)
	}
	// A directory role change blocks the existing privileged session even before a fresh login.
	nativeUser.Role = 1
	if e = a.syncDirectorySnapshot(context.Background()); e != nil {
		t.Fatal(e)
	}
	if w := request("GET", "/api/me", "", adminSession); w.Code != 401 {
		t.Fatal("downgraded administrator remained logged in", w.Code)
	}
	nativeUser.Role = 10
	if e = a.syncDirectorySnapshot(context.Background()); e != nil {
		t.Fatal(e)
	}
	if w := request("GET", "/api/me", "", adminSession); w.Code != 401 {
		t.Fatal("revoked session revived", w.Code)
	}
	nativeUser.Role = 1
	p, cookie = flow()
	good = request("GET", p, "", cookie)
	for _, c := range good.Result().Cookies() {
		if c.Name == "ts_session" {
			session = c
		}
	}
	me = request("GET", "/api/me", "", session)
	if json.Unmarshal(me.Body.Bytes(), &adminUser) != nil || adminUser.ID != user.ID || adminUser.RoleID != member {
		t.Fatal("demoted user did not retain ID", me.Code)
	}
	if w := request("GET", "/api/extensions/newapi-navigation", "", session); w.Code != 403 {
		t.Fatal("member retained management access", w.Code)
	}
	if _, e = scoped.Exec("UPDATE newapi_directory SET status=2 WHERE id=102"); e != nil {
		t.Fatal(e)
	}
	if w := request("GET", "/api/me", "", session); w.Code != 401 {
		t.Fatal("disabled upstream user remained logged in")
	}
	if e = scoped.QueryRow("SELECT count(*) FROM users").Scan(&count); e != nil || count != 3 {
		t.Fatal("unexpected member count")
	}
	// Existing local Root ownership still requires explicit dual authentication.
	nativeUser = newAPIBrowserUser{ID: 103, Username: "not-root", Status: 1, Role: 10}
	p, cookie = flow(adminCookie)
	denied := request("GET", p, "", cookie, adminCookie)
	if !strings.Contains(denied.Header().Get("Location"), "auth_error=") {
		t.Fatal("non-root upstream bound local root")
	}
	nativeUser = newAPIBrowserUser{ID: 104, Username: "confirmed-root", Status: 1, Role: 100}
	p, cookie = flow(adminCookie)
	linked := request("GET", p, "", cookie, adminCookie)
	if linked.Header().Get("Location") != "/" {
		t.Fatal("explicit root binding failed", linked.Header().Get("Location"))
	}
	for _, c := range linked.Result().Cookies() {
		if c.Name == "ts_session" {
			session = c
		}
	}
	me = request("GET", "/api/me", "", session)
	if json.Unmarshal(me.Body.Bytes(), &user) != nil || user.ID != 1 || user.RoleID != root {
		t.Fatal("root binding did not preserve local privilege", me.Code)
	}
	if w := request("POST", "/api/federated/admin-login", `{"Email":"root@example.test","Password":"root-example-password"}`); w.Code != 401 {
		t.Fatal("linked root could bypass New API", w.Code)
	}
	p, cookie = flow()
	linked = request("GET", p, "", cookie)
	if linked.Header().Get("Location") != "/" {
		t.Fatal("root subsequent native login failed")
	}
	nativeUser = newAPIBrowserUser{ID: 101, Username: "legacy", Email: "old@example.test", Status: 1, Role: 10}
	p, cookie = flow()
	good = request("GET", p, "", cookie)
	for _, c := range good.Result().Cookies() {
		if c.Name == "ts_session" {
			session = c
		}
	}
	me = request("GET", "/api/me", "", session)
	if json.Unmarshal(me.Body.Bytes(), &user) != nil || user.ID != oldID || user.Role != federatedAdminRoleName {
		t.Fatal("existing member promotion did not preserve identity", me.Code)
	}
	if w := request("POST", "/api/federated/admin-login", `{"Email":"old@example.test","Password":"old-long-password"}`); w.Code != 401 {
		t.Fatal("former member password gained administrator access", w.Code)
	}
	var owner int64
	if e = scoped.QueryRow("SELECT owner_id FROM supplier_earnings WHERE event_id='existing'").Scan(&owner); e != nil || owner != oldID {
		t.Fatal("promotion changed business data", e)
	}
}
