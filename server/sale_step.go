package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// A supplier can only inspect resources derived from their own persisted binding.
// Never forward raw upstream JSON, credentials, administrator URLs or arbitrary IDs.
type saleStepBinding struct {
	ID, Owner, Group, Account, Service, Key, Channel              int64
	Provider, Stage, ResourceStatus, Phase, Issue, Health, Models string
	Enabled, Admitted                                             bool
	Ratio, Applied                                                float64
	Checked                                                       *time.Time
}
type saleStepView struct {
	State, Source, Message string
	Fields                 []saleStepField
	Description            *string `json:",omitempty"`
	ServiceConcurrency     *int    `json:",omitempty"`
	MaxConcurrency         int     `json:",omitempty"`
}
type saleStepField struct{ Label, Value string }

func (v *saleStepView) field(label, value string) {
	v.Fields = append(v.Fields, saleStepField{label, value})
}
func sid(id int64) string {
	if id <= 0 {
		return "尚未创建"
	}
	return fmt.Sprintf("#%d", id)
}
func flag(b bool) string {
	if b {
		return "是"
	}
	return "否"
}
func money(v float64) string            { return strconv.FormatFloat(v, 'f', 4, 64) }
func stepName(b saleStepBinding) string { return fmt.Sprintf("tokenshop-%d-%d", b.Owner, b.ID) }

type saleNativeGroup struct {
	ID                                  int64
	Name, Platform, Description, Status string
	Exclusive                           bool    `json:"is_exclusive"`
	Rate                                float64 `json:"rate_multiplier"`
	Subscription                        string  `json:"subscription_type"`
}

func readSaleGroup(ctx context.Context, b saleStepBinding) (saleNativeGroup, bool) {
	var g saleNativeGroup
	ok := b.Group > 0 && poolAPI(ctx, true, fmt.Sprintf("/api/v1/admin/groups/%d", b.Group), 0, &g) && g.ID == b.Group && g.Name == stepName(b) && g.Platform == b.Provider && g.Exclusive
	return g, ok
}

type saleNativeUser struct {
	ID                         int64
	Role, Status, Notes, Email string
	Balance                    float64
	Concurrency                int
	Groups                     []int64 `json:"allowed_groups"`
	Restricted                 bool    `json:"restrict_public_groups"`
}

