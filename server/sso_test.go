package main

import (
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

func openTestSSODB(dsn string) (*sql.DB, error) { return sql.Open("postgres", dsn) }
func hexTestSSO(b []byte) string                { return hex.EncodeToString(b) }

func TestSSO(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("test database required")
	}
	db, e := openTestSSODB(dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	schema := "sso_" + hexTestSSO(random(8))
	if _, e = db.Exec("CREATE SCHEMA " + schema); e != nil {
		t.Fatal(e)
	}
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	scoped, e := openTestSSODB(dsn + " search_path=" + schema)
	if e != nil {
		t.Fatal(e)
	}
	defer scoped.Close()
	if e = migrate(scoped); e != nil {
		t.Fatal(e)
	}
	if e = bootstrap(scoped, "test@example.test", "long-test-password"); e != nil {
		t.Fatal(e)
	}
	t.Setenv("SSO_CLIENT_ID", "newapi")
	t.Setenv("SSO_CLIENT_SECRET", strings.Repeat("s", 32))
	t.Setenv("SSO_REDIRECT_URI", "https://new.example/oauth/tokenshop")
	a := app{scoped, "https://shop.example", true}
	h := a.handler()
	login := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"Email":"test@example.test","Password":"long-test-password"}`))
	login.Header.Set("Content-Type", "application/json")
	login.Header.Set("Origin", a.origin)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, login)
	if w.Code != 204 {
		t.Fatal(w.Code)
	}
	cookie := w.Result().Cookies()[0]
	q := url.Values{"client_id": {"newapi"}, "redirect_uri": {"https://new.example/oauth/tokenshop"}, "response_type": {"code"}, "state": {"nonce"}}
	req := httptest.NewRequest("GET", "/api/sso/authorize?"+q.Encode(), nil)
	req.AddCookie(cookie)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	dest, e := url.Parse(w.Header().Get("Location"))
	if e != nil || w.Code != 303 || dest.Query().Get("state") != "nonce" {
		t.Fatal("authorize failed")
	}
	code := dest.Query().Get("code")
	exchange := func(secret string) *httptest.ResponseRecorder {
		form := url.Values{"client_id": {"newapi"}, "client_secret": {secret}, "grant_type": {"authorization_code"}, "redirect_uri": {"https://new.example/oauth/tokenshop"}, "code": {code}}
		r := httptest.NewRequest("POST", "/api/sso/token", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if exchange("bad").Code != 401 {
		t.Fatal("client authentication")
	}
	w = exchange(strings.Repeat("s", 32))
	var result struct {
		AccessToken string `json:"access_token"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.AccessToken == "" {
		t.Fatal("exchange")
	}
	if exchange(strings.Repeat("s", 32)).Code != 400 {
		t.Fatal("code replay")
	}
	req = httptest.NewRequest("GET", "/api/sso/userinfo", nil)
	req.Header.Set("Authorization", "Bearer "+result.AccessToken)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "test@example.test") {
		t.Fatal("userinfo")
	}
	logout := httptest.NewRequest("POST", "/api/logout", strings.NewReader("{}"))
	logout.Header.Set("Content-Type", "application/json")
	logout.Header.Set("Origin", a.origin)
	logout.AddCookie(cookie)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, logout)
	if w.Code != 204 {
		t.Fatal("logout", w.Code)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 401 {
		t.Fatal("SSO access token should expire with local login", w.Code)
	}
}
