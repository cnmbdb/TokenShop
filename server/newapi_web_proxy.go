package main

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

//go:embed extensions/navigation.js
var navigationJS []byte

//go:embed extensions/navigation.css
var navigationCSS []byte

const navBase = "/_tokenshop-navigation/"
const navWritePath = "/api/user/auth/tokenshop-navigation"
const navHTMLLimit = 2 << 20

var navProxyReady atomic.Bool

var navInjection = []byte(`<link rel="stylesheet" href="/_tokenshop-navigation/style.css"><script defer src="/_tokenshop-navigation/index.js"></script>`)

func webUpstream() (*url.URL, error) {
	u, e := url.Parse(os.Getenv("NEW_API_URL"))
	if e != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Opaque != "" || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errNewConfig
	}
	return u, nil
}
func navDocument(r *http.Request) bool {
	if r.Method != "GET" || r.Header.Get("Range") != "" {
		return false
	}
	p := r.URL.Path
	for _, prefix := range []string{"/api/", "/v1/", "/v1beta/", "/assets/", navBase} {
		if strings.HasPrefix(p, prefix) {
			return false
		}
	}
	return r.Header.Get("Sec-Fetch-Dest") == "document" || strings.Contains(r.Header.Get("Accept"), "text/html")
}
func addNavMarkup(body []byte) ([]byte, bool) {
	if bytes.Contains(body, []byte(navBase+"index.js")) {
		return body, false
	}
	lower := bytes.ToLower(body)
	i := bytes.Index(lower, []byte("</head>"))
	if i < 0 {
		return body, false
	}
	out := make([]byte, 0, len(body)+len(navInjection))
	out = append(out, body[:i]...)
	out = append(out, navInjection...)
	out = append(out, body[i:]...)
	return out, true
}

type bodyWithReader struct {
	io.Reader
	io.Closer
}

func injectNavResponse(r *http.Response) error {
	if r.StatusCode != 200 || r.Request == nil || !navDocument(r.Request) || r.Header.Get("Content-Encoding") != "" || r.Header.Get("Content-Disposition") != "" {
		return nil
	}
	typ, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || typ != "text/html" || r.ContentLength > navHTMLLimit {
		return nil
	}
	b, e := io.ReadAll(io.LimitReader(r.Body, navHTMLLimit+1))
	if e != nil {
		return e
	}
	if len(b) > navHTMLLimit {
		r.Body = bodyWithReader{io.MultiReader(bytes.NewReader(b), r.Body), r.Body}
		return nil
	}
	r.Body.Close()
	out, changed := addNavMarkup(b)
	r.Body = io.NopCloser(bytes.NewReader(out))
	if changed {
		r.ContentLength = int64(len(out))
		r.Header.Del("Content-Length")
		r.Header.Del("ETag")
		r.Header.Del("Last-Modified")
		r.Header.Del("Content-MD5")
		r.Header.Del("Digest")
		r.Header.Set("Cache-Control", "no-store")
	}
	return nil
}
func stripShopCookie(r *http.Request) {
	// Preserve every unrelated cookie string verbatim (including encodings).
	all := r.Header.Values("Cookie")
	r.Header.Del("Cookie")
	for _, v := range all {
		var keep []string
		for _, p := range strings.Split(v, ";") {
			p = strings.TrimSpace(p)
			if name, _, ok := strings.Cut(p, "="); ok && name != "ts_session" {
				keep = append(keep, p)
			}
		}
		if len(keep) > 0 {
			r.Header.Add("Cookie", strings.Join(keep, "; "))
		}
	}
}
func (a *app) navProxy(origin, target *url.URL) http.Handler {
	client := &httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
		p.SetURL(target)
		p.SetXForwarded()
		p.Out.Host = origin.Host
		p.Out.Header.Set("X-Forwarded-Host", origin.Host)
		p.Out.Header.Set("X-Forwarded-Proto", origin.Scheme)
		p.Out.Header.Del("Forwarded")
		stripShopCookie(p.Out)
		if navDocument(p.In) {
			p.Out.Header.Del("Accept-Encoding")
			p.Out.Header.Del("If-None-Match")
			p.Out.Header.Del("If-Modified-Since")
		}
	}, ModifyResponse: func(r *http.Response) error {
		if r.Request == nil || !navDocument(r.Request) {
			return nil
		}
		// Failed extension storage never breaks the upstream HTML.
		ctx, cancel := context.WithTimeout(r.Request.Context(), time.Second)
		defer cancel()
		c, e := a.loadNav(ctx, a.db)
		if e != nil || !c.Enabled {
			return nil
		}
		return injectNavResponse(r)
	}, ErrorHandler: func(w http.ResponseWriter, r *http.Request, e error) { fail(w, 502, "New API 暂不可用") }, FlushInterval: -1}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Never expose the extension admin API on alternative hosts. Native proxy traffic
		// may use Railway's internal health checks, so only reserved paths are host-bound.
		if strings.HasPrefix(r.URL.Path, navBase) || r.URL.Path == navWritePath {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			if !strings.EqualFold(r.Host, origin.Host) {
				fail(w, 403, "访问地址不匹配")
				return
			}
			if r.URL.Path == navWritePath {
				a.navFromNewAPI(w, r, origin)
				return
			}
			if r.Method != "GET" {
				fail(w, 405, "仅支持读取")
				return
			}
			switch r.URL.Path {
			case navBase + "index.js":
				w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
				w.Write(navigationJS)
			case navBase + "style.css":
				w.Header().Set("Content-Type", "text/css; charset=utf-8")
				w.Write(navigationCSS)
			case navBase + "config":
				c, e := a.loadNav(r.Context(), a.db)
				if e != nil {
					fail(w, 503, "导航配置暂不可用")
					return
				}
				if !c.Enabled {
					c.Items = []navItem{}
				}
				respond(w, c)
			default:
				http.NotFound(w, r)
			}
			return
		}
		client.ServeHTTP(w, r)
	})
}

