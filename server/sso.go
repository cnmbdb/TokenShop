package main

import (
	"crypto/subtle"
	"encoding/hex"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
)

var slugPattern = regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,62}$")

func validBrowserURL(u *url.URL) bool {
	if u == nil || u.Host == "" || u.User != nil {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	if u.Scheme != "http" {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback())
}
func ssoRedirect() (*url.URL, string, bool) {
	u, e := url.Parse(os.Getenv("SSO_REDIRECT_URI"))
	if e != nil || !validBrowserURL(u) || u.RawQuery != "" || u.Fragment != "" || !strings.HasPrefix(u.Path, "/oauth/") {
		return nil, "", false
	}
	slug := strings.TrimPrefix(u.Path, "/oauth/")
	return u, slug, slugPattern.MatchString(slug)
}
func ssoConfigured() bool {
	_, _, ok := ssoRedirect()
	return ok && os.Getenv("SSO_CLIENT_ID") != "" && len(os.Getenv("SSO_CLIENT_SECRET")) >= 32
}
func (a *app) ssoAuthorize(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	q := r.URL.Query()
	redirect := os.Getenv("SSO_REDIRECT_URI")
	if !ssoConfigured() || q.Get("client_id") != os.Getenv("SSO_CLIENT_ID") || q.Get("redirect_uri") != redirect || q.Get("response_type") != "code" || q.Get("state") == "" || len(q.Get("state")) > 512 {
		fail(w, 400, "无效授权请求")
		return
	}
	var id int64
	err := a.db.QueryRowContext(r.Context(), "SELECT u.id FROM users u JOIN sessions s ON s.user_id=u.id WHERE s.digest=$1 AND s.expires>now() AND u.enabled", token(r)).Scan(&id)
	if err != nil {
		// Preserve only the validated local authorization request.
		http.Redirect(w, r, "/?sso_return="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
		return
	}
	u, err := url.Parse(redirect)
	if err != nil || !validBrowserURL(u) {
		fail(w, 400, "无效回调配置")
		return
	}
	_, _ = a.db.ExecContext(r.Context(), "DELETE FROM sso_codes WHERE expires<=now(); DELETE FROM sso_tokens WHERE expires<=now()")
	code := hex.EncodeToString(random(32))
	_, err = a.db.ExecContext(r.Context(), "INSERT INTO sso_codes(digest,user_id,redirect_uri,expires,session_digest) VALUES($1,$2,$3,now()+interval '60 seconds',$4)", digest(code), id, redirect, token(r))
	if err != nil {
		internal(w, err)
		return
	}
	p := u.Query()
	p.Set("code", code)
	p.Set("state", q.Get("state"))
	u.RawQuery = p.Encode()
	http.Redirect(w, r, u.String(), http.StatusSeeOther)
}
func (a *app) ssoToken(w http.ResponseWriter, r *http.Request) {
	if !ssoConfigured() {
		fail(w, 404, "未启用单点登录")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if r.ParseForm() != nil {
		fail(w, 400, "无效请求")
		return
	}
	client, secret, ok := r.BasicAuth()
	if !ok {
		client = r.PostForm.Get("client_id")
		secret = r.PostForm.Get("client_secret")
	}
	if subtle.ConstantTimeCompare([]byte(client), []byte(os.Getenv("SSO_CLIENT_ID"))) != 1 || subtle.ConstantTimeCompare([]byte(secret), []byte(os.Getenv("SSO_CLIENT_SECRET"))) != 1 || r.PostForm.Get("grant_type") != "authorization_code" || r.PostForm.Get("redirect_uri") != os.Getenv("SSO_REDIRECT_URI") {
		fail(w, 401, "无效客户端")
		return
	}
	tx, e := a.db.BeginTx(r.Context(), nil)
	if e != nil {
		internal(w, e)
		return
	}
	defer tx.Rollback()
	var id int64
	var session []byte
	e = tx.QueryRowContext(r.Context(), `DELETE FROM sso_codes WHERE digest=$1 AND redirect_uri=$2 AND expires>now() AND EXISTS(SELECT FROM users WHERE id=sso_codes.user_id AND enabled) AND EXISTS(SELECT FROM sessions WHERE digest=sso_codes.session_digest AND user_id=sso_codes.user_id AND expires>now()) RETURNING user_id,session_digest`, digest(r.PostForm.Get("code")), os.Getenv("SSO_REDIRECT_URI")).Scan(&id, &session)
	if e != nil {
		fail(w, 400, "授权码无效或已使用")
		return
	}
	access := hex.EncodeToString(random(32))
	if _, e = tx.ExecContext(r.Context(), "INSERT INTO sso_tokens(digest,user_id,expires,session_digest) VALUES($1,$2,now()+interval '5 minutes',$3)", digest(access), id, session); e != nil {
		internal(w, e)
		return
	}
	if e = tx.Commit(); e != nil {
		internal(w, e)
		return
	}
	respond(w, map[string]any{"access_token": access, "token_type": "Bearer", "expires_in": 300})
}
func (a *app) ssoUserinfo(w http.ResponseWriter, r *http.Request) {
	if !ssoConfigured() {
		fail(w, 404, "未启用单点登录")
		return
	}
	auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if auth == "" || auth == r.Header.Get("Authorization") {
		fail(w, 401, "需要授权")
		return
	}
	var id int64
	var email string
	e := a.db.QueryRowContext(r.Context(), "SELECT u.id,u.email FROM users u JOIN sso_tokens t ON t.user_id=u.id WHERE t.digest=$1 AND t.expires>now() AND u.enabled AND EXISTS(SELECT FROM sessions s WHERE s.digest=t.session_digest AND s.user_id=u.id AND s.expires>now())", digest(auth)).Scan(&id, &email)
	if e != nil {
		fail(w, 401, "授权已过期")
		return
	}
	respond(w, map[string]any{"id": strconv.FormatInt(id, 10), "username": email, "name": email, "email": email})
}
