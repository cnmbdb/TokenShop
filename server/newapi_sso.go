package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Shared-browser exchange is opt-in. Cookies are host-scoped, not port-scoped;
// the native New API refresh cookie can only reach this route on the same host.
// Separate domains use the normal TokenShop OAuth provider instead.
func newAPIIssuer() string {
	target, _, ok := ssoRedirect()
	if !ok {
		return ""
	}
	return target.String() + "|" + os.Getenv("SSO_CLIENT_ID")
}
func (a *app) sharedBrowser() bool {
	target, _, ok := ssoRedirect()
	origin, e := url.Parse(a.origin)
	return ssoConfigured() && ok && e == nil && validBrowserURL(origin) && strings.EqualFold(origin.Hostname(), target.Hostname()) && origin.Scheme == target.Scheme && os.Getenv("SSO_SHARED_BROWSER") == "1"
}
func (a *app) ssoConfig(w http.ResponseWriter, r *http.Request) {
	respond(w, map[string]bool{"Enabled": ssoConfigured(), "SharedBrowser": a.sharedBrowser()})
}
func newAPISSOClient() *http.Client {
	return &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
func newAPISSORequest(ctx context.Context, method, path string, body any) (*http.Request, error) {
	base := strings.TrimRight(os.Getenv("NEW_API_URL"), "/")
	u, e := url.Parse(base)
	if e != nil || u.Host == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || u.RawQuery != "" || u.Fragment != "" {
		return nil, errNewConfig
	}
	var payload io.Reader
	if body != nil {
		b, e := json.Marshal(body)
		if e != nil {
			return nil, e
		}
		payload = bytes.NewReader(b)
	}
	req, e := http.NewRequestWithContext(ctx, method, base+"/api/"+path, payload)
	if e == nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, e
}
func readNewAPI(resp *http.Response, out any) error {
	defer resp.Body.Close()
	var envelope struct {
		Success bool
		Data    json.RawMessage
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&envelope) != nil || !envelope.Success {
		return unavailable
	}
	if out != nil && json.Unmarshal(envelope.Data, out) != nil {
		return unavailable
	}
	return nil
}
func (a *app) currentSSOUser(ctx context.Context, r *http.Request) (int64, error) {
	var id int64
	err := a.db.QueryRowContext(ctx, "SELECT u.id FROM users u JOIN sessions s ON s.user_id=u.id WHERE s.digest=$1 AND s.expires>now() AND u.enabled", token(r)).Scan(&id)
	return id, err
}

// Start New API's official OAuth flow, then use its native callback page.
// The state is issued by New API, never fabricated by TokenShop.
func (a *app) ssoOpen(w http.ResponseWriter, r *http.Request) {
	if !ssoConfigured() {
		fail(w, 404, "未启用单点登录")
		return
	}
	id, e := a.currentSSOUser(r.Context(), r)
	if e != nil {
		fail(w, 401, "请先登录 TokenShop")
		return
	}
	var pending bool
	e = a.db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM newapi_links WHERE user_id=$1 AND issuer=$2 AND NOT oauth_bound)", id, newAPIIssuer()).Scan(&pending)
	if e != nil {
		internal(w, e)
		return
	}
	target, slug, _ := ssoRedirect()
	if pending {
		fail(w, 409, "请先在 New API 账号安全设置绑定 TokenShop，避免重复创建账号")
		return
	}
	req, e := newAPISSORequest(r.Context(), "POST", "oauth/state", map[string]string{"provider": slug, "intent": "login"})
	if e != nil {
		fail(w, 503, "New API 尚未连接")
		return
	}
	resp, e := newAPISSOClient().Do(req)
	if e != nil {
		fail(w, 503, "New API 暂不可用")
		return
	}
	var flow struct {
		Token string `json:"flow_token"`
	}
	if readNewAPI(resp, &flow) != nil || flow.Token == "" || len(flow.Token) > 512 {
		fail(w, 503, "New API 未配置 TokenShop OAuth 提供商")
		return
	}
	values := url.Values{"client_id": {os.Getenv("SSO_CLIENT_ID")}, "redirect_uri": {target.String()}, "response_type": {"code"}, "state": {flow.Token}}
	respond(w, map[string]string{"URL": "/api/sso/authorize?" + values.Encode()})
}

