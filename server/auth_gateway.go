package main

// The gateway is a separate process using the same TokenShop binary. Native New
// API owns credentials, registration, MFA and session rotation. The only thing
// the client receives is an opaque, short-lived, single-use authorization code.
import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"html/template"
	"io"
	"log"
	"mime"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const gatewayPrefix = "/api/user/auth/tokenshop-gateway/"
const gatewayTokenPath = "/_tokenshop-auth/token"
const gatewayScriptPath = "/_tokenshop-auth/resume.js"
const gatewayCookie = "ts_gateway_flow"
const gatewayTTL = 10 * time.Minute

func exactOrigin(raw string) (*url.URL, bool) {
	u, e := url.Parse(raw)
	return u, e == nil && validBrowserURL(u) && raw == u.Scheme+"://"+u.Host && u.Opaque == ""
}
func fixedHTTPURL(raw string) (*url.URL, bool) {
	u, e := url.Parse(raw)
	return u, e == nil && u.Hostname() != "" && u.User == nil && u.Opaque == "" && (u.Scheme == "https" || u.Scheme == "http") && (u.Path == "" || u.Path == "/") && u.RawQuery == "" && u.Fragment == ""
}
func opaque(n int) string { return base64.RawURLEncoding.EncodeToString(random(n)) }
func pkce(v string) string {
	h := sha256.Sum256([]byte(v))
	return base64.RawURLEncoding.EncodeToString(h[:])
}
func equalSecret(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
func validOpaque(v string) bool {
	b, e := base64.RawURLEncoding.DecodeString(v)
	return e == nil && len(b) == 32 && base64.RawURLEncoding.EncodeToString(b) == v
}

type gatewayResumeKey struct{}

type gatewayFlow struct {
	state, challenge, csrf, action string
	expires                        time.Time
}
type gatewayGrant struct {
	flow    gatewayFlow
	user    newAPIBrowserUser
	expires time.Time
}
type authGateway struct {
	origin, target, legacy     *url.URL
	clientID, secret, callback string
	mu                         sync.Mutex
	flows                      map[string]gatewayFlow
	grants                     map[string]gatewayGrant
	proxy                      *httputil.ReverseProxy
}

func newAuthGateway(origin, target, id, secret, callback string) (*authGateway, error) {
	o, ok := exactOrigin(origin)
	t, up := fixedHTTPURL(target)
	c, e := url.Parse(callback)
	if !ok || !up || e != nil || !validBrowserURL(c) || c.Path != "/api/federated/callback" || c.RawQuery != "" || c.Fragment != "" || c.Opaque != "" || c.Scheme != o.Scheme || c.Scheme+"://"+c.Host == origin || id == "" || len(id) > 128 || len(secret) < 32 || len(secret) > 512 || strings.EqualFold(t.Host, o.Host) {
		return nil, fmt.Errorf("invalid gateway origin, upstream, client or callback")
	}
	g := &authGateway{origin: o, target: t, clientID: id, secret: secret, callback: callback, flows: map[string]gatewayFlow{}, grants: map[string]gatewayGrant{}}
	g.proxy = &httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
		p.SetURL(t)
		p.SetXForwarded()
		p.Out.Host = o.Host
		p.Out.Header.Set("X-Forwarded-Host", o.Host)
		p.Out.Header.Set("X-Forwarded-Proto", o.Scheme)
		p.Out.Header.Del("Forwarded")
		// The gateway cookie and the TokenShop session must never reach New API.
		var keep []string
		for _, v := range p.Out.Header.Values("Cookie") {
			for _, part := range strings.Split(v, ";") {
				part = strings.TrimSpace(part)
				name, _, ok := strings.Cut(part, "=")
				if ok && name != gatewayCookie && name != "__Host-"+gatewayCookie && name != "ts_session" && name != federatedFlowCookie && name != "__Host-"+federatedFlowCookie {
					keep = append(keep, part)
				}
			}
		}
		p.Out.Header.Del("Cookie")
		if len(keep) > 0 {
			p.Out.Header.Set("Cookie", strings.Join(keep, "; "))
		}
		if _, ok := g.browserFlow(p.In); ok && strings.EqualFold(p.In.Host, g.origin.Host) && navDocument(p.In) {
			p.Out.Header.Del("Accept-Encoding")
			p.Out.Header.Del("If-None-Match")
			p.Out.Header.Del("If-Modified-Since")
			p.Out = p.Out.WithContext(context.WithValue(p.Out.Context(), gatewayResumeKey{}, true))
		}
	}, ModifyResponse: func(r *http.Response) error {
		if r.Request == nil || r.Request.Context().Value(gatewayResumeKey{}) != true || r.StatusCode != 200 || r.Header.Get("Content-Encoding") != "" || r.Header.Get("Content-Disposition") != "" {
			return nil
		}
		kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if kind != "text/html" || r.ContentLength > navHTMLLimit {
			return nil
		}
		body, e := io.ReadAll(io.LimitReader(r.Body, navHTMLLimit+1))
		if e != nil {
			return e
		}
		if len(body) > navHTMLLimit {
			r.Body = bodyWithReader{io.MultiReader(bytes.NewReader(body), r.Body), r.Body}
			return nil
		}
		r.Body.Close()
		i := bytes.Index(bytes.ToLower(body), []byte("</head>"))
		if i >= 0 {
			out := append([]byte{}, body[:i]...)
			out = append(out, []byte(`<script defer src="/_tokenshop-auth/resume.js"></script>`)...)
			body = append(out, body[i:]...)
			r.Header.Del("Content-Length")
			r.Header.Del("ETag")
			r.Header.Del("Last-Modified")
			r.Header.Del("Content-MD5")
			r.Header.Del("Digest")
			r.Header.Set("Cache-Control", "no-store")
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		r.ContentLength = int64(len(body))
		return nil
	}, ErrorHandler: func(w http.ResponseWriter, r *http.Request, e error) { fail(w, 502, "New API 暂不可用") }, FlushInterval: -1}
	return g, nil
}
func (g *authGateway) cookie(w http.ResponseWriter, id string) {
	age := int(gatewayTTL.Seconds())
	if id == "" {
		age = -1
	}
	http.SetCookie(w, &http.Cookie{Name: g.cookieName(), Value: id, Path: "/", HttpOnly: true, Secure: g.origin.Scheme == "https", SameSite: http.SameSiteLaxMode, MaxAge: age})
}
func (g *authGateway) cookieName() string {
	if g.origin.Scheme == "https" {
		return "__Host-" + gatewayCookie
	}
	return gatewayCookie
}
func (g *authGateway) key(r *http.Request) string {
	c, e := r.Cookie(g.cookieName())
	if e != nil || !validOpaque(c.Value) {
		return ""
	}
	return hex.EncodeToString(digest(c.Value))
}
func (g *authGateway) browserFlow(r *http.Request) (gatewayFlow, bool) {
	key := g.key(r)
	g.mu.Lock()
	defer g.mu.Unlock()
	f, ok := g.flows[key]
	return f, ok && time.Now().Before(f.expires)
}
func (g *authGateway) prune() {
	now := time.Now()
	for k, v := range g.flows {
		if !now.Before(v.expires) {
			delete(g.flows, k)
		}
	}
	for k, v := range g.grants {
		if !now.Before(v.expires) {
			delete(g.grants, k)
		}
	}
}
func (g *authGateway) reserved(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
}

