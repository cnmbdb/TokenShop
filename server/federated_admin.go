package main

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

var nativeUsername = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,19}$`)

// Search native users, including archived rows, and verify exact identity rather
// than accepting the first fuzzy result. Native creation does not return an ID.
func findNativeUsername(ctx context.Context, username string) (*directoryUser, error) {
	var match *directoryUser
	total := -1
	count := 0
	for page := 1; page <= 1000; page++ {
		var result struct {
			Items       []directoryUser
			Total, Page int
			PageSize    int `json:"page_size"`
		}
		if err := newAPIRequest(ctx, "GET", fmt.Sprintf("user/search?keyword=%s&p=%d&page_size=100&sort_by=id&sort_order=asc", url.QueryEscape(username), page), nil, &result); err != nil {
			return nil, err
		}
		if total < 0 {
			total = result.Total
		}
		if total != result.Total || total < 0 || total > 100000 || result.Page != page || result.PageSize <= 0 || result.PageSize > 100 || len(result.Items) > result.PageSize {
			return nil, unavailable
		}
		for _, v := range result.Items {
			if strings.EqualFold(v.Username, username) {
				if match != nil || v.ID <= 0 {
					return nil, unavailable
				}
				copy := v
				match = &copy
			}
		}
		count += len(result.Items)
		if count == total {
			return match, nil
		}
		if count > total || len(result.Items) != result.PageSize {
			return nil, unavailable
		}
	}
	return nil, unavailable
}

// A native ordinary account is linked only by its verified immutable ID.
// Never attach to an existing local account based on username/email.
func materializeNativeMember(tx *sql.Tx, up directoryUser) (int64, error) {
	if up.ID <= 0 || up.Role != 1 || up.Status != 1 || up.DeletedAt != nil || up.DeletedAtSnake != nil {
		return 0, errors.New("not an active ordinary member")
	}
	issuer := federationIssuer()
	var id int64
	err := tx.QueryRow("SELECT user_id FROM newapi_links WHERE issuer=$1 AND newapi_id=$2", issuer, up.ID).Scan(&id)
	if err == nil {
		return 0, errors.New("already linked")
	}
	if err != sql.ErrNoRows {
		return 0, err
	}
	if email := normalize(up.Email); email != "" {
		var exists bool
		if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM users WHERE email=$1)", email).Scan(&exists); err != nil {
			return 0, err
		}
		if exists {
			return 0, errors.New("existing local email requires explicit migration")
		}
	}
	addr := fmt.Sprintf("newapi-%s-%d@sso.tokenshop.invalid", hex.EncodeToString(digest(issuer)[:6]), up.ID)
	if err = tx.QueryRow("INSERT INTO users(email,password_hash,role_id) VALUES($1,$2,1) RETURNING id", addr, hashPassword(opaque(32))).Scan(&id); err != nil {
		return 0, err
	}
	if _, err = tx.Exec("INSERT INTO newapi_links(issuer,newapi_id,user_id,oauth_bound) VALUES($1,$2,$3,true)", issuer, up.ID, id); err != nil {
		return 0, err
	}
	result, err := tx.Exec(`INSERT INTO newapi_directory(id,username,email,status,seen,upstream_role) VALUES($1,$2,$3,1,true,1)
 ON CONFLICT(id) DO UPDATE SET username=excluded.username,email=excluded.email,status=1,upstream_role=1,updated_at=now() WHERE newapi_directory.seen`, up.ID, up.Username, up.Email)
	if err != nil {
		return 0, err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return 0, errors.New("directory record archived")
	}
	return id, nil
}

func (a *app) createNativeMember(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	if !federatedMode() || u.RoleID != root {
		fail(w, 403, "仅超级管理员可创建统一登录账号")
		return
	}
	var in struct{ Username, Password, DisplayName string }
	if !decode(w, r, &in) {
		return
	}
	in.Username = strings.TrimSpace(in.Username)
	in.DisplayName = strings.TrimSpace(in.DisplayName)
	if !nativeUsername.MatchString(in.Username) || !validPassword(in.Password) || utf8.RuneCountInString(in.Password) > 128 || len([]rune(in.DisplayName)) > 20 {
		fail(w, 400, "用户名须为 1–20 位字母、数字、点、下划线或横线；密码至少 12 位、最多 128 位")
		return
	}
	// Serialize with the periodic directory snapshot so a concurrent older
	// snapshot cannot archive the just-created membership.
	if _, err := tx.ExecContext(r.Context(), "SELECT pg_advisory_xact_lock(771823,1)"); err != nil {
		internal(w, err)
		return
	}
	previous, err := findNativeUsername(r.Context(), in.Username)
	if err != nil {
		fail(w, 503, "无法核验用户名，请检查系统集成后重试")
		return
	}
	if previous != nil {
		fail(w, 409, "用户名已存在或已归档，请使用其他用户名")
		return
	}
	// Only these four native fields can ever be submitted, with role fixed at 1.
	if err = newAPIRequest(r.Context(), "POST", "user/", map[string]any{"username": in.Username, "password": in.Password, "display_name": in.DisplayName, "role": 1}, nil); err != nil {
		fail(w, 502, "创建请求未确认，请先同步用户目录核实，避免重复创建")
		return
	}
	up, err := findNativeUsername(r.Context(), in.Username)
	if err != nil || up == nil || up.Username != in.Username {
		fail(w, 502, "账号已提交创建，但同步未确认，请刷新用户目录后核实")
		return
	}
	id, err := materializeNativeMember(tx, *up)
	if err != nil {
		fail(w, 409, "账号已创建，但未能关联会员，请同步目录后核实或手动关联")
		return
	}
	done(w, tx, audit(tx, u.ID, "创建统一登录普通会员", fmt.Sprintf("New API #%d → TokenShop #%d · %s", up.ID, id, up.Username)))
}

// Recover an unlinked ordinary native user (including one created before the
// first sign-in), without merging historical accounts by matching email.
func (a *app) importNativeMember(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	if !federatedMode() || u.RoleID != root {
		fail(w, 403, "仅超级管理员可同步会员")
		return
	}
	var in struct{ NewAPIID int64 }
	if !decode(w, r, &in) {
		return
	}
	if in.NewAPIID <= 0 {
		fail(w, 400, "无效账号")
		return
	}
	if _, err := tx.ExecContext(r.Context(), "SELECT pg_advisory_xact_lock(771823,1)"); err != nil {
		internal(w, err)
		return
	}
	var up directoryUser
	if err := newAPIRequest(r.Context(), "GET", fmt.Sprintf("user/%d", in.NewAPIID), nil, &up); err != nil || up.ID != in.NewAPIID || up.Role != 1 || up.Status != 1 || up.DeletedAt != nil || up.DeletedAtSnake != nil {
		fail(w, 409, "仅能同步正常的普通用户")
		return
	}
	id, err := materializeNativeMember(tx, up)
	if err != nil {
		fail(w, 409, "无法创建会员关联；如已有原会员，请核验身份后手动关联")
		return
	}
	done(w, tx, audit(tx, u.ID, "同步统一登录普通会员", fmt.Sprintf("New API #%d → TokenShop #%d", up.ID, id)))
}
