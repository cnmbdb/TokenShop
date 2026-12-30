package main

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const settlementPageSize = 30
const supplierLabelSQL = "COALESCE(NULLIF(btrim(s.name),''),NULLIF(btrim(d.username),''),'未设置名称')"
const supplierJoinSQL = " FROM suppliers s JOIN users u ON u.id=s.user_id LEFT JOIN newapi_links l ON l.user_id=u.id AND l.issuer=$1 LEFT JOIN newapi_directory d ON d.id=l.newapi_id "

type settlementFilter struct {
	From, Until, Now time.Time
	Owner            int64
	Page             int
	Search, State    string
}

func settlementFilters(r *http.Request) (settlementFilter, error) {
	now := time.Now()
	china := time.FixedZone("Asia/Shanghai", 8*60*60)
	today := now.In(china).Format("2006-01-02")
	q := r.URL.Query()
	from, to := q.Get("from"), q.Get("to")
	if from == "" {
		from = now.In(china).AddDate(0, 0, -29).Format("2006-01-02")
	}
	if to == "" {
		to = today
	}
	f := settlementFilter{Now: now, Page: 1, Search: strings.TrimSpace(q.Get("search")), State: q.Get("state")}
	var e error
	f.From, e = time.ParseInLocation("2006-01-02", from, china)
	if e != nil {
		return f, e
	}
	last, e := time.ParseInLocation("2006-01-02", to, china)
	if e != nil {
		return f, e
	}
	f.Until = last.AddDate(0, 0, 1)
	if f.Until.Sub(f.From) > 366*24*time.Hour || !f.From.Before(f.Until) || from > today || to > today || len([]rune(f.Search)) > 80 {
		return f, errors.New("invalid date or search")
	}
	if raw := q.Get("owner"); raw != "" {
		f.Owner, e = strconv.ParseInt(raw, 10, 64)
		if e != nil || f.Owner < 0 {
			return f, errors.New("invalid owner")
		}
	}
	if raw := q.Get("page"); raw != "" {
		f.Page, e = strconv.Atoi(raw)
		if e != nil || f.Page < 1 || f.Page > 10000 {
			return f, errors.New("invalid page")
		}
	}
	return f, nil
}
func reportFilter(w http.ResponseWriter, r *http.Request) (settlementFilter, bool) {
	f, e := settlementFilters(r)
	if e != nil {
		fail(w, 400, "请检查日期范围（最多366天）、搜索和分页")
		return f, false
	}
	return f, true
}

type settlementTotals struct {
	Suppliers, Resources, ActiveResources, Entries, PeriodEntries int64
	Today, Period, Pending, Settled, Total                        string
	Gross, Fee, PeriodGross, PeriodFee                            string
	Unconfigured, SyncErrors, SyncPending, Review                 int64
}
type settlementSupplier struct {
	ID                                                 int64
	Name, Username, Status                             string
	Enabled, Archived                                  bool
	Resources, ActiveResources, Entries, PeriodEntries int64
	Today, Period, Pending, Settled, Total             string
	FeeRate                                            *string
	Gross, Fee, PeriodGross, PeriodFee                 string
	SyncErrors, SyncPending, Review                    int64
}
type settlementOverview struct {
	Totals                    settlementTotals
	Suppliers                 []settlementSupplier
	Page, PageSize            int
	AsOf                      time.Time
	SyncConfigured, CanManage bool
}