func readSaleUser(ctx context.Context, b saleStepBinding) (saleNativeUser, bool) {
	var u saleNativeUser
	if _, ok := readSaleGroup(ctx, b); !ok {
		return u, false
	}
	ok := b.Service > 0 && b.Group > 0 && poolAPI(ctx, true, fmt.Sprintf("/api/v1/admin/users/%d", b.Service), 0, &u) && u.ID == b.Service && u.Role == "user" && u.Restricted && len(u.Groups) == 1 && u.Groups[0] == b.Group
	return u, ok
}
func readSaleAccountLimit(ctx context.Context, b saleStepBinding) int {
	var a struct {
		ID          int64
		Platform    string
		Groups      []int64 `json:"group_ids"`
		Concurrency int
	}
	if !poolAPI(ctx, true, fmt.Sprintf("/api/v1/admin/accounts/%d", b.Account), 0, &a) || a.ID != b.Account || a.Platform != b.Provider || len(a.Groups) != 1 || a.Groups[0] != b.Group || a.Concurrency < 1 {
		return 0
	}
	return min(a.Concurrency, 100)
}
func nativeSaleStep(ctx context.Context, b saleStepBinding, step string) saleStepView {
	v := saleStepView{State: "pending", Source: "TokenShop 配置记录", Fields: []saleStepField{}}
	pending := func() {
		v.Message = "尚未创建。请在渠道及定价配置中填写托售模型和倍率，系统按顺序创建专属资源。"
	}
	failed := func() {
		v.State = "unverified"
		v.Message = "无法从对应内核核实映射，请刷新或联系管理员。不会重复创建资源。"
	}
	verified := func(source string) { v.State = "verified"; v.Source = source }
	switch step {
	case "group":
		v.field("分组名称", stepName(b))
		v.field("服务商", b.Provider)
		v.field("分组编号", sid(b.Group))
		if b.Group <= 0 {
			pending()
			v.field("专属分组", "是")
			v.field("计费倍率", "1（系统管理）")
			break
		}
		g, ok := readSaleGroup(ctx, b)
		if !ok {
			failed()
			break
		}
		verified("Sub2API · 分组管理")
		v.Description = &g.Description
		v.field("状态", g.Status)
		v.field("专属分组", flag(g.Exclusive))
		v.field("计费倍率", money(g.Rate))
		v.field("订阅类型", g.Subscription)
	case "identity":
		v.field("服务账号编号", sid(b.Service))
		v.field("专属分组", sid(b.Group))
		if b.Service <= 0 {
			pending()
			v.field("账号角色", "普通服务用户")
			break
		}
		u, ok := readSaleUser(ctx, b)
		if !ok {
			failed()
			break
		}
		verified("Sub2API · 用户管理")
		v.field("账号状态", u.Status)
		v.field("账号角色", u.Role)
		v.field("并发数", strconv.Itoa(u.Concurrency))
		v.Description = &u.Notes
		v.ServiceConcurrency = &u.Concurrency
		v.MaxConcurrency = readSaleAccountLimit(ctx, b)
		v.field("内部服务余额（USD）", money(u.Balance))
		v.field("仅允许专属分组", flag(u.Restricted))
		if u.Balance <= 0 {
			if serviceAutoRefillEnabled() {
				v.Message = "内部服务余额不足，系统将尝试自动补足；若未恢复请联系管理员（会员不能自行充值平台服务额度）。"
			} else {
				v.Message = "内部服务余额不足，请联系管理员补充；会员不能自行充值平台服务额度。"
			}
		}
	case "key":
		v.field("密钥编号", sid(b.Key))
		v.field("关联服务账号", sid(b.Service))
		v.field("关联专属分组", sid(b.Group))
		if b.Key <= 0 {
			pending()
			break
		}
		if _, ok := readSaleUser(ctx, b); !ok {
			failed()
			break
		}
		var keys struct {
			Items []struct {
				ID           int64
				UserID       int64 `json:"user_id"`
				GroupID      int64 `json:"group_id"`
				Name, Status string
				Quota        float64    `json:"quota"`
				QuotaUsed    float64    `json:"quota_used"`
				Expires      *time.Time `json:"expires_at"`
			}
		}
		if !poolAPI(ctx, true, fmt.Sprintf("/api/v1/admin/users/%d/api-keys?page=1&page_size=100", b.Service), 0, &keys) {
			failed()
			break
		}
		for _, k := range keys.Items {
			if k.ID == b.Key && k.UserID == b.Service && k.GroupID == b.Group {
				verified("Sub2API · API 密钥")
				v.field("名称", k.Name)
				v.field("状态", k.Status)
				v.field("密钥", "已托管（不可查看）")
				if k.Quota > 0 {
					v.field("额度（USD）", money(k.Quota))
				} else {
					v.field("额度（USD）", "不限（受服务账号余额限制）")
				}
				v.field("已使用额度（USD）", money(k.QuotaUsed))
				if k.Expires != nil {
					v.field("到期时间", k.Expires.Format(time.RFC3339))
				} else {
					v.field("到期时间", "无")
				}
				break
			}
		}
		if v.State != "verified" {
			failed()
		}
	case "channel":
		v.field("渠道名称", stepName(b))
		v.field("渠道编号", sid(b.Channel))
		v.field("渠道类型", strconv.Itoa(channelType(b.Provider)))
		v.field("分组", saleGroup(b.Owner, b.ID))
		v.field("请求地址", "平台内部 Sub2API")
		v.field("密钥", "系统托管")
		if b.Channel <= 0 {
			pending()
			break
		}
		n := node{ID: b.ID, Owner: b.Owner, Account: b.Account, Group: b.Group, Channel: b.Channel, Provider: b.Provider}
		if !n.channel(ctx, fmt.Sprintf("/api/channel/%d", b.Channel)) {
			failed()
			break
		}
		verified("New API · 渠道管理")
		v.field("渠道状态", map[int]string{1: "启用", 2: "停用", 3: "自动停用"}[n.Status])
		v.field("实际渠道模型", strings.Join(n.Models, ","))
	case "price":
		v.field("专属定价分组", saleGroup(b.Owner, b.ID))
		v.field("配置倍率", money(b.Ratio)+"×")
		if b.Channel <= 0 {
			pending()
			break
		}
		prices, e := readRatios(ctx)
		if e != nil {
			failed()
			break
		}
		var real float64
		if json.Unmarshal(prices[saleGroup(b.Owner, b.ID)], &real) != nil {
			v.Message = "New API 尚未同步此分组倍率。"
			break
		}
		verified("New API · 分组倍率")
		v.field("实际倍率", money(real)+"×")
		if real != b.Ratio {
			v.Message = "倍率未同步一致，保存定价后重新校验。"
		}
	case "admission":
		v.State = "verified"
		v.Source = "TokenShop · 平台准入"
		v.field("申请托售", flag(b.Enabled))
		v.field("平台准入", flag(b.Admitted))
		if !b.Admitted {
			v.Message = "平台准入由管理员策略决定。开启托售后等待自动准入或管理员审核，不能自行绕过。"
		} else {
			v.Message = "已满足平台准入条件；仍需完成渠道、定价及健康验证。"
		}
	case "health":
		v.Source = "TokenShop · 内核核验记录"
		v.field("渠道编号", sid(b.Channel))
		v.field("最近结果", b.Health)
		v.field("同步状态", b.Phase)
		if b.Checked != nil {
			v.State = "verified"
			v.field("检查时间", b.Checked.Format(time.RFC3339))
		}
		v.Message = "健康检查验证账号调度、专属分组、服务余额、渠道和定价；不代表真实模型推理测试。"
		if b.Issue != "" {
			v.field("待处理事项", b.Issue)
		}
	}
	return v
}

