package main

import (
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// The official New API analytics loader can load our own JS on its existing
// origin. Only these narrowly scoped routes can accept cross-origin requests.
const navScriptBase = "/api/extensions/newapi-navigation/script/"

func (a *app) scriptOrigin() (*url.URL, bool) {
	raw := os.Getenv("NEW_API_SCRIPT_ORIGIN")
	u, err := url.Parse(raw)
	shop, shopErr := url.Parse(a.origin)
	return u, err == nil && shopErr == nil && validBrowserURL(u) && validBrowserURL(shop) &&
		raw == u.Scheme+"://"+u.Host && a.origin == shop.Scheme+"://"+shop.Host &&
		raw != a.origin && u.Scheme == shop.Scheme && (!a.secure || u.Scheme == "https")
}

// Parse only the public claims of a native browser JWT to reject opaque PATs
// and choose the native User header. Never trust claims for authorization:
// New API verifies the signature, session, identity and current role.
func navBrowserID(raw string) (int64, bool) {
	if len(raw) == 0 || len(raw) > 4096 {
		return 0, false
	}
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return 0, false
	}
	data, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return 0, false
	}
	var claims struct {
		Issuer   string   `json:"iss"`
		Audience []string `json:"aud"`
		Subject  string   `json:"sub"`
		Use      string   `json:"token_use"`
		Session  string   `json:"sid"`
		Expires  int64    `json:"exp"`
		Issued   int64    `json:"iat"`
	}
	if json.Unmarshal(data, &claims) != nil || claims.Issuer != "new-api" || claims.Use != "access" || claims.Session == "" {
		return 0, false
	}
	now := time.Now().Unix()
	if claims.Expires <= now || claims.Issued > now+10 || claims.Issued < now-120 || claims.Expires-claims.Issued > 16*60 {
		return 0, false
	}
	aud := false
	for _, v := range claims.Audience {
		if v == "new-api-dashboard" {
			aud = true
		}
	}
	id, err := strconv.ParseInt(claims.Subject, 10, 64)
	return id, aud && err == nil && id > 0
}

func (a *app) navScriptHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	origin, ok := a.scriptOrigin()
	shop, _ := url.Parse(a.origin)
	if !ok || shop == nil || !strings.EqualFold(r.Host, shop.Host) {
		http.NotFound(w, r)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, navScriptBase)
	if path == "index.js" || path == "style.css" {
		if r.Method != "GET" {
			fail(w, 405, "仅支持读取")
			return
		}
		// Classic script/style subresource loads may omit Origin. The script
		// checks the exact New API origin before executing any DOM or API work.
		if o := r.Header.Get("Origin"); o != "" && o != origin.String() {
			fail(w, 403, "访问地址不匹配")
			return
		}
		w.Header().Set("Cross-Origin-Resource-Policy", "cross-origin")
		if path == "style.css" {
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
			w.Write(navigationCSS)
		} else {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			// JSON encoding also escapes characters that could break JS syntax.
			conf, _ := json.Marshal(map[string]string{"origin": origin.String(), "base": a.origin + navScriptBase})
			w.Write([]byte("(()=>{const tsExternal=" + string(conf) + ";\n"))
			w.Write(navigationJS)
			w.Write([]byte("\n})();"))
		}
		return
	}
	if path != "config" && path != "save" {
		http.NotFound(w, r)
		return
	}
	w.Header().Add("Vary", "Origin")
	if r.Header.Get("Origin") != origin.String() {
		fail(w, 403, "请从已配置的 New API 站点发起请求")
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", origin.String())
	if r.Method == "OPTIONS" {
		method := "GET"
		if path == "save" {
			method = "POST"
		}
		if r.Header.Get("Access-Control-Request-Method") != method {
			fail(w, 403, "请求方法不匹配")
			return
		}
		w.Header().Set("Access-Control-Allow-Methods", method)
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		w.Header().Set("Access-Control-Max-Age", "300")
		w.WriteHeader(204)
		return
	}
	if path == "config" && r.Method == "GET" {
		c, e := a.loadNav(r.Context(), a.db)
		if e != nil {
			fail(w, 503, "导航配置暂不可用")
			return
		}
		if !c.Enabled {
			c.Items = []navItem{}
		}
		respond(w, c)
		return
	}
	if path != "save" || r.Method != "POST" {
		fail(w, 405, "请求方法不匹配")
		return
	}
	if r.Header.Get("Content-Type") != "application/json" {
		fail(w, 415, "请求格式错误")
		return
	}
	// Never use browser cookies or TokenShop management credentials here.
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	id, valid := navBrowserID(raw)
	if !ok || !valid {
		fail(w, 401, "请重新登录 New API Root 管理员")
		return
	}
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	if !a.allow(w, "nav-script:"+ip, 60) {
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
	if !c.Enabled || !validateNav(&c, !a.secure && origin.Scheme == "http") {
		fail(w, 400, "菜单名称或地址无效")
		return
	}
	req, e := newAPISSORequest(r.Context(), "GET", "user/self", nil)
	if e != nil {
		fail(w, 503, "New API 暂不可用")
		return
	}
	req.Header.Set("Authorization", "Bearer "+raw)
	req.Header.Set("New-Api-User", strconv.FormatInt(id, 10))
	resp, e := newAPISSOClient().Do(req)
	if e != nil {
		fail(w, 503, "New API 暂不可用")
		return
	}
	var user struct {
		ID           int64
		Role, Status int
	}
	if readNewAPI(resp, &user) != nil || user.ID != id || user.Status != 1 {
		fail(w, 401, "New API 会话无效")
		return
	}
	if user.Role != 100 {
		fail(w, 403, "需要 New API Root 管理员权限")
		return
	}
	tx, e := a.db.BeginTx(r.Context(), nil)
	if e != nil {
		internal(w, e)
		return
	}
	defer tx.Rollback()
	// Revision also prevents a stale browser from re-enabling a disabled plugin.
	if e = saveNav(r.Context(), tx, c, "newapi", id); e != nil {
		navSaveError(w, e)
		return
	}
	done(w, tx, nil)
}