const settlementSummarySQL = `WITH er AS (
 SELECT owner_id,count(*) AS entries,count(*) FILTER(WHERE earned_at >= $2 AND earned_at < $3) AS period_entries,
 coalesce(sum(amount) FILTER(WHERE (earned_at AT TIME ZONE 'Asia/Shanghai')::date=($4::timestamptz AT TIME ZONE 'Asia/Shanghai')::date),0) AS today,
 coalesce(sum(amount) FILTER(WHERE earned_at >= $2 AND earned_at < $3),0) AS period,
 coalesce(sum(amount) FILTER(WHERE status='pending'),0) AS pending,
 coalesce(sum(amount) FILTER(WHERE status='settled'),0) AS settled,
 coalesce(sum(amount),0) AS total
 FROM supplier_earnings WHERE earned_at <= $4 GROUP BY owner_id
), cr AS (
 SELECT owner_id,coalesce(sum(gross) FILTER(WHERE event_id IS NOT NULL),0) gross,coalesce(sum(fee),0) fee,
 coalesce(sum(gross) FILTER(WHERE event_id IS NOT NULL AND occurred_at >= $2 AND occurred_at < $3),0) period_gross,
 coalesce(sum(fee) FILTER(WHERE occurred_at >= $2 AND occurred_at < $3),0) period_fee,
 count(*) FILTER(WHERE issue<>'') review
 FROM consignment_receipts WHERE occurred_at <= $4 GROUP BY owner_id
), sr AS (
 SELECT r.owner_id,count(*) FILTER(WHERE c.error<>'') sync_errors,
 count(*) FILTER(WHERE c.last_success IS NULL OR c.cursor_at<$4::timestamptz-interval '5 minutes') sync_pending
 FROM supplier_resources r LEFT JOIN consignment_sync c ON c.resource_id=r.id WHERE r.automatic AND r.channel_id>0 GROUP BY r.owner_id
), rr AS (
 SELECT owner_id,count(*) resources,count(*) FILTER(WHERE status='active' AND pool_enabled AND channel_status=1 AND health='正常' AND checked_at>$4::timestamptz-interval '90 seconds') active_resources
 FROM supplier_resources WHERE status<>'cancelled' GROUP BY owner_id
), report AS (
 SELECT s.user_id AS id,` + supplierLabelSQL + ` AS name,COALESCE(d.username,'') AS username,s.status,u.enabled,COALESCE(NOT d.seen,false) AS archived,
 coalesce(rr.resources,0) resources,CASE WHEN u.enabled AND s.status='approved' THEN coalesce(rr.active_resources,0) ELSE 0 END active_resources,
 coalesce(er.entries,0) entries,coalesce(er.period_entries,0) period_entries,coalesce(er.today,0) today,coalesce(er.period,0) period,coalesce(er.pending,0) pending,coalesce(er.settled,0) settled,coalesce(er.total,0) total,
 (SELECT rate::text FROM supplier_commission_rates WHERE owner_id=s.user_id ORDER BY effective_at DESC LIMIT 1) fee_rate,
 coalesce(cr.gross,0) gross,coalesce(cr.fee,0) fee,coalesce(cr.period_gross,0) period_gross,coalesce(cr.period_fee,0) period_fee,coalesce(cr.review,0) review,
 coalesce(sr.sync_errors,0) sync_errors,coalesce(sr.sync_pending,0) sync_pending
 ` + supplierJoinSQL + ` LEFT JOIN er ON er.owner_id=s.user_id LEFT JOIN rr ON rr.owner_id=s.user_id LEFT JOIN cr ON cr.owner_id=s.user_id LEFT JOIN sr ON sr.owner_id=s.user_id
 WHERE ($5::bigint=0 OR s.user_id=$5) AND ($6='' OR strpos(lower(` + supplierLabelSQL + `),lower($6))>0 OR strpos(lower(coalesce(d.username,'')),lower($6))>0)
)`

