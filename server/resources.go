package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"os"
	"strconv"
	"strings"
	"time"
)

type resource struct {
	ID                            int64
	Name, Status, Provider, Stage string
	GroupID, ChannelID            int64
	Created                       time.Time
}
type summary struct {
	Providers                                 map[string]bool
	Today, Yesterday, Pending, Settled, Total string
	Enabled                                   bool
	Accounts                                  []resource
}

func groupID() int64 { n, _ := strconv.ParseInt(os.Getenv("SUB2API_OAUTH_GROUP_ID"), 10, 64); return n }

// oauthRedirectURI must match Sub2API/OpenAI's registered Codex callback.
// Sub2API uses a local callback URL and the browser remains on that URL after
// authorization, so the user can paste its code/state back into TokenShop.
func oauthRedirectURI() string {
	if v := strings.TrimSpace(os.Getenv("SUB2API_OAUTH_REDIRECT_URI")); v != "" {
		return v
	}
	return "http://localhost:1455/auth/callback"
}
func localDevOrigin(origin string) bool {
	return origin == "http://127.0.0.1:5173" || origin == "http://localhost:5173"
}
func (a *app) enabled() bool {
	// HTTPS is required in production, but the local dev compose uses the
	// loopback origin so OAuth can be exercised against the local Sub2API.
	return (a.secure || localDevOrigin(a.origin)) && os.Getenv("SUB2API_URL") != "" && (os.Getenv("SUB2API_ADMIN_API_KEY") != "" || os.Getenv("SUB2API_ADMIN_JWT") != "")
}
func approved(w http.ResponseWriter, tx *sql.Tx, u User) bool {
	var ok bool
	if e := tx.QueryRow("SELECT EXISTS(SELECT FROM suppliers WHERE user_id=$1 AND status='approved')", u.ID).Scan(&ok); e != nil {
		internal(w, e)
		return false
	}
	if !ok {
		fail(w, 403, "仅限已通过审核的供应商")
	}
	return ok
}
func (a *app) center(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	if !approved(w, tx, u) {
		return
	}
	v := summary{Providers: map[string]bool{}, Enabled: a.enabled(), Accounts: []resource{}}
	for p := range providers {
		v.Providers[p] = a.enabled()
	}
	e := tx.QueryRow(`WITH entries AS (SELECT amount,status,(now() AT TIME ZONE 'Asia/Shanghai')::date-(earned_at AT TIME ZONE 'Asia/Shanghai')::date AS days FROM supplier_earnings WHERE owner_id=$1 AND earned_at<=now())
 SELECT coalesce(sum(amount) FILTER(WHERE days=0),0),coalesce(sum(amount) FILTER(WHERE days=1),0),
 coalesce(sum(amount) FILTER(WHERE status='pending'),0),coalesce(sum(amount) FILTER(WHERE status='settled'),0),coalesce(sum(amount),0) FROM entries`, u.ID).Scan(&v.Today, &v.Yesterday, &v.Pending, &v.Settled, &v.Total)
	if e != nil {
		internal(w, e)
		return
	}
	rows, e := tx.Query(`SELECT id,name,CASE WHEN status='pending' AND expires<=now() THEN 'expired' ELSE status END,created_at,provider,stage,group_id,coalesce(channel_id,0) FROM supplier_resources WHERE owner_id=$1 AND status<>'cancelled' ORDER BY id DESC`, u.ID)
	if e != nil {
		internal(w, e)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var item resource
		if e = rows.Scan(&item.ID, &item.Name, &item.Status, &item.Created, &item.Provider, &item.Stage, &item.GroupID, &item.ChannelID); e != nil {
			internal(w, e)
			return
		}
		v.Accounts = append(v.Accounts, item)
	}
	if e = rows.Err(); e != nil {
		internal(w, e)
		return
	}
	respond(w, v)
}

type oauthReply struct {
	Code *int
	Data struct {
		URL       string `json:"auth_url"`
		Session   string `json:"session_id"`
		ID        int64
		Exclusive bool `json:"is_exclusive"`
		Platform  string
	}
}

func sub2apiRequest(ctx context.Context, method, path string, data any) error {
	var body io.Reader
	if data != nil {
		b, err := json.Marshal(data)
		if err != nil { return err }
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(os.Getenv("SUB2API_URL"), "/")+"/api/v1/admin/"+strings.TrimLeft(path, "/"), body)
	if err != nil { return err }
	if data != nil { req.Header.Set("Content-Type", "application/json") }
	if k := os.Getenv("SUB2API_ADMIN_API_KEY"); k != "" { req.Header.Set("x-api-key", k) } else { req.Header.Set("Authorization", "Bearer "+os.Getenv("SUB2API_ADMIN_JWT")) }
	res, err := (&http.Client{Timeout: 12 * time.Second}).Do(req)
	if err != nil { return err }
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 { return errors.New("sub2api account operation failed") }
	return nil
}

