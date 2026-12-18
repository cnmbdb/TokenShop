package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type resource struct {
	ID           int64
	Name, Status string
	Created      time.Time
}
type summary struct {
	Today, Yesterday, Pending, Settled, Total string
	Enabled                                   bool
	Accounts                                  []resource
}

func groupID() int64 { n, _ := strconv.ParseInt(os.Getenv("SUB2API_OAUTH_GROUP_ID"), 10, 64); return n }
func (a *app) enabled() bool {
	return a.secure && groupID() > 0 && os.Getenv("SUB2API_URL") != "" && (os.Getenv("SUB2API_ADMIN_API_KEY") != "" || os.Getenv("SUB2API_ADMIN_JWT") != "")
}
func approved(w http.ResponseWriter, tx *sql.Tx, u User) bool {
	var ok bool
	if e := tx.QueryRow("SELECT EXISTS(SELECT FROM suppliers WHERE user_id=$1 AND status='approved')", u.ID).Scan(&ok); e != nil {
		internal(w, e)
		return false
	}
	if !ok {
		fail(w, 403, "仅限已通过审核的供应商")
	}
	return ok
}
func (a *app) center(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	if !approved(w, tx, u) {
		return
	}
	v := summary{Enabled: a.enabled(), Accounts: []resource{}}
	e := tx.QueryRow(`WITH entries AS (SELECT amount,status,(now() AT TIME ZONE 'Asia/Shanghai')::date-(earned_at AT TIME ZONE 'Asia/Shanghai')::date AS days FROM supplier_earnings WHERE owner_id=$1 AND earned_at<=now())
 SELECT coalesce(sum(amount) FILTER(WHERE days=0),0),coalesce(sum(amount) FILTER(WHERE days=1),0),
 coalesce(sum(amount) FILTER(WHERE status='pending'),0),coalesce(sum(amount) FILTER(WHERE status='settled'),0),coalesce(sum(amount),0) FROM entries`, u.ID).Scan(&v.Today, &v.Yesterday, &v.Pending, &v.Settled, &v.Total)
	if e != nil {
		internal(w, e)
		return
	}
	rows, e := tx.Query(`SELECT id,name,CASE WHEN status='pending' AND expires<=now() THEN 'expired' ELSE status END,created_at FROM supplier_resources WHERE owner_id=$1 AND status<>'cancelled' ORDER BY id DESC`, u.ID)
	if e != nil {
		internal(w, e)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var item resource
		if e = rows.Scan(&item.ID, &item.Name, &item.Status, &item.Created); e != nil {
			internal(w, e)
			return
		}
		v.Accounts = append(v.Accounts, item)
	}
	if e = rows.Err(); e != nil {
		internal(w, e)
		return
	}
	respond(w, v)
}

type oauthReply struct {
	Code *int
	Data struct {
		URL      string `json:"auth_url"`
		Session  string `json:"session_id"`
		ID       int64
		Platform string
	}
}