func listSettlement(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	f, ok := reportFilter(w, r)
	if !ok {
		return
	}
	args := []any{directoryIssuer(), f.From, f.Until, f.Now, f.Owner, f.Search}
	out := settlementOverview{Suppliers: []settlementSupplier{}, Page: f.Page, PageSize: settlementPageSize, AsOf: f.Now, SyncConfigured: os.Getenv("TS_SETTLEMENT_LOG_ID_MODE") == "sql", CanManage: u.can("settlement.manage")}
	t := &out.Totals
	e := tx.QueryRowContext(r.Context(), settlementSummarySQL+` SELECT count(*),coalesce(sum(resources),0),coalesce(sum(active_resources),0),coalesce(sum(entries),0),coalesce(sum(period_entries),0),coalesce(sum(today),0)::text,coalesce(sum(period),0)::text,coalesce(sum(pending),0)::text,coalesce(sum(settled),0)::text,coalesce(sum(total),0)::text,coalesce(sum(gross),0)::text,coalesce(sum(fee),0)::text,coalesce(sum(period_gross),0)::text,coalesce(sum(period_fee),0)::text,count(*) FILTER(WHERE fee_rate IS NULL),coalesce(sum(sync_errors),0),coalesce(sum(sync_pending),0),coalesce(sum(review),0) FROM report`, args...).Scan(&t.Suppliers, &t.Resources, &t.ActiveResources, &t.Entries, &t.PeriodEntries, &t.Today, &t.Period, &t.Pending, &t.Settled, &t.Total, &t.Gross, &t.Fee, &t.PeriodGross, &t.PeriodFee, &t.Unconfigured, &t.SyncErrors, &t.SyncPending, &t.Review)
	if e != nil {
		internal(w, e)
		return
	}
	rows, e := tx.QueryContext(r.Context(), settlementSummarySQL+` SELECT id,name,username,status,enabled,archived,resources,active_resources,entries,period_entries,today::text,period::text,pending::text,settled::text,total::text,fee_rate,gross::text,fee::text,period_gross::text,period_fee::text,sync_errors,sync_pending,review FROM report ORDER BY pending DESC,total DESC,id DESC LIMIT $7 OFFSET $8`, append(args, settlementPageSize, (f.Page-1)*settlementPageSize)...)
	if e != nil {
		internal(w, e)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var v settlementSupplier
		if e = rows.Scan(&v.ID, &v.Name, &v.Username, &v.Status, &v.Enabled, &v.Archived, &v.Resources, &v.ActiveResources, &v.Entries, &v.PeriodEntries, &v.Today, &v.Period, &v.Pending, &v.Settled, &v.Total, &v.FeeRate, &v.Gross, &v.Fee, &v.PeriodGross, &v.PeriodFee, &v.SyncErrors, &v.SyncPending, &v.Review); e != nil {
			internal(w, e)
			return
		}
		out.Suppliers = append(out.Suppliers, v)
	}
	if e = rows.Err(); e != nil {
		internal(w, e)
		return
	}
	respond(w, out)
}

type settlementEntry struct {
	Event, Supplier, Username, Resource, Provider, Amount, Status string
	Owner, ResourceID                                             int64
	Time                                                          time.Time
	Gross, Fee, Rate                                              *string
}
type settlementLedger struct {
	Items          []settlementEntry
	Total          int64
	Sum            string
	Page, PageSize int
}

func listSettlementLedger(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	f, ok := reportFilter(w, r)
	if !ok {
		return
	}
	if f.State != "" && f.State != "pending" && f.State != "settled" {
		fail(w, 400, "无效结算状态")
		return
	}
	out := settlementLedger{Items: []settlementEntry{}, Page: f.Page, PageSize: settlementPageSize}
	query := supplierJoinSQL + ` JOIN supplier_earnings e ON e.owner_id=s.user_id JOIN supplier_resources r ON r.id=e.resource_id AND r.owner_id=e.owner_id LEFT JOIN consignment_receipts cr ON cr.event_id=e.event_id
 WHERE e.earned_at>=$2 AND e.earned_at<$3 AND e.earned_at<=$4 AND ($5::bigint=0 OR s.user_id=$5)
 AND ($6='' OR strpos(lower(` + supplierLabelSQL + `),lower($6))>0 OR strpos(lower(coalesce(d.username,'')),lower($6))>0 OR strpos(lower(e.event_id),lower($6))>0 OR strpos(lower(r.name),lower($6))>0)
 AND ($7='' OR e.status=$7)`
	args := []any{directoryIssuer(), f.From, f.Until, f.Now, f.Owner, f.Search, f.State}
	e := tx.QueryRowContext(r.Context(), "SELECT count(*),coalesce(sum(e.amount),0)::text"+query, args...).Scan(&out.Total, &out.Sum)
	if e != nil {
		internal(w, e)
		return
	}
	rows, e := tx.QueryContext(r.Context(), "SELECT e.event_id,"+supplierLabelSQL+",coalesce(d.username,''),r.name,r.provider,e.amount::text,e.status,s.user_id,r.id,e.earned_at,cr.gross::text,cr.fee::text,cr.rate::text"+query+" ORDER BY e.earned_at DESC,e.event_id DESC LIMIT $8 OFFSET $9", append(args, settlementPageSize, (f.Page-1)*settlementPageSize)...)
	if e != nil {
		internal(w, e)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var v settlementEntry
		if e = rows.Scan(&v.Event, &v.Supplier, &v.Username, &v.Resource, &v.Provider, &v.Amount, &v.Status, &v.Owner, &v.ResourceID, &v.Time, &v.Gross, &v.Fee, &v.Rate); e != nil {
			internal(w, e)
			return
		}
		out.Items = append(out.Items, v)
	}
	if e = rows.Err(); e != nil {
		internal(w, e)
		return
	}
	respond(w, out)
}

