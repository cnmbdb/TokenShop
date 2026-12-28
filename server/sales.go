package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

type sale struct {
	ID                                                int64
	Provider, Models                                  string
	Enabled                                           bool
	Ratio                                             float64
	Name, Phase, Issue, Health                        string
	Channel                                           int64
	Applied                                           float64
	Approved, Active, Listed                          bool
	Stage, ResourceStatus                             string
	AccountBound, GroupReady, IdentityReady, KeyReady bool
}

var modelID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9./:_+-]{0,127}$`)

func saleModels(raw string) (string, bool) {
	var result []string
	seen := map[string]bool{}
	for _, m := range strings.Split(raw, ",") {
		m = strings.TrimSpace(m)
		if !modelID.MatchString(m) {
			return "", false
		}
		if !seen[m] {
			result = append(result, m)
			seen[m] = true
		}
	}
	return strings.Join(result, ","), len(result) > 0 && len(result) <= 64
}
func (a *app) sales(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	if !approved(w, tx, u) {
		return
	}
	if r.Method == "GET" {
		out := struct {
			Defaults, Accounts    []sale
			Configured, AutoAdmit bool
		}{[]sale{}, []sale{}, os.Getenv("NEW_API_ACCESS_TOKEN") != "" && os.Getenv("NEW_API_USER_ID") != "" && os.Getenv("NEW_API_URL") != "", false}
		if err := tx.QueryRow("SELECT auto_admit FROM cl_policy WHERE singleton").Scan(&out.AutoAdmit); err != nil {
			internal(w, err)
			return
		}
		rows, err := tx.Query("SELECT provider,models,enabled,ratio FROM sale_defaults WHERE owner_id=$1 ORDER BY provider", u.ID)
		if err != nil {
			internal(w, err)
			return
		}
		defer rows.Close()
		for rows.Next() {
			var v sale
			if err = rows.Scan(&v.Provider, &v.Models, &v.Enabled, &v.Ratio); err != nil {
				internal(w, err)
				return
			}
			out.Defaults = append(out.Defaults, v)
		}
		if err = rows.Err(); err != nil {
			internal(w, err)
			return
		}
		rows, err = tx.Query(`SELECT r.id,r.name,r.provider,coalesce(s.enabled,false),coalesce(s.models,array_to_string(r.models,','),''),coalesce(s.ratio,1),coalesce(s.applied,0),coalesce(s.phase,'idle'),coalesce(s.issue,''),coalesce(r.channel_id,0),r.health,r.pool_enabled,r.status='active',coalesce(p.eligible,false) AND coalesce(s.enabled AND s.phase='synced' AND s.applied=s.ratio,false),
 r.stage,CASE WHEN r.status='pending' AND r.expires<=now() THEN 'expired' ELSE r.status END,
 coalesce(r.upstream_id>0,false),coalesce(r.automatic AND r.group_id>0,false),coalesce(r.service_user_id>0,false),coalesce(r.key_id>0,false)
 FROM supplier_resources r LEFT JOIN sale_listings s ON s.resource_id=r.id LEFT JOIN pool p ON p.id=r.id
 WHERE r.owner_id=$1 AND r.status<>'cancelled' ORDER BY r.id DESC`, u.ID)
		if err != nil {
			internal(w, err)
			return
		}
		defer rows.Close()
		for rows.Next() {
			var v sale
			if err = rows.Scan(&v.ID, &v.Name, &v.Provider, &v.Enabled, &v.Models, &v.Ratio, &v.Applied, &v.Phase, &v.Issue, &v.Channel, &v.Health, &v.Approved, &v.Active, &v.Listed, &v.Stage, &v.ResourceStatus, &v.AccountBound, &v.GroupReady, &v.IdentityReady, &v.KeyReady); err != nil {
				internal(w, err)
				return
			}
			out.Accounts = append(out.Accounts, v)
		}
		if err = rows.Err(); err != nil {
			internal(w, err)
			return
		}
		respond(w, out)
		return
	}
	var v struct {
		ID       int64
		Provider string
		saleChoice
	}
	if !decode(w, r, &v) {
		return
	}
	models, ok := saleModels(v.Models)
	if !ok || v.Ratio < 0.01 || v.Ratio > 100 {
		fail(w, 400, "请输入有效模型列表及 0.01 至 100 的价格倍率")
		return
	}
	var err error
	if v.ID == 0 {
		if singleEndpoints[v.Provider] == "" && routesByChannel[v.Provider] == nil && v.Provider != "antigravity" {
			fail(w, 400, "未知平台")
			return
		}
		_, err = tx.Exec(`INSERT INTO sale_defaults(owner_id,provider,enabled,models,ratio) VALUES($1,$2,$3,$4,$5) ON CONFLICT(owner_id,provider) DO UPDATE SET enabled=excluded.enabled,models=excluded.models,ratio=excluded.ratio`, u.ID, v.Provider, v.Enabled, models, v.Ratio)
	} else {
		var existing, hadListing bool
		if _, err = tx.ExecContext(r.Context(), "SELECT pg_advisory_xact_lock(-$1::bigint)", v.ID); err != nil {
			internal(w, err)
			return
		}
		err = tx.QueryRow(`SELECT r.channel_id IS NOT NULL,s.resource_id IS NOT NULL FROM supplier_resources r LEFT JOIN sale_listings s ON s.resource_id=r.id WHERE r.owner_id=$1 AND r.id=$2 AND r.stage='ready' AND r.status IN ('active','paused') AND coalesce(s.phase,'idle') NOT IN ('queued','provisioning','review') FOR UPDATE OF r`, u.ID, v.ID).Scan(&existing, &hadListing)
		if err == sql.ErrNoRows {
			fail(w, 409, "账号尚未就绪或无权修改")
			return
		}
		if err == nil {
			if v.Enabled && !existing && !hadListing {
				if _, err = tx.Exec("UPDATE supplier_resources SET pool_enabled=true WHERE id=$1 AND owner_id=$2 AND (SELECT auto_admit FROM cl_policy WHERE singleton)", v.ID, u.ID); err != nil {
					internal(w, err)
					return
				}
			}
			if _, err = tx.Exec("UPDATE supplier_resources SET checked_at=NULL,health='等待托售同步' WHERE id=$1", v.ID); err != nil {
				internal(w, err)
				return
			}
			_, err = tx.Exec(`INSERT INTO sale_listings(resource_id,owner_id,enabled,models,ratio) VALUES($1,$2,$3,$4,$5) ON CONFLICT(resource_id) DO UPDATE SET enabled=excluded.enabled,models=excluded.models,ratio=excluded.ratio,phase='queued',issue='',updated_at=now()`, v.ID, u.ID, v.Enabled, models, v.Ratio)
		}
	}
	if err == nil {
		err = audit(tx, u.ID, "保存托售配置", fmt.Sprintf("%d/%s", v.ID, v.Provider))
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internal(w, err)
		return
	}
	w.WriteHeader(204)
}

// Recover the gap left by older releases after binding. A partially recorded
// upstream creation is ambiguous, so never replay non-idempotent requests.
func (a *app) recoverSales(ctx context.Context) error {
	_, err := a.db.ExecContext(ctx, `WITH stale AS (
 SELECT s.resource_id, (r.automatic AND r.stage='ready' AND r.status IN ('active','paused')
 AND r.channel_id>0 AND r.group_id>0 AND r.upstream_id>0 AND r.key_id>0 AND r.service_user_id>0) AS bound
 FROM sale_listings s JOIN supplier_resources r ON r.id=s.resource_id
 WHERE s.phase='provisioning' AND s.updated_at < now()-interval '5 minutes'
 FOR UPDATE OF r,s SKIP LOCKED
 )
 UPDATE sale_listings s SET phase=CASE WHEN stale.bound THEN 'queued' ELSE 'review' END,
 issue=CASE WHEN stale.bound THEN '' ELSE '开通中断，请管理员核对已创建的分组、密钥和渠道，勿重复添加' END,
 updated_at=now() FROM stale WHERE stale.resource_id=s.resource_id`)
	return err
}

func (a *app) saleWorker(ctx context.Context) {
	var nextRecovery time.Time
	for ctx.Err() == nil {
		if time.Now().After(nextRecovery) {
			if err := a.recoverSales(ctx); err != nil && ctx.Err() == nil {
				log.Print("sale recovery scan failed")
			}
			nextRecovery = time.Now().Add(time.Minute)
		}
		var id int64
		err := a.db.QueryRowContext(ctx, `SELECT s.resource_id FROM sale_listings s JOIN supplier_resources r ON r.id=s.resource_id WHERE s.phase='queued' AND r.stage='ready' AND r.status IN ('active','paused') ORDER BY s.updated_at LIMIT 1`).Scan(&id)
		if err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
			}
			continue
		}
		a.syncSale(id)
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}
func (a *app) syncSale(id int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	tx, e := a.db.BeginTx(ctx, nil)
	if e != nil {
		return
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(-$1::bigint)", id); e != nil {
		return
	}
	var v sale
	var owner, account, group int64
	var allowed bool
	e = tx.QueryRowContext(ctx, `SELECT r.owner_id,r.provider,r.upstream_id,r.group_id,coalesce(r.channel_id,0),s.enabled,s.models,s.ratio,u.enabled AND sp.status='approved' FROM supplier_resources r JOIN sale_listings s ON s.resource_id=r.id JOIN suppliers sp ON sp.user_id=r.owner_id JOIN users u ON u.id=r.owner_id WHERE r.id=$1 AND r.stage='ready' AND r.status IN ('paused','active') AND s.phase='queued' FOR UPDATE OF r,s`, id).Scan(&owner, &v.Provider, &account, &group, &v.Channel, &v.Enabled, &v.Models, &v.Ratio, &allowed)
	if e != nil {
		return
	}
	finish := func(phase, issue string) bool {
		if _, err := tx.ExecContext(ctx, "UPDATE sale_listings SET phase=$2,issue=$3,updated_at=now() WHERE resource_id=$1", id, phase, issue); err == nil {
			return tx.Commit() == nil
		}
		return false
	}
	if v.Channel == 0 && v.Enabled && !allowed {
		finish("error", "供应商或用户已停用")
		return
	}
	if v.Enabled && v.Channel == 0 {
		prices, err := readRatios(ctx)
		if err == nil && prices[saleGroup(owner, id)] != nil {
			finish("error", "New API 已存在同名定价分组，请管理员核对")
			return
		}
		if err != nil {
			finish("error", err.Error())
			return
		}
	}
	if v.Channel == 0 {
		if !v.Enabled {
			finish("synced", "")
			return
		}
		if _, e = tx.ExecContext(ctx, "UPDATE supplier_resources SET stage='group',status='checking',automatic=true,group_id=0 WHERE id=$1", id); e != nil {
			return
		}
		if !finish("provisioning", "") {
			return
		}
		if e = a.bindSale(ctx, id, owner, account, v.Provider, v.Models); e != nil {
			a.db.Exec("UPDATE sale_listings SET phase='review',issue=$2,updated_at=now() WHERE resource_id=$1 AND phase='provisioning'", id, e.Error())
			return
		}
		return
	}

	path := fmt.Sprintf("channel/%d", v.Channel)
	node := node{Owner: owner, ID: id, Channel: v.Channel, Account: account, Group: group, Provider: v.Provider}
	if !node.channel(ctx, "/api/"+path) {
		finish("error", "渠道映射校验失败")
		return
	}
	if node.Status == 1 && (!poolAPI(ctx, false, "/api/"+path+"/status", 2, nil) || !node.channel(ctx, "/api/"+path) || node.Status != 2) {
		finish("error", "渠道下架失败，请立即核对")
		return
	}
	if err := saleVisibility(ctx, tx, owner, id, v.Provider, false); err != nil {
		finish("error", "未能移除买家分组，请检查 New API 权限")
		return
	}
	if node.Status != 2 && node.Status != 3 {
		finish("error", "渠道状态异常")
		return
	}
	if _, e = tx.ExecContext(ctx, "UPDATE supplier_resources SET status='paused',channel_status=2,checked_at=NULL WHERE id=$1", id); e != nil {
		return
	}
	if !v.Enabled || !allowed {
		if e = sub2apiRequest(ctx, "PUT", fmt.Sprintf("accounts/%d", account), map[string]string{"status": "inactive"}); e != nil {
			finish("error", "渠道已下架，暂停账号失败")
			return
		}
		if !allowed && v.Enabled {
			finish("error", "供应商或用户已停用")
			return
		}
		finish("synced", "")
		return
	}
	if strings.Join(node.Models, ",") != v.Models {
		// Only update the mapped channel's model list via the native patch API.
		// The channel has already been disabled and hidden from buyers. No
		// credentials, group, upstream URL, status or pricing are editable here.
		if !patchSaleModels(ctx, &node, v.Models) {
			finish("error", "New API 模型同步失败，渠道保持下架，请刷新核对后重试")
			return
		}
	}
	if e = setSalePrice(ctx, tx, owner, id, v.Ratio); e != nil {
		finish("error", e.Error())
		return
	}
	if e = sub2apiRequest(ctx, "PUT", fmt.Sprintf("accounts/%d", account), map[string]string{"status": "active"}); e != nil {
		finish("error", "Sub2API 账号启用失败")
		return
	}
	if _, e = tx.ExecContext(ctx, "UPDATE sale_listings SET applied=ratio WHERE resource_id=$1", id); e != nil {
		return
	}
	if _, e = tx.ExecContext(ctx, "UPDATE supplier_resources SET status='active' WHERE id=$1", id); e != nil {
		return
	}
	if finish("synced", "") {
		_ = a.checkNode(id)
	}
}

// The worker calls this only after hiding the buyer group and disabling the
// channel. The native patch never includes the key, status or routing fields.
func patchSaleModels(ctx context.Context, n *node, models string) bool {
	if n.Status != 2 && n.Status != 3 {
		return false
	}
	if e := newAPIRequest(ctx, http.MethodPut, "channel/", map[string]any{"id": n.Channel, "models": models}, nil); e != nil {
		return false
	}
	return n.channel(ctx, fmt.Sprintf("/api/channel/%d", n.Channel)) && strings.Join(n.Models, ",") == models && (n.Status == 2 || n.Status == 3)
}

func (a *app) bindSale(ctx context.Context, id, owner, account int64, p, models string) error {
	name := fmt.Sprintf("tokenshop-%d-%d", owner, id)
	g, e := oauthCall(ctx, "groups", map[string]any{"name": name, "platform": p, "is_exclusive": true, "subscription_type": "standard", "rate_multiplier": 1})
	if e != nil || g.Data.ID <= 0 || g.Data.Platform != p || !g.Data.Exclusive {
		return errors.New("Sub2API 专属分组创建失败")
	}
	if _, e = a.db.Exec("UPDATE supplier_resources SET group_id=$1, stage='account' WHERE id=$2", g.Data.ID, id); e != nil {
		return unavailable
	}
	if e = sub2apiRequest(ctx, "PUT", fmt.Sprintf("accounts/%d", account), map[string]any{"group_ids": []int64{g.Data.ID}, "status": "inactive"}); e != nil {
		return errors.New("Sub2API 账号绑定失败")
	}
	stage := func(step string) error {
		_, err := a.db.Exec("UPDATE supplier_resources SET stage=$1 WHERE id=$2", step, id)
		return err
	}
	if e = a.createRoute(ctx, id, owner, g.Data.ID, p, name, models, stage); e != nil {
		return errors.New("专属密钥或渠道创建失败，请管理员核对进度")
	}
	return nil
}

type saleChoice struct {
	Enabled bool
	Models  string
	Ratio   float64
}

func clPolicy(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	var v struct{ AutoAdmit *bool }
	if r.Method == "GET" {
		if err := tx.QueryRow("SELECT auto_admit FROM cl_policy WHERE singleton").Scan(&v.AutoAdmit); err != nil {
			internal(w, err)
			return
		}
		respond(w, v)
		return
	}
	if !decode(w, r, &v) {
		return
	}
	if v.AutoAdmit == nil {
		fail(w, 400, "请选择自动准入策略")
		return
	}
	_, err := tx.Exec("UPDATE cl_policy SET auto_admit=$1 WHERE singleton", *v.AutoAdmit)
	if err == nil {
		err = audit(tx, u.ID, "自动 CL 准入", fmt.Sprint(*v.AutoAdmit))
	}
	done(w, tx, err)
}
