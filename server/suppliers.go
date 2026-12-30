package main

import (
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type supplier struct {
	ID, Revision                             int64
	Name, Email, Description, Status, Reason string
	Updated                                  time.Time
}

func supplierList(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	query := "SELECT s.user_id,s.revision,s.name,u.email,s.description,s.status,s.reason,s.updated_at FROM suppliers s JOIN users u ON u.id=s.user_id"
	args := []any{}
	if r.URL.Path == "/api/supplier" {
		query += " WHERE s.user_id=$1"
		args = append(args, u.ID)
	} else if federatedMode() {
		query += " WHERE NOT EXISTS(SELECT 1 FROM newapi_links l JOIN newapi_directory d ON d.id=l.newapi_id WHERE l.user_id=s.user_id AND l.issuer=$1 AND NOT d.seen)"
		args = append(args, federationIssuer())
	}
	rows, e := tx.Query(query+" ORDER BY (s.status='pending') DESC,s.updated_at DESC", args...)
	if e != nil {
		internal(w, e)
		return
	}
	defer rows.Close()
	out := []supplier{}
	for rows.Next() {
		var s supplier
		if e = rows.Scan(&s.ID, &s.Revision, &s.Name, &s.Email, &s.Description, &s.Status, &s.Reason, &s.Updated); e != nil {
			internal(w, e)
			return
		}
		out = append(out, s)
	}
	if e = rows.Err(); e != nil {
		internal(w, e)
		return
	}
	respond(w, out)
}
func supplierChange(w http.ResponseWriter, tx *sql.Tx, u User, id int64, result sql.Result, e error) {
	if e != nil {
		internal(w, e)
		return
	}
	n, e := result.RowsAffected()
	if e != nil {
		internal(w, e)
		return
	}
	if n != 1 {
		fail(w, 409, "状态已变化或此操作不适用，请刷新")
		return
	}
	var status string
	e = tx.QueryRow("INSERT INTO supplier_history SELECT user_id,revision,$1,to_jsonb(s),now() FROM suppliers s WHERE user_id=$2 RETURNING snapshot->>'status'", u.ID, id).Scan(&status)
	if e == nil {
		e = audit(tx, u.ID, "供应商状态更新", fmt.Sprintf("会员 #%d · %s", id, status))
	}
	done(w, tx, e)
}
func applySupplier(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	var v struct {
		Name, Description string
		Revision          int64
	}
	if !decode(w, r, &v) {
		return
	}
	v.Name = strings.TrimSpace(v.Name)
	v.Description = strings.TrimSpace(v.Description)
	if v.Name == "" || len([]rune(v.Name)) > 48 || v.Description == "" || len([]rune(v.Description)) > 500 {
		fail(w, 400, "请填写名称（最多 48 字）和供应说明（最多 500 字）")
		return
	}
	var res sql.Result
	var e error
	if v.Revision == 0 {
		res, e = tx.Exec("INSERT INTO suppliers(user_id,name,description,status) VALUES($1,$2,$3,'pending') ON CONFLICT DO NOTHING", u.ID, v.Name, v.Description)
	} else {
		res, e = tx.Exec("UPDATE suppliers SET name=$2,description=$3,status='pending',reason='',revision=revision+1,updated_at=now() WHERE user_id=$1 AND revision=$4 AND status='rejected'", u.ID, v.Name, v.Description, v.Revision)
	}
	supplierChange(w, tx, u, u.ID, res, e)
}
func reviewSupplier(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	var v struct {
		ID, Revision      int64
		Status, Reason    string
		Name, Description string
	}
	if !decode(w, r, &v) {
		return
	}
	if v.ID == u.ID {
		fail(w, 403, "不能审核自己的申请")
		return
	}
	// Account management can approve a member who has not yet applied.
	// Never review one's own account or an inactive/privileged/archived identity.
	if v.Revision == 0 {
		if v.Status != "approved" || v.ID <= 0 {
			fail(w, 400, "仅可直接开通未申请的普通会员")
			return
		}
		v.Name = strings.TrimSpace(v.Name)
		v.Description = strings.TrimSpace(v.Description)
		if v.Name == "" || len([]rune(v.Name)) > 48 || v.Description == "" || len([]rune(v.Description)) > 500 || len([]rune(v.Reason)) > 300 {
			fail(w, 400, "请填写供应商名称、说明及有效审核反馈")
			return
		}
		query := `INSERT INTO suppliers(user_id,name,description,status,reason)
   SELECT id,$2,$3,'approved',$4 FROM users WHERE id=$1 AND role_id=1 AND enabled`
		args := []any{v.ID, v.Name, v.Description, strings.TrimSpace(v.Reason)}
		if federatedMode() {
			query += ` AND EXISTS(SELECT 1 FROM newapi_links l JOIN newapi_directory d ON d.id=l.newapi_id WHERE l.user_id=users.id AND l.issuer=$5 AND d.seen AND d.status=1 AND d.upstream_role=1)`
			args = append(args, federationIssuer())
		}
		query += " ON CONFLICT DO NOTHING"
		res, e := tx.Exec(query, args...)
		supplierChange(w, tx, u, v.ID, res, e)
		return
	}
	v.Reason = strings.TrimSpace(v.Reason)
	if len([]rune(v.Reason)) > 300 || ((v.Status == "rejected" || v.Status == "suspended") && v.Reason == "") {
		fail(w, 400, "驳回或暂停时请填写原因，最多 300 字")
		return
	}
	query := `UPDATE suppliers SET status=$3,reason=$4,revision=revision+1,updated_at=now()
 WHERE user_id=$1 AND revision=$2 AND ((status='pending' AND $3 IN ('approved','rejected'))
 OR (status='approved' AND $3='suspended') OR (status IN ('suspended','rejected') AND $3='approved'))`
	args := []any{v.ID, v.Revision, v.Status, v.Reason}
	if federatedMode() {
		query += " AND NOT EXISTS(SELECT 1 FROM newapi_links l JOIN newapi_directory d ON d.id=l.newapi_id WHERE l.user_id=suppliers.user_id AND l.issuer=$5 AND NOT d.seen)"
		args = append(args, federationIssuer())
	}
	res, e := tx.Exec(query, args...)
	supplierChange(w, tx, u, v.ID, res, e)
}
