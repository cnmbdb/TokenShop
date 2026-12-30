package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/lib/pq"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

type node struct {
	ID, Owner, Account, Group, Channel        int64
	Name, Provider, Health                    string
	OwnerName, OwnerUsername                  string
	Status                                    int
	Approved, Active, Enabled, Eligible, Busy bool
	Checked                                   *time.Time
	Models                                    pq.StringArray
}

const poolFields = `SELECT id,owner_id,upstream_id,group_id,channel_id,name,provider,health,channel_status,approved,status='active',pool_enabled,eligible,busy,checked_at,models FROM pool `

func (v *node) scan(r interface{ Scan(...any) error }, extra ...any) error {
	return r.Scan(append([]any{&v.ID, &v.Owner, &v.Account, &v.Group, &v.Channel, &v.Name, &v.Provider, &v.Health, &v.Status, &v.Approved, &v.Active, &v.Enabled, &v.Eligible, &v.Busy, &v.Checked, &v.Models}, extra...)...)
}
func listPool(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	// Only the authorized admin list needs display identity. The pool view
	// and monitor continue to use immutable local IDs for all operations.
	rows, e := tx.Query(`SELECT p.*,COALESCE(NULLIF(btrim(s.name),''),NULLIF(btrim(d.username),''),'未设置名称'),
 COALESCE(btrim(d.username),'')
 FROM (`+poolFields+`) p
 JOIN suppliers s ON s.user_id=p.owner_id
 LEFT JOIN newapi_links l ON l.user_id=p.owner_id AND l.issuer=$1
 LEFT JOIN newapi_directory d ON d.id=l.newapi_id
 ORDER BY p.id DESC`, directoryIssuer())
	if e != nil {
		internal(w, e)
		return
	}
	defer rows.Close()
	out := []node{}
	for rows.Next() {
		var v node
		if e = v.scan(rows, &v.OwnerName, &v.OwnerUsername); e != nil {
			internal(w, e)
			return
		}
		out = append(out, v)
	}
	if e = rows.Err(); e != nil {
		internal(w, e)
		return
	}
	respond(w, out)
}
func poolAPI(ctx context.Context, sub bool, path string, status int, out any) bool {
	base := os.Getenv("NEW_API_URL")
	if sub {
		base = os.Getenv("SUB2API_URL")
	}
	method := "GET"
	var body io.Reader
	if status != 0 {
		method = "POST"
		body = strings.NewReader(fmt.Sprintf(`{"status":%d}`, status))
	}
	req, e := http.NewRequestWithContext(ctx, method, strings.TrimRight(base, "/")+path, body)
	if e != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	if sub {
		if key := os.Getenv("SUB2API_ADMIN_API_KEY"); key != "" {
			req.Header.Set("x-api-key", key)
		} else {
			req.Header.Set("Authorization", "Bearer "+os.Getenv("SUB2API_ADMIN_JWT"))
		}
	} else {
		req.Header.Set("Authorization", "Bearer "+os.Getenv("NEW_API_ACCESS_TOKEN"))
		req.Header.Set("New-Api-User", os.Getenv("NEW_API_USER_ID"))
	}
	c := http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := c.Do(req)
	if e != nil {
		return false
	}
	defer res.Body.Close()
	var envelope struct {
		Code    *int
		Success bool
		Data    json.RawMessage
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&envelope) != nil {
		return false
	}
	if sub {
		if envelope.Code == nil || *envelope.Code != 0 {
			return false
		}
	} else if !envelope.Success {
		return false
	}
	return out == nil || json.Unmarshal(envelope.Data, out) == nil
}
func (v node) accountHealth(ctx context.Context) string {
	var a struct {
		ID               int64
		Platform, Status string
		Schedulable      bool
		Groups           []int64   `json:"group_ids"`
		Expiry           int64     `json:"expires_at"`
		Reset            time.Time `json:"rate_limit_reset_at"`
		Overload         time.Time `json:"overload_until"`
		Blocked          time.Time `json:"temp_unschedulable_until"`
	}
	if !poolAPI(ctx, true, fmt.Sprintf("/api/v1/admin/accounts/%d", v.Account), 0, &a) {
		return "账号检查失败"
	}
	if a.ID != v.Account || a.Platform != v.Provider || len(a.Groups) != 1 || a.Groups[0] != v.Group {
		return "账号分组不匹配"
	}
	now := time.Now()
	if a.Expiry > 0 && a.Expiry <= now.Unix() {
		return "账号已过期"
	}
	if a.Reset.After(now) || a.Overload.After(now) || a.Blocked.After(now) {
		return "限流或冷却"
	}
	if a.Status != "active" || !a.Schedulable {
		return "账号不可调度"
	}
	return "正常"
}
func (v *node) channel(ctx context.Context, path string) bool {
	var c struct {
		ID                  int64
		Type, Status        int
		Name, Group, Models string
		Base                string `json:"base_url"`
	}
	if !poolAPI(ctx, false, path, 0, &c) || c.ID != v.Channel || c.Type != channelType(v.Provider) || c.Name != fmt.Sprintf("tokenshop-%d-%d", v.Owner, v.ID) || c.Group != fmt.Sprintf("ts_%d_%d", v.Owner, v.ID) || strings.TrimRight(c.Base, "/") != strings.TrimRight(os.Getenv("SUB2API_URL"), "/") {
		return false
	}
	v.Models = pq.StringArray{}
	v.Status = c.Status
	for _, m := range strings.Split(c.Models, ",") {
		if m = strings.TrimSpace(m); m != "" {
			v.Models = append(v.Models, m)
		}
	}
	return true
}