func oauthCall(ctx context.Context, path string, data any) (oauthReply, error) {
	var out oauthReply
	b, e := json.Marshal(data)
	if e != nil {
		return out, e
	}
	req, e := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(os.Getenv("SUB2API_URL"), "/")+"/api/v1/admin/openai/"+path, bytes.NewReader(b))
	if e != nil {
		return out, e
	}
	req.Header.Set("Content-Type", "application/json")
	if k := os.Getenv("SUB2API_ADMIN_API_KEY"); k != "" {
		req.Header.Set("x-api-key", k)
	} else {
		req.Header.Set("Authorization", "Bearer "+os.Getenv("SUB2API_ADMIN_JWT"))
	}
	client := http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Do(req)
	if e != nil {
		return out, e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out) != nil || out.Code == nil || *out.Code != 0 {
		return out, errors.New("sub2api oauth failed")
	}
	return out, nil
}
func (a *app) resources(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	if !approved(w, tx, u) {
		return
	}
	var in struct {
		ID                int64
		Name, Code, State string
	}
	if !decode(w, r, &in) {
		return
	}
	action := r.PathValue("action")
	redirect := a.origin + "/"
	if action == "start" || action == "finish" {
		if !a.enabled() {
			fail(w, 409, "尚未配置授权")
			return
		}
	}
	switch action {
	case "start":
		name := strings.TrimSpace(in.Name)
		if name == "" || len([]rune(name)) > 48 {
			fail(w, 400, "请填写 48 字以内的账号别名")
			return
		}
		if !a.allow(w, "oauth:"+u.Email, 10) {
			return
		}
		if e := tx.Commit(); e != nil {
			internal(w, e)
			return
		}
		result, e := oauthCall(r.Context(), "generate-auth-url", map[string]string{"redirect_uri": redirect})
		target, err := url.Parse(result.Data.URL)
		if e != nil || err != nil || target.Scheme != "https" || target.Host != "auth.openai.com" || target.User != nil || target.Query().Get("state") == "" || target.Query().Get("redirect_uri") != redirect || result.Data.Session == "" {
			fail(w, 502, "未获得有效授权链接，请检查 Sub2API 权限和回调设置")
			return
		}
		_, e = a.db.Exec(`INSERT INTO supplier_resources(owner_id,name,group_id,status,state_digest,session_digest,upstream_session) VALUES($1,$2,$3,'pending',$4,$5,$6)`, u.ID, name, groupID(), digest(target.Query().Get("state")), token(r), result.Data.Session)
		if e != nil {
			internal(w, e)
			return
		}
		respond(w, map[string]string{"url": target.String()})
	case "finish":
		if in.Code == "" || in.State == "" {
			fail(w, 400, "回调参数不完整")
			return
		}
		var id int64
		var session string
		e := tx.QueryRow(`SELECT id,upstream_session FROM supplier_resources WHERE owner_id=$1 AND state_digest=$2 AND session_digest=$3 AND expires>now() AND status='pending' AND group_id=$4 FOR UPDATE`, u.ID, digest(in.State), token(r), groupID()).Scan(&id, &session)
		if e == sql.ErrNoRows {
			fail(w, 409, "授权已过期、已使用或登录会话不匹配")
			return
		}
		if e == nil {
			_, e = tx.Exec("UPDATE supplier_resources SET status='checking',state_digest=NULL,session_digest=NULL,upstream_session=NULL WHERE id=$1", id)
		}
		if e == nil {
			e = audit(tx, u.ID, "提交算力授权", fmt.Sprint(id))
		}
		if e == nil {
			e = tx.Commit()
		}
		if e != nil {
			internal(w, e)
			return
		}
		result, e := oauthCall(r.Context(), "create-from-oauth", map[string]any{"code": in.Code, "state": in.State, "session_id": session, "redirect_uri": redirect, "name": fmt.Sprintf("tokenshop-%d-%d", u.ID, id), "concurrency": 1, "group_ids": []int64{groupID()}})
		if e != nil || result.Data.ID < 1 || result.Data.Platform != "openai" {
			fail(w, 502, "授权结果待核对，请联系管理员，勿重复添加")
			return
		}
		_, e = a.db.Exec("UPDATE supplier_resources SET upstream_id=$1,status='paused' WHERE id=$2", result.Data.ID, id)
		if e != nil {
			internal(w, e)
			return
		}
		w.WriteHeader(204)
	default:
		transitions := map[string][2]string{"pause": {"active", "paused"}, "enable": {"paused", "active"}, "cancel": {"pending", "cancelled"}}
		pair, ok := transitions[action]
		if !ok {
			fail(w, 404, "未知操作")
			return
		}
		res, e := tx.Exec("UPDATE supplier_resources SET status=$1,state_digest=NULL,session_digest=NULL,upstream_session=NULL WHERE owner_id=$2 AND id=$3 AND status=$4", pair[1], u.ID, in.ID, pair[0])
		if e != nil {
			internal(w, e)
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			fail(w, 409, "账号状态已变化")
			return
		}
		done(w, tx, audit(tx, u.ID, "算力账号 "+action, fmt.Sprint(in.ID)))
	}
}
