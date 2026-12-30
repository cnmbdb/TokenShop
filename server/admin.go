package main

import (
	"database/sql"
	"fmt"
	"github.com/lib/pq"
	"net/http"
	"strings"
	"time"
)

type Role struct {
	ID          int64
	Name        string
	Permissions pq.StringArray
	Builtin     bool
}

func listUsers(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	query := "SELECT " + fields + accounts
	args := []any{}
	if federatedMode() {
		query += " WHERE NOT EXISTS(SELECT 1 FROM newapi_links l JOIN newapi_directory d ON d.id=l.newapi_id WHERE l.user_id=u.id AND l.issuer=$1 AND NOT d.seen)"
		args = append(args, federationIssuer())
	}
	rows, e := tx.Query(query+" ORDER BY u.id DESC", args...)
	if e != nil {
		internal(w, e)
		return
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		var v User
		if e = v.scan(rows); e != nil {
			internal(w, e)
			return
		}
		out = append(out, v)
	}
	if e = rows.Err(); e != nil {
		internal(w, e)
		return
	}
	rows.Close()
	if federatedMode() {
		links, err := tx.Query("SELECT l.user_id,l.newapi_id,COALESCE(d.username,''),COALESCE(d.email,'') FROM newapi_links l LEFT JOIN newapi_directory d ON d.id=l.newapi_id WHERE l.issuer=$1", federationIssuer())
		if err != nil {
			internal(w, err)
			return
		}
		defer links.Close()
		index := make(map[int64]*User, len(out))
		for i := range out {
			index[out[i].ID] = &out[i]
		}
		for links.Next() {
			var local, upstream int64
			var username, email string
			if err = links.Scan(&local, &upstream, &username, &email); err != nil {
				internal(w, err)
				return
			}
			if v := index[local]; v != nil {
				v.NewAPIID = upstream
				v.IdentityLabel = username
				v.UpstreamEmail = email
			}
		}
		if err = links.Err(); err != nil {
			internal(w, err)
			return
		}
	}
	respond(w, out)
}
func listRoles(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	rows, e := tx.Query("SELECT id,name,permissions,builtin FROM roles ORDER BY id")
	if e != nil {
		internal(w, e)
		return
	}
	defer rows.Close()
	out := []Role{}
	for rows.Next() {
		var v Role
		if e = rows.Scan(&v.ID, &v.Name, &v.Permissions, &v.Builtin); e != nil {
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
func history(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	rows, e := tx.Query("SELECT u.email,a.action,a.detail,a.created_at FROM audit a JOIN users u ON u.id=a.actor ORDER BY a.id DESC LIMIT 100")
	if e != nil {
		internal(w, e)
		return
	}
	defer rows.Close()
	type entry struct {
		Email, Action, Detail string
		At                    time.Time
	}
	out := []entry{}
	for rows.Next() {
		var v entry
		if e = rows.Scan(&v.Email, &v.Action, &v.Detail, &v.At); e != nil {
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
func saveUser(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	var in struct {
		ID, RoleID      int64
		Email, Password string
		Enabled         *bool
		Revoke          bool
	}
	if !decode(w, r, &in) {
		return
	}
	if u.RoleID != root || in.ID == u.ID {
		fail(w, 403, "不可修改自身权限或状态")
		return
	}
	var e error
	var email, action, detail string
	if in.RoleID > 0 {
		var reserved bool
		if e = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM roles WHERE id=$1 AND name=$2 AND builtin)", in.RoleID, federatedAdminRoleName).Scan(&reserved); e != nil {
			internal(w, e)
			return
		}
		if reserved && (!federatedMode() || in.ID == 0) {
			fail(w, 403, "该角色由 New API 自动同步")
			return
		}
	}
	if in.ID == 0 {
		if federatedMode() {
			fail(w, 403, "请在 New API 创建用户，再由 TokenShop 分配业务权限")
			return
		}
		email = normalize(in.Email)
		if email == "" || !validPassword(in.Password) || in.RoleID <= 0 || in.Revoke {
			fail(w, 400, "请检查邮箱、角色及密码长度")
			return
		}
		_, e = tx.Exec("INSERT INTO users(email,password_hash,role_id) VALUES($1,$2,$3)", email, hashPassword(in.Password), in.RoleID)
		action = "创建账号"
		detail = fmt.Sprintf("%s · 角色 #%d", email, in.RoleID)
	} else {
		var old int64
		if federatedMode() {
			var archived bool
			if e = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM newapi_links l JOIN newapi_directory d ON d.id=l.newapi_id WHERE l.user_id=$1 AND l.issuer=$2 AND NOT d.seen)", in.ID, federationIssuer()).Scan(&archived); e != nil {
				internal(w, e)
				return
			}
			if archived {
				fail(w, 409, "该 New API 账号已删除，历史记录已保留")
				return
			}
		}
		e = tx.QueryRow("SELECT email,role_id FROM users WHERE id=$1", in.ID).Scan(&email, &old)
		if e == sql.ErrNoRows {
			fail(w, 404, "账号不存在")
			return
		}
		if e != nil {
			internal(w, e)
			return
		}
		switch {
		case in.Revoke:
			action = "撤销会话"
			detail = email
		case in.Enabled != nil && in.RoleID > 0:
			if federatedMode() {
				var linked bool
				if e = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM newapi_links WHERE user_id=$1 AND issuer=$2)", in.ID, federationIssuer()).Scan(&linked); e != nil {
					internal(w, e)
					return
				}
				if !linked {
					var reserved bool
					if e = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM roles WHERE id=$1 AND name=$2 AND builtin)", in.RoleID, federatedAdminRoleName).Scan(&reserved); e != nil {
						internal(w, e)
						return
					}
					if reserved {
						fail(w, 403, "该角色由 New API 自动同步")
						return
					}
				}
				if linked && in.RoleID != old {
					fail(w, 403, "统一登录账号的角色由 New API 管理")
					return
				}
			}
			_, e = tx.Exec("UPDATE users SET enabled=$1,role_id=$2 WHERE id=$3", *in.Enabled, in.RoleID, in.ID)
			action = "更新账号"
			detail = fmt.Sprintf("%s · 角色 #%d → #%d · 启用 %t", email, old, in.RoleID, *in.Enabled)
		default:
			fail(w, 400, "缺少角色或账号状态")
			return
		}
		if e == nil {
			_, e = tx.Exec("DELETE FROM sessions WHERE user_id=$1", in.ID)
		}
	}
	if e == nil {
		e = audit(tx, u.ID, action, detail)
	}
	done(w, tx, e)
}
func saveRole(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	var in struct {
		ID          int64
		Name        string
		Permissions pq.StringArray
		Delete      bool
	}
	if !decode(w, r, &in) {
		return
	}
	if u.RoleID != root || in.ID < 0 || (in.ID > 0 && in.ID <= 3) {
		fail(w, 403, "内置角色不可修改")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	var e error
	action := "保存角色"
	if in.Delete && in.ID > 0 {
		action = "删除角色"
		e = tx.QueryRow("DELETE FROM roles WHERE id=$1 AND NOT builtin RETURNING name,permissions", in.ID).Scan(&in.Name, &in.Permissions)
	} else {
		if in.Name == federatedAdminRoleName || len(in.Name) == 0 || len([]rune(in.Name)) > 32 || len(in.Permissions) == 0 || in.Delete {
			fail(w, 400, "请填写角色名并选择权限")
			return
		}
		seen := map[string]bool{}
		for _, p := range in.Permissions {
			if seen[p] || (p != "verify.read" && p != "users.read" && p != "audit.read" && p != "settlement.read") {
				fail(w, 400, "不允许授予该权限")
				return
			}
			seen[p] = true
		}
		if in.ID == 0 {
			e = tx.QueryRow("INSERT INTO roles(name,permissions) VALUES($1,$2) RETURNING id", in.Name, in.Permissions).Scan(&in.ID)
		} else {
			e = tx.QueryRow("UPDATE roles SET name=$1,permissions=$2 WHERE id=$3 AND NOT builtin RETURNING id", in.Name, in.Permissions, in.ID).Scan(&in.ID)
			if e == nil {
				_, e = tx.Exec("DELETE FROM sessions USING users WHERE users.id=sessions.user_id AND users.role_id=$1", in.ID)
			}
		}
	}
	if e == sql.ErrNoRows {
		fail(w, 404, "角色不存在")
		return
	}
	if e == nil {
		e = audit(tx, u.ID, action, fmt.Sprintf("#%d %s · %s", in.ID, in.Name, strings.Join(in.Permissions, ", ")))
	}
	done(w, tx, e)
}
