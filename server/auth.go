package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/lib/pq"
	"golang.org/x/crypto/argon2"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

type app struct {
	db     *sql.DB
	origin string
	secure bool
}

var emailPattern = regexp.MustCompile("^[a-z0-9_+%-]+([.][a-z0-9_+%-]+)*@[a-z0-9-]+([.][a-z0-9-]+)+$")

func validPassword(s string) bool { return utf8.RuneCountInString(s) >= 12 && len(s) <= 256 }

var slots = make(chan struct{}, 4)

func derive(p string, salt []byte) []byte {
	slots <- struct{}{}
	defer func() { <-slots }()
	return argon2.IDKey([]byte(p), salt, 2, 32*1024, 1, 32)
}
func random(n int) []byte {
	b := make([]byte, n)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return b
}
func hashPassword(p string) []byte {
	s := random(16)
	return append(append([]byte{1}, s...), derive(p, s)...)
}
func matches(p string, h []byte) bool {
	if len(h) != 49 || h[0] != 1 {
		derive(p, make([]byte, 16))
		return false
	}
	return subtle.ConstantTimeCompare(h[17:], derive(p, h[1:17])) == 1
}
func digest(s string) []byte { b := sha256.Sum256([]byte(s)); return b[:] }
func token(r *http.Request) []byte {
	c, e := r.Cookie("ts_session")
	if e != nil {
		return nil
	}
	return digest(c.Value)
}
func (a *app) cookie(w http.ResponseWriter, s string) {
	age := 43200
	if s == "" {
		age = -1
	}
	http.SetCookie(w, &http.Cookie{Name: "ts_session", Path: "/", Value: s, HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteLaxMode, MaxAge: age})
}
func respond(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, n int, s string) { http.Error(w, s, n) }
func internal(w http.ResponseWriter, e error) {
	var p *pq.Error
	if errors.As(e, &p) && (p.Code == "23505" || p.Code == "23503") {
		fail(w, 409, "记录重复或仍被使用")
		return
	}
	log.Printf("database operation failed (%T)", e)
	fail(w, 500, "服务暂时不可用")
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		fail(w, 400, "请求格式错误")
		return false
	}
	return true
}
func (a *app) allow(w http.ResponseWriter, key string, limit int) bool {
	var n int
	e := a.db.QueryRow(`INSERT INTO attempts AS a VALUES($1,1,now()+interval '10 minutes')
 ON CONFLICT(subject) DO UPDATE SET n=CASE WHEN a.expires<=now() THEN 1 ELSE a.n+1 END,
 expires=CASE WHEN a.expires<=now() THEN excluded.expires ELSE a.expires END RETURNING n`, key).Scan(&n)
	if e != nil {
		internal(w, e)
		return false
	}
	if n > limit {
		fail(w, 429, "尝试过多，请稍后再试")
		return false
	}
	return true
}
func (a *app) auth(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email, Password, Code string }
	if !decode(w, r, &in) {
		return
	}
	email := normalize(in.Email)
	if email == "" || !validPassword(in.Password) {
		fail(w, 400, "请填写有效邮箱和至少 12 位密码（最多 256 字节）")
		return
	}
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	if !a.allow(w, "ip:"+ip, 100) || !a.allow(w, r.URL.Path+":"+email, 10) {
		return
	}
	if r.URL.Path == "/api/register" {
		tx, e := a.db.BeginTx(r.Context(), nil)
		if e != nil {
			internal(w, e)
			return
		}
		defer tx.Rollback()
		c, e := loadMail(tx)
		if e != nil {
			internal(w, e)
			return
		}
		verified := false
		if c.Enabled && (c.RequireRegistration || in.Code != "") {
			if !c.ready() {
				fail(w, 503, "邮件验证暂时不可用")
				return
			}
			var ok bool
			ok, e = consumeMailCode(tx, email, "register", in.Code, 0, nil)
			if !ok || e != nil {
				rejectMailCode(w, tx, e)
				return
			}
			verified = true
		}
		_, e = tx.Exec("INSERT INTO users(email,password_hash,email_verified_at) VALUES($1,$2,CASE WHEN $3 THEN now() END)", email, hashPassword(in.Password), verified)
		if e == nil {
			e = tx.Commit()
		}
		if e != nil {
			internal(w, e)
			return
		}
		w.WriteHeader(201)
		return
	}
	var id int64
	var h []byte
	query := "SELECT id,password_hash FROM users WHERE email=$1 AND enabled"
	args := []any{email}
	if federatedMode() {
		query += " AND role_id<>1 AND NOT EXISTS(SELECT 1 FROM newapi_links l WHERE l.user_id=users.id AND l.issuer=$2)"
		args = append(args, federationIssuer())
	}
	e := a.db.QueryRow(query, args...).Scan(&id, &h)
	if e != nil && e != sql.ErrNoRows {
		internal(w, e)
		return
	}
	if !matches(in.Password, h) {
		fail(w, 401, "邮箱或密码错误，或账号已停用")
		return
	}
	s := hex.EncodeToString(random(32))
	tx, e := a.db.Begin()
	if e != nil {
		internal(w, e)
		return
	}
	defer tx.Rollback()
	query = "UPDATE users SET last_login=now() WHERE id=$1 AND enabled AND password_hash=$2"
	args = []any{id, h}
	if federatedMode() {
		query += " AND role_id<>1 AND NOT EXISTS(SELECT 1 FROM newapi_links l WHERE l.user_id=users.id AND l.issuer=$3)"
		args = append(args, federationIssuer())
	}
	e = tx.QueryRow(query+" RETURNING id", args...).Scan(&id)
	if e == nil {
		_, e = tx.Exec("INSERT INTO sessions(digest,user_id,expires) VALUES($1,$2,now()+interval '12 hours')", digest(s), id)
	}
	if e == nil {
		_, e = tx.Exec("DELETE FROM sessions WHERE digest=$1 OR expires<=now()", token(r))
	}
	if e == nil {
		_, e = tx.Exec("DELETE FROM attempts WHERE subject=$1 OR expires<=now()", r.URL.Path+":"+email)
	}
	if e == nil {
		e = audit(tx, id, "登录", email)
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		internal(w, e)
		return
	}
	a.cookie(w, s)
	w.WriteHeader(204)
	a.loginMail(id, email)
}