type saleRequirements struct {
	Service   int64
	Ratio     float64
	Models    string
	Permitted bool
}

func (v node) saleHealth(ctx context.Context, s saleRequirements) string {
	if !s.Permitted {
		return "托售未开启或待同步"
	}
	if strings.Join(v.Models, ",") != s.Models {
		return "渠道模型与托售设置不符"
	}
	var user saleNativeUser
	check, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if !poolAPI(check, true, fmt.Sprintf("/api/v1/admin/users/%d", s.Service), 0, &user) || user.ID != s.Service {
		return "服务用户核验失败"
	}
	if user.Status != "active" || !user.Restricted || len(user.Groups) != 1 || user.Groups[0] != v.Group {
		return "服务用户状态或分组异常"
	}
	prices, err := readRatios(check)
	if err != nil {
		return "New API 定价核验失败"
	}
	var actual float64
	if json.Unmarshal(prices[saleGroup(v.Owner, v.ID)], &actual) != nil || actual != s.Ratio {
		return "渠道倍率不一致，请重新同步价格"
	}
	if serviceAutoRefillEnabled() && v.Active && v.Approved && v.Enabled && user.Balance <= serviceInitialBalance()/10 {
		// Other health checks passed and reconciliation holds the resource lock.
		if v.refillServiceBalance(check, s.Service) {
			return "正常"
		}
	}
	if user.Balance <= 0 {
		return "Sub2API 服务用户余额不足"
	}
	return "正常"
}
func (v *node) sync(ctx context.Context, s *saleRequirements) {
	path := fmt.Sprintf("/api/channel/%d", v.Channel)
	v.Status = 0
	v.Models = pq.StringArray{}
	if !v.channel(ctx, path) {
		v.Health = "渠道不可读或映射不符"
		return
	}
	v.Health = v.accountHealth(ctx)
	if len(v.Models) == 0 {
		v.Health = "未配置模型"
	}
	if s != nil && v.Health == "正常" {
		v.Health = v.saleHealth(ctx, *s)
	}
	want := 2
	if v.Enabled && v.Active && v.Approved && v.Health == "正常" {
		want = 1
	}
	if v.Status == 3 {
		v.Health = "上游自动禁用"
		return
	}
	if v.Status == want {
		return
	}
	if v.Status != 1 && v.Status != 2 {
		v.Health = "渠道状态异常"
		return
	}
	v.Status = 0
	v.Models = pq.StringArray{}
	if !poolAPI(ctx, false, path+"/status", want, nil) || !v.channel(ctx, path) || v.Status != want {
		v.Health = "渠道同步失败"
	}
}
func (a *app) checkNode(id int64) error {
	return a.reconcileNode(id, true)
}
func (a *app) reconcileNode(id int64, wait bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 22*time.Second)
	defer cancel()
	tx, e := a.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	// A user change must see the new state even when an older check is in flight.
	if wait {
		if _, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(-$1::bigint)", id); e != nil {
			return e
		}
	} else {
		var locked bool
		if e = tx.QueryRowContext(ctx, "SELECT pg_try_advisory_xact_lock(-$1::bigint)", id).Scan(&locked); e != nil || !locked {
			return e
		}
	}
	var v node
	if e = v.scan(tx.QueryRow(poolFields+" WHERE id=$1", id)); e == sql.ErrNoRows {
		return nil
	} else if e != nil {
		return e
	}
	var saleCheck saleRequirements
	var requirements *saleRequirements
	e = tx.QueryRowContext(ctx, `SELECT coalesce(r.service_user_id,0),s.ratio,s.models,s.enabled AND s.phase='synced' AND s.applied IS NOT DISTINCT FROM s.ratio FROM sale_listings s JOIN supplier_resources r ON r.id=s.resource_id WHERE s.resource_id=$1`, id).Scan(&saleCheck.Service, &saleCheck.Ratio, &saleCheck.Models, &saleCheck.Permitted)
	if e == nil {
		requirements = &saleCheck
	} else if e != sql.ErrNoRows {
		return e
	}
	v.sync(ctx, requirements)
	if requirements != nil {
		visible := v.Health == "正常" && v.Status == 1 && v.Approved && v.Active && v.Enabled
		if err := saleVisibility(ctx, tx, v.Owner, v.ID, v.Provider, visible); err != nil {
			if visible {
				path := fmt.Sprintf("/api/channel/%d", v.Channel)
				v.Status = 0
				if poolAPI(ctx, false, path+"/status", 2, nil) {
					v.channel(ctx, path)
				}
			}
			v.Health = "买家分组同步失败"
		}
	}
	_, e = tx.Exec(`UPDATE supplier_resources SET health=$1,checked_at=now(),channel_status=$2,models=$3 WHERE id=$4 AND pool_enabled=$5 AND (status='active')=$6 AND (SELECT approved FROM pool WHERE id=$4)=$7`, v.Health, v.Status, v.Models, id, v.Enabled, v.Active, v.Approved)
	if e != nil {
		return e
	}
	return tx.Commit()
}
func (a *app) monitor() {
	workers := make(chan struct{}, 6)
	for {
		rows, e := a.db.Query("SELECT id FROM pool WHERE checked_at IS NULL OR checked_at<now()-interval '30 seconds' ORDER BY checked_at NULLS FIRST LIMIT 100")
		if e != nil {
			log.Print("pool scan failed")
			time.Sleep(10 * time.Second)
			continue
		}
		var ids []int64
		for rows.Next() {
			var id int64
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
		for _, id := range ids {
			workers <- struct{}{}
			go func(n int64) {
				defer func() { <-workers }()
				if a.reconcileNode(n, false) != nil {
					log.Printf("resource %d check failed", n)
				}
			}(id)
		}
		time.Sleep(5 * time.Second)
	}
}
func (a *app) poolAction(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	var in struct {
		ID      int64
		Enabled *bool
	}
	if !decode(w, r, &in) {
		return
	}
	var id int64
	e := tx.QueryRow(`UPDATE supplier_resources SET pool_enabled=coalesce($2,pool_enabled),health='待检查',checked_at=NULL WHERE id=$1 AND id IN (SELECT id FROM pool) RETURNING id`, in.ID, in.Enabled).Scan(&id)
	if e == sql.ErrNoRows {
		fail(w, 404, "资源不存在")
		return
	}
	if e == nil {
		action := "检查资源"
		if in.Enabled != nil {
			action = fmt.Sprintf("资源准入 %t", *in.Enabled)
		}
		e = audit(tx, u.ID, action, fmt.Sprint(id))
	}
	a.afterChange(w, tx, id, e)
}
func (a *app) afterChange(w http.ResponseWriter, tx *sql.Tx, id int64, e error) {
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		internal(w, e)
		return
	}
	if e = a.checkNode(id); e != nil {
		fail(w, 503, "已保存，渠道待重新检查")
		return
	}
	w.WriteHeader(204)
}
