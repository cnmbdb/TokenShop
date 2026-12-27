package main

import (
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
)

const federatedFlowCookie = "ts_federated_flow"
const federatedAdminRoleName = "New API 管理员"

// Map exact official New API roles. Unknown and ordinary roles cannot grant
// privilege. Only verified Root receives TokenShop's root-only permissions.
func federatedRole(tx *sql.Tx, upstream int) (int64, error) {
	switch upstream {
	case 100:
		return root, nil
	case 10:
		var id int64
		err := tx.QueryRow("SELECT id FROM roles WHERE name=$1 AND builtin", federatedAdminRoleName).Scan(&id)
		return id, err
	default:
		return member, nil
	}
}

type federatedConfig struct{ origin, endpoint, id, secret, callback string }

func federatedMode() bool     { return os.Getenv("AUTH_MODE") == "newapi" }
func localAdminEnabled() bool { return os.Getenv("AUTH_LOCAL_ADMIN") == "1" }
func (a *app) federation() (federatedConfig, bool) {
	c := federatedConfig{os.Getenv("AUTH_GATEWAY_ORIGIN"), os.Getenv("AUTH_GATEWAY_INTERNAL_URL"), os.Getenv("AUTH_GATEWAY_CLIENT_ID"), os.Getenv("AUTH_GATEWAY_CLIENT_SECRET"), a.origin + "/api/federated/callback"}
	o, ok := exactOrigin(c.origin)
	_, endpointOK := fixedHTTPURL(c.endpoint)
	shop, shopOK := exactOrigin(a.origin)
	identity, identityOK := exactOrigin(federationIdentityOrigin())
	return c, federatedMode() && ok && endpointOK && shopOK && identityOK && identity.Scheme == o.Scheme && identity.String() != shop.String() && o.Scheme == shop.Scheme && o.String() != shop.String() && c.id != "" && len(c.id) <= 128 && len(c.secret) >= 32 && len(c.secret) <= 512
}