type endpoint func(http.ResponseWriter, *http.Request, *sql.Tx, User)

func (a *app) guard(perm string, next endpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tx, e := a.db.BeginTx(r.Context(), nil)
		if e != nil {
			internal(w, e)
			return
		}
		defer tx.Rollback()
		if r.Method != "GET" {
			if _, e = tx.Exec("SELECT pg_advisory_xact_lock(729119)"); e != nil {
				internal(w, e)
				return
			}
		}
		var u User
		e = u.scan(tx.QueryRow("SELECT "+fields+accounts+" JOIN sessions s ON s.user_id=u.id WHERE s.digest=$1 AND s.expires>now() AND u.enabled", token(r)))
		if e == sql.ErrNoRows {
			fail(w, 401, "请重新登录")
			return
		}
		if e != nil {
			internal(w, e)
			return
		}
		if federatedMode() {
			var source string
			if e = tx.QueryRow("SELECT auth_source FROM sessions WHERE digest=$1", token(r)).Scan(&source); e != nil {
				fail(w, 401, "请重新登录")
				return
			}
			if source == "newapi" {
				var upstream int
				var seen, fresh bool
				var status int
				e = tx.QueryRow(`SELECT d.upstream_role,d.status,d.seen,d.updated_at>now()-interval '10 minutes'
					FROM newapi_links l JOIN newapi_directory d ON d.id=l.newapi_id
					WHERE l.user_id=$1 AND l.issuer=$2`, u.ID, federationIssuer()).Scan(&upstream, &status, &seen, &fresh)
				if e != nil || status != 1 || !seen {
					fail(w, 401, "New API 账号不可用")
					return
				}
				expected, err := federatedRole(tx, upstream)
				if err != nil {
					internal(w, err)
					return
				}
				if u.RoleID != expected || (expected != member && !fresh) {
					fail(w, 401, "New API 权限已变更或暂不可验证，请重新登录")
					return
				}
			} else {
				var linked bool
				if e = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM newapi_links WHERE user_id=$1 AND issuer=$2)", u.ID, federationIssuer()).Scan(&linked); e != nil {
					internal(w, e)
					return
				}
				if linked {
					fail(w, 401, "请使用 New API 统一登录")
					return
				}
			}
		}
		if !u.can(perm) {
			fail(w, 403, "没有操作权限")
			return
		}
		next(w, r, tx, u)
	}
}
func done(w http.ResponseWriter, tx *sql.Tx, e error) {
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		internal(w, e)
		return
	}
	w.WriteHeader(204)
}
func (a *app) password(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	if federatedMode() {
		var linked bool
		if e := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM newapi_links WHERE user_id=$1 AND issuer=$2)", u.ID, federationIssuer()).Scan(&linked); e != nil {
			internal(w, e)
			return
		}
		if u.RoleID == member || linked {
			fail(w, 403, "请在 New API 管理密码")
			return
		}
	}
	var in struct{ Current, Password string }
	if !decode(w, r, &in) {
		return
	}
	if !validPassword(in.Password) || in.Password == in.Current {
		fail(w, 400, "请使用不同的新密码，至少 12 位，最多 256 字节")
		return
	}
	if !a.allow(w, "change:"+u.Email, 10) {
		return
	}
	var h []byte
	e := tx.QueryRow("SELECT password_hash FROM users WHERE id=$1", u.ID).Scan(&h)
	if e != nil {
		internal(w, e)
		return
	}
	if !matches(in.Current, h) {
		fail(w, 400, "当前密码错误")
		return
	}
	_, e = tx.Exec("UPDATE users SET password_hash=$1 WHERE id=$2", hashPassword(in.Password), u.ID)
	if e == nil {
		_, e = tx.Exec("DELETE FROM sessions WHERE user_id=$1", u.ID)
	}
	if e == nil {
		e = audit(tx, u.ID, "修改密码", u.Email)
	}
	if e == nil {
		a.cookie(w, "")
	}
	done(w, tx, e)
}
func (a *app) handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /api/federated/config", a.federatedConfig)
	m.HandleFunc("GET /api/federated/start", a.federatedStart)
	m.HandleFunc("POST /api/federated/link", a.federatedStart)
	m.HandleFunc("GET /api/federated/callback", a.federatedCallback)
	m.HandleFunc("POST /api/federated/admin-login", a.auth)
	m.HandleFunc("POST /api/newapi-directory/link", a.guard("users.manage", a.federatedLink))
	m.HandleFunc("GET /api/extensions/newapi-navigation", a.guard("extensions.manage", a.navSettings))
	m.HandleFunc("POST /api/extensions/newapi-navigation", a.guard("extensions.manage", a.navSettings))
	m.HandleFunc("GET /api/mail/config", a.publicMail)
	m.HandleFunc("POST /api/mail/code", a.publicCode)
	m.HandleFunc("POST /api/mail/reset", a.resetMailPassword)
	m.HandleFunc("POST /api/mail/verify", a.guard("", a.verifyOwnEmail))
	m.HandleFunc("GET /api/mail/settings", a.guard("mail.manage", a.mailSettings))
	m.HandleFunc("POST /api/mail/settings", a.guard("mail.manage", a.mailSettings))
	m.HandleFunc("POST /api/mail/test", a.guard("mail.manage", a.mailTest))
	m.HandleFunc("GET /api/mail/logs", a.guard("mail.manage", a.mailLogs))
	m.HandleFunc("POST /api/login", a.auth)
	m.HandleFunc("POST /api/register", a.auth)
	m.HandleFunc("POST /api/logout", func(w http.ResponseWriter, r *http.Request) {
		if _, e := a.db.Exec("DELETE FROM sessions WHERE digest=$1", token(r)); e != nil {
			internal(w, e)
			return
		}
		a.cookie(w, "")
		w.WriteHeader(204)
	})
	m.HandleFunc("GET /api/sso/authorize", a.ssoAuthorize)
	m.HandleFunc("POST /api/sso/token", a.ssoToken)
	m.HandleFunc("GET /api/sso/userinfo", a.ssoUserinfo)
	m.HandleFunc("GET /api/newapi-directory", a.guard("users.read", a.directory))
	m.HandleFunc("POST /api/newapi-directory", a.guard("users.manage", a.refreshDirectory))
	m.HandleFunc("GET /api/sso/config", a.ssoConfig)
	m.HandleFunc("POST /api/sso/open", a.ssoOpen)
	m.HandleFunc("POST /api/user/auth/tokenshop", a.newAPIBrowserSSO)
	m.HandleFunc("GET /api/me", a.guard("", func(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
		if federatedMode() {
			var username, email string
			e := tx.QueryRow("SELECT l.newapi_id,COALESCE(d.username,''),COALESCE(d.email,'') FROM newapi_links l LEFT JOIN newapi_directory d ON d.id=l.newapi_id WHERE l.user_id=$1 AND l.issuer=$2", u.ID, federationIssuer()).Scan(&u.NewAPIID, &username, &email)
			if e != nil && !errors.Is(e, sql.ErrNoRows) {
				internal(w, e)
				return
			}
			if normalize(email) != "" {
				u.IdentityLabel = email
			} else {
				u.IdentityLabel = username
			}
		}
		respond(w, u)
	}))
	m.HandleFunc("POST /api/password", a.guard("", a.password))
	m.HandleFunc("GET /api/demo/verify", a.guard("verify.read", func(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) { preview(w, r) }))
	m.HandleFunc("GET /api/users", a.guard("users.read", listUsers))
	m.HandleFunc("POST /api/users", a.guard("users.manage", saveUser))
	m.HandleFunc("POST /api/users/native-create", a.guard("users.manage", a.createNativeMember))
	m.HandleFunc("POST /api/users/native-import", a.guard("users.manage", a.importNativeMember))
	m.HandleFunc("GET /api/users/native-delete-methods", a.guard("users.manage", a.nativeDeleteMethods))
	m.HandleFunc("POST /api/users/native-delete", a.guard("users.manage", a.deleteNativeMember))
	m.HandleFunc("GET /api/pool", a.guard("pool.manage", listPool))
	m.HandleFunc("GET /api/settlement", a.guard("settlement.read", listSettlement))
	m.HandleFunc("POST /api/settlement/fee", a.guard("settlement.manage", setSupplierFee))
	m.HandleFunc("GET /api/settlement/ledger", a.guard("settlement.read", listSettlementLedger))
	m.HandleFunc("GET /api/settlement/resources", a.guard("settlement.read", listUsageResources))
	m.HandleFunc("GET /api/settlement/usage", a.guard("settlement.read", listSettlementUsage))
	m.HandleFunc("POST /api/pool", a.guard("pool.manage", a.poolAction))
	m.HandleFunc("POST /api/pool/dispatch", a.guard("pool.manage", dispatch))
	m.HandleFunc("GET /api/provisioning", a.guard("integrations.manage", provisioning))
	m.HandleFunc("POST /api/integrations/{provider}", a.guard("integrations.manage", probeIntegration))
	m.HandleFunc("GET /api/roles", a.guard("roles.manage", listRoles))
	m.HandleFunc("POST /api/roles", a.guard("roles.manage", saveRole))
	m.HandleFunc("GET /api/cl-policy", a.guard("pool.manage", clPolicy))
	m.HandleFunc("POST /api/cl-policy", a.guard("pool.manage", clPolicy))
	m.HandleFunc("GET /api/sale-connections", a.guard("", saleConnections))
	m.HandleFunc("GET /api/sales", a.guard("", a.sales))
	m.HandleFunc("POST /api/sales", a.guard("", a.sales))
	m.HandleFunc("GET /api/sales/{id}/{step}", a.guard("", a.saleStep))
	m.HandleFunc("POST /api/sales/{id}/{step}", a.guard("", a.saleStep))
	m.HandleFunc("GET /api/center", a.guard("", a.center))
	m.HandleFunc("POST /api/center/{action}", a.guard("", a.resources))
	m.HandleFunc("GET /api/supplier", a.guard("", supplierList))
	m.HandleFunc("POST /api/supplier", a.guard("", applySupplier))
	m.HandleFunc("GET /api/suppliers", a.guard("suppliers.review", supplierList))
	m.HandleFunc("POST /api/suppliers", a.guard("suppliers.review", reviewSupplier))
	m.HandleFunc("GET /api/audit", a.guard("audit.read", history))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if strings.HasPrefix(r.URL.Path, navScriptBase) {
			a.navScriptHandler(w, r)
			return
		}
		if r.Method != "GET" && r.URL.Path != "/api/sso/token" && (r.Header.Get("Origin") != a.origin || r.Header.Get("Content-Type") != "application/json") {
			fail(w, 403, "请从配置的站点发起请求")
			return
		}
		if federatedMode() {
			switch r.URL.Path {
			case "/api/login", "/api/register", "/api/mail/code", "/api/mail/reset", "/api/mail/verify", "/api/sso/authorize", "/api/sso/token", "/api/sso/userinfo", "/api/sso/open", "/api/user/auth/tokenshop":
				fail(w, 403, "请通过 New API 统一登录与管理账号")
				return
			case "/api/federated/admin-login":
				if !localAdminEnabled() {
					http.NotFound(w, r)
					return
				}
			}
		} else if r.URL.Path == "/api/federated/admin-login" {
			http.NotFound(w, r)
			return
		}
		m.ServeHTTP(w, r)
	})
}
func main() {
	if os.Getenv("TOKSHOP_RUN_MODE") == "auth-gateway" || (len(os.Args) == 2 && os.Args[1] == "auth-gateway") {
		runAuthGateway()
		return
	}
	if mode := os.Getenv("AUTH_MODE"); mode != "" && mode != "legacy" && mode != "newapi" {
		log.Fatal("unsupported AUTH_MODE")
	}
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		log.Fatal("DATABASE_URL required")
	}
	db, e := sql.Open("postgres", url)
	if e != nil {
		log.Fatal("invalid database config")
	}
	defer db.Close()
	if e = migrate(db); e != nil {
		log.Fatal(e)
	}
	if len(os.Args) > 1 {
		if len(os.Args) != 3 || os.Args[1] != "bootstrap" {
			log.Fatal("usage: bootstrap email < password-file")
		}
		scanner := bufio.NewScanner(os.Stdin)
		if !scanner.Scan() {
			log.Fatal("password required on stdin")
		}
		if e = bootstrap(db, os.Args[2], scanner.Text()); e != nil {
			log.Fatal(e)
		}
		return
	}
	origin := os.Getenv("APP_ORIGIN")
	secure := strings.HasPrefix(origin, "https://")
	if !secure && origin != "http://127.0.0.1:5173" && origin != "http://localhost:5173" {
		log.Fatal("set APP_ORIGIN to HTTPS origin or http://127.0.0.1:5173")
	}
	a := app{db, origin, secure}
	if federatedMode() {
		if _, ok := a.federation(); !ok {
			log.Fatal("invalid New API federation configuration")
		}
		if !localAdminEnabled() {
			var bound bool
			if e = db.QueryRow("SELECT EXISTS(SELECT 1 FROM newapi_links l JOIN users u ON u.id=l.user_id WHERE l.issuer=$1 AND u.enabled AND u.role_id=2)", federationIssuer()).Scan(&bound); e != nil || !bound {
				log.Fatal("bind and verify a New API Root before disabling local emergency admin")
			}
		}

	}
	a.startNewAPIWebProxy()
	go a.directoryWorker()
	go a.mailWorker()
	go a.monitor()
	go a.saleWorker(context.Background())
	go a.receiptWorker(context.Background())
	listen := "127.0.0.1:8080"
	var handler http.Handler = a.handler()
	if os.Getenv("TOKSHOP_CONTAINER") == "1" {
		listen = ":8080"
		router := http.NewServeMux()
		router.Handle("/api/", handler)
		router.Handle("/", http.FileServer(http.Dir("/app/web")))
		handler = router
	}
	if raw := os.Getenv("APP_LEGACY_ORIGIN"); raw != "" {
		var err error
		handler, err = legacyShopHandler(handler, origin, raw)
		if err != nil {
			log.Fatal(err)
		}
	}
	s := http.Server{Addr: listen, Handler: handler, ReadTimeout: 10 * time.Second, WriteTimeout: 90 * time.Second, IdleTimeout: 60 * time.Second}
	log.Fatal(s.ListenAndServe())
}
