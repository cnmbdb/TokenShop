package main

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func testNavJWT(id int, issued int64, kind string) string {
	b, _ := json.Marshal(map[string]any{"iss": "new-api", "aud": []string{"new-api-dashboard"}, "sub": fmt.Sprint(id), "sid": "test-session", "token_use": kind, "iat": issued, "exp": issued + 900})
	return "header." + base64.RawURLEncoding.EncodeToString(b) + ".signature"
}
func TestNavScriptOriginAndAssets(t *testing.T) {
	a := app{nil, "https://shop.example", true}
	for _, origin := range []string{"", "http://evil.example", "https://api.example/", "https://api.example/path", "https://user@api.example", "https://shop.example", "https://api.example?x=1"} {
		t.Setenv("NEW_API_SCRIPT_ORIGIN", origin)
		if _, ok := a.scriptOrigin(); ok {
			t.Fatalf("accepted %q", origin)
		}
	}
	t.Setenv("NEW_API_SCRIPT_ORIGIN", "https://api.example")
	call := func(method, path, origin string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://shop.example"+navScriptBase+path, nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if method == "OPTIONS" {
			r.Header.Set("Access-Control-Request-Method", "POST")
		}
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, r)
		return w
	}
	w := call("GET", "index.js", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "https://api.example") || !strings.Contains(w.Body.String(), "https://shop.example"+navScriptBase) || !strings.Contains(w.Body.String(), "location.origin !== external.origin") {
		t.Fatal("script missing exact origin")
	}
	if w := call("GET", "index.js", "https://bad.example"); w.Code != 403 {
		t.Fatal("foreign asset", w.Code)
	}
	if w := call("GET", "config", "https://bad.example"); w.Code != 403 || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("foreign origin read")
	}
	if w := call("OPTIONS", "save", "https://api.example"); w.Code != 204 || w.Header().Get("Access-Control-Allow-Origin") != "https://api.example" || w.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Fatal("preflight", w.Code)
	}
	if w := call("POST", "save", "https://bad.example"); w.Code != 403 {
		t.Fatal("foreign write")
	}
	now := time.Now().Unix()
	if id, ok := navBrowserID(testNavJWT(42, now, "access")); !ok || id != 42 {
		t.Fatal("fresh JWT format")
	}
	for _, x := range []string{"opaque", testNavJWT(1, now-180, "access"), testNavJWT(1, now, "security_proof"), testNavJWT(0, now, "access")} {
		if _, ok := navBrowserID(x); ok {
			t.Fatal("invalid token type accepted")
		}
	}
}
func TestNavScriptSaveDB(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("test database required")
	}
	db, e := sql.Open("postgres", dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	schema := fmt.Sprintf("navscript_%x", random(8))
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
	if _, e = scoped.Exec("UPDATE newapi_navigation SET enabled=true"); e != nil {
		t.Fatal(e)
	}
	a := app{scoped, "https://shop.example", true}
	t.Setenv("NEW_API_SCRIPT_ORIGIN", "https://api.example")
	now := time.Now().Unix()
	root, member := testNavJWT(1, now, "access"), testNavJWT(2, now, "access")
	native := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/user/self" || r.Method != "GET" || r.Header.Get("Cookie") != "" {
			t.Error("unexpected upstream request")
			w.WriteHeader(400)
			return
		}
		var id, role int
		switch r.Header.Get("Authorization") {
		case "Bearer " + root:
			id, role = 1, 100
		case "Bearer " + member:
			id, role = 2, 1
		default:
			w.WriteHeader(401)
			return
		}
		if r.Header.Get("New-Api-User") != fmt.Sprint(id) {
			t.Error("wrong native id")
		}
		respond(w, map[string]any{"success": true, "data": map[string]any{"id": id, "role": role, "status": 1}})
	}))
	defer native.Close()
	t.Setenv("NEW_API_URL", native.URL)
	c, e := a.loadNav(context.Background(), scoped)
	if e != nil {
		t.Fatal(e)
	}
	c.Items[0].Title = "脚本导航"
	b, _ := json.Marshal(c)
	save := func(origin, tok string) int {
		r := httptest.NewRequest("POST", a.origin+navScriptBase+"save", strings.NewReader(string(b)))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+tok)
		r.AddCookie(&http.Cookie{Name: "ts_session", Value: "do-not-forward"})
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, r)
		return w.Code
	}
	if n := save("https://bad.example", root); n != 403 {
		t.Fatal("bad origin", n)
	}
	if n := save("https://api.example", member); n != 403 {
		t.Fatal("member", n)
	}
	if n := save("https://api.example", "opaque"); n != 401 {
		t.Fatal("PAT", n)
	}
	if n := save("https://api.example", testNavJWT(3, now, "access")); n != 401 {
		t.Fatal("forged", n)
	}
	if n := save("https://api.example", root); n != 204 {
		t.Fatal("root", n)
	}
	if n := save("https://api.example", root); n != 409 {
		t.Fatal("stale revision", n)
	}
	c, e = a.loadNav(context.Background(), scoped)
	if e != nil || c.Items[0].Title != "脚本导航" || c.Revision != 1 {
		t.Fatal("not persisted", c, e)
	}
	if _, e = scoped.Exec("UPDATE newapi_navigation SET enabled=false"); e != nil {
		t.Fatal(e)
	}
	if n := save("https://api.example", root); n != 403 {
		t.Fatal("disabled root", n)
	}
	r := httptest.NewRequest("GET", a.origin+navScriptBase+"config", nil)
	r.Header.Set("Origin", "https://api.example")
	w := httptest.NewRecorder()
	a.handler().ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "\"Items\":[]") {
		t.Fatal("disabled config", w.Body.String())
	}
}
