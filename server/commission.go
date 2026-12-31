package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var feePattern = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,2})(?:\.[0-9]{1,4})?$`)

func validFee(raw string) bool {
	if !feePattern.MatchString(raw) {
		return false
	}
	n, e := strconv.ParseFloat(raw, 64)
	return e == nil && n >= 0 && n <= 100
}

func setSupplierFee(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	var in struct {
		Owner int64
		Rate  string
	}
	if !decode(w, r, &in) {
		return
	}
	in.Rate = strings.TrimSpace(in.Rate)
	if in.Owner <= 0 || !validFee(in.Rate) {
		fail(w, 400, "请输入 0–100% 的手续费（最多四位小数）")
		return
	}
	var owner int64
	e := tx.QueryRow("SELECT user_id FROM suppliers WHERE user_id=$1 FOR UPDATE", in.Owner).Scan(&owner)
	if e == sql.ErrNoRows {
		fail(w, 404, "供应商不存在")
		return
	}
	if e != nil {
		internal(w, e)
		return
	}
	var latest string
	var when time.Time
	e = tx.QueryRow("SELECT rate::text,effective_at FROM supplier_commission_rates WHERE owner_id=$1 ORDER BY effective_at DESC LIMIT 1", owner).Scan(&latest, &when)
	var effective time.Time
	if e == sql.ErrNoRows {
		effective = time.Unix(0, 0).UTC()
	} else if e != nil {
		internal(w, e)
		return
	} else {
		if old, _ := strconv.ParseFloat(latest, 64); old == mustFee(in.Rate) {
			done(w, tx, nil)
			return
		}
		effective = time.Now().UTC().Truncate(time.Second).Add(time.Second)
		if !effective.After(when) {
			fail(w, 409, "费率刚更新，请稍后再试")
			return
		}
	}
	if _, e = tx.Exec("INSERT INTO supplier_commission_rates(owner_id,rate,effective_at,actor) VALUES($1,$2::numeric,$3,$4)", owner, in.Rate, effective, u.ID); e == nil {
		e = audit(tx, u.ID, "设置供应商手续费", fmt.Sprintf("供应商 #%d · %s%% → %s%%", owner, latest, in.Rate))
	}
	done(w, tx, e)
}
func mustFee(s string) float64 { n, _ := strconv.ParseFloat(s, 64); return n }

type receiptTarget struct {
	node
	Created time.Time
}
type sourceUsage struct {
	nativeUsageLog
	ChannelName string `json:"channel_name"`
	Other       string `json:"other"`
}
type sourcePage struct {
	Items    []sourceUsage
	Total    int
	Page     int
	PageSize int `json:"page_size"`
}

// rc.53 generates public task IDs from 32 random alphanumeric characters.
// Async billing logs get a fresh request_id, but carry task_id in "other".
// Only retain a digest of that identifier, not the raw metadata.
var nativeTaskID = regexp.MustCompile(`^task_[0-9a-zA-Z]{32}$`)

func receiptTask(item sourceUsage) (key string, adjustment bool) {
	var meta struct {
		Task        string `json:"task_id"`
		PreConsumed *int64 `json:"pre_consumed_quota"`
		Actual      *int64 `json:"actual_quota"`
		IsTask      bool   `json:"is_task"`
	}
	if json.Unmarshal([]byte(item.Other), &meta) != nil {
		return "", false
	}
	adjustment = item.Type == 6 || meta.PreConsumed != nil || meta.Actual != nil
	if nativeTaskID.MatchString(meta.Task) {
		return fmt.Sprintf("%x", digest(meta.Task)), adjustment
	}
	// An async adjustment without a verified ID must not guess a historical fee.
	return "", meta.PreConsumed != nil || meta.Actual != nil || (item.Type == 6 && (meta.IsTask || meta.Task != ""))
}

const receiptPageSize = 100
const maxReceiptCount = 5000

func sourceReceiptID(v receiptTarget, item sourceUsage) string {
	// SQL New API log IDs are stable. The source namespace is pinned by the
	// same configured identity origin used for federated accounts.
	return fmt.Sprintf("newapi-sale:v1:%x:%d", digest(directoryIssuer())[:8], item.ID)
}
func fetchReceiptWindow(ctx context.Context, v receiptTarget, start, end time.Time, typ int) ([]sourceUsage, error) {
	out := []sourceUsage{}
	ids := map[int64]bool{}
	expected := -1
	for p := 1; p <= maxReceiptCount/receiptPageSize+1; p++ {
		q := url.Values{"channel": {strconv.FormatInt(v.Channel, 10)}, "type": {strconv.Itoa(typ)}, "start_timestamp": {strconv.FormatInt(start.Unix(), 10)}, "end_timestamp": {strconv.FormatInt(end.Unix()-1, 10)}, "p": {strconv.Itoa(p)}, "page_size": {strconv.Itoa(receiptPageSize)}}
		var data sourcePage
		if e := newAPIRequest(ctx, "GET", "log/?"+q.Encode(), nil, &data); e != nil {
			return nil, e
		}
		if expected < 0 {
			expected = data.Total
		}
		if data.Page != p || data.PageSize != receiptPageSize || data.Total != expected || expected < 0 || expected > maxReceiptCount || len(data.Items) > receiptPageSize {
			return nil, errors.New("日志分页超限或不一致")
		}
		for _, item := range data.Items {
			if item.ID <= 0 || ids[item.ID] || item.Type != typ || item.Channel != v.Channel || item.Quota < 0 || item.Created < start.Unix() || item.Created >= end.Unix() || item.ChannelName != fmt.Sprintf("tokenshop-%d-%d", v.Owner, v.ID) || len(item.Request) > 128 || len([]rune(item.Model)) > 200 {
				return nil, errors.New("日志身份或归属无法核实")
			}
			ids[item.ID] = true
			out = append(out, item)
		}
		if len(out) == expected {
			return out, nil
		}
		if len(data.Items) == 0 || len(out) > expected {
			return nil, errors.New("日志分页不完整")
		}
	}
	return nil, errors.New("日志分页超限")
}

// Keep the raw billing amount separate from the ledger. PostgreSQL numeric
// rounds gross and fee to 6 decimal places; net = rounded gross - rounded fee.
func storeReceipt(ctx context.Context, tx *sql.Tx, v receiptTarget, item sourceUsage, unit string) error {
	source := sourceReceiptID(v, item)
	occurred := time.Unix(item.Created, 0).UTC()
	taskKey, taskAdjustment := receiptTask(item)
	// Existing IDs must have identical immutable fields. This detects log ID
	// reuse or unstable ClickHouse presentation IDs instead of double booking.
	var same bool
	e := tx.QueryRowContext(ctx, `SELECT owner_id=$2 AND resource_id=$3 AND channel_id=$4 AND native_id=$5 AND request_id=$6 AND kind=$7 AND model=$8 AND occurred_at=$9 AND quota=$10 AND task_key=$11 AND task_adjustment=$12 FROM consignment_receipts WHERE source_id=$1`, source, v.Owner, v.ID, v.Channel, item.ID, item.Request, item.Type, item.Model, occurred, item.Quota, taskKey, taskAdjustment).Scan(&same)
	if e == nil {
		if !same {
			return errors.New("上游日志编号冲突，停止入账")
		}
		return nil
	}
	if e != sql.ErrNoRows {
		return e
	}
	// A first explicit rate is required; unknown historical fees are never
	// silently assumed. Rate changes only affect later consumption.
	var rate string
	e = tx.QueryRowContext(ctx, "SELECT rate::text FROM supplier_commission_rates WHERE owner_id=$1 AND effective_at<=$2 ORDER BY effective_at DESC LIMIT 1", v.Owner, occurred).Scan(&rate)
	if e != nil {
		return e
	}
	issue := ""
	if item.Type == 6 || taskAdjustment {
		// A native asynchronous task's adjustment uses its unique original
		// charge, even when the log request IDs differ. Match only exact mapping,
		// model and chronological predecessor, and require a single original.
		var original, originalUnit string
		if taskKey != "" {
			e = tx.QueryRowContext(ctx, `SELECT min(rate)::text,min(unit)::text FROM consignment_receipts WHERE owner_id=$1 AND resource_id=$2 AND channel_id=$3 AND model=$4 AND task_key=$5 AND kind=2 AND NOT task_adjustment AND event_id IS NOT NULL AND (occurred_at<$6 OR (occurred_at=$6 AND native_id<$7)) HAVING count(*)=1`, v.Owner, v.ID, v.Channel, item.Model, taskKey, occurred, item.ID).Scan(&original, &originalUnit)
		} else if !taskAdjustment && item.Type == 6 && item.Request != "" {
			e = tx.QueryRowContext(ctx, `SELECT min(rate)::text,min(unit)::text FROM consignment_receipts WHERE owner_id=$1 AND resource_id=$2 AND channel_id=$3 AND model=$4 AND request_id=$5 AND kind=2 AND event_id IS NOT NULL AND (occurred_at<$6 OR (occurred_at=$6 AND native_id<$7)) HAVING count(*)=1`, v.Owner, v.ID, v.Channel, item.Model, item.Request, occurred, item.ID).Scan(&original, &originalUnit)
		} else {
			e = sql.ErrNoRows
		}
		if e == nil {
			rate = original
			unit = originalUnit
		} else if e != sql.ErrNoRows {
			return e
		} else if taskKey != "" || taskAdjustment {
			issue = "异步任务差额无法核实原单，待人工核对"
		} else {
			var count int
			if e = tx.QueryRowContext(ctx, "SELECT count(DISTINCT rate) FROM supplier_commission_rates WHERE owner_id=$1 AND effective_at<=$2", v.Owner, occurred).Scan(&count); e != nil {
				return e
			}
			var unitMismatch bool
			if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM consignment_receipts WHERE resource_id=$1 AND occurred_at<=$2 AND unit<>$3::numeric)", v.ID, occurred, unit).Scan(&unitMismatch); e != nil {
				return e
			}
			if count > 1 || unitMismatch {
				issue = "退款无法匹配原单费率或额度单位，待人工核对"
			}
		}
	}
	sign := 1
	if item.Type == 6 {
		sign = -1
	}
	var gross, fee, net string
	if e = tx.QueryRowContext(ctx, `WITH a AS(SELECT round($1::numeric/$2::numeric*$3::numeric,6) gross),b AS(SELECT gross,round(gross*$4::numeric/100,6) fee FROM a) SELECT gross::text,fee::text,(gross-fee)::text FROM b`, item.Quota, unit, sign, rate).Scan(&gross, &fee, &net); e != nil {
		return e
	}
	var event any
	if issue == "" {
		// Ledger entries do not settle or pay out funds. They only record the
		// supplier's commission-adjusted payable amount, exactly once.
		if _, e = tx.ExecContext(ctx, "INSERT INTO supplier_earnings(event_id,owner_id,resource_id,amount,status,earned_at) VALUES($1,$2,$3,$4::numeric,'pending',$5)", source, v.Owner, v.ID, net, occurred); e != nil {
			return e
		}
		event = source
	}
	if issue != "" {
		_, e = tx.ExecContext(ctx, `INSERT INTO consignment_receipts(source_id,event_id,owner_id,resource_id,channel_id,native_id,request_id,kind,model,occurred_at,quota,unit,gross,issue,task_key,task_adjustment) VALUES($1,NULL,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::numeric,$12::numeric,$13,$14,$15)`, source, v.Owner, v.ID, v.Channel, item.ID, item.Request, item.Type, item.Model, occurred, item.Quota, unit, gross, issue, taskKey, taskAdjustment)
	} else {
		_, e = tx.ExecContext(ctx, `INSERT INTO consignment_receipts(source_id,event_id,owner_id,resource_id,channel_id,native_id,request_id,kind,model,occurred_at,quota,unit,gross,rate,fee,net,issue,task_key,task_adjustment) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12::numeric,$13::numeric,$14::numeric,$15::numeric,$16::numeric,'',$17,$18)`, source, event, v.Owner, v.ID, v.Channel, item.ID, item.Request, item.Type, item.Model, occurred, item.Quota, unit, gross, rate, fee, net, taskKey, taskAdjustment)
	}
	return e
}
func (a *app) syncReceiptTarget(ctx context.Context, v receiptTarget) error {
	tx, e := a.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	// Same owner lock as rate changes; one worker per resource and immutable
	// current mapping verified under lock.
	var ok bool
	if e = tx.QueryRowContext(ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended('consignment:'||$1::text,0))", v.ID).Scan(&ok); e != nil || !ok {
		return e
	}
	var lockedOwner int64
	if e = tx.QueryRowContext(ctx, "SELECT user_id FROM suppliers WHERE user_id=$1 FOR SHARE", v.Owner).Scan(&lockedOwner); e != nil {
		return e
	}
	var owner int64
	var channel sql.NullInt64
	if e = tx.QueryRowContext(ctx, "SELECT owner_id,channel_id FROM supplier_resources WHERE id=$1", v.ID).Scan(&owner, &channel); e != nil || owner != v.Owner || !channel.Valid || channel.Int64 != v.Channel {
		return errors.New("资源映射已变更")
	}
	// Do not recalculate existing non-source financial entries. Start after
	// the latest legacy entry on resources that already have manual history.
	var start time.Time
	if e = tx.QueryRowContext(ctx, `SELECT greatest($1::timestamptz,coalesce((SELECT date_trunc('second',max(earned_at))+interval '1 second' FROM supplier_earnings WHERE resource_id=$2 AND event_id NOT LIKE 'newapi-sale:v1:%'),$1::timestamptz))`, v.Created.Truncate(time.Second), v.ID).Scan(&start); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO consignment_sync(resource_id,cursor_at) VALUES($1,$2) ON CONFLICT DO NOTHING", v.ID, start); e != nil {
		return e
	}
	var cursor time.Time
	if e = tx.QueryRowContext(ctx, "SELECT cursor_at FROM consignment_sync WHERE resource_id=$1 FOR UPDATE", v.ID).Scan(&cursor); e != nil {
		return e
	}
	cutoff := time.Now().UTC().Truncate(time.Second).Add(-2 * time.Minute)
	if cursor.Before(start) {
		cursor = start
	}
	if !cursor.Before(cutoff) {
		return tx.Commit()
	}
	if !v.channel(ctx, fmt.Sprintf("/api/channel/%d", v.Channel)) {
		return errors.New("渠道映射无法核实")
	}
	var status struct {
		QuotaPerUnit json.Number `json:"quota_per_unit"`
	}
	if e = newAPIRequest(ctx, "GET", "status", nil, &status); e != nil {
		return e
	}
	unit := status.QuotaPerUnit.String()
	uf, e := strconv.ParseFloat(unit, 64)
	if e != nil || uf <= 0 || uf > 1e15 || math.IsInf(uf, 0) || math.IsNaN(uf) {
		return errors.New("额度单位不可核实")
	}
	end := cursor.Add(24 * time.Hour)
	if end.After(cutoff) {
		end = cutoff
	}
	// Two-minute settling lag + five-minute replay overlap. The stable receipt
	// key prevents double credit on retries, concurrency, or overlapping scans.
	from := cursor.Add(-5 * time.Minute)
	if from.Before(start) {
		from = start
	}
	var consume, refund []sourceUsage
	for {
		consume, e = fetchReceiptWindow(ctx, v, from, end, 2)
		if e == nil {
			refund, e = fetchReceiptWindow(ctx, v, from, end, 6)
		}
		if e == nil {
			break
		}
		if !strings.Contains(e.Error(), "分页超限") || end.Sub(cursor) <= time.Minute {
			return e
		}
		end = cursor.Add(end.Sub(cursor) / 2).Truncate(time.Second)
	}
	items := append(consume, refund...)
	sort.Slice(items, func(i, j int) bool {
		if items[i].Created != items[j].Created {
			return items[i].Created < items[j].Created
		}
		return items[i].ID < items[j].ID
	})
	for _, item := range items {
		if e = storeReceipt(ctx, tx, v, item, unit); e != nil {
			return e
		}
	}
	if _, e = tx.ExecContext(ctx, "UPDATE consignment_sync SET cursor_at=$2,last_attempt=now(),last_success=now(),error='' WHERE resource_id=$1", v.ID, end); e != nil {
		return e
	}
	return tx.Commit()
}
func (a *app) receiptWorker(ctx context.Context) {
	// ClickHouse exposes per-page display IDs, not durable SQL log IDs.
	// The deployment must confirm a SQL-backed New API log database.
	if os.Getenv("TS_SETTLEMENT_LOG_ID_MODE") != "sql" {
		return
	}
	for {
		// Do not query any supplier that has not explicitly configured a rate.
		rows, e := a.db.QueryContext(ctx, `SELECT r.id,r.owner_id,r.channel_id,r.provider,r.created_at
 FROM supplier_resources r JOIN suppliers s ON s.user_id=r.owner_id LEFT JOIN consignment_sync c ON c.resource_id=r.id
 WHERE r.automatic AND r.channel_id>0 AND EXISTS(SELECT 1 FROM supplier_commission_rates f WHERE f.owner_id=r.owner_id)
 ORDER BY c.last_attempt NULLS FIRST,r.id LIMIT 30`)
		if e == nil {
			targets := []receiptTarget{}
			for rows.Next() {
				var v receiptTarget
				if rows.Scan(&v.ID, &v.Owner, &v.Channel, &v.Provider, &v.Created) == nil {
					targets = append(targets, v)
				}
			}
			rows.Close()
			for _, v := range targets {
				check, cancel := context.WithTimeout(ctx, 45*time.Second)
				err := a.syncReceiptTarget(check, v)
				cancel()
				if err != nil {
					note := "计费日志同步失败，未推进账本游标"
					if errors.Is(err, errNewAuth) {
						note = "New API 缺少 log:read 权限或令牌已失效"
					}
					if strings.Contains(err.Error(), "编号冲突") {
						note = "上游日志编号冲突，需人工核对"
					}
					_, _ = a.db.ExecContext(ctx, `INSERT INTO consignment_sync(resource_id,cursor_at,last_attempt,error) VALUES($1,$2,now(),$3) ON CONFLICT(resource_id) DO UPDATE SET last_attempt=now(),error=excluded.error`, v.ID, v.Created.Truncate(time.Second), note)
					log.Printf("consignment sync resource %d unavailable", v.ID)
				} else {
					_, _ = a.db.ExecContext(ctx, "UPDATE consignment_sync SET last_attempt=now() WHERE resource_id=$1", v.ID)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
	}
}