type usageResource struct {
	ID, Owner, Channel                 int64
	Name, Provider, Supplier, Username string
}
type usageResourceResult struct {
	Items          []usageResource
	Total          int64
	Page, PageSize int
}

func listUsageResources(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	f, ok := reportFilter(w, r)
	if !ok {
		return
	}
	q := supplierJoinSQL + ` JOIN supplier_resources r ON r.owner_id=s.user_id
 WHERE r.automatic AND r.channel_id>0 AND ($2::bigint=0 OR s.user_id=$2) AND ($3='' OR strpos(lower(` + supplierLabelSQL + `),lower($3))>0 OR strpos(lower(coalesce(d.username,'')),lower($3))>0 OR strpos(lower(r.name),lower($3))>0)`
	out := usageResourceResult{Items: []usageResource{}, Page: f.Page, PageSize: settlementPageSize}
	args := []any{directoryIssuer(), f.Owner, f.Search}
	if e := tx.QueryRowContext(r.Context(), "SELECT count(*)"+q, args...).Scan(&out.Total); e != nil {
		internal(w, e)
		return
	}
	rows, e := tx.QueryContext(r.Context(), "SELECT r.id,s.user_id,r.channel_id,r.name,r.provider,"+supplierLabelSQL+",coalesce(d.username,'')"+q+" ORDER BY r.id DESC LIMIT $4 OFFSET $5", append(args, settlementPageSize, (f.Page-1)*settlementPageSize)...)
	if e != nil {
		internal(w, e)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var v usageResource
		if e = rows.Scan(&v.ID, &v.Owner, &v.Channel, &v.Name, &v.Provider, &v.Supplier, &v.Username); e != nil {
			internal(w, e)
			return
		}
		out.Items = append(out.Items, v)
	}
	if e = rows.Err(); e != nil {
		internal(w, e)
		return
	}
	respond(w, out)
}

type nativeUsageLog struct {
	ID                    int64   `json:"id"`
	Created               int64   `json:"created_at"`
	Type                  int     `json:"type"`
	Model                 string  `json:"model_name"`
	Quota                 int64   `json:"quota"`
	Input                 int64   `json:"prompt_tokens"`
	Output                int64   `json:"completion_tokens"`
	Seconds               int64   `json:"use_time"`
	Channel               int64   `json:"channel"`
	Request               string  `json:"request_id"`
	Gross, Fee, Net, Rate *string `json:",omitempty"`
	AccountingIssue       string  `json:",omitempty"`
}
type usageReport struct {
	Resource       usageResource
	Items          []nativeUsageLog
	Total          int64
	Page, PageSize int
	Quota          *int64
	QuotaPerUnit   *float64
	Source         string
}

