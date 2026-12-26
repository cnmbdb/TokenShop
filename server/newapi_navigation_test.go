package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestNavValidation(t *testing.T) {
	for _, tc := range []struct {
		url         string
		local, want bool
	}{{"https://tokenshop.example/#/users", false, true}, {"http://127.0.0.1:5173", true, true}, {"http://127.0.0.1:5173", false, false}, {"http://evil.example/", true, false}, {"javascript:alert(1)", true, false}, {"https://user:pass@evil.example/", false, false}, {"//evil.example", true, false}, {"https://evil.example\\@good.example", false, false}} {
		c := navConfig{Items: []navItem{{Title: " 加入托售 Token ", URL: tc.url, Enabled: true}}}
		if got := validateNav(&c, tc.local); got != tc.want {
			t.Errorf("validation %q got %t", tc.url, got)
		}
	}
	for _, body := range []string{`null`, `{}`, `{"Enabled":true,"Items":[],"Revision":0}{}`, `{"Enabled":true,"Items":[],"Revision":0,"Other":1}`} {
		w := httptest.NewRecorder()
		if decodeNav(w, httptest.NewRequest("POST", "/", strings.NewReader(body)), &navConfig{}) || w.Code != 400 {
			t.Fatalf("invalid body accepted: %s", body)
		}
	}
}
func TestNavHTMLAndCookies(t *testing.T) {
	source := []byte(`<!doctype html><HTML><HEAD><meta charset="utf-8"></HEAD><body>original</body></HTML>`)
	out, changed := addNavMarkup(source)
	if !changed || !bytes.Contains(out, navInjection) || !bytes.Contains(out, []byte("original")) {
		t.Fatal("injection failed")
	}
	if _, changed = addNavMarkup(out); changed {
		t.Fatal("duplicated injection")
	}
	req := httptest.NewRequest("GET", "http://example.test/", nil)
	req.Header.Set("Accept", "text/html")
	req.Header.Set("Cookie", "new_api_refresh=abc; ts_session=hidden; other=hello%20world")
	stripShopCookie(req)
	if req.Header.Get("Cookie") != "new_api_refresh=abc; other=hello%20world" {
		t.Fatal("cookie isolation")
	}
	for _, tc := range []struct {
		path, contentType string
		want              bool
	}{{"/", "text/html", true}, {"/api/status", "text/html", false}, {"/v1/chat/completions", "text/html", false}, {"/", "text/event-stream", false}, {"/", "application/json", false}} {
		r := httptest.NewRequest("GET", "http://example.test"+tc.path, nil)
		r.Header.Set("Accept", "text/html")
		response := &http.Response{StatusCode: 200, Request: r, Header: http.Header{"Content-Type": {tc.contentType}, "ETag": {"old"}}, Body: io.NopCloser(bytes.NewReader(source)), ContentLength: int64(len(source))}
		if e := injectNavResponse(response); e != nil {
			t.Fatal(e)
		}
		b, _ := io.ReadAll(response.Body)
		if bytes.Contains(b, navInjection) != tc.want {
			t.Fatalf("unexpected injection %s %s", tc.path, tc.contentType)
		}
		if tc.want && (response.Header.Get("ETag") != "" || response.Header.Get("Cache-Control") != "no-store") {
			t.Fatal("stale HTTP cache")
		}
	}
}
func TestNavigationExtensionDB(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("test database required")
	}
	db, e := sql.Open("postgres", dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	schema := fmt.Sprintf("nav_%x", random(8))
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
	if e = bootstrap(scoped, "navroot@example.test", "qa-long-password"); e != nil {
		t.Fatal(e)
	}
	a := app{scoped, "http://127.0.0.1:5173", false}
	h := a.handler()
	call := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if method != "GET" {
			r.Header.Set("Origin", a.origin)
			r.Header.Set("Content-Type", "application/json")
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if got := call("GET", "/api/extensions/newapi-navigation", "", nil).Code; got != 401 {
		t.Fatal(got)
	}
	login := call("POST", "/api/login", `{"Email":"navroot@example.test","Password":"qa-long-password"}`, nil)
	if login.Code != 204 {
		t.Fatal(login.Code)
	}
	rootCookie := login.Result().Cookies()[0]
	reg := call("POST", "/api/register", `{"Email":"navmember@example.test","Password":"qa-long-password"}`, nil)
	if reg.Code != 201 {
		t.Fatal(reg.Code)
	}
	m := call("POST", "/api/login", `{"Email":"navmember@example.test","Password":"qa-long-password"}`, nil)
	if m.Code != 204 {
		t.Fatal(m.Code)
	}
	if got := call("GET", "/api/extensions/newapi-navigation", "", m.Result().Cookies()[0]).Code; got != 403 {
		t.Fatal(got)
	}
	c, e := a.loadNav(context.Background(), scoped)
	if e != nil || c.Enabled || len(c.Items) != 1 || c.Items[0].URL != a.origin {
		t.Fatal("default off", e)
	}
	c.Enabled = true
	raw, _ := json.Marshal(c)
	if got := call("POST", "/api/extensions/newapi-navigation", string(raw), rootCookie).Code; got != 204 {
		t.Fatal(got)
	}
	if got := call("POST", "/api/extensions/newapi-navigation", string(raw), rootCookie).Code; got != 409 {
		t.Fatal("stale revision", got)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/user/auth/refresh" {
			cookie, _ := r.Cookie("new_api_refresh")
			role := 1
			if cookie != nil && cookie.Value == "root" {
				role = 100
			}
			http.SetCookie(w, &http.Cookie{Name: "new_api_refresh", Value: "rotated", Path: "/api/user/auth", HttpOnly: true})
			http.SetCookie(w, &http.Cookie{Name: "new_api_has_session", Value: "1", Path: "/"})
			respond(w, map[string]any{"success": true, "data": map[string]any{"access_token": "test-only", "user": map[string]any{"id": 9, "role": role, "status": 1}}})
			return
		}
		if r.URL.Path == "/v1/chat/completions" {
			if strings.Contains(r.Header.Get("Cookie"), "ts_session") {
				t.Error("leaked TokenShop cookie")
			}
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: original\n\n")
			return
		}
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<html><head></head><body>official site</body></html>")
	}))
	defer upstream.Close()
	t.Setenv("NEW_API_URL", upstream.URL)
	origin, _ := url.Parse("http://127.0.0.1:13000")
	target, _ := url.Parse(upstream.URL)
	proxy := a.navProxy(origin, target)
	proxyCall := func(method, p, originHeader, role, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, origin.String()+p, strings.NewReader(body))
		r.Header.Set("Origin", originHeader)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "text/html")
		if role != "" {
			r.AddCookie(&http.Cookie{Name: "new_api_refresh", Value: role})
		}
		r.AddCookie(&http.Cookie{Name: "ts_session", Value: "private"})
		w := httptest.NewRecorder()
		proxy.ServeHTTP(w, r)
		return w
	}
	if got := proxyCall("GET", "/", "", "", ""); !strings.Contains(got.Body.String(), navBase+"index.js") {
		t.Fatal("enabled HTML not injected", got.Code)
	}
	if got := proxyCall("POST", "/v1/chat/completions", "", "", ""); got.Body.String() != "data: original\n\n" {
		t.Fatal("relay changed")
	}
	c, e = a.loadNav(context.Background(), scoped)
	if e != nil || c.Revision != 1 {
		t.Fatal(c, e)
	}
	c.Items[0].Title = "供应商中心"
	raw, _ = json.Marshal(c)
	if got := proxyCall("POST", navWritePath, "http://untrusted.test", "root", string(raw)).Code; got != 403 {
		t.Fatal("CSRF", got)
	}
	if got := proxyCall("POST", navWritePath, origin.String(), "member", string(raw)).Code; got != 403 {
		t.Fatal("member save", got)
	}
	if got := proxyCall("POST", navWritePath, origin.String(), "root", string(raw)).Code; got != 204 {
		t.Fatal("Root save", got)
	}
	c, e = a.loadNav(context.Background(), scoped)
	if e != nil || c.Revision != 2 || c.Items[0].Title != "供应商中心" {
		t.Fatal(c, e)
	}
	c.Enabled = false
	raw, _ = json.Marshal(c)
	if got := call("POST", "/api/extensions/newapi-navigation", string(raw), rootCookie).Code; got != 204 {
		t.Fatal(got)
	}
	if got := proxyCall("GET", "/", "", "", ""); strings.Contains(got.Body.String(), navBase) {
		t.Fatal("disabled injected")
	}
	if got := proxyCall("POST", navWritePath, origin.String(), "root", string(raw)).Code; got != 403 {
		t.Fatal("disabled root editor", got)
	}
	var n int
	if e = scoped.QueryRow("SELECT count(*) FROM newapi_navigation_audit").Scan(&n); e != nil || n != 3 {
		t.Fatal("audit", n, e)
	}
}
