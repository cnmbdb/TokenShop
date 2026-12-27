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
	OllamaModels                              []string
	Routes                                    channelRoutes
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
	v := summary{OllamaModels: ollamaModels, Routes: routesByChannel, Providers: map[string]bool{}, Enabled: a.enabled(), Accounts: []resource{}}
	for p := range providers {
		v.Providers[p] = a.enabled() && ready(p)
	}
	for p := range nativeHosts {
		v.Providers[p] = a.enabled() && ready(p)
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
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(os.Getenv("SUB2API_URL"), "/")+"/api/v1/admin/"+strings.TrimLeft(path, "/"), body)
	if err != nil {
		return err
	}
	if data != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if k := os.Getenv("SUB2API_ADMIN_API_KEY"); k != "" {
		req.Header.Set("x-api-key", k)
	} else {
		req.Header.Set("Authorization", "Bearer "+os.Getenv("SUB2API_ADMIN_JWT"))
	}
	res, err := (&http.Client{Timeout: 12 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return errors.New("sub2api account operation failed")
	}
	return nil
}

func oauthCall(ctx context.Context, path string, data any) (oauthReply, error) {
	var out oauthReply
	err := adminPost(ctx, path, data, &out, &out.Code)
	return out, err
}

type upstreamStatus int

func (status upstreamStatus) Error() string { return fmt.Sprintf("Sub2API HTTP %d", status) }
func upstreamHint(err error, fallback string) string {
	switch err {
	case upstreamStatus(401):
		return "Sub2API 管理凭据无效或已过期，请联系管理员更新"
	case upstreamStatus(403):
		return "Sub2API 拒绝该操作，请联系管理员核对接口权限"
	case upstreamStatus(423):
		return "Sub2API 管理接口已锁定，请管理员登录检查合规确认"
	case upstreamStatus(429):
		return "Sub2API 请求过于频繁，请稍后重试"
	}
	return fallback
}
func adminPost(ctx context.Context, path string, data, out any, code **int) error {
	b, e := json.Marshal(data)
	if e != nil {
		return e
	}
	return adminJSON(ctx, http.MethodPost, path, bytes.NewReader(b), out, code)
}
func adminJSON(ctx context.Context, method, path string, body io.Reader, out any, code **int) error {
	req, e := http.NewRequestWithContext(ctx, method, strings.TrimRight(os.Getenv("SUB2API_URL"), "/")+"/api/v1/admin/"+path, body)
	if e != nil {
		return e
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
		return e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 && res.StatusCode != 201 {
		return upstreamStatus(res.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out) != nil || (*code) == nil || *(*code) != 0 {
		return errors.New("sub2api oauth failed")
	}
	return nil
}
func (a *app) resources(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	if !approved(w, tx, u) {
		return
	}
	var in struct {
		Sale                                                                                                       *saleChoice
		Settings                                                                                                   *accountSettings
		OpenAI                                                                                                     *openAISettings
		ModelMapping                                                                                               map[string]string
		ID                                                                                                         int64
		Name, Remark, Code, State, Provider, ProjectID                                                             string
		AccountType, AuthMethod, ProxyURL, UpstreamID, ExpiresAt, CustomRelayURL, Groups                           string
		Concurrency, LoadFactor, Priority, BillingMultiplier                                                       float64
		AutoPauseOnExpiry, TemporaryUnavailable, InterceptWarmup, TLSFingerprint, SessionMasking, CacheTTLOverride bool
		Quota5h, QuotaSession, QuotaRPM, QuotaUserRate                                                             bool
		UserRateMode                                                                                               string
		Credentials                                                                                                json.RawMessage
	}
	if !decode(w, r, &in) {
		return
	}
	action := r.PathValue("action")
	if action == "account-settings" || action == "update-settings" || action == "account-models" || action == "account-sync-models" {
		a.memberAccount(w, r, tx, u, in.ID, in.Settings, action)
		return
	}
	var choice any
	if in.Sale != nil {
		if action != "start" && action != "manual" {
			fail(w, 400, "只能在添加时选择托售方式")
			return
		}
		if in.Sale.Enabled {
			models, valid := saleModels(in.Sale.Models)
			if !valid || in.Sale.Ratio < 0.01 || in.Sale.Ratio > 100 {
				fail(w, 400, "请填写托售模型及 0.01 至 100 的倍率")
				return
			}
			in.Sale.Models = models
		}
		raw, err := json.Marshal(in.Sale)
		if err != nil {
			internal(w, err)
			return
		}
		choice = string(raw)
	}
	for from, to := range in.ModelMapping {
		if strings.TrimSpace(from) == "" || strings.TrimSpace(to) == "" || len(from) > 200 || len(to) > 200 || len(in.ModelMapping) > 150 {
			fail(w, 400, "请检查模型映射，最多支持 150 项")
			return
		}
	}
	var fields map[string]any
	if in.Settings != nil {
		var valid bool
		fields, valid = in.Settings.fields()
		if !valid {
			fail(w, 400, "请检查并发数、优先级、负载因子和过期时间")
			return
		}
	}
	var extra map[string]any
	if in.OpenAI != nil {
		var valid bool
		extra, valid = in.OpenAI.extra(action == "finish")
		if !valid || in.Provider != "openai" || (action != "finish" && action != "manual") {
			fail(w, 400, "OpenAI 配置与所选渠道不匹配")
			return
		}
	}
	redirect := oauthRedirectURI()
	if action == "start" || action == "finish" {
		if !a.enabled() {
			fail(w, 409, "尚未配置授权")
			return
		}
	}
	switch action {
	case "gemini-capabilities":
		if !a.enabled() {
			fail(w, 409, "尚未配置 Sub2API 授权")
			return
		}
		if err := tx.Commit(); err != nil {
			internal(w, err)
			return
		}
		if automatic() {
			respond(w, map[string]bool{"automatic": true, "aiStudio": ready("gemini")})
			return
		}
		var caps struct {
			Code *int
			Data struct {
				Enabled *bool `json:"ai_studio_oauth_enabled"`
			}
		}
		err := adminJSON(r.Context(), http.MethodGet, "gemini/oauth/capabilities", nil, &caps, &caps.Code)
		if err != nil || caps.Data.Enabled == nil {
			fail(w, 502, upstreamHint(err, "无法读取 Gemini 授权配置"))
			return
		}
		respond(w, map[string]bool{"automatic": false, "aiStudio": *caps.Data.Enabled})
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
		method := in.AuthMethod
		if method == "" {
			method = "oauth"
		}
		if p == "gemini" && !automatic() && method == "oauth" {
			method = "code_assist"
		}
		if method != "oauth" && (automatic() || !(p == "anthropic" && method == "setup-token" || p == "gemini" && (method == "code_assist" || method == "google_one" || method == "ai_studio"))) {
			fail(w, 400, "该平台不支持此授权方式")
			return
		}
		link, state, session, e := authorize(r.Context(), p, redirect, method, strings.TrimSpace(in.ProjectID))
		if e != nil {
			hint := "未获得有效授权链接"
			if p == "gemini" && method == "ai_studio" && e == upstreamStatus(400) {
				hint = "请确认 Sub2API 已配置 AI Studio OAuth 客户端，或改用 Google One / Code Assist"
			}
			fail(w, 502, upstreamHint(e, hint))
			return
		}
		group := groupID()
		if automatic() || p != "openai" {
			group = 0
		}
		var resourceID int64
		e = a.db.QueryRow(`INSERT INTO supplier_resources(owner_id,name,group_id,status,state_digest,session_digest,upstream_session,provider,automatic,stage,sale_choice) VALUES($1,$2,$3,'pending',$4,$5,$6,$7,$8,'authorization',$9) RETURNING id`, u.ID, name, group, digest(state), token(r), session, p, automatic(), choice).Scan(&resourceID)
		if e != nil {
			internal(w, e)
			return
		}
		respond(w, map[string]any{"url": link, "resource_id": resourceID})
	case "manual", "models":
		name := strings.TrimSpace(in.Name)
		p := strings.ToLower(strings.TrimSpace(in.Provider))
		if action == "manual" && (name == "" || len([]rune(name)) > 48) {
			fail(w, 400, "请填写 48 字以内的账号名称")
			return
		}
		if p == "ollama" {
			p = "ollama_cloud"
		}
		if routesByChannel[p] == nil && singleEndpoints[p] == "" {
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
		if automatic() || p != "openai" {
			group = 0
		}
		if !a.enabled() {
			fail(w, 409, "Sub2API 尚未配置")
			return
		}
		if !a.allow(w, action+"-account:"+u.Email, 10) {
			return
		}
		if e := tx.Commit(); e != nil {
			internal(w, e)
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 20*time.Second)
		defer cancel()
		key, _ := credentials["api_key"].(string)
		if strings.TrimSpace(key) == "" {
			fail(w, 400, "请输入 API Key")
			return
		}
		mode, _ := credentials["account_mode"].(string)
		protocol, _ := credentials["api_protocol"].(string)
		safe, valid := keyCredentials(p, mode, protocol, key)
		if !valid {
			fail(w, 400, "账号模式或协议与所选平台不匹配")
			return
		}
		if p == "ollama_cloud" && action == "manual" {
			if in.ModelMapping == nil {
				in.ModelMapping = map[string]string{}
				for _, m := range ollamaModels {
					in.ModelMapping[m] = m
				}
			}
			if len(in.ModelMapping) == 0 {
				fail(w, 400, "Ollama Cloud 至少需要一个可计费模型")
				return
			}
			if mode == "ollama_credits" {
				credit := 60.0
				if supplied, ok := credentials["monthly_credit_usd"]; ok {
					credit, _ = supplied.(float64)
				}
				if credit <= 0 {
					fail(w, 400, "请输入有效的每月额度")
					return
				}
				safe["monthly_credit_usd"] = credit
			}
		}
		if action == "models" {
			var result struct {
				Code *int
				Data struct{ Models []string }
			}
			if err := adminPost(ctx, "accounts/models/sync-upstream-preview", map[string]any{"platform": p, "type": "apikey", "api_key": key, "base_url": safe["base_url"]}, &result, &result.Code); err != nil || len(result.Data.Models) == 0 {
				fail(w, 502, upstreamHint(err, "未获取到模型，请检查 API Key 或手动添加模型"))
				return
			}
			respond(w, result.Data.Models)
			return
		}

		if len(in.ModelMapping) > 0 {
			safe["model_mapping"] = in.ModelMapping
		}
		payload := map[string]any{"name": upstreamName, "notes": in.Remark, "platform": p, "type": "apikey", "credentials": safe, "concurrency": 1, "priority": 1}
		for k, v := range fields {
			payload[k] = v
		}
		if len(extra) > 0 {
			payload["extra"] = extra
		}
		if group > 0 {
			payload["group_ids"] = []int64{group}
		}
		account, e := oauthCall(ctx, "accounts", payload)
		if e != nil || account.Data.ID <= 0 || account.Data.Platform != p {
			fail(w, 502, upstreamHint(e, "Sub2API 未接受该账号，请检查账号模式、模型限制及分组配置"))
			return
		}
		var resourceID int64
		e = a.db.QueryRowContext(ctx, `INSERT INTO supplier_resources(owner_id,name,group_id,upstream_id,status,provider,automatic,stage,sale_choice) VALUES($1,$2,$3,$4,'checking',$5,false,'pause',$6) RETURNING id`, u.ID, name, group, account.Data.ID, p, choice).Scan(&resourceID)
		if e != nil {
			// Even if the local write failed, try to keep this account out of rotation.
			rescue, stop := context.WithTimeout(context.Background(), 12*time.Second)
			defer stop()
			_ = sub2apiRequest(rescue, "PUT", fmt.Sprintf("accounts/%d", account.Data.ID), map[string]string{"status": "inactive"})
			w.Header().Set("X-Account-Submission", "review")
			fail(w, 502, "上游已创建，本地记录失败，请联系管理员核对，勿重复添加")
			return
		}
		if e = a.completePause(ctx, u.ID, resourceID); e != nil {
			w.Header().Set("X-Account-Submission", "review")
			fail(w, 502, "账号已创建，请关闭弹窗并在账号列表重试暂停，勿重复添加")
			return
		}
		respond(w, map[string]any{"id": account.Data.ID, "resource_id": resourceID, "name": upstreamName, "status": "paused"})
	case "retry-pause":
		if err := tx.Commit(); err != nil {
			internal(w, err)
			return
		}
		if err := a.completePause(r.Context(), u.ID, in.ID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				fail(w, 409, "该账号没有待重试的暂停操作")
				return
			}
			fail(w, 502, "暂停失败，请稍后重试或联系管理员")
			return
		}
		w.WriteHeader(204)
	case "finish":
		if in.Code == "" || in.State == "" {
			fail(w, 400, "回调参数不完整")
			return
		}
		var id int64
		var session, p, alias string
		var auto bool
		var group int64
		e := tx.QueryRow(`SELECT id,upstream_session,provider,automatic,group_id,name FROM supplier_resources WHERE owner_id=$1 AND state_digest=$2 AND expires>now() AND status='pending' FOR UPDATE`, u.ID, digest(in.State)).Scan(&id, &session, &p, &auto, &group, &alias)
		if e == nil && ((in.Provider != "" && in.Provider != p) || auto != automatic() || !ready(p) || (!auto && p == "openai" && group != groupID())) {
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
		if e = a.provision(ctx, id, u.ID, group, p, alias, session, in.Code, in.State, redirect, auto, in.ModelMapping, extra, fields); e != nil {
			w.Header().Set("X-Account-Submission", "review")
			fail(w, 502, "授权或配置待核对，请联系管理员，勿重复添加")
			return
		}
		w.WriteHeader(204)
	default:
		transitions := map[string][2]string{"pause": {"active", "paused"}, "enable": {"paused", "active"}, "delete": {"paused", "cancelled"}, "cancel": {"pending", "cancelled"}}
		pair, ok := transitions[action]
		if action == "delete" {
			pair, ok = [2]string{"active", "cancelled"}, true
		}
		if !ok {
			fail(w, 404, "未知操作")
			return
		}
		var upstreamID int64
		var e error
		// Use the same per-resource lock as the monitor and pricing worker.
		// Otherwise a concurrent health check can republish a deleted group.
		if in.ID <= 0 {
			fail(w, 400, "无效账号编号")
			return
		}
		if _, err := tx.ExecContext(r.Context(), "SELECT pg_advisory_xact_lock(-$1::bigint)", in.ID); err != nil {
			internal(w, err)
			return
		}
		query := "SELECT coalesce(upstream_id,0) FROM supplier_resources WHERE owner_id=$1 AND id=$2 AND status=$3"
		args := []any{u.ID, in.ID, pair[0]}
		if action == "delete" {
			query, args = "SELECT coalesce(upstream_id,0) FROM supplier_resources WHERE owner_id=$1 AND id=$2 AND status IN ('active','paused')", []any{u.ID, in.ID}
		}
		if e = tx.QueryRow(query+" FOR UPDATE", args...).Scan(&upstreamID); e != nil {
			if e == sql.ErrNoRows {
				fail(w, 409, "账号状态已变化")
				return
			}
			internal(w, e)
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 15*time.Second)
		defer cancel()
		if action == "delete" {
			var ch int64
			var provider string
			if err := tx.QueryRow("SELECT coalesce(channel_id,0),provider FROM supplier_resources WHERE owner_id=$1 AND id=$2 FOR UPDATE", u.ID, in.ID).Scan(&ch, &provider); err != nil {
				internal(w, err)
				return
			}
			if ch > 0 {
				var managed bool
				if err := tx.QueryRow("SELECT EXISTS(SELECT FROM sale_listings WHERE resource_id=$1)", in.ID).Scan(&managed); err != nil {
					internal(w, err)
					return
				}
				if managed && saleVisibility(ctx, tx, u.ID, in.ID, provider, false) != nil {
					fail(w, 502, "买家分组移除失败，暂未删除")
					return
				}
				v := node{ID: in.ID, Owner: u.ID, Channel: ch, Provider: provider}
				path := fmt.Sprintf("/api/channel/%d", ch)
				if !v.channel(ctx, path) || v.Status == 1 && (!poolAPI(ctx, false, path+"/status", 2, nil) || !v.channel(ctx, path) || v.Status != 2) {
					fail(w, 502, "未能确认 New API 渠道已下架，暂未删除")
					return
				}
			}
		}
		if upstreamID > 0 {
			if action == "delete" {
				e = sub2apiRequest(ctx, http.MethodDelete, fmt.Sprintf("accounts/%d", upstreamID), nil)
			} else {
				status := "inactive"
				if action == "enable" {
					status = "active"
				}
				e = sub2apiRequest(ctx, http.MethodPut, fmt.Sprintf("accounts/%d", upstreamID), map[string]any{"status": status})
			}
			if e != nil {
				fail(w, 502, "Sub2API 同步失败，TokenShop 未修改")
				return
			}
		}
		update := "UPDATE supplier_resources SET status=$1,health='待检查',checked_at=NULL,state_digest=NULL,session_digest=NULL,upstream_session=NULL WHERE owner_id=$2 AND id=$3 AND status=$4"
		updateArgs := []any{pair[1], u.ID, in.ID, pair[0]}
		if action == "delete" {
			update = "UPDATE supplier_resources SET status=$1,health='待检查',checked_at=NULL,state_digest=NULL,session_digest=NULL,upstream_session=NULL WHERE owner_id=$2 AND id=$3 AND status IN ('active','paused')"
			updateArgs = []any{pair[1], u.ID, in.ID}
		}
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

// Retry only the idempotent status update. Never replay creation or code exchange.
func (a *app) completePause(ctx context.Context, owner, id int64) error {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var upstream int64
	err = tx.QueryRowContext(ctx, `SELECT upstream_id FROM supplier_resources WHERE id=$1 AND owner_id=$2 AND status='checking' AND stage='pause' AND NOT automatic AND upstream_id>0 FOR UPDATE`, id, owner).Scan(&upstream)
	if err != nil {
		return err
	}
	if err = sub2apiRequest(ctx, http.MethodPut, fmt.Sprintf("accounts/%d", upstream), map[string]string{"status": "inactive"}); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE supplier_resources SET status='paused',stage='ready' WHERE id=$1", id); err != nil {
		return err
	}
	return tx.Commit()
}