func listSettlementUsage(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	f, ok := reportFilter(w, r)
	if !ok {
		return
	}
	resource, e := strconv.ParseInt(r.URL.Query().Get("resource"), 10, 64)
	if e != nil || resource <= 0 || (f.State != "" && f.State != "consume" && f.State != "refund") {
		fail(w, 400, "请选择托售渠道和有效订单类型")
		return
	}
	v := usageReport{Items: []nativeUsageLog{}, Page: f.Page, PageSize: settlementPageSize, Source: "New API 原生计费日志"}
	// A caller supplies only our resource ID. Upstream channel always comes
	// from the immutable stored mapping, never from arbitrary request input.
	e = tx.QueryRowContext(r.Context(), "SELECT r.id,s.user_id,r.channel_id,r.name,r.provider,"+supplierLabelSQL+",coalesce(d.username,'')"+supplierJoinSQL+` JOIN supplier_resources r ON r.owner_id=s.user_id WHERE r.id=$2 AND r.automatic AND r.channel_id>0 AND ($3::bigint=0 OR s.user_id=$3)`, directoryIssuer(), resource, f.Owner).Scan(&v.Resource.ID, &v.Resource.Owner, &v.Resource.Channel, &v.Resource.Name, &v.Resource.Provider, &v.Resource.Supplier, &v.Resource.Username)
	if e == sql.ErrNoRows {
		fail(w, 404, "托售渠道不存在")
		return
	}
	if e != nil {
		internal(w, e)
		return
	}
	// Confirm the persisted channel still identifies this exact resource.
	var n node
	n.ID = v.Resource.ID
	n.Owner = v.Resource.Owner
	n.Channel = v.Resource.Channel
	n.Provider = v.Resource.Provider
	if !n.channel(r.Context(), fmt.Sprintf("/api/channel/%d", n.Channel)) {
		fail(w, 409, "渠道映射无法核实，未读取账单")
		return
	}
	typ := 2
	if f.State == "refund" {
		typ = 6
	}
	values := url.Values{"channel": {strconv.FormatInt(n.Channel, 10)}, "type": {strconv.Itoa(typ)}, "start_timestamp": {strconv.FormatInt(f.From.Unix(), 10)}, "end_timestamp": {strconv.FormatInt(min(f.Until.Unix()-1, f.Now.Unix()), 10)}, "p": {strconv.Itoa(f.Page)}, "page_size": {strconv.Itoa(settlementPageSize)}}
	// Do not forward content, user email, credentials, client IP or metadata.
	var data struct {
		Items    []nativeUsageLog
		Total    int64
		Page     int
		PageSize int `json:"page_size"`
	}
	if e = newAPIRequest(r.Context(), "GET", "log/?"+values.Encode(), nil, &data); e != nil {
		if errors.Is(e, errNewAuth) {
			fail(w, 502, "后台 New API 管理令牌缺少日志读取权限（log:read），请管理员配置后刷新")
			return
		}
		fail(w, 502, "New API 计费日志暂不可读，请刷新重试")
		return
	}
	if data.Page != f.Page || data.PageSize != settlementPageSize || data.Total < 0 || len(data.Items) > settlementPageSize {
		fail(w, 502, "上游日志分页无法核实")
		return
	}
	for _, item := range data.Items {
		if item.ID <= 0 || item.Channel != n.Channel || item.Type != typ || item.Created < f.From.Unix() || item.Created > min(f.Until.Unix()-1, f.Now.Unix()) {
			fail(w, 502, "上游日志归属或时间不一致，未展示")
			return
		}
	}
	for i := range data.Items {
		item := &data.Items[i]
		item.Gross, item.Fee, item.Net, item.Rate = nil, nil, nil, nil
		item.AccountingIssue = ""
		source := sourceReceiptID(receiptTarget{node: n}, sourceUsage{nativeUsageLog: *item})
		err := tx.QueryRowContext(r.Context(), `SELECT gross::text,fee::text,net::text,rate::text,issue FROM consignment_receipts WHERE source_id=$1 AND resource_id=$2 AND native_id=$3 AND request_id=$4 AND kind=$5 AND quota=$6 AND occurred_at=to_timestamp($7) AND model=$8`, source, n.ID, item.ID, item.Request, item.Type, item.Quota, item.Created, item.Model).Scan(&item.Gross, &item.Fee, &item.Net, &item.Rate, &item.AccountingIssue)
		if err != nil && err != sql.ErrNoRows {
			internal(w, err)
			return
		}
	}
	v.Items = append(v.Items, data.Items...)
	v.Total = data.Total
	if typ == 2 {
		values.Del("p")
		values.Del("page_size")
		var stats struct{ Quota *int64 }
		if newAPIRequest(r.Context(), "GET", "log/stat?"+values.Encode(), nil, &stats) == nil {
			v.Quota = stats.Quota
		}
	}
	var status struct {
		QuotaPerUnit float64 `json:"quota_per_unit"`
	}
	if newAPIRequest(r.Context(), "GET", "status", nil, &status) == nil && status.QuotaPerUnit > 0 && status.QuotaPerUnit <= 1e15 {
		v.QuotaPerUnit = &status.QuotaPerUnit
	}
	respond(w, v)
}