// A previous public hostname may continue serving native API clients, but
// never participates in issuing or exchanging new federation credentials.
func (g *authGateway) setLegacy(raw string) error {
	if raw == "" {
		return nil
	}
	u, ok := exactOrigin(raw)
	if !ok || u.Scheme != "https" || g.origin.Scheme != "https" || strings.EqualFold(u.Host, g.origin.Host) || strings.EqualFold(u.Host, g.target.Host) {
		return fmt.Errorf("invalid legacy New API origin")
	}
	g.legacy = u
	return nil
}
func (g *authGateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/_tokenshop-auth/health" && r.Method == "GET" {
		w.WriteHeader(204)
		return
	}
	if !strings.EqualFold(r.Host, g.origin.Host) {
		if g.legacy == nil || !strings.EqualFold(r.Host, g.legacy.Host) {
			fail(w, 403, "访问地址不匹配")
			return
		}
		if strings.HasPrefix(r.URL.Path, gatewayPrefix) || strings.HasPrefix(r.URL.Path, "/_tokenshop-auth/") {
			fail(w, 403, "请从新的统一登录地址进入")
			return
		}
		if navDocument(r) {
			redirectCanonical(w, r, g.origin)
			return
		}
		// API requests retain their original method/body; never redirect a
		// model request or issue federation tokens from an alternate host.
		g.proxy.ServeHTTP(w, r)
		return
	}
	if r.URL.Path == gatewayTokenPath {
		g.reserved(w)
		g.exchange(w, r)
		return
	}
	if r.URL.Path == gatewayScriptPath {
		g.reserved(w)
		if r.Method != "GET" {
			w.WriteHeader(405)
			return
		}
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		io.WriteString(w, gatewayResumeJS)
		return
	}
	if strings.HasPrefix(r.URL.Path, gatewayPrefix) {
		g.reserved(w)
		switch r.URL.Path {
		case gatewayPrefix + "authorize":
			g.authorize(w, r)
		case gatewayPrefix + "resume":
			g.resume(w, r)
		case gatewayPrefix + "continue":
			g.complete(w, r)
		default:
			http.NotFound(w, r)
		}
		return
	}
	if strings.HasPrefix(r.URL.Path, "/_tokenshop-auth/") {
		http.NotFound(w, r)
		return
	}
	g.proxy.ServeHTTP(w, r)
}
func (g *authGateway) authorize(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		w.WriteHeader(405)
		return
	}
	q := r.URL.Query()
	action := q.Get("action")
	if q.Get("client_id") != g.clientID || q.Get("redirect_uri") != g.callback || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || !validOpaque(q.Get("state")) || !validOpaque(q.Get("code_challenge")) || (action != "login" && action != "register") {
		fail(w, 400, "无效授权请求")
		return
	}
	id := opaque(32)
	f := gatewayFlow{state: q.Get("state"), challenge: q.Get("code_challenge"), csrf: opaque(32), action: action, expires: time.Now().Add(gatewayTTL)}
	g.mu.Lock()
	g.prune()
	if len(g.flows) >= 4096 || len(g.grants) >= 4096 {
		g.mu.Unlock()
		fail(w, 503, "授权服务繁忙，请重试")
		return
	}
	delete(g.flows, g.key(r))
	g.flows[hex.EncodeToString(digest(id))] = f
	g.mu.Unlock()
	g.cookie(w, id)
	http.Redirect(w, r, gatewayPrefix+"resume", http.StatusSeeOther)
}
func (g *authGateway) nativeLogin(w http.ResponseWriter, r *http.Request, action string) {
	path := "/login"
	if action == "register" {
		path = "/register"
	}
	http.Redirect(w, r, path+"?redirect="+url.QueryEscape(gatewayPrefix+"resume"), http.StatusSeeOther)
}

