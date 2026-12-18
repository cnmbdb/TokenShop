package main

import (
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type assignment struct {
	Resource, Channel int64
	Request, Model    string
	Expires           time.Time
}

// A reservation does not send an inference request. The caller must release it
// after completion. A request ID is never reassigned, even after expiry.
func reserve(tx *sql.Tx, buyer int64, request, model string) (assignment, error) {
	var v assignment
	v.Request = request
	v.Model = model
	var valid bool
	e := tx.QueryRow(`SELECT d.resource_id,d.channel_id,d.expires,d.buyer=$2 AND d.model=$3 AND d.released IS NULL AND d.expires>now() AND p.eligible AND p.channel_id=d.channel_id AND d.model=ANY(p.models)
 FROM dispatches d LEFT JOIN pool p ON p.id=d.resource_id WHERE d.request_id=$1`, request, buyer, model).Scan(&v.Resource, &v.Channel, &v.Expires, &valid)
	if e == nil {
		if !valid {
			return v, unavailable
		}
		return v, nil
	}
	if e != sql.ErrNoRows {
		return v, e
	}
	e = tx.QueryRow(`SELECT r.id,p.channel_id FROM supplier_resources r JOIN pool p ON p.id=r.id
 WHERE p.eligible AND NOT p.busy AND p.owner_id<>$1 AND $2=ANY(p.models)
 ORDER BY r.last_selected NULLS FIRST,r.id LIMIT 1 FOR UPDATE OF r SKIP LOCKED`, buyer, model).Scan(&v.Resource, &v.Channel)
	if e != nil {
		return v, e
	}
	e = tx.QueryRow(`INSERT INTO dispatches(request_id,buyer,resource_id,model,channel_id,expires)
 VALUES($1,$2,$3,$4,$5,now()+interval '60 seconds') RETURNING expires`, request, buyer, v.Resource, model, v.Channel).Scan(&v.Expires)
	if e == nil {
		_, e = tx.Exec("UPDATE supplier_resources SET last_selected=clock_timestamp() WHERE id=$1", v.Resource)
	}
	return v, e
}
func dispatch(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	var in struct {
		Model, Request string
		Release        bool
	}
	if !decode(w, r, &in) {
		return
	}
	in.Model = strings.TrimSpace(in.Model)
	if len(in.Request) < 8 || len(in.Request) > 100 || (!in.Release && (in.Model == "" || len(in.Model) > 160)) {
		fail(w, 400, "请填写模型和请求编号")
		return
	}
	if in.Release {
		_, e := tx.Exec("UPDATE dispatches SET released=now() WHERE buyer=$1 AND request_id=$2 AND released IS NULL", u.ID, in.Request)
		done(w, tx, e)
		return
	}
	v, e := reserve(tx, u.ID, in.Request, in.Model)
	if e == unavailable {
		fail(w, 409, "请求已失效或与原派单不一致")
		return
	}
	if e == sql.ErrNoRows {
		fail(w, 409, "没有符合条件的空闲资源")
		return
	}
	if e == nil {
		e = audit(tx, u.ID, "预留算力", fmt.Sprintf("%s · #%d", in.Model, v.Resource))
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		internal(w, e)
		return
	}
	respond(w, v)
}