// The identity namespace is normally the public origin. When moving the
// very same trusted New API deployment to a different public domain, pin the
// original origin to preserve existing links. This never changes the OAuth
// callback's actual issuer verification, which uses the current gateway origin.
func federationIdentityOrigin() string {
	if v := os.Getenv("AUTH_GATEWAY_IDENTITY_ORIGIN"); v != "" {
		return v
	}
	return os.Getenv("AUTH_GATEWAY_ORIGIN")
}
func federationIssuer() string { return "newapi-gateway:" + federationIdentityOrigin() }
func directoryIssuer() string {
	if federatedMode() {
		return federationIssuer()
	}
	return newAPIIssuer()
}
func (a *app) flowCookie(w http.ResponseWriter, id string) {
	age := 600
	if id == "" {
		age = -1
	}
	name := federatedFlowCookie
	if a.secure {
		name = "__Host-" + name
	}
	http.SetCookie(w, &http.Cookie{Name: name, Value: id, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: a.secure, MaxAge: age})
}
func (a *app) readFlowCookie(r *http.Request) string {
	name := federatedFlowCookie
	if a.secure {
		name = "__Host-" + name
	}
	c, e := r.Cookie(name)
	if e != nil || !validOpaque(c.Value) {
		return ""
	}
	return c.Value
}
func (a *app) federatedConfig(w http.ResponseWriter, r *http.Request) {
	c, ok := a.federation()
	respond(w, map[string]any{"Enabled": federatedMode(), "Ready": ok, "AdminFallback": localAdminEnabled(), "NewAPIOrigin": c.origin})
}
func (a *app) federatedStart(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	c, ok := a.federation()
	if !ok {
		fail(w, 503, "New API 统一登录尚未配置")
		return
	}
	var user any
	var session []byte
	action := "login"
	if r.Method == "POST" {
		id, e := a.currentSSOUser(r.Context(), r)
		if e != nil {
			fail(w, 401, "请先登录现有 TokenShop 账号")
			return
		}
		var role int64
		if e = a.db.QueryRowContext(r.Context(), "SELECT role_id FROM users WHERE id=$1 AND enabled", id).Scan(&role); e != nil {
			fail(w, 403, "原账号不可用")
			return
		}
		user = id
		session = token(r)
	} else {
		if r.URL.Query().Get("action") == "register" {
			action = "register"
		}
	}
	id, state, verifier := opaque(32), opaque(32), opaque(32)
	// Clear this browser's previous pending flow and expired flows, never accounts.
	if prior := a.readFlowCookie(r); prior != "" {
		_, _ = a.db.ExecContext(r.Context(), "DELETE FROM federated_flows WHERE digest=$1", digest(prior))
	}
	_, _ = a.db.ExecContext(r.Context(), "DELETE FROM federated_flows WHERE expires<=now()")
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	if !a.allow(w, "federated-start:"+ip, 100) {
		return
	}
	if _, e := a.db.ExecContext(r.Context(), "INSERT INTO federated_flows(digest,state,verifier,local_user_id,session_digest,expires) VALUES($1,$2,$3,$4,$5,now()+interval '10 minutes')", digest(id), state, verifier, user, session); e != nil {
		internal(w, e)
		return
	}
	a.flowCookie(w, id)
	q := url.Values{"client_id": {c.id}, "redirect_uri": {c.callback}, "response_type": {"code"}, "state": {state}, "code_challenge": {pkce(verifier)}, "code_challenge_method": {"S256"}, "action": {action}}
	dest := c.origin + gatewayPrefix + "authorize?" + q.Encode()
	if r.Method == "POST" {
		respond(w, map[string]string{"URL": dest})
		return
	}
	http.Redirect(w, r, dest, http.StatusSeeOther)
}
func federationError(w http.ResponseWriter, r *http.Request, message string) {
	http.Redirect(w, r, "/?auth_error="+url.QueryEscape(message), http.StatusSeeOther)
}
func (a *app) federatedCallback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	c, ok := a.federation()
	if !ok {
		fail(w, 503, "统一登录暂不可用")
		return
	}
	id, state, code := a.readFlowCookie(r), r.URL.Query().Get("state"), r.URL.Query().Get("code")
	if id == "" || !validOpaque(state) || !validOpaque(code) {
		federationError(w, r, "授权请求无效，请重试")
		return
	}
	var verifier string
	var local sql.NullInt64
	var session []byte
	e := a.db.QueryRowContext(r.Context(), "DELETE FROM federated_flows WHERE digest=$1 AND state=$2 AND expires>now() RETURNING verifier,local_user_id,session_digest", digest(id), state).Scan(&verifier, &local, &session)
	if e != nil {
		federationError(w, r, "授权已过期或不属于当前浏览器，请重试")
		return
	}
	a.flowCookie(w, "")
	if local.Valid && !equalSecret(hex.EncodeToString(session), hex.EncodeToString(token(r))) {
		federationError(w, r, "原 TokenShop 会话已变更，请重新关联")
		return
	}
	// Server-to-server exchange; only fixed private endpoint, client authentication
	// and verifier. Never fetch a URL supplied by the browser or receive raw JWTs.
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier}, "redirect_uri": {c.callback}}
	req, e := http.NewRequestWithContext(r.Context(), "POST", strings.TrimRight(c.endpoint, "/")+gatewayTokenPath, strings.NewReader(form.Encode()))
	if e != nil {
		federationError(w, r, "授权服务不可用")
		return
	}
	origin, _ := url.Parse(c.origin)
	req.Host = origin.Host
	req.SetBasicAuth(c.id, c.secret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, e := newAPISSOClient().Do(req)
	if e != nil {
		federationError(w, r, "授权服务暂不可用，请重试")
		return
	}
	defer resp.Body.Close()
	var result struct {
		Issuer string            `json:"issuer"`
		User   newAPIBrowserUser `json:"user"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&result) != nil || result.Issuer != c.origin || result.User.ID <= 0 || result.User.Status != 1 {
		federationError(w, r, "New API 授权未通过，请重试")
		return
	}
	newSession, message, e := a.federatedIdentity(r, result.User, local, session)
	if e != nil {
		internal(w, e)
		return
	}
	if message != "" {
		federationError(w, r, message)
		return
	}
	a.cookie(w, newSession)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
func (a *app) federatedIdentity(r *http.Request, up newAPIBrowserUser, local sql.NullInt64, oldSession []byte) (string, string, error) {
	tx, e := a.db.BeginTx(r.Context(), nil)
	if e != nil {
		return "", "", e
	}
	defer tx.Rollback()
	if _, e = tx.Exec("SELECT pg_advisory_xact_lock(729119)"); e != nil {
		return "", "", e
	}
	issuer := federationIssuer()
	var id int64
	e = tx.QueryRow("SELECT user_id FROM newapi_links WHERE issuer=$1 AND newapi_id=$2", issuer, up.ID).Scan(&id)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return "", "", e
	}
	// An existing legacy OAuth link can migrate only when explicitly configured as
	// the same trusted issuer, and the immutable upstream ID is unchanged.
	if id == 0 {
		legacy := os.Getenv("AUTH_MIGRATE_LEGACY_ISSUER")
		if legacy != "" && legacy == newAPIIssuer() {
			e = tx.QueryRow("SELECT user_id FROM newapi_links WHERE issuer=$1 AND newapi_id=$2", legacy, up.ID).Scan(&id)
			if e != nil && !errors.Is(e, sql.ErrNoRows) {
				return "", "", e
			}
			if id > 0 {
				if _, e = tx.Exec("UPDATE newapi_links SET issuer=$1,oauth_bound=false WHERE issuer=$2 AND newapi_id=$3", issuer, legacy, up.ID); e != nil {
					return "", "", e
				}
			}
		}
	}
	wasLinked := id > 0
	if local.Valid {
		var sessionOK bool
		e = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.digest=$1 AND s.user_id=$2 AND s.expires>now() AND u.enabled)", oldSession, local.Int64).Scan(&sessionOK)
		if e != nil {
			return "", "", e
		}
		if !sessionOK {
			return "", "原会员会话已失效", nil
		}
		if id > 0 && id != local.Int64 {
			return "", "该 New API 账号已关联其他会员", nil
		}
		id = local.Int64
	}
	if id == 0 {
		// Email equality is only a collision warning, never a login or auto-link.
		if email := normalize(up.Email); email != "" {
			var exists bool
			e = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM users WHERE email=$1)", email).Scan(&exists)
			if e != nil {
				return "", "", e
			}
			if exists {
				return "", "已有 TokenShop 账号，请联系管理员关联原账号以保留业务记录", nil
			}
		}
		addr := fmt.Sprintf("newapi-%s-%d@sso.tokenshop.invalid", hex.EncodeToString(digest(issuer)[:6]), up.ID)
		if e = tx.QueryRow("INSERT INTO users(email,password_hash,role_id) VALUES($1,$2,1) RETURNING id", addr, hashPassword(opaque(32))).Scan(&id); e != nil {
			return "", "", e
		}
	}
	var role int64
	var enabled bool
	if e = tx.QueryRow("SELECT role_id,enabled FROM users WHERE id=$1", id).Scan(&role, &enabled); e != nil {
		return "", "", e
	}
	if !enabled {
		return "", "关联账号已停用", nil
	}
	// The first explicit link must not bind a privileged local account to a
	// lower upstream role. Existing links instead follow New API on every login.
	if local.Valid && !wasLinked && role != member && (role == root && up.Role != 100 || role != root && up.Role != 10 && up.Role != 100) {
		return "", "New API 管理员身份不足以关联原 TokenShop 后台账号", nil
	}
	targetRole, e := federatedRole(tx, up.Role)
	if e != nil {
		return "", "", e
	}

	var existingID int64
	var existingIssuer string
	e = tx.QueryRow("SELECT issuer,newapi_id FROM newapi_links WHERE user_id=$1", id).Scan(&existingIssuer, &existingID)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return "", "", e
	}
	if e == nil && (existingIssuer != issuer || existingID != up.ID) {
		return "", "原会员已存在其他身份关联", nil
	}
	if _, e = tx.Exec("INSERT INTO newapi_links(issuer,newapi_id,user_id,oauth_bound) VALUES($1,$2,$3,true) ON CONFLICT(issuer,newapi_id) DO NOTHING", issuer, up.ID, id); e != nil {
		return "", "", e
	}
	// Directory metadata is not account ownership; only native confirmed ID is.
	dirResult, e := tx.Exec(`INSERT INTO newapi_directory(id,username,email,status,seen,upstream_role) VALUES($1,$2,$3,1,true,$4) ON CONFLICT(id) DO UPDATE SET username=excluded.username,email=excluded.email,status=1,seen=true,upstream_role=excluded.upstream_role,updated_at=now() WHERE newapi_directory.seen`, up.ID, up.Username, up.Email, up.Role)
	if e != nil {
		return "", "", e
	}
	if n, e := dirResult.RowsAffected(); e != nil {
		return "", "", e
	} else if n != 1 {
		return "", "New API 账号已删除或尚未重新同步", nil
	}
	// Revoke old sessions before privilege changes; ordinary local passwords
	// must never become administrator credentials by virtue of a promotion.
	if role != targetRole {
		if _, e = tx.Exec("DELETE FROM sessions WHERE user_id=$1", id); e != nil {
			return "", "", e
		}
		if e = audit(tx, id, "同步 New API 角色", fmt.Sprintf("TokenShop #%d → #%d", role, targetRole)); e != nil {
			return "", "", e
		}
	}
	s := hex.EncodeToString(random(32))
	if _, e = tx.Exec("UPDATE users SET last_login=now(),role_id=$2 WHERE id=$1", id, targetRole); e == nil {
		_, e = tx.Exec("INSERT INTO sessions(digest,user_id,expires,auth_source) VALUES($1,$2,now()+interval '12 hours','newapi')", digest(s), id)
	}
	if e == nil {
		_, e = tx.Exec("DELETE FROM sessions WHERE digest=$1 OR expires<=now()", token(r))
	}
	if e == nil {
		_, e = tx.Exec("DELETE FROM sessions WHERE user_id=$1 AND auth_source='local'", id)
	}
	if e == nil {
		e = audit(tx, id, "New API 统一登录", fmt.Sprintf("New API #%d", up.ID))
	}
	if e == nil {
		e = tx.Commit()
	}
	return s, "", e
}

// Explicit root-only migration: no linking by mutable email or username.
func (a *app) federatedLink(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	if !federatedMode() || u.RoleID != root {
		fail(w, 403, "仅管理员可关联原会员")
		return
	}
	var in struct{ NewAPIID, UserID int64 }
	if !decode(w, r, &in) {
		return
	}
	if in.NewAPIID <= 0 || in.UserID <= 0 {
		fail(w, 400, "请输入两个有效 ID")
		return
	}
	var upstream directoryUser
	if e := newAPIRequest(r.Context(), "GET", "user/"+strconv.FormatInt(in.NewAPIID, 10), nil, &upstream); e != nil || upstream.ID != in.NewAPIID || upstream.Status != 1 {
		fail(w, 400, "New API 账号不存在、已停用或无法验证")
		return
	}
	var valid bool
	e := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM users WHERE id=$1 AND role_id=1 AND enabled)", in.UserID).Scan(&valid)
	if e != nil {
		internal(w, e)
		return
	}
	if !valid {
		fail(w, 400, "仅可关联启用的原普通会员")
		return
	}
	_, e = tx.Exec("INSERT INTO newapi_links(issuer,newapi_id,user_id,oauth_bound) VALUES($1,$2,$3,true)", federationIssuer(), in.NewAPIID, in.UserID)
	if e == nil {
		e = audit(tx, u.ID, "手动关联 New API 身份", fmt.Sprintf("New API #%d → TokenShop #%d", in.NewAPIID, in.UserID))
	}
	done(w, tx, e)
}
