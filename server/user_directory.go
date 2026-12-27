package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/lib/pq"
	"net/http"
	"time"
)

// Only identity metadata and the official role are retained. Passwords, tokens and balances
// are deliberately excluded from the synchronized directory.
type directoryUser struct {
	ID           int64
	Username     string
	Email        string
	Status       int
	Role         int
	LinkedUserID *int64
	// New API's Unscoped user list includes GORM soft-deleted rows. Its native
	// JSON field is DeletedAt; accept the snake_case spelling as well.
	DeletedAt      *time.Time `json:"DeletedAt,omitempty"`
	DeletedAtSnake *time.Time `json:"deleted_at,omitempty"`
}
type directoryResult struct {
	Users       []directoryUser
	LastSuccess *time.Time
	LastAttempt *time.Time
	Error       string
}

func (a *app) syncDirectory(ctx context.Context) error {
	err := a.syncDirectorySnapshot(ctx)
	if err != nil {
		message := "同步中断，上次成功的数据已保留"
		switch {
		case errors.Is(err, errNewConfig):
			message = "请配置 New API 管理员 ID、访问令牌和地址"
		case errors.Is(err, errNewAuth):
			message = "New API 管理令牌失效或权限不足"
		}
		// The failed fetch may have exhausted its context; record the failure using a
		// separate bounded database operation without replacing the snapshot.
		recordCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, _ = a.db.ExecContext(recordCtx, "UPDATE newapi_directory_sync SET last_attempt=now(),last_error=$1 WHERE singleton", message)
	}
	return err
}
func (a *app) syncDirectorySnapshot(ctx context.Context) error {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(771823,1)"); err != nil {
		return err
	}
	seen := map[int64]bool{}
	active := make([]int64, 0)
	expected := -1
	for page := 1; page <= 1000; page++ {
		var data struct {
			Items    []directoryUser
			Total    int
			Page     int
			PageSize int `json:"page_size"`
		}
		if err = newAPIRequest(ctx, "GET", fmt.Sprintf("user/?p=%d&page_size=100&sort_by=id&sort_order=asc", page), nil, &data); err != nil {
			return err
		}
		if expected < 0 {
			expected = data.Total
		}
		if data.Total != expected || data.Total < 0 || data.Total > 100000 || data.Page != page || data.PageSize <= 0 || data.PageSize > 100 || len(data.Items) > data.PageSize {
			return unavailable
		}
		for _, u := range data.Items {
			if u.ID <= 0 || seen[u.ID] {
				return unavailable
			}
			seen[u.ID] = true
			live := u.DeletedAt == nil && u.DeletedAtSnake == nil
			if live {
				active = append(active, u.ID)
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO newapi_directory(id,username,email,status,seen,upstream_role) VALUES($1,$2,$3,$4,$6,$5)
 ON CONFLICT(id) DO UPDATE SET username=excluded.username,email=excluded.email,status=excluded.status,seen=excluded.seen,upstream_role=excluded.upstream_role,updated_at=now()
 WHERE newapi_directory.updated_at <= transaction_timestamp() OR NOT excluded.seen`, u.ID, u.Username, u.Email, u.Status, u.Role, live); err != nil {
				return err
			}
		}
		if len(seen) == expected {
			// Count all returned records for pagination, but only non-deleted rows
			// belong to the active directory. Avoid marking a just-verified account
			// that was created after this snapshot started as absent.
			if _, err = tx.ExecContext(ctx, "UPDATE newapi_directory SET seen=false WHERE NOT(id=ANY($1)) AND updated_at<=transaction_timestamp()", pq.Array(active)); err != nil {
				return err
			}
			if federatedMode() {
				// A manually linked account may not have a directory row yet.
				if _, err = tx.ExecContext(ctx, `INSERT INTO newapi_directory(id,username,email,status,seen)
					SELECT l.newapi_id,'','',2,false FROM newapi_links l
					WHERE l.issuer=$1 AND l.created_at<=transaction_timestamp() AND NOT(l.newapi_id=ANY($2))
					ON CONFLICT(id) DO NOTHING`, federationIssuer(), pq.Array(active)); err != nil {
					return err
				}
				// Archive linked identities without deleting user, supplier, ledger
				// or audit rows. Revocation applies to every session source.
				if _, err = tx.ExecContext(ctx, `UPDATE users u SET enabled=false FROM newapi_links l,newapi_directory d
					WHERE l.user_id=u.id AND l.issuer=$1 AND l.newapi_id=d.id AND NOT d.seen AND u.enabled`, federationIssuer()); err != nil {
					return err
				}
				if _, err = tx.ExecContext(ctx, `DELETE FROM sessions s USING newapi_links l,newapi_directory d
					WHERE s.user_id=l.user_id AND l.issuer=$1 AND l.newapi_id=d.id AND NOT d.seen`, federationIssuer()); err != nil {
					return err
				}
				if _, err = tx.ExecContext(ctx, `DELETE FROM sessions s USING users u,newapi_links l,newapi_directory d,roles r
					WHERE s.user_id=u.id AND s.auth_source='newapi' AND l.user_id=u.id AND l.issuer=$1 AND l.newapi_id=d.id AND r.id=u.role_id
					AND (NOT d.seen OR d.status<>1 OR NOT (
						(d.upstream_role=100 AND u.role_id=2) OR
						(d.upstream_role=10 AND r.builtin AND r.name=$2) OR
						(d.upstream_role NOT IN(10,100) AND u.role_id=1)))`, federationIssuer(), federatedAdminRoleName); err != nil {
					return err
				}
			}
			if _, err = tx.ExecContext(ctx, "UPDATE newapi_directory_sync SET last_success=now(),last_attempt=now(),last_error='' WHERE singleton"); err != nil {
				return err
			}
			return tx.Commit()
		}
		if len(data.Items) != data.PageSize || len(seen) > expected {
			return unavailable
		}
	}
	return unavailable
}
func (a *app) directory(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	out := directoryResult{Users: []directoryUser{}}
	if err := tx.QueryRow("SELECT last_success,last_attempt,last_error FROM newapi_directory_sync WHERE singleton").Scan(&out.LastSuccess, &out.LastAttempt, &out.Error); err != nil {
		internal(w, err)
		return
	}
	rows, err := tx.Query("SELECT d.id,d.username,d.email,d.status,d.upstream_role,l.user_id FROM newapi_directory d LEFT JOIN newapi_links l ON l.newapi_id=d.id AND l.issuer=$1 WHERE d.seen ORDER BY d.id LIMIT 100000", directoryIssuer())
	if err != nil {
		internal(w, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var v directoryUser
		if err = rows.Scan(&v.ID, &v.Username, &v.Email, &v.Status, &v.Role, &v.LinkedUserID); err != nil {
			internal(w, err)
			return
		}
		out.Users = append(out.Users, v)
	}
	if err = rows.Err(); err != nil {
		internal(w, err)
		return
	}
	respond(w, out)
}
func (a *app) refreshDirectory(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	if err := a.syncDirectory(ctx); err != nil {
		fail(w, 503, "New API 同步失败，上次成功的数据已保留")
		return
	}
	w.WriteHeader(204)
}
func (a *app) directoryWorker() {
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		_ = a.syncDirectory(ctx)
		cancel()
		time.Sleep(5 * time.Minute)
	}
}