func oauthCall(ctx context.Context, path string, data any) (oauthReply, error) {
	var out oauthReply
	b, e := json.Marshal(data)
	if e != nil {
		return out, e
	}
	req, e := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(os.Getenv("SUB2API_URL"), "/")+"/api/v1/admin/"+path, bytes.NewReader(b))
	if e != nil {
		return out, e
	}
	req.Header.Set("Content-Type", "application/json")
	if k := os.Getenv("SUB2API_ADMIN_API_KEY"); k != "" {
		req.Header.Set("x-api-key", k)
	} else {
		req.Header.Set("Authorization", "Bearer "+os.Getenv("SUB2API_ADMIN_JWT"))
	}
	client := http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Do(req)
	if e != nil {
		return out, e
	}
	defer res.Body.Close()
	if (res.StatusCode != 200 && res.StatusCode != 201) || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out) != nil || out.Code == nil || *out.Code != 0 {
		return out, errors.New("sub2api oauth failed")
	}
	return out, nil
}
func (a *app) resources(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	if !approved(w, tx, u) {
		return
	}
	var in struct {
		ID                          int64
		Name, Remark, Code, State, Provider string
		AccountType, AuthMethod, ProxyURL, UpstreamID, ExpiresAt, CustomRelayURL, Groups string
		Concurrency, LoadFactor, Priority, BillingMultiplier float64
		AutoPauseOnExpiry, TemporaryUnavailable, InterceptWarmup, TLSFingerprint, SessionMasking, CacheTTLOverride bool
		Quota5h, QuotaSession, QuotaRPM, QuotaUserRate bool
		UserRateMode string
		Credentials                 json.RawMessage
	}
	if !decode(w, r, &in) {
		return
	}
	action := r.PathValue("action")
	redirect := oauthRedirectURI()
	if action == "start" || action == "finish" {
		if !a.enabled() {
			fail(w, 409, "尚未配置授权")
			return
		}
	}
	switch action {
	case "start":
		name := strings.TrimSpace(in.Name)
		if name == "" || len([]rune(name)) > 48 {
			fail(w, 400, "请填写 48 字以内的账号别名")
			return
		}
		if !a.allow(w, "oauth:"+u.Email, 10) {
			return
		}
		if e := tx.Commit(); e != nil {
			internal(w, e)
			return
		}
		p := in.Provider
		if p == "" {
			p = "openai"
		}
		if !ready(p) {
			fail(w, 409, "该服务商尚未配置")
			return
		}
		link, state, session, e := authorize(r.Context(), p, redirect)
		if e != nil {
			fail(w, 502, "未获得有效授权链接")
			return
		}
		group := groupID()
		if automatic() {
			group = 0
		}
		_, e = a.db.Exec(`INSERT INTO supplier_resources(owner_id,name,group_id,status,state_digest,session_digest,upstream_session,provider,automatic,stage) VALUES($1,$2,$3,'pending',$4,$5,$6,$7,$8,'authorization')`, u.ID, name, group, digest(state), token(r), session, p, automatic())
		if e != nil {
			internal(w, e)
			return
		}
		respond(w, map[string]string{"url": link})
	case "manual":
		name := strings.TrimSpace(in.Name)
		p := strings.ToLower(strings.TrimSpace(in.Provider))
		if name == "" || len([]rune(name)) > 48 {
			fail(w, 400, "请填写 48 字以内的账号名称")
			return
		}
		if _, ok := providers[p]; !ok {
			fail(w, 400, "不支持的服务商")
			return
		}
		var credentials map[string]any
		if len(in.Credentials) == 0 || json.Unmarshal(in.Credentials, &credentials) != nil || len(credentials) == 0 {
			fail(w, 400, "请填写有效的 Sub2API 凭证 JSON")
			return
		}
		// The owner prefix is sent upstream. Raw credentials are forwarded only;
		// they are never written to TokenShop's database.
		upstreamName := fmt.Sprintf("ts-%d-%s", u.ID, name)
		group := groupID()
		if automatic() {
			group = 0
		}
		if !a.enabled() {
			fail(w, 409, "Sub2API 尚未配置")
			return
		}
		if !a.allow(w, "manual-account:"+u.Email, 10) {
			return
		}
		if e := tx.Commit(); e != nil {
			internal(w, e)
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 20*time.Second)
		defer cancel()
		payload := map[string]any{
			"name": upstreamName, "remark": strings.TrimSpace(in.Remark), "platform": p, "credentials": credentials,
			"type": "manual", "group_ids": []int64{group}, "account_type": in.AccountType, "auth_method": in.AuthMethod,
			"proxy_url": strings.TrimSpace(in.ProxyURL), "upstream_id": strings.TrimSpace(in.UpstreamID),
			"concurrency": in.Concurrency, "load_factor": in.LoadFactor, "priority": in.Priority,
			"billing_multiplier": in.BillingMultiplier, "expires_at": strings.TrimSpace(in.ExpiresAt),
			"auto_pause_on_expiry": in.AutoPauseOnExpiry, "temporary_unavailable": in.TemporaryUnavailable,
			"intercept_warmup": in.InterceptWarmup, "tls_fingerprint": in.TLSFingerprint,
			"session_masking": in.SessionMasking, "cache_ttl_override": in.CacheTTLOverride,
			"quota_5h": in.Quota5h, "quota_session": in.QuotaSession, "quota_rpm": in.QuotaRPM,
			"quota_user_rate": in.QuotaUserRate, "user_rate_mode": in.UserRateMode,
			"custom_relay_url": strings.TrimSpace(in.CustomRelayURL), "groups": strings.TrimSpace(in.Groups),
		}
		account, e := oauthCall(ctx, "accounts", payload)
		if e != nil || account.Data.ID <= 0 || account.Data.Platform != p {
			fail(w, 502, "Sub2API 未接受该账号数据，请检查凭证格式")
			return
		}
		_, e = a.db.Exec(`INSERT INTO supplier_resources(owner_id,name,group_id,upstream_id,status,provider,automatic,stage) VALUES($1,$2,$3,$4,'paused',$5,false,'ready')`, u.ID, name, group, account.Data.ID, p)
		if e != nil {
			internal(w, e)
			return
		}
		respond(w, map[string]any{"id": account.Data.ID, "name": upstreamName, "status": "paused"})
	case "finish":
		if in.Code == "" || in.State == "" {
			fail(w, 400, "回调参数不完整")
			return
		}
		var id int64
		var session, p string
		var auto bool
		var group int64
		e := tx.QueryRow(`SELECT id,upstream_session,provider,automatic,group_id FROM supplier_resources WHERE owner_id=$1 AND state_digest=$2 AND expires>now() AND status='pending' FOR UPDATE`, u.ID, digest(in.State)).Scan(&id, &session, &p, &auto, &group)
		if e == nil && (auto != automatic() || !ready(p) || (!auto && group != groupID())) {
			fail(w, 409, "配置已更新，请重新授权")
			return
		}
		if e == sql.ErrNoRows {
			fail(w, 409, "授权已过期、已使用或登录会话不匹配")
			return
		}
		if e == nil {
			_, e = tx.Exec("UPDATE supplier_resources SET status='checking',state_digest=NULL,session_digest=NULL,upstream_session=NULL WHERE id=$1", id)
		}
		if e == nil {
			e = audit(tx, u.ID, "提交算力授权", fmt.Sprint(id))
		}
		if e == nil {
			e = tx.Commit()
		}
		if e != nil {
			internal(w, e)
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 80*time.Second)
		defer cancel()
		if e = a.provision(ctx, id, u.ID, group, p, session, in.Code, in.State, redirect, auto); e != nil {
			fail(w, 502, "授权或配置待核对，请联系管理员，勿重复添加")
			return
		}
		w.WriteHeader(204)
	default:
		transitions := map[string][2]string{"pause": {"active", "paused"}, "enable": {"paused", "active"}, "delete": {"paused", "cancelled"}, "cancel": {"pending", "cancelled"}}
		pair, ok := transitions[action]
		if action == "delete" { pair, ok = [2]string{"active", "cancelled"}, true }
		if !ok {
			fail(w, 404, "未知操作")
			return
		}
		var upstreamID int64
		var e error
		query := "SELECT coalesce(upstream_id,0) FROM supplier_resources WHERE owner_id=$1 AND id=$2 AND status=$3"
		args := []any{u.ID, in.ID, pair[0]}
		if action == "delete" { query, args = "SELECT coalesce(upstream_id,0) FROM supplier_resources WHERE owner_id=$1 AND id=$2 AND status IN ('active','paused')", []any{u.ID, in.ID} }
		if e = tx.QueryRow(query, args...).Scan(&upstreamID); e != nil {
			if e == sql.ErrNoRows { fail(w, 409, "账号状态已变化"); return }
			internal(w, e); return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 15*time.Second)
		defer cancel()
		if upstreamID > 0 {
			if action == "delete" {
				e = sub2apiRequest(ctx, http.MethodDelete, fmt.Sprintf("accounts/%d", upstreamID), nil)
			} else {
				status := "inactive"
				if action == "enable" { status = "active" }
				e = sub2apiRequest(ctx, http.MethodPut, fmt.Sprintf("accounts/%d", upstreamID), map[string]any{"status": status})
			}
			if e != nil { fail(w, 502, "Sub2API 同步失败，TokenShop 未修改"); return }
		}
		update := "UPDATE supplier_resources SET status=$1,health='待检查',checked_at=NULL,state_digest=NULL,session_digest=NULL,upstream_session=NULL WHERE owner_id=$2 AND id=$3 AND status=$4"
		updateArgs := []any{pair[1], u.ID, in.ID, pair[0]}
		if action == "delete" { update = "UPDATE supplier_resources SET status=$1,health='待检查',checked_at=NULL,state_digest=NULL,session_digest=NULL,upstream_session=NULL WHERE owner_id=$2 AND id=$3 AND status IN ('active','paused')"; updateArgs = []any{pair[1], u.ID, in.ID} }
		res, e := tx.Exec(update, updateArgs...)
		if e != nil {
			internal(w, e)
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			fail(w, 409, "账号状态已变化")
			return
		}
		a.afterChange(w, tx, in.ID, audit(tx, u.ID, "算力账号 "+action, fmt.Sprint(in.ID)))
	}
}
