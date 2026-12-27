package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestAuthGateway(t *testing.T) {
	const origin = "https://new.test"
	const callback = "https://shop.test/api/federated/callback"
	secret := strings.Repeat("a", 48)
	refreshes := 0
	native := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/user/auth/refresh" {
			refreshes++
			if r.Header.Get("Origin") != origin || r.Host != "new.test" || r.Method != "POST" {
				t.Error("native origin mismatch")
			}
			c, e := r.Cookie("new_api_refresh")
			if e != nil || c.Value != "native-refresh" || len(r.Cookies()) != 1 {
				t.Error("unexpected native cookie")
			}
			http.SetCookie(w, &http.Cookie{Name: "new_api_refresh", Value: "rotated-native", Path: "/api/user/auth", Secure: true, HttpOnly: true})
			http.SetCookie(w, &http.Cookie{Name: "new_api_has_session", Value: "1", Path: "/", Secure: true})
			http.SetCookie(w, &http.Cookie{Name: "unexpected", Value: "private", Path: "/"})
			io.WriteString(w, `{"success":true,"data":{"access_token":"native-secret-jwt","user":{"id":42,"username":"supplier","email":"member@example.test","status":1,"role":100}}}`)
			return
		}
		if r.URL.Path == "/login" {
			if _, e := r.Cookie("__Host-" + gatewayCookie); e == nil {
				t.Error("gateway cookie forwarded")
			}
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, "<html><head></head><body>Native login</body></html>")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"untouched":true}`)
	}))
	defer native.Close()
	g, e := newAuthGateway(origin, native.URL, "shop", secret, callback)
	if e != nil {
		t.Fatal(e)
	}
	browser := func(method, path, body string, flow, native *http.Cookie, referer string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		if flow != nil {
			r.AddCookie(flow)
		}
		if native != nil {
			r.AddCookie(native)
		}
		if referer != "" {
			r.Header.Set("Origin", referer)
		}
		if method == "POST" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if path == "/login" {
			r.Header.Set("Accept", "text/html")
		}
		w := httptest.NewRecorder()
		g.ServeHTTP(w, r)
		return w
	}
	state, verifier := opaque(32), opaque(32)
	q := url.Values{"client_id": {"shop"}, "redirect_uri": {"https://evil.test/callback"}, "response_type": {"code"}, "code_challenge_method": {"S256"}, "code_challenge": {pkce(verifier)}, "state": {state}, "action": {"login"}}
	if w := browser("GET", gatewayPrefix+"authorize?"+q.Encode(), "", nil, nil, ""); w.Code != 400 {
		t.Fatal("open redirect", w.Code)
	}
	q.Set("redirect_uri", callback)
	w := browser("GET", gatewayPrefix+"authorize?"+q.Encode(), "", nil, nil, "")
	if w.Code != 303 || len(w.Result().Cookies()) != 1 {
		t.Fatal("authorize", w.Code)
	}
	flow := w.Result().Cookies()[0]
	if !flow.HttpOnly || !flow.Secure || flow.Path != "/" || flow.Name != "__Host-"+gatewayCookie {
		t.Fatal("flow cookie protection")
	}
	w = browser("GET", gatewayPrefix+"resume", "", flow, nil, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "正在检查登录状态") ||
		!strings.Contains(w.Body.String(), "resume?entered=1") ||
		!strings.Contains(w.Body.String(), gatewayDuckGIFPath) ||
		!strings.Contains(w.Body.String(), "prefers-reduced-motion") ||
		!strings.Contains(w.Header().Get("Content-Security-Policy"), "img-src 'self'") ||
		w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("branded loading page missing or incorrectly secured", w.Code)
	}
	for _, asset := range []struct {
		path, mime string
		body       []byte
	}{{gatewayDuckGIFPath, "image/gif", gatewayDuckGIF}, {gatewayDuckStillPath, "image/webp", gatewayDuckStill}} {
		img := browser("GET", asset.path, "", nil, nil, "")
		if img.Code != 200 || img.Header().Get("Content-Type") != asset.mime || !bytes.Equal(img.Body.Bytes(), asset.body) {
			t.Fatal("gateway brand asset", asset.path, img.Code)
		}
		if bad := browser("POST", asset.path, "", nil, nil, ""); bad.Code != 405 {
			t.Fatal("unexpected asset method", bad.Code)
		}
	}
	w = browser("GET", gatewayPrefix+"resume?entered=1", "", flow, nil, "")
	if w.Code != 303 || !strings.HasPrefix(w.Header().Get("Location"), "/login?redirect=") {
		t.Fatal("native login redirect", w.Code)
	}
	w = browser("GET", "/login", "", flow, nil, "")
	if !strings.Contains(w.Body.String(), gatewayScriptPath) {
		t.Fatal("pending browser resume script missing", w.Body.String())
	}
	w = browser("GET", "/login", "", nil, nil, "")
	if strings.Contains(w.Body.String(), gatewayScriptPath) {
		t.Fatal("injected ordinary New API page")
	}
	if w = browser("GET", "/v1/models", "", flow, nil, ""); w.Body.String() != `{"untouched":true}` {
		t.Fatal("relay proxy modified")
	}
	n := &http.Cookie{Name: "new_api_refresh", Value: "native-refresh"}
	w = browser("GET", gatewayPrefix+"resume", "", flow, n, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "继续登录 TokenShop") {
		t.Fatal("resume", w.Code)
	}
	f, ok := g.browserFlow(func() *http.Request { r := httptest.NewRequest("GET", origin, nil); r.AddCookie(flow); return r }())
	if !ok {
		t.Fatal("missing flow")
	}
	form := url.Values{"csrf": {f.csrf}}.Encode()
	if w = browser("POST", gatewayPrefix+"continue", form, flow, n, "https://evil.test"); w.Code != 403 {
		t.Fatal("csrf origin")
	}
	if refreshes != 0 {
		t.Fatal("unsafe refresh")
	}
	if w = browser("POST", gatewayPrefix+"continue", "csrf=invalid", flow, n, origin); w.Code != 400 {
		t.Fatal("csrf token")
	}
	w = browser("POST", gatewayPrefix+"continue", form, flow, n, origin)
	if w.Code != 303 || refreshes != 1 {
		t.Fatal("completion", w.Code, w.Body.String())
	}
	location, e := url.Parse(w.Header().Get("Location"))
	if e != nil || location.Host != "shop.test" || location.Query().Get("state") != state || !validOpaque(location.Query().Get("code")) {
		t.Fatal("callback validation")
	}
	if strings.Contains(location.String(), "native-secret") || strings.Contains(location.String(), "rotated-native") || strings.Contains(location.String(), "member@example") {
		t.Fatal("secret in callback")
	}
	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == "unexpected" {
			t.Fatal("unrelated cookie reflected")
		}
	}
	if w = browser("POST", gatewayPrefix+"continue", form, flow, n, origin); w.Code != 400 {
		t.Fatal("flow replay")
	}
	exchange := func(s, v string) *httptest.ResponseRecorder {
		f := url.Values{"grant_type": {"authorization_code"}, "redirect_uri": {callback}, "code": {location.Query().Get("code")}, "code_verifier": {v}}
		r := httptest.NewRequest("POST", origin+gatewayTokenPath, strings.NewReader(f.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.SetBasicAuth("shop", s)
		w := httptest.NewRecorder()
		g.ServeHTTP(w, r)
		return w
	}
	if w = exchange("wrong", verifier); w.Code != 401 {
		t.Fatal("client authentication")
	}
	if w = exchange(secret, opaque(32)); w.Code != 400 {
		t.Fatal("PKCE mismatch")
	}
	w = exchange(secret, verifier)
	if w.Code != 200 {
		t.Fatal("exchange", w.Code, w.Body.String())
	}
	var data struct {
		Issuer string
		User   newAPIBrowserUser
	}
	if json.Unmarshal(w.Body.Bytes(), &data) != nil || data.Issuer != origin || data.User.ID != 42 || strings.Contains(w.Body.String(), "native-secret") || data.User.Role != 100 {
		t.Fatal("identity response")
	}
	if w = exchange(secret, verifier); w.Code != 400 {
		t.Fatal("code replay")
	}
	q.Set("action", "register")
	w = browser("GET", gatewayPrefix+"authorize?"+q.Encode(), "", nil, nil, "")
	flow = w.Result().Cookies()[0]
	w = browser("GET", gatewayPrefix+"resume?entered=1", "", flow, nil, "")
	if !strings.HasPrefix(w.Header().Get("Location"), "/register?redirect=") {
		t.Fatal("registration must be native")
	}
	g.mu.Lock()
	for k, f := range g.flows {
		f.expires = time.Now().Add(-time.Second)
		g.flows[k] = f
	}
	g.mu.Unlock()
	if w = browser("GET", gatewayPrefix+"resume", "", flow, n, ""); w.Code != 400 {
		t.Fatal("expired flow")
	}
	r := httptest.NewRequest("GET", "https://evil.test"+gatewayPrefix+"authorize?"+q.Encode(), nil)
	w = httptest.NewRecorder()
	g.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("host checking")
	}
}
func TestGatewayInvalidConfig(t *testing.T) {
	for _, c := range []string{"https://shop.test/other", "https://shop.test/api/federated/callback?x=1", "http://shop.test/api/federated/callback"} {
		if _, err := newAuthGateway("https://new.test", "http://private:3000", "shop", strings.Repeat("s", 32), c); err == nil {
			t.Fatal(fmt.Sprintf("accepted %s", c))
		}
	}
}

func TestLegacyPublicOrigin(t *testing.T) {
	var requests int
	native := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer synthetic" {
			t.Error("legacy API request altered")
		}
		if body, _ := io.ReadAll(r.Body); string(body) != "{\"test\":true}" {
			t.Error("legacy body changed")
		}
		io.WriteString(w, `{"ok":true}`)
	}))
	defer native.Close()
	g, e := newAuthGateway("https://imtokenshop.test", native.URL, "shop", strings.Repeat("a", 48), "https://tokenshop.imtokenshop.test/api/federated/callback")
	if e != nil {
		t.Fatal(e)
	}
	if e = g.setLegacy("https://old.test"); e != nil {
		t.Fatal(e)
	}
	call := func(method, path, host, accept string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, host+path, strings.NewReader(`{"test":true}`))
		r.Header.Set("Authorization", "Bearer synthetic")
		r.Header.Set("Accept", accept)
		w := httptest.NewRecorder()
		g.ServeHTTP(w, r)
		return w
	}
	if w := call("POST", "/v1/chat/completions", "https://old.test", "application/json"); w.Code != 200 || requests != 1 {
		t.Fatal("legacy API not preserved", w.Code)
	}
	if w := call("GET", "/login", "https://old.test", "text/html"); w.Code != 307 || w.Header().Get("Location") != "https://imtokenshop.test/login" {
		t.Fatal("legacy browser not redirected", w.Code)
	}
	for _, path := range []string{gatewayPrefix + "authorize", gatewayTokenPath, gatewayScriptPath} {
		if w := call("GET", path, "https://old.test", "text/html"); w.Code != 403 {
			t.Fatal("legacy federation accepted", path, w.Code)
		}
	}
	if w := call("POST", "/v1/chat/completions", "https://evil.test", "application/json"); w.Code != 403 || requests != 1 {
		t.Fatal("untrusted host accepted", w.Code)
	}
}
func TestLegacyShopRedirect(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	h, e := legacyShopHandler(next, "https://shop.test", "https://old-shop.test")
	if e != nil {
		t.Fatal(e)
	}
	call := func(method, path, host string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, host+path, nil))
		return w
	}
	if w := call("GET", "//evil.test/?a=1", "https://old-shop.test"); w.Code != 307 || !strings.HasPrefix(w.Header().Get("Location"), "https://shop.test/") {
		t.Fatal("unsafe redirect", w.Header())
	}
	if w := call("POST", "/api/login", "https://old-shop.test"); w.Code != 403 {
		t.Fatal("legacy login forwarded", w.Code)
	}
	if w := call("GET", "/api/federated/callback?code=secret", "https://old-shop.test"); w.Code != 403 {
		t.Fatal("stale callback forwarded", w.Code)
	}
	if w := call("GET", "/", "https://shop.test"); w.Code != 204 {
		t.Fatal("canonical blocked", w.Code)
	}
}