// Native New API owns authentication. No TokenShop admin key or role is
// transferred to the browser. Refresh is restricted to this trusted origin.
func (a *app) navFromNewAPI(w http.ResponseWriter, r *http.Request, origin *url.URL) {
	if r.Method != "POST" {
		fail(w, 405, "仅支持 POST")
		return
	}
	if r.Header.Get("Origin") != origin.String() || r.Header.Get("Content-Type") != "application/json" {
		fail(w, 403, "请从 New API 站点发起请求")
		return
	}
	c0, e := a.loadNav(r.Context(), a.db)
	if e != nil || !c0.Enabled {
		fail(w, 403, "导航扩展未启用")
		return
	}
	var c navConfig
	if !decodeNav(w, r, &c) {
		return
	}
	if !validateNav(&c, !a.secure && origin.Scheme == "http") {
		fail(w, 400, "菜单名称或地址无效")
		return
	}
	// Only the New API's own scoped HttpOnly cookie is forwarded.
	cookie, e := r.Cookie("new_api_refresh")
	if e != nil || cookie.Value == "" || len(cookie.Value) > 4096 {
		fail(w, 401, "请登录 New API 管理员")
		return
	}
	req, e := newAPISSORequest(r.Context(), "POST", "user/auth/refresh", map[string]any{})
	if e != nil {
		fail(w, 503, "New API 暂不可用")
		return
	}
	req.Header.Set("Origin", origin.String())
	req.Header.Set("User-Agent", r.UserAgent())
	req.AddCookie(&http.Cookie{Name: cookie.Name, Value: cookie.Value})
	resp, e := newAPISSOClient().Do(req)
	if e != nil {
		fail(w, 503, "New API 暂不可用")
		return
	}
	rotated := resp.Cookies()
	var data struct {
		AccessToken string `json:"access_token"`
		User        struct {
			ID     int64
			Role   int
			Status int
		}
	}
	if e = readNewAPI(resp, &data); e != nil || data.AccessToken == "" || data.User.ID <= 0 || data.User.Status != 1 {
		fail(w, 401, "New API 会话无效")
		return
	}
	// Reflect only valid native rotated cookies, even when the caller is not Root.
	found := false
	for _, c := range rotated {
		if c.Domain != "" || (origin.Scheme == "https" && !c.Secure) {
			continue
		}
		if c.Name == "new_api_refresh" && c.Path == "/api/user/auth" && c.HttpOnly && len(c.Value) > 0 && len(c.Value) <= 4096 {
			http.SetCookie(w, c)
			found = true
		}
		if c.Name == "new_api_has_session" && c.Path == "/" && c.Value == "1" {
			http.SetCookie(w, c)
		}
	}
	if !found {
		fail(w, 503, "无法验证 New API 会话")
		return
	}
	if data.User.Role != 100 {
		fail(w, 403, "需要 New API Root 管理员权限")
		return
	}
	tx, e := a.db.BeginTx(r.Context(), nil)
	if e != nil {
		internal(w, e)
		return
	}
	defer tx.Rollback()
	// The native editor cannot re-enable a plugin disabled in TokenShop.
	if !c.Enabled {
		fail(w, 400, "请在 TokenShop 后台关闭扩展")
		return
	}
	if e = saveNav(r.Context(), tx, c, "newapi", data.User.ID); e != nil {
		navSaveError(w, e)
		return
	}
	done(w, tx, nil)
}
func (a *app) startNewAPIWebProxy() {
	if os.Getenv("NEW_API_WEB_ORIGIN") == "" {
		return
	}
	origin, ok := navOrigin()
	target, e := webUpstream()
	if !ok || e != nil || strings.EqualFold(origin.Host, target.Host) {
		log.Print("invalid New API web proxy configuration; extension proxy disabled")
		return
	}
	addr := "127.0.0.1:8081"
	if os.Getenv("TOKSHOP_CONTAINER") == "1" {
		addr = ":8081"
	}
	l, e := net.Listen("tcp", addr)
	if e != nil {
		log.Print("New API web proxy listen failed; extension proxy disabled")
		return
	}
	navProxyReady.Store(true)
	s := &http.Server{Handler: a.navProxy(origin, target), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}
	go func() {
		if e := s.Serve(l); e != nil && !errors.Is(e, http.ErrServerClosed) {
			navProxyReady.Store(false)
			log.Print("New API web proxy stopped; TokenShop remains available")
		}
	}()
}
