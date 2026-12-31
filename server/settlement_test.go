package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSettlementAdmin(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("isolated database required")
	}
	db, e := sql.Open("postgres", dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	schema := fmt.Sprintf("settlement_%x", random(8))
	if _, e = db.Exec("CREATE SCHEMA " + schema); e != nil {
		t.Fatal(e)
	}
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	scoped, e := sql.Open("postgres", dsn+" search_path="+schema)
	if e != nil {
		t.Fatal(e)
	}
	defer scoped.Close()
	if e = migrate(scoped); e != nil {
		t.Fatal(e)
	}
	t.Setenv("AUTH_MODE", "newapi")
	t.Setenv("AUTH_GATEWAY_ORIGIN", "https://qa.example.test")
	t.Setenv("AUTH_GATEWAY_IDENTITY_ORIGIN", "https://qa.example.test")
	t.Setenv("NEW_API_USER_ID", "1")
	t.Setenv("NEW_API_ACCESS_TOKEN", "qa-read-only")
	run := func(q string, args ...any) {
		t.Helper()
		if _, e := scoped.Exec(q, args...); e != nil {
			t.Fatal(e)
		}
	}
	run("INSERT INTO users(id,email,password_hash,role_id,enabled) VALUES(1,'root@example.test',$1,2,true),(2,'member@example.test',$1,1,true),(3,'old@example.test',$1,1,false)", []byte{1})
	run("INSERT INTO users(id,email,password_hash,role_id) SELECT 4,'operator@example.test',$1,id FROM roles WHERE name='New API 管理员'", []byte{1})
	for _, v := range []struct {
		id   int
		name string
		role int
		seen bool
	}{{1, "root", 100, true}, {2, "alice", 1, true}, {3, "archived", 1, false}, {4, "operator", 10, true}} {
		run("INSERT INTO newapi_links(issuer,newapi_id,user_id,oauth_bound) VALUES($1,$2,$2,true)", federationIssuer(), v.id)
		run("INSERT INTO newapi_directory(id,username,email,status,seen,upstream_role) VALUES($1,$2,'private@example.test',1,$3,$4)", v.id, v.name, v.seen, v.role)
		if v.seen {
			run("INSERT INTO sessions(digest,user_id,expires,auth_source) VALUES($1,$2,now()+interval '1 hour','newapi')", digest(v.name), v.id)
		}
	}
	run("INSERT INTO suppliers(user_id,name,description,status) VALUES(2,'Alpha','qa','approved'),(3,'Old','qa','suspended')")
	run("INSERT INTO supplier_resources(id,owner_id,name,group_id,status,provider,automatic,stage,channel_id,upstream_id,key_id,pool_enabled,health,channel_status,checked_at) VALUES(10,2,'GPT QA',5,'active','openai',true,'ready',9,8,7,true,'正常',1,now()),(11,3,'Archived QA',6,'paused','openai',true,'ready',10,18,17,false,'待检查',2,now())")
	run("INSERT INTO supplier_earnings(event_id,owner_id,resource_id,amount,status,earned_at) VALUES('live',2,10,10.123456,'pending',now()-interval '1 second'),('refund',2,10,-0.123456,'pending',now()-interval '2 second'),('paid',3,11,3.2,'settled',now()-interval '3 second'),('future',2,10,1000,'pending',now()+interval '1 day'),('old',3,11,2,'settled',now()-interval '90 day')")
	now := time.Now().Add(-time.Minute).Unix()
	workerTime := time.Now().Add(-4 * time.Minute).Unix()
	mode := "ok"
	logCalls := 0
	var mock *httptest.Server
	mock = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer qa-read-only" {
			t.Error("not read only")
			w.WriteHeader(403)
			return
		}
		switch r.URL.Path {
		case "/api/channel/9":
			fmt.Fprintf(w, `{"success":true,"data":{"id":9,"type":1,"name":"tokenshop-2-10","group":"ts_2_10","models":"gpt-test","status":1,"base_url":%q}}`, mock.URL)
		case "/api/channel/12":
			fmt.Fprintf(w, `{"success":true,"data":{"id":12,"type":1,"name":"tokenshop-2-12","group":"ts_2_12","models":"gpt-test","status":1,"base_url":%q}}`, mock.URL)
		case "/api/log/":
			if r.URL.Query().Get("channel") == "12" {
				if r.URL.Query().Get("page_size") != "100" {
					t.Error("worker page size")
				}
				if r.URL.Query().Get("type") == "6" {
					fmt.Fprint(w, `{"success":true,"data":{"page":1,"page_size":100,"total":0,"items":[]}}`)
					return
				}
				from, _ := strconv.ParseInt(r.URL.Query().Get("start_timestamp"), 10, 64)
				until, _ := strconv.ParseInt(r.URL.Query().Get("end_timestamp"), 10, 64)
				if workerTime < from || workerTime > until {
					fmt.Fprint(w, `{"success":true,"data":{"page":1,"page_size":100,"total":0,"items":[]}}`)
					return
				}
				fmt.Fprintf(w, `{"success":true,"data":{"page":1,"page_size":100,"total":1,"items":[{"id":99,"created_at":%d,"type":2,"channel":12,"channel_name":"tokenshop-2-12","model_name":"gpt-test","quota":5000000,"request_id":"worker-99"}]}}`, workerTime)
				return
			}
			logCalls++
			if r.URL.Query().Get("channel") != "9" || r.URL.Query().Get("type") != "2" || r.URL.Query().Get("page_size") != "30" {
				t.Error("wrong usage filter")
			}
			if mode == "denied" {
				w.WriteHeader(403)
				return
			}
			channel := 9
			if mode == "foreign" {
				channel = 999
			}
			fmt.Fprintf(w, `{"success":true,"data":{"page":1,"page_size":30,"total":1,"items":[{"id":5,"type":2,"created_at":%d,"channel":%d,"model_name":"gpt-test","quota":500000,"prompt_tokens":500,"completion_tokens":100,"request_id":"qa-order","ip":"secret-ip","content":"secret-content","other":"secret-token","username":"private-buyer"}]}}`, now, channel)
		case "/api/log/stat":
			fmt.Fprint(w, `{"success":true,"data":{"quota":500000}}`)
		case "/api/status":
			fmt.Fprint(w, `{"success":true,"data":{"quota_per_unit":500000}}`)
		default:
			t.Errorf("unexpected route %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer mock.Close()
	t.Setenv("SUB2API_URL", mock.URL)
	t.Setenv("NEW_API_URL", mock.URL)
	a := app{scoped, "https://test.example", true}
	h := a.handler()
	call := func(actor, path string, code int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/"+path, nil)
		if actor != "" {
			r.AddCookie(&http.Cookie{Name: "ts_session", Value: actor})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s %s: %d != %d: %s", actor, path, w.Code, code, w.Body.String())
		}
		return w
	}
	call("", "settlement", 401)
	call("alice", "settlement", 403)
	call("alice", "settlement/ledger", 403)
	call("alice", "settlement/resources", 403)
	call("alice", "settlement/usage?resource=10", 403)
	for _, actor := range []string{"root", "operator"} {
		var v settlementOverview
		raw := call(actor, "settlement", 200).Body.Bytes()
		if json.Unmarshal(raw, &v) != nil || v.Totals.Suppliers != 2 || v.Totals.Pending != "10.000000" || v.Totals.Settled != "5.200000" || v.Totals.Total != "15.200000" || v.Totals.Period != "13.200000" || v.Totals.ActiveResources != 1 || v.Totals.Entries != 4 || strings.Contains(string(raw), "private@example.test") {
			t.Fatalf("bad overview: %s", raw)
		}
		if len(v.Suppliers) != 2 || !v.Suppliers[1].Archived {
			t.Fatal("archive omitted")
		}
		var l settlementLedger
		if json.Unmarshal(call(actor, "settlement/ledger?state=pending&owner=2", 200).Body.Bytes(), &l) != nil || l.Total != 2 || l.Sum != "10.000000" {
			t.Fatalf("bad ledger %+v", l)
		}
		var rs usageResourceResult
		if json.Unmarshal(call(actor, "settlement/resources?owner=2", 200).Body.Bytes(), &rs) != nil || rs.Total != 1 || rs.Items[0].Channel != 9 {
			t.Fatal("bad resource mapping")
		}
	}
	call("root", "settlement/usage?resource=999", 404)
	call("root", "settlement/usage?resource=10&owner=3", 404)
	if logCalls != 0 {
		t.Fatal("unknown resource queried upstream")
	}
	body := call("root", "settlement/usage?resource=10&state=consume", 200).Body.Bytes()
	var v usageReport
	if json.Unmarshal(body, &v) != nil || len(v.Items) != 1 || v.Quota == nil || *v.Quota != 500000 || v.QuotaPerUnit == nil || *v.QuotaPerUnit != 500000 {
		t.Fatalf("bad usage %s", body)
	}
	for _, s := range []string{"secret-ip", "secret-content", "secret-token", "private-buyer"} {
		if strings.Contains(string(body), s) {
			t.Fatalf("private detail leaked %s", s)
		}
	}
	mode = "foreign"
	call("root", "settlement/usage?resource=10", 502)
	mode = "denied"
	call("root", "settlement/usage?resource=10", 502)
	call("root", "settlement?from=2020-01-01", 400)
	call("root", "settlement/ledger?state=unknown", 400)
	var entries int
	if e = scoped.QueryRow("SELECT count(*) FROM supplier_earnings").Scan(&entries); e != nil || entries != 5 {
		t.Fatal("read-only report changed ledger")
	}
	post := func(actor, body string, code int) {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/settlement/fee", strings.NewReader(body))
		req.Header.Set("Origin", a.origin)
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "ts_session", Value: actor})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("commission %s: %d %s", actor, w.Code, w.Body.String())
		}
	}
	post("alice", `{"Owner":2,"Rate":"10"}`, 403)
	post("root", `{"Owner":2,"Rate":"101"}`, 400)
	post("root", `{"Owner":2,"Rate":"10.00001"}`, 400)
	post("root", `{"Owner":2,"Rate":"10"}`, 204)
	post("operator", `{"Owner":2,"Rate":"10.0000"}`, 204)
	// 10% of a $100 billed receipt = $10 fee, $90 net. Duplicate
	// pages/retries must not alter the payable balance.
	ctx := context.Background()
	target := receiptTarget{node: node{ID: 10, Owner: 2, Channel: 9, Provider: "openai"}}
	bookedAt := time.Now().Add(-10 * time.Minute).Unix()
	// Native rc.53 task submission has a public task_id; the later adjustment
	// gets a different log request ID. Only the hashed identifier is stored.
	charge := sourceUsage{nativeUsageLog: nativeUsageLog{ID: 81, Type: 2, Channel: 9, Created: bookedAt, Quota: 50000000, Request: "order-81", Model: "gpt-test"}, Other: `{"is_task":true,"task_id":"task_0123456789abcdefghijklmnopqrstuv","root_info":{"secret":"private-metadata"}}`}
	book := func(item sourceUsage, wantErr bool) {
		t.Helper()
		tx, e := scoped.Begin()
		if e != nil {
			t.Fatal(e)
		}
		defer tx.Rollback()
		e = storeReceipt(ctx, tx, target, item, "500000")
		if (e != nil) != wantErr {
			t.Fatalf("book failed: %v", e)
		}
		if !wantErr {
			if e = tx.Commit(); e != nil {
				t.Fatal(e)
			}
		}
	}
	book(charge, false)
	book(charge, false)
	conflict := charge
	conflict.Quota++
	book(conflict, true)
	var gross, fee, net string
	if e = scoped.QueryRow("SELECT gross::text,fee::text,net::text FROM consignment_receipts WHERE native_id=81").Scan(&gross, &fee, &net); e != nil || gross != "100.000000" || fee != "10.000000" || net != "90.000000" {
		t.Fatalf("wrong amounts %s %s %s %v", gross, fee, net, e)
	}
	post("root", `{"Owner":2,"Rate":"20"}`, 204)
	// Move this revision back in the isolated test to exercise transactions
	// on both sides of the effective instant without sleeping.
	run("UPDATE supplier_commission_rates SET effective_at=now()-interval '5 minutes' WHERE owner_id=2 AND rate=20")
	fresh := charge
	fresh.ID = 82
	fresh.Request = "order-82"
	fresh.Other = ""
	fresh.Created = time.Now().Add(-3 * time.Minute).Unix()
	book(fresh, false)
	refund := charge
	refund.ID = 83
	refund.Type = 6
	refund.Request = "different-refund-request"
	refund.Other = `{"task_id":"task_0123456789abcdefghijklmnopqrstuv","pre_consumed_quota":50000000,"actual_quota":40000000}`
	refund.Created = fresh.Created
	refund.Quota = 10000000
	book(refund, false)
	book(refund, false)
	if e = scoped.QueryRow("SELECT gross::text,fee::text,net::text FROM consignment_receipts WHERE native_id=83").Scan(&gross, &fee, &net); e != nil || gross != "-20.000000" || fee != "-2.000000" || net != "-18.000000" {
		t.Fatalf("refund did not use original fee: %s %s %s %v", gross, fee, net, e)
	}
	var taskNet string
	if e = scoped.QueryRow("SELECT sum(amount)::text FROM supplier_earnings WHERE event_id IN (SELECT event_id FROM consignment_receipts WHERE native_id IN (81,83))").Scan(&taskNet); e != nil || taskNet != "72.000000" {
		t.Fatalf("expected $72 after $20 refund from the original $100 sale: %s %v", taskNet, e)
	}
	unknown := refund
	unknown.ID = 84
	unknown.Request = "unmatched-refund"
	unknown.Other = `{"task_id":"task_1123456789abcdefghijklmnopqrstuv","reason":"fixture"}`
	book(unknown, false)
	var issue string
	var event sql.NullString
	if e = scoped.QueryRow("SELECT issue,event_id FROM consignment_receipts WHERE native_id=84").Scan(&issue, &event); e != nil || issue == "" || event.Valid {
		t.Fatal("ambiguous refund should not book", e)
	}
	var total settlementOverview
	if json.Unmarshal(call("root", "settlement?owner=2", 200).Body.Bytes(), &total) != nil || total.Totals.Gross != "180.000000" || total.Totals.Fee != "28.000000" || total.Totals.Pending != "162.000000" || total.Totals.Review != 1 || total.Suppliers[0].FeeRate == nil || *total.Suppliers[0].FeeRate != "20.0000" {
		t.Fatalf("wrong combined fees and balance %+v", total)
	}
	if e = scoped.QueryRow("SELECT count(*) FROM supplier_earnings WHERE event_id LIKE 'newapi-sale:v1:%'").Scan(&entries); e != nil || entries != 3 {
		t.Fatal("duplicate or ambiguous bookkeeping")
	}
	var taskKey string
	if e = scoped.QueryRow("SELECT task_key FROM consignment_receipts WHERE native_id=81").Scan(&taskKey); e != nil || len(taskKey) != 64 {
		t.Fatal("expected only opaque task hash", e)
	}
	// Positive asynchronous quota difference must inherit the original fee too.
	adjustment := refund
	adjustment.ID = 85
	adjustment.Type = 2
	adjustment.Request = "different-adjustment-request"
	adjustment.Quota = 5000000
	adjustment.Other = `{"task_id":"task_0123456789abcdefghijklmnopqrstuv","pre_consumed_quota":40000000,"actual_quota":45000000}`
	book(adjustment, false)
	book(adjustment, false)
	if e = scoped.QueryRow("SELECT gross::text,fee::text,net::text FROM consignment_receipts WHERE native_id=85").Scan(&gross, &fee, &net); e != nil || gross != "10.000000" || fee != "1.000000" || net != "9.000000" {
		t.Fatalf("async extra debit used wrong rate %s %s %s %v", gross, fee, net, e)
	}
	if e = scoped.QueryRow("SELECT sum(amount)::text FROM supplier_earnings WHERE event_id IN (SELECT event_id FROM consignment_receipts WHERE task_key=$1)", taskKey).Scan(&net); e != nil || net != "81.000000" {
		t.Fatalf("incorrect task total %s %v", net, e)
	}

	directRefund := fresh
	directRefund.ID = 86
	directRefund.Type = 6
	directRefund.Quota = 10000000
	book(directRefund, false)
	if e = scoped.QueryRow("SELECT net::text FROM consignment_receipts WHERE native_id=86").Scan(&net); e != nil || net != "-16.000000" {
		t.Fatalf("same-request refund incorrectly reconciled: %s %v", net, e)
	}
	run("INSERT INTO supplier_resources(id,owner_id,name,group_id,status,provider,automatic,stage,channel_id,upstream_id,key_id,created_at) VALUES(12,2,'Worker QA',7,'paused','openai',true,'ready',12,19,20,now()-interval '20 minutes')")
	targetWorker := receiptTarget{node: node{ID: 12, Owner: 2, Channel: 12, Provider: "openai"}, Created: time.Now().Add(-20 * time.Minute)}
	if e = a.syncReceiptTarget(ctx, targetWorker); e != nil {
		t.Fatal("worker sync", e)
	}
	// Force an overlapping replay of the same source window.
	run("UPDATE consignment_sync SET cursor_at=now()-interval '6 minutes' WHERE resource_id=12")
	if e = a.syncReceiptTarget(ctx, targetWorker); e != nil {
		t.Fatal("worker replay", e)
	}
	if e = scoped.QueryRow("SELECT count(*),coalesce(sum(amount),0)::text FROM supplier_earnings WHERE resource_id=12").Scan(&entries, &net); e != nil || entries != 1 || net != "8.000000" {
		t.Fatalf("worker duplicate or incorrect net: %d %s %v", entries, net, e)
	}

}
