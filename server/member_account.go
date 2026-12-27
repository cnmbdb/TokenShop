package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"time"
)

// Only account-scoped operational metadata is exposed; credentials, routing,
// service-user quota, billing and group membership stay server-owned.
type memberAccountSettings struct {
	Name, MappedName, Platform, Type string
	UpstreamID                       int64
	ModelMapping                     map[string]string
	RateMultiplier                   float64
	InterceptWarmup                  bool
	Concurrency                      int
	Priority                         int
	LoadFactor                       *int
	Remark                           string
	AutoPauseOnExpiry                bool
	ExpiresAt                        string
}
type upstreamMemberAccount struct {
	Name, Type     string
	RateMultiplier float64 `json:"rate_multiplier"`
	Credentials    struct {
		ModelMapping    map[string]string `json:"model_mapping"`
		InterceptWarmup bool              `json:"intercept_warmup_requests"`
	}
	ID          int64
	Platform    string
	Concurrency int
	Priority    int
	LoadFactor  *int `json:"load_factor"`
	Notes       string
	AutoPause   bool  `json:"auto_pause_on_expired"`
	Expires     int64 `json:"expires_at"`
}

func (v upstreamMemberAccount) view(name string) memberAccountSettings {
	out := memberAccountSettings{Name: name, MappedName: v.Name, Platform: v.Platform, Type: v.Type, UpstreamID: v.ID, ModelMapping: v.Credentials.ModelMapping, RateMultiplier: v.RateMultiplier, InterceptWarmup: v.Credentials.InterceptWarmup, Concurrency: v.Concurrency, Priority: v.Priority, LoadFactor: v.LoadFactor, Remark: v.Notes, AutoPauseOnExpiry: v.AutoPause}
	if v.Expires > 0 {
		out.ExpiresAt = time.Unix(v.Expires, 0).UTC().Format(time.RFC3339)
	}
	return out
}
func (a *app) memberAccount(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User, id int64, settings *accountSettings, action string) {
	if id <= 0 {
		fail(w, 400, "无效账号编号")
		return
	}
	if _, err := tx.ExecContext(r.Context(), "SELECT pg_advisory_xact_lock(-$1::bigint)", id); err != nil {
		internal(w, err)
		return
	}
	var upstream int64
	var provider, name string
	var phase string
	err := tx.QueryRowContext(r.Context(), `SELECT coalesce(r.upstream_id,0),r.provider,r.name,coalesce(s.phase,'idle') FROM supplier_resources r LEFT JOIN sale_listings s ON s.resource_id=r.id WHERE r.id=$1 AND r.owner_id=$2 AND r.stage='ready' AND r.status IN ('active','paused') FOR UPDATE OF r`, id, u.ID).Scan(&upstream, &provider, &name, &phase)
	if err == sql.ErrNoRows || (err == nil && upstream <= 0) {
		fail(w, 409, "账号尚未绑定或无权修改")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	update := action == "update-settings"
	if action != "account-settings" && (phase == "queued" || phase == "provisioning" || phase == "review") {
		fail(w, 409, "托售同步中或待核对，请等待完成")
		return
	}
	if action == "account-sync-models" && !a.allow(w, fmt.Sprintf("member-model-sync:%d", u.ID), 12) {
		return
	}
	path := fmt.Sprintf("/api/v1/admin/accounts/%d", upstream)
	read := func() (upstreamMemberAccount, bool) {
		var v upstreamMemberAccount
		ok := poolAPI(r.Context(), true, path, 0, &v) && v.ID == upstream && v.Platform == provider && v.Concurrency > 0
		return v, ok
	}
	current, ok := read()
	if !ok {
		fail(w, 502, "无法确认 Sub2API 账号配置")
		return
	}
	if action == "account-models" || action == "account-sync-models" {
		// Fixed routes and server-derived identity: no arbitrary account IDs or URLs.
		var models []string
		if action == "account-models" {
			var native []struct {
				ID string `json:"id"`
			}
			if !poolAPI(r.Context(), true, path+"/models", 0, &native) {
				fail(w, 502, "无法读取 Sub2API 支持模型")
				return
			}
			for _, m := range native {
				models = append(models, m.ID)
			}
		} else {
			var reply struct {
				Code *int
				Data struct {
					Models []string
					Source string `json:"discovery_source"`
				}
			}
			if err = adminJSON(r.Context(), http.MethodPost, fmt.Sprintf("accounts/%d/models/sync-upstream", upstream), nil, &reply, &reply.Code); err != nil || reply.Data.Source == "configured_fallback" {
				fail(w, 502, "上游模型同步失败或无法确认实时模型")
				return
			}
			models = reply.Data.Models
		}
		result := []string{}
		seen := map[string]bool{}
		for _, m := range models {
			m = strings.TrimSpace(m)
			if m != "" && len(m) <= 200 && !seen[m] && len(result) < 150 {
				seen[m] = true
				result = append(result, m)
			}
		}
		respond(w, result)
		return
	}
	if !update {
		respond(w, current.view(name))
		return
	}
	if settings == nil || settings.Concurrency < 1 || settings.Concurrency > 100 || settings.Priority < 0 || settings.Priority > 1000 || len([]rune(settings.Remark)) > 500 || (settings.LoadFactor != nil && (*settings.LoadFactor < 1 || *settings.LoadFactor > 100)) {
		fail(w, 400, "并发数、负载因子须为 1–100，优先级 0–1000，备注不超过 500 字")
		return
	}
	fields := map[string]any{"concurrency": settings.Concurrency, "priority": settings.Priority, "notes": settings.Remark, "auto_pause_on_expired": settings.AutoPauseOnExpiry}
	if settings.Name != nil {
		alias := strings.TrimSpace(*settings.Name)
		if alias == "" || len([]rune(alias)) > 80 || strings.ContainsAny(alias, "\r\n\t") {
			fail(w, 400, "请输入 1–80 字的账号名称")
			return
		}
		if alias != name {
			name = alias
			fields["name"] = fmt.Sprintf("ts-%d-%s", u.ID, name)
		}
	}
	if len(settings.ModelMapping) > 150 {
		fail(w, 400, "模型映射最多 150 项")
		return
	}
	for from, to := range settings.ModelMapping {
		if strings.TrimSpace(from) != from || strings.TrimSpace(to) != to || from == "" || to == "" || len(from) > 200 || len(to) > 200 {
			fail(w, 400, "请检查模型映射")
			return
		}
	}
	if settings.ClearLoadFactor {
		fields["load_factor"] = 0
	} else if settings.LoadFactor != nil {
		fields["load_factor"] = *settings.LoadFactor
	}
	if settings.ClearExpiry && settings.ExpiresAt != "" {
		fail(w, 400, "过期时间配置冲突")
		return
	}
	if settings.ClearExpiry {
		fields["expires_at"] = int64(0)
	}
	if settings.ExpiresAt != "" {
		expiry, e := time.Parse(time.RFC3339, settings.ExpiresAt)
		if e != nil || !expiry.After(time.Now()) && expiry.Unix() != current.Expires {
			fail(w, 400, "请选择未来的过期时间")
			return
		}
		fields["expires_at"] = expiry.Unix()
	}
	// Use native single-account bulk patch for credential metadata: JSONB merge
	// preserves OAuth/API tokens, other credentials and concurrent token refresh.
	// Normal PUT could replace the credential object on older Sub2API versions.
	patch := map[string]any{}
	if settings.ModelMapping != nil && !maps.Equal(settings.ModelMapping, current.Credentials.ModelMapping) {
		patch["model_mapping"] = settings.ModelMapping
	}
	if settings.InterceptWarmup != nil && *settings.InterceptWarmup != current.Credentials.InterceptWarmup {
		patch["intercept_warmup_requests"] = *settings.InterceptWarmup
	}
	if len(patch) > 0 {
		payload, _ := json.Marshal(map[string]any{"account_ids": []int64{upstream}, "credentials": patch})
		var result struct {
			Code *int
			Data struct {
				Success    int
				Failed     int
				SuccessIDs []int64 `json:"success_ids"`
			}
		}
		if err = adminJSON(r.Context(), http.MethodPost, "accounts/bulk-update", bytes.NewReader(payload), &result, &result.Code); err != nil || result.Data.Failed != 0 || result.Data.Success != 1 || len(result.Data.SuccessIDs) != 1 || result.Data.SuccessIDs[0] != upstream {
			fail(w, 502, "Sub2API 模型配置更新失败，请刷新检查")
			return
		}
	}
	body, _ := json.Marshal(fields)
	var result struct{ Code *int }
	if err = adminJSON(r.Context(), http.MethodPut, fmt.Sprintf("accounts/%d", upstream), bytes.NewReader(body), &result, &result.Code); err != nil {
		fail(w, 502, "Sub2API 配置同步失败，部分修改可能已提交，请刷新检查")
		return
	}
	next, ok := read()
	if !ok || next.Concurrency != settings.Concurrency || next.Priority != settings.Priority || next.Notes != settings.Remark || next.AutoPause != settings.AutoPauseOnExpiry {
		fail(w, 502, "已提交，未能核实配置，请刷新后检查")
		return
	}
	if settings.ClearLoadFactor && next.LoadFactor != nil {
		fail(w, 502, "已提交，未能核实负载因子")
		return
	}
	if !settings.ClearLoadFactor && settings.LoadFactor != nil && (next.LoadFactor == nil || *next.LoadFactor != *settings.LoadFactor) {
		fail(w, 502, "已提交，未能核实负载因子，请刷新后检查")
		return
	}
	if expiry, ok := fields["expires_at"].(int64); ok && next.Expires != expiry {
		fail(w, 502, "已提交，未能核实过期时间，请刷新后检查")
		return
	}
	if newName, changed := fields["name"].(string); changed && next.Name != newName {
		fail(w, 502, "已提交，未能核实账号名称")
		return
	}
	if settings.ModelMapping != nil && !maps.Equal(next.Credentials.ModelMapping, settings.ModelMapping) {
		fail(w, 502, "已提交，未能核实模型映射")
		return
	}
	if settings.InterceptWarmup != nil && next.Credentials.InterceptWarmup != *settings.InterceptWarmup {
		fail(w, 502, "已提交，未能核实账号行为")
		return
	}
	if _, err = tx.Exec("UPDATE supplier_resources SET name=$3,checked_at=NULL,health='待检查' WHERE id=$1 AND owner_id=$2", id, u.ID, name); err == nil {
		err = audit(tx, u.ID, "更新会员内核配置", fmt.Sprint(id))
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internal(w, err)
		return
	}
	respond(w, next.view(name))
}
