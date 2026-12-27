package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// Only scheduling metadata is exposed; upstream credentials, group membership,
// service-user quota and keys remain exclusively server-owned.
type memberAccountSettings struct {
	Concurrency       int
	Priority          int
	LoadFactor        *int
	Remark            string
	AutoPauseOnExpiry bool
	ExpiresAt         string
}
type upstreamMemberAccount struct {
	ID          int64
	Platform    string
	Concurrency int
	Priority    int
	LoadFactor  *int `json:"load_factor"`
	Notes       string
	AutoPause   bool  `json:"auto_pause_on_expired"`
	Expires     int64 `json:"expires_at"`
}

func (v upstreamMemberAccount) view() memberAccountSettings {
	out := memberAccountSettings{Concurrency: v.Concurrency, Priority: v.Priority, LoadFactor: v.LoadFactor, Remark: v.Notes, AutoPauseOnExpiry: v.AutoPause}
	if v.Expires > 0 {
		out.ExpiresAt = time.Unix(v.Expires, 0).UTC().Format(time.RFC3339)
	}
	return out
}
func (a *app) memberAccount(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User, id int64, settings *accountSettings, update bool) {
	if id <= 0 {
		fail(w, 400, "无效账号编号")
		return
	}
	if _, err := tx.ExecContext(r.Context(), "SELECT pg_advisory_xact_lock(-$1::bigint)", id); err != nil {
		internal(w, err)
		return
	}
	var upstream int64
	var provider string
	var phase string
	err := tx.QueryRowContext(r.Context(), `SELECT coalesce(r.upstream_id,0),r.provider,coalesce(s.phase,'idle') FROM supplier_resources r LEFT JOIN sale_listings s ON s.resource_id=r.id WHERE r.id=$1 AND r.owner_id=$2 AND r.stage='ready' AND r.status IN ('active','paused') FOR UPDATE OF r`, id, u.ID).Scan(&upstream, &provider, &phase)
	if err == sql.ErrNoRows || (err == nil && upstream <= 0) {
		fail(w, 409, "账号尚未绑定或无权修改")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	if update && (phase == "queued" || phase == "provisioning" || phase == "review") {
		fail(w, 409, "托售同步中或待核对，请等待完成")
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
	if !update {
		respond(w, current.view())
		return
	}
	if settings == nil || settings.Concurrency < 1 || settings.Concurrency > 100 || settings.Priority < 0 || settings.Priority > 1000 || len([]rune(settings.Remark)) > 500 || (settings.LoadFactor != nil && (*settings.LoadFactor < 1 || *settings.LoadFactor > 100)) {
		fail(w, 400, "并发数、负载因子须为 1–100，优先级 0–1000，备注不超过 500 字")
		return
	}
	fields := map[string]any{"concurrency": settings.Concurrency, "priority": settings.Priority, "notes": settings.Remark, "auto_pause_on_expired": settings.AutoPauseOnExpiry}
	if settings.LoadFactor != nil {
		fields["load_factor"] = *settings.LoadFactor
	}
	if settings.ExpiresAt != "" {
		expiry, e := time.Parse(time.RFC3339, settings.ExpiresAt)
		if e != nil || !expiry.After(time.Now()) {
			fail(w, 400, "请选择未来的过期时间")
			return
		}
		fields["expires_at"] = expiry.Unix()
	}
	body, _ := json.Marshal(fields)
	var result struct{ Code *int }
	if err = adminJSON(r.Context(), http.MethodPut, fmt.Sprintf("accounts/%d", upstream), bytes.NewReader(body), &result, &result.Code); err != nil {
		fail(w, 502, "Sub2API 配置同步失败")
		return
	}
	next, ok := read()
	if !ok || next.Concurrency != settings.Concurrency || next.Priority != settings.Priority || next.Notes != settings.Remark || next.AutoPause != settings.AutoPauseOnExpiry {
		fail(w, 502, "已提交，未能核实配置，请刷新后检查")
		return
	}
	if settings.LoadFactor != nil && (next.LoadFactor == nil || *next.LoadFactor != *settings.LoadFactor) {
		fail(w, 502, "已提交，未能核实负载因子，请刷新后检查")
		return
	}
	if expiry, ok := fields["expires_at"].(int64); ok && next.Expires != expiry {
		fail(w, 502, "已提交，未能核实过期时间，请刷新后检查")
		return
	}
	if _, err = tx.Exec("UPDATE supplier_resources SET checked_at=NULL,health='待检查' WHERE id=$1 AND owner_id=$2", id, u.ID); err == nil {
		err = audit(tx, u.ID, "更新会员内核配置", fmt.Sprint(id))
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internal(w, err)
		return
	}
	respond(w, next.view())
}