type newAPIBrowserUser struct {
	ID       int64
	Username string
	Email    string
	Status   int
	Role     int
}
type newAPIBinding struct {
	Slug    string `json:"provider_slug"`
	Subject string `json:"provider_user_id"`
}

// Native refresh is validated and rotated by New API, not decoded or trusted
// by TokenShop. Only the original browser gets the rotated host-only cookie.
func (a *app) verifyNewAPIBrowser(w http.ResponseWriter, r *http.Request) (newAPIBrowserUser, int64, error) {
	var u newAPIBrowserUser
	cookie, e := r.Cookie("new_api_refresh")
	if e != nil || cookie.Value == "" || len(cookie.Value) > 4096 {
		return u, 0, sql.ErrNoRows
	}
	target, slug, _ := ssoRedirect()
	req, e := newAPISSORequest(r.Context(), "POST", "user/auth/refresh", map[string]any{})
	if e != nil {
		return u, 0, e
	}
	req.Header.Set("Origin", target.Scheme+"://"+target.Host)
	// Explicit configuration is trusted; only send the upstream's own cookie.
	req.Header.Set("User-Agent", r.UserAgent())
	req.AddCookie(&http.Cookie{Name: cookie.Name, Value: cookie.Value})
	resp, e := newAPISSOClient().Do(req)
	if e != nil {
		return u, 0, e
	}
	rotated := resp.Cookies()
	var data struct {
		AccessToken string `json:"access_token"`
		User        newAPIBrowserUser
	}
	if e = readNewAPI(resp, &data); e != nil {
		return u, 0, sql.ErrNoRows
	}
	if data.User.ID <= 0 || data.User.Status != 1 || data.AccessToken == "" {
		return u, 0, sql.ErrNoRows
	}
	// Do not forward arbitrary cookie names, paths, domains or application tokens.
	var refresh *http.Cookie
	for _, c := range rotated {
		if c.Name == "new_api_refresh" && c.Path == "/api/user/auth" && c.Domain == "" && c.HttpOnly && c.Value != "" && len(c.Value) <= 4096 && (!a.secure || c.Secure) {
			refresh = c
		}
	}
	if refresh == nil {
		return u, 0, unavailable
	}
	http.SetCookie(w, refresh)
	for _, c := range rotated {
		if c.Name == "new_api_has_session" && c.Path == "/" && c.Domain == "" && c.Value == "1" && (!a.secure || c.Secure) {
			http.SetCookie(w, c)
		}
	}
	// Ask native New API for this authenticated user's actual OAuth bindings.
	req, e = newAPISSORequest(r.Context(), "GET", "user/oauth/bindings", nil)
	if e != nil {
		return u, 0, e
	}
	req.Header.Set("Authorization", "Bearer "+data.AccessToken)
	req.Header.Set("New-Api-User", strconv.FormatInt(data.User.ID, 10))
	resp, e = newAPISSOClient().Do(req)
	if e != nil {
		return u, 0, e
	}
	var bindings []newAPIBinding
	if e = readNewAPI(resp, &bindings); e != nil {
		return u, 0, e
	}
	var subject int64
	for _, b := range bindings {
		if b.Slug == slug {
			subject, e = strconv.ParseInt(b.Subject, 10, 64)
			if e != nil || subject <= 0 {
				return u, 0, unavailable
			}
			break
		}
	}
	return data.User, subject, nil
}
func (a *app) newAPIBrowserSSO(w http.ResponseWriter, r *http.Request) {
	if !a.sharedBrowser() {
		fail(w, 404, "未启用同域浏览器登录")
		return
	}
	var in struct{ Mode string }
	if !decode(w, r, &in) {
		return
	}
	if in.Mode != "login" && in.Mode != "open" && in.Mode != "link" {
		fail(w, 400, "无效操作")
		return
	}
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	if !a.allow(w, "sso-browser:"+ip, 100) {
		return
	}
	var current int64
	current, e := a.currentSSOUser(r.Context(), r)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		internal(w, e)
		return
	}
	if (in.Mode == "open" || in.Mode == "link") && current == 0 {
		fail(w, 401, "请先登录 TokenShop")
		return
	}
	if in.Mode == "login" && current > 0 {
		fail(w, 409, "TokenShop 已登录")
		return
	}
	upstream, subject, e := a.verifyNewAPIBrowser(w, r)
	if e != nil {
		if errors.Is(e, sql.ErrNoRows) {
			fail(w, 401, "没有有效的 New API 浏览器会话")
		} else {
			fail(w, 503, "无法验证 New API 会话")
		}
		return
	}
	tx, e := a.db.BeginTx(r.Context(), nil)
	if e != nil {
		internal(w, e)
		return
	}
	defer tx.Rollback()
	if _, e = tx.Exec("SELECT pg_advisory_xact_lock(729119)"); e != nil {
		internal(w, e)
		return
	}
	var id int64
	e = tx.QueryRow("SELECT user_id FROM newapi_links WHERE newapi_id=$1 AND issuer=$2", upstream.ID, newAPIIssuer()).Scan(&id)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		internal(w, e)
		return
	}
	// Existing official OAuth binding is authoritative; never link by username
	// or email. An inconsistent binding fails closed.
	if subject > 0 && id > 0 && subject != id {
		fail(w, 409, "两平台账号关联不一致，请联系管理员")
		return
	}
	if subject > 0 {
		id = subject
	}
	if in.Mode == "open" {
		if id != current {
			fail(w, 409, "当前浏览器的 New API 账号未与此 TokenShop 账号关联。请先关联当前 New API 账号，或在 New API 切换到正确账号。")
			return
		}
	}
	if in.Mode == "link" {
		if id > 0 && id != current {
			fail(w, 409, "New API 已关联其他账号")
			return
		}
		id = current
	}
	if id == 0 {
		if in.Mode != "login" {
			fail(w, 409, "请先关联账号")
			return
		}
		// No password or upstream privilege is imported. A synthetic address avoids
		// account takeover or squatting through unverified upstream email.
		e = tx.QueryRow("INSERT INTO users(email,password_hash,role_id) VALUES($1,$2,1) RETURNING id", fmt.Sprintf("newapi-%s-%d@sso.tokenshop.invalid", hex.EncodeToString(digest(newAPIIssuer())[:6]), upstream.ID), hashPassword(hex.EncodeToString(random(32)))).Scan(&id)
		if e != nil {
			internal(w, e)
			return
		}
	}
	var role int64
	var enabled bool
	if e = tx.QueryRow("SELECT role_id,enabled FROM users WHERE id=$1", id).Scan(&role, &enabled); e != nil || !enabled {
		fail(w, 403, "关联 TokenShop 账号不可用")
		return
	}
	if role != member && (in.Mode == "login" || in.Mode == "link") {
		fail(w, 403, "管理员必须使用 TokenShop 原有登录方式")
		return
	}
	if _, e = tx.Exec("INSERT INTO newapi_links(issuer,newapi_id,user_id,oauth_bound) VALUES($1,$2,$3,$4) ON CONFLICT(issuer,newapi_id) DO UPDATE SET oauth_bound=excluded.oauth_bound WHERE newapi_links.user_id=excluded.user_id", newAPIIssuer(), upstream.ID, id, subject == id); e != nil {
		internal(w, e)
		return
	}
	if in.Mode != "login" {
		if e = tx.Commit(); e != nil {
			internal(w, e)
			return
		}
		target, _, _ := ssoRedirect()
		respond(w, map[string]string{"URL": target.Scheme + "://" + target.Host + "/dashboard"})
		return
	}
	session := hex.EncodeToString(random(32))
	if _, e = tx.Exec("UPDATE users SET last_login=now() WHERE id=$1", id); e == nil {
		_, e = tx.Exec("INSERT INTO sessions(digest,user_id,expires) VALUES($1,$2,now()+interval '12 hours')", digest(session), id)
	}
	if e == nil {
		e = audit(tx, id, "New API 单点登录", fmt.Sprintf("New API #%d", upstream.ID))
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		internal(w, e)
		return
	}
	a.cookie(w, session)
	w.WriteHeader(204)
}
