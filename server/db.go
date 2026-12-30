package main

import (
	"database/sql"
	"embed"
	"fmt"
	"github.com/lib/pq"
	"strings"
	"time"
)

//go:embed migrations/*.sql
var migrations embed.FS

func migrate(db *sql.DB) error {
	tx, e := db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.Exec("SELECT pg_advisory_xact_lock(729118); CREATE TABLE IF NOT EXISTS schema_versions (version text PRIMARY KEY)"); e != nil {
		return e
	}
	files, e := migrations.ReadDir("migrations")
	if e != nil {
		return e
	}
	for _, f := range files {
		var done bool
		if e = tx.QueryRow("SELECT EXISTS(SELECT FROM schema_versions WHERE version=$1)", f.Name()).Scan(&done); e != nil {
			return e
		}
		if done {
			continue
		}
		body, e := migrations.ReadFile("migrations/" + f.Name())
		if e != nil {
			return e
		}
		if _, e = tx.Exec(string(body)); e != nil {
			return fmt.Errorf("%s: %w", f.Name(), e)
		}
		if _, e = tx.Exec("INSERT INTO schema_versions VALUES($1)", f.Name()); e != nil {
			return e
		}
	}
	return tx.Commit()
}

const member = 1
const root = 2

type User struct {
	ID            int64
	Email         string
	RoleID        int64
	Role          string
	Enabled       bool
	Permissions   pq.StringArray
	LastLogin     *time.Time
	EmailVerified bool
	IdentityLabel string `json:",omitempty"`
	NewAPIID      int64  `json:",omitempty"`
	UpstreamEmail string `json:",omitempty"`
}

func (u User) can(p string) bool {
	if p == "" {
		return true
	}
	for _, v := range u.Permissions {
		if v == p {
			return true
		}
	}
	return false
}

const fields = "u.id,u.email,u.role_id,r.name,u.enabled,r.permissions,u.last_login,u.email_verified_at IS NOT NULL"
const accounts = " FROM users u JOIN roles r ON r.id=u.role_id "

func (u *User) scan(row interface{ Scan(...any) error }) error {
	return row.Scan(&u.ID, &u.Email, &u.RoleID, &u.Role, &u.Enabled, &u.Permissions, &u.LastLogin, &u.EmailVerified)
}
func audit(tx *sql.Tx, id int64, action, detail string) error {
	_, e := tx.Exec("INSERT INTO audit(actor,action,detail) VALUES($1,$2,$3)", id, action, detail)
	return e
}
func bootstrap(db *sql.DB, email, password string) error {
	email = normalize(email)
	if email == "" || !validPassword(password) {
		return fmt.Errorf("invalid email or password length")
	}
	tx, e := db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.Exec("SELECT pg_advisory_xact_lock(729119)"); e != nil {
		return e
	}
	var id int64
	e = tx.QueryRow("INSERT INTO users(email,password_hash,role_id) SELECT $1,$2,2 WHERE NOT EXISTS(SELECT FROM users WHERE role_id=2) RETURNING id", email, hashPassword(password)).Scan(&id)
	if e != nil {
		return fmt.Errorf("bootstrap refused: check database, existing root or duplicate email")
	}
	if e = audit(tx, id, "初始化超级管理员", email); e != nil {
		return e
	}
	return tx.Commit()
}
func normalize(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) > 254 || !emailPattern.MatchString(s) {
		return ""
	}
	return s
}