var gatewayPage = template.Must(template.New("authorize").Parse(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>New API 授权登录</title><main style="font:16px system-ui;max-width:420px;margin:12vh auto;padding:24px"><h1>正在连接 TokenShop</h1><p>使用当前 New API 登录身份。不会将密码、API 密钥或原生会话交给 TokenShop。</p><form method="post" action="/api/user/auth/tokenshop-gateway/continue"><input type="hidden" name="csrf" value="{{.}}"><button>继续登录 TokenShop</button></form><script nonce="{{.}}">document.forms[0].requestSubmit()</script></main></html>`))

func (g *authGateway) resume(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		w.WriteHeader(405)
		return
	}
	f, ok := g.browserFlow(r)
	if !ok {
		fail(w, 400, "授权已过期，请返回 TokenShop 重新登录")
		return
	}
	if c, e := r.Cookie("new_api_refresh"); e != nil || c.Value == "" {
		// Strict cookies are not sent during a cross-site redirect chain. Establish
		// a top-level same-origin document, then retry once before showing login.
		if r.URL.Query().Get("entered") != "1" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
			io.WriteString(w, `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta http-equiv="refresh" content="0;url=/api/user/auth/tokenshop-gateway/resume?entered=1"><title>检查 New API 登录状态</title><p>正在检查 New API 登录状态… <a href="/api/user/auth/tokenshop-gateway/resume?entered=1">继续</a></p></html>`)
			return
		}
		g.nativeLogin(w, r, f.action)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// A no-referrer policy can cause Chromium to emit Origin:null on a same-origin form POST.
	// same-origin protects the redirect while retaining the browser origin for CSRF validation.
	w.Header().Set("Referrer-Policy", "same-origin")
	callback, _ := url.Parse(g.callback)
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self' "+callback.Scheme+"://"+callback.Host+"; script-src 'nonce-"+f.csrf+"'; frame-ancestors 'none'; base-uri 'none'")
	_ = gatewayPage.Execute(w, f.csrf)
}

const gatewayResumeJS = `(()=>{const p='/api/user/auth/tokenshop-gateway/resume';let done=false;function check(){if(done)return;const path=location.pathname;if(path===p||(!/^\/(login|sign-in|register|sign-up|oauth|verify|reset|forgot|forgot-password|reset-password)(\/|$)/.test(path)&&document.cookie.split('; ').includes('new_api_has_session=1'))){done=true;location.replace(p)}};check();const timer=setInterval(()=>{check();if(done)clearInterval(timer)},250);setTimeout(()=>clearInterval(timer),600000)})();`

func (g *authGateway) complete(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || r.Header.Get("Origin") != g.origin.String() {
		fail(w, 403, "授权请求来源无效")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	if r.ParseForm() != nil {
		fail(w, 400, "无效请求")
		return
	}
	f, ok := g.browserFlow(r)
	if !ok || !equalSecret(f.csrf, r.PostForm.Get("csrf")) {
		fail(w, 400, "授权已过期")
		return
	}
	// Claim flow before doing native session refresh; double-clicks cannot rotate twice.
	key := g.key(r)
	g.mu.Lock()
	current, ok := g.flows[key]
	if ok && current.csrf == f.csrf {
		delete(g.flows, key)
	} else {
		ok = false
	}
	g.mu.Unlock()
	if !ok {
		fail(w, 409, "授权已处理，请返回 TokenShop")
		return
	}
	cookie, e := r.Cookie("new_api_refresh")
	if e != nil || len(cookie.Value) > 4096 || cookie.Value == "" {
		g.cookie(w, "")
		fail(w, 401, "请返回 TokenShop 重新登录 New API")
		return
	}
	u := *g.target
	u.Path = "/api/user/auth/refresh"
	req, e := http.NewRequestWithContext(r.Context(), "POST", u.String(), strings.NewReader("{}"))
	if e != nil {
		fail(w, 503, "授权服务暂不可用")
		return
	}
	req.Host = g.origin.Host
	req.Header.Set("X-Forwarded-Host", g.origin.Host)
	req.Header.Set("X-Forwarded-Proto", g.origin.Scheme)
	req.Header.Set("Origin", g.origin.String())
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", r.UserAgent())
	req.AddCookie(&http.Cookie{Name: cookie.Name, Value: cookie.Value})
	resp, e := newAPISSOClient().Do(req)
	if e != nil {
		g.cookie(w, "")
		fail(w, 503, "New API 暂不可用")
		return
	}
	rotated := resp.Cookies()
	var data struct {
		AccessToken string `json:"access_token"`
		User        newAPIBrowserUser
	}
	if readNewAPI(resp, &data) != nil || data.User.ID <= 0 || data.User.Status != 1 || data.AccessToken == "" {
		g.cookie(w, "")
		fail(w, 401, "New API 会话未通过验证，请返回 TokenShop 重试")
		return
	}
	// Only send validated native rotated cookies back to the original browser.
	found := false
	for _, c := range rotated {
		if c.Name == "new_api_refresh" && c.Path == "/api/user/auth" && c.Domain == "" && c.HttpOnly && c.Value != "" && len(c.Value) <= 4096 && (g.origin.Scheme != "https" || c.Secure) {
			http.SetCookie(w, c)
			found = true
		}
		if c.Name == "new_api_has_session" && c.Path == "/" && c.Domain == "" && c.Value == "1" && (g.origin.Scheme != "https" || c.Secure) {
			http.SetCookie(w, c)
		}
	}
	if !found {
		g.cookie(w, "")
		fail(w, 503, "无法验证 New API 会话轮换")
		return
	}
	g.cookie(w, "")
	code := opaque(32)
	g.mu.Lock()
	g.prune()
	if len(g.grants) >= 4096 {
		g.mu.Unlock()
		fail(w, 503, "授权服务繁忙")
		return
	}
	g.grants[hex.EncodeToString(digest(code))] = gatewayGrant{flow: f, user: data.User, expires: time.Now().Add(60 * time.Second)}
	g.mu.Unlock()
	callback, _ := url.Parse(g.callback)
	q := callback.Query()
	q.Set("code", code)
	q.Set("state", f.state)
	callback.RawQuery = q.Encode()
	http.Redirect(w, r, callback.String(), http.StatusSeeOther)
}
func (g *authGateway) exchange(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	id, secret, ok := r.BasicAuth()
	if !ok || !equalSecret(id, g.clientID) || !equalSecret(secret, g.secret) {
		fail(w, 401, "无效授权客户端")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if r.ParseForm() != nil || r.PostForm.Get("grant_type") != "authorization_code" || r.PostForm.Get("redirect_uri") != g.callback || !validOpaque(r.PostForm.Get("code")) || !validOpaque(r.PostForm.Get("code_verifier")) {
		fail(w, 400, "无效授权码请求")
		return
	}
	key := hex.EncodeToString(digest(r.PostForm.Get("code")))
	g.mu.Lock()
	v, ok := g.grants[key]
	if ok && time.Now().Before(v.expires) && equalSecret(v.flow.challenge, pkce(r.PostForm.Get("code_verifier"))) {
		delete(g.grants, key)
	} else {
		ok = false
	}
	g.mu.Unlock()
	if !ok {
		fail(w, 400, "授权码无效或已使用")
		return
	}
	respond(w, map[string]any{"issuer": g.origin.String(), "user": v.user})
}
func runAuthGateway() {
	g, e := newAuthGateway(os.Getenv("AUTH_GATEWAY_ORIGIN"), os.Getenv("NEW_API_URL"), os.Getenv("AUTH_GATEWAY_CLIENT_ID"), os.Getenv("AUTH_GATEWAY_CLIENT_SECRET"), os.Getenv("AUTH_GATEWAY_CALLBACK"))
	if e != nil {
		log.Fatal(e)
	}
	if e = g.setLegacy(os.Getenv("AUTH_GATEWAY_LEGACY_ORIGIN")); e != nil {
		log.Fatal(e)
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	s := http.Server{Addr: ":" + port, Handler: g, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	log.Fatal(s.ListenAndServe())
}