func (a *app) saleStep(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	if !approved(w, tx, u) {
		return
	}
	id, e := strconv.ParseInt(r.PathValue("id"), 10, 64)
	step := r.PathValue("step")
	switch step {
	case "group", "identity", "key", "channel", "price", "admission", "health":
	default:
		fail(w, 404, "未知配置步骤")
		return
	}
	if e != nil || id <= 0 {
		fail(w, 400, "无效账号")
		return
	}
	if !a.allow(w, fmt.Sprintf("sale-step:%d", u.ID), 60) {
		return
	}
	if r.Method == http.MethodPost {
		if _, e = tx.ExecContext(r.Context(), "SELECT pg_advisory_xact_lock(-$1::bigint)", id); e != nil {
			internal(w, e)
			return
		}
	}
	b := saleStepBinding{ID: id, Owner: u.ID}
	e = tx.QueryRowContext(r.Context(), `SELECT r.provider,r.stage,r.status,CASE WHEN r.automatic THEN coalesce(r.group_id,0) ELSE 0 END,coalesce(r.upstream_id,0),CASE WHEN r.automatic THEN coalesce(r.service_user_id,0) ELSE 0 END,CASE WHEN r.automatic THEN coalesce(r.key_id,0) ELSE 0 END,coalesce(r.channel_id,0),coalesce(s.phase,'idle'),coalesce(s.issue,''),r.health,coalesce(s.models,''),coalesce(s.enabled,false),r.pool_enabled,coalesce(s.ratio,1),coalesce(s.applied,0),r.checked_at FROM supplier_resources r LEFT JOIN sale_listings s ON s.resource_id=r.id WHERE r.id=$1 AND r.owner_id=$2 AND r.status<>'cancelled'`, id, u.ID).Scan(&b.Provider, &b.Stage, &b.ResourceStatus, &b.Group, &b.Account, &b.Service, &b.Key, &b.Channel, &b.Phase, &b.Issue, &b.Health, &b.Models, &b.Enabled, &b.Admitted, &b.Ratio, &b.Applied, &b.Checked)
	if e == sql.ErrNoRows {
		fail(w, 404, "账号不存在或无权访问")
		return
	}
	if e != nil {
		internal(w, e)
		return
	}
	if r.Method == http.MethodGet {
		respond(w, nativeSaleStep(r.Context(), b, step))
		return
	}
	if b.Stage != "ready" || (b.ResourceStatus != "active" && b.ResourceStatus != "paused") || b.Phase == "queued" || b.Phase == "provisioning" || b.Phase == "review" {
		fail(w, 409, "账号同步中或待核对")
		return
	}
	switch step {
	case "group":
		var in struct{ Description *string }
		if !decode(w, r, &in) {
			return
		}
		if in.Description == nil || len([]rune(*in.Description)) > 500 {
			fail(w, 400, "备注最多500字")
			return
		}
		if _, ok := readSaleGroup(r.Context(), b); !ok {
			fail(w, 409, "专属分组尚未确认")
			return
		}
		payload, _ := json.Marshal(map[string]any{"description": *in.Description})
		var result struct{ Code *int }
		if e = adminJSON(r.Context(), http.MethodPut, fmt.Sprintf("groups/%d", b.Group), bytes.NewReader(payload), &result, &result.Code); e != nil {
			fail(w, 502, "Sub2API 分组配置同步失败")
			return
		}
		g, ok := readSaleGroup(r.Context(), b)
		if !ok || g.Description != *in.Description {
			fail(w, 502, "分组已提交，未能核实结果")
			return
		}
		e = audit(tx, u.ID, "修改专属分组备注", fmt.Sprint(id))
	case "identity":
		var in struct {
			Description *string
			Concurrency *int
		}
		if !decode(w, r, &in) {
			return
		}
		if in.Description == nil || len([]rune(*in.Description)) > 500 || in.Concurrency == nil {
			fail(w, 400, "请输入有效备注及并发数")
			return
		}
		current, ok := readSaleUser(r.Context(), b)
		if !ok {
			fail(w, 409, "专属服务账号尚未确认")
			return
		}
		limit := readSaleAccountLimit(r.Context(), b)
		if limit <= 0 || *in.Concurrency < 1 || (*in.Concurrency > limit && *in.Concurrency != current.Concurrency) {
			fail(w, 400, "并发数不得超过所属算力账号调度上限")
			return
		}
		payload, _ := json.Marshal(map[string]any{"notes": *in.Description, "concurrency": *in.Concurrency})
		var result struct{ Code *int }
		if e = adminJSON(r.Context(), http.MethodPut, fmt.Sprintf("users/%d", b.Service), bytes.NewReader(payload), &result, &result.Code); e != nil {
			fail(w, 502, "Sub2API 服务账号同步失败")
			return
		}
		next, ok := readSaleUser(r.Context(), b)
		if !ok || next.Notes != *in.Description || next.Concurrency != *in.Concurrency {
			fail(w, 502, "已提交，未能核实服务账号修改")
			return
		}
		e = audit(tx, u.ID, "修改专属服务账号设置", fmt.Sprint(id))
	case "health":
		if b.Channel <= 0 {
			fail(w, 409, "请先创建渠道")
			return
		}
		// The reconciler performs the same policy and ownership-aware checks as the
		// automatic monitor; requesting a check does not approve or force listing.
		_, e = tx.ExecContext(r.Context(), "UPDATE supplier_resources SET checked_at=NULL WHERE id=$1 AND owner_id=$2", id, u.ID)
	default:
		fail(w, 405, "此步骤由平台管理")
		return
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		internal(w, e)
		return
	}
	w.WriteHeader(204)
}
