package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/mail"
	"os"
	"strings"
	"time"
)

// Providers are backend-only; adding another driver does not alter account flows.
type mailDelivery struct {
	From    string   `json:"from"`
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	Text    string   `json:"text"`
}
type mailProvider interface {
	Send(context.Context, string, mailDelivery) (id, code string, retry bool)
}
type resendProvider struct {
	key      string
	client   *http.Client
	endpoint string
}

func (p resendProvider) Send(ctx context.Context, id string, message mailDelivery) (string, string, bool) {
	body, err := json.Marshal(message)
	if err != nil {
		return "", "invalid_payload", false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", "invalid_endpoint", false
	}
	req.Header.Set("Authorization", "Bearer "+p.key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "tokenshop/"+id)
	resp, err := p.client.Do(req)
	if err != nil {
		return "", "network", true
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Sprintf("http_%d", resp.StatusCode), resp.StatusCode == 429 || resp.StatusCode == 408 || resp.StatusCode >= 500
	}
	var out struct {
		ID string `json:"id"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&out) != nil || len(out.ID) == 0 || len(out.ID) > 128 {
		return "", "invalid_response", true
	}
	return out.ID, "", false
}
func productionResend(key string) mailProvider {
	return resendProvider{key, &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, "https://api.resend.com/emails"}
}

func mailKey() []byte {
	b, e := hex.DecodeString(os.Getenv("MAIL_ENCRYPTION_KEY"))
	if e != nil || len(b) != 32 {
		return nil
	}
	return b
}
func mailCipher(key []byte) (cipher.AEAD, error) {
	b, e := aes.NewCipher(key)
	if e != nil {
		return nil, e
	}
	return cipher.NewGCM(b)
}
func sealMail(key []byte, scope string, plain []byte) ([]byte, error) {
	g, e := mailCipher(key)
	if e != nil {
		return nil, e
	}
	n := random(g.NonceSize())
	return g.Seal(n, n, plain, []byte(scope)), nil
}
func openMail(key []byte, scope string, blob []byte) ([]byte, error) {
	g, e := mailCipher(key)
	if e != nil {
		return nil, e
	}
	if len(blob) < g.NonceSize() {
		return nil, errors.New("invalid ciphertext")
	}
	return g.Open(nil, blob[:g.NonceSize()], blob[g.NonceSize():], []byte(scope))
}

type mailConfig struct {
	Enabled, RequireRegistration, LoginNotices bool
	SenderName, SenderEmail                    string
	encrypted                                  []byte
}
type mailQuery interface{ QueryRow(string, ...any) *sql.Row }

func loadMail(q mailQuery) (c mailConfig, e error) {
	e = q.QueryRow("SELECT enabled,require_registration,login_notices,sender_name,sender_email,resend_key FROM mail_settings WHERE singleton").Scan(&c.Enabled, &c.RequireRegistration, &c.LoginNotices, &c.SenderName, &c.SenderEmail, &c.encrypted)
	return
}
func validResendKey(k string) bool {
	return strings.HasPrefix(k, "re_") && len(k) >= 12 && len(k) <= 256 && !strings.ContainsAny(k, " \r\n\t")
}
func (c mailConfig) apiKey() string {
	if len(c.encrypted) > 0 {
		b, e := openMail(mailKey(), "resend-key", c.encrypted)
		if e == nil && validResendKey(string(b)) {
			return string(b)
		}
		return ""
	}
	k := os.Getenv("RESEND_API_KEY")
	if validResendKey(k) {
		return k
	}
	return ""
}
func (c mailConfig) ready() bool {
	return len(mailKey()) == 32 && normalize(c.SenderEmail) != "" && c.apiKey() != ""
}
func (c mailConfig) from() string {
	return (&mail.Address{Name: c.SenderName, Address: c.SenderEmail}).String()
}
func (a *app) publicMail(w http.ResponseWriter, r *http.Request) {
	c, e := loadMail(a.db)
	if e != nil {
		internal(w, e)
		return
	}
	respond(w, map[string]bool{"Enabled": c.Enabled && c.ready(), "RequireRegistration": c.Enabled && c.RequireRegistration})
}
func (a *app) mailSettings(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	c, e := loadMail(tx)
	if e != nil {
		internal(w, e)
		return
	}
	if r.Method == "GET" {
		source := ""
		if len(c.encrypted) > 0 {
			source = "database"
		} else if c.apiKey() != "" {
			source = "environment"
		}
		respond(w, map[string]any{"Provider": "resend", "Enabled": c.Enabled, "RequireRegistration": c.RequireRegistration, "LoginNotices": c.LoginNotices, "SenderName": c.SenderName, "SenderEmail": c.SenderEmail, "Configured": c.ready(), "KeyConfigured": c.apiKey() != "", "KeySource": source, "EncryptionReady": len(mailKey()) == 32})
		return
	}
	var in struct {
		Enabled, RequireRegistration, LoginNotices, ClearKey bool
		SenderName, SenderEmail, APIKey                      string
	}
	if !decode(w, r, &in) {
		return
	}
	c.Enabled = in.Enabled
	c.RequireRegistration = in.RequireRegistration
	c.LoginNotices = in.LoginNotices
	c.SenderName = strings.TrimSpace(in.SenderName)
	c.SenderEmail = normalize(in.SenderEmail)
	if len(c.SenderName) > 100 || strings.ContainsAny(c.SenderName, "\r\n") || c.SenderEmail == "" || in.ClearKey && in.APIKey != "" {
		fail(w, 400, "请填写有效发件人，密钥操作不可冲突")
		return
	}
	if in.ClearKey {
		c.encrypted = nil
	}
	if in.APIKey != "" {
		if len(mailKey()) != 32 || !validResendKey(in.APIKey) {
			fail(w, 400, "请配置 MAIL_ENCRYPTION_KEY 并填写有效 Resend API Key")
			return
		}
		c.encrypted, e = sealMail(mailKey(), "resend-key", []byte(in.APIKey))
		if e != nil {
			internal(w, e)
			return
		}
	}
	if c.Enabled && !c.ready() {
		fail(w, 400, "启用前请配置加密密钥、有效发件地址和 Resend API Key")
		return
	}
	_, e = tx.Exec("UPDATE mail_settings SET enabled=$1,require_registration=$2,login_notices=$3,sender_name=$4,sender_email=$5,resend_key=$6,updated_at=now() WHERE singleton", c.Enabled, c.RequireRegistration, c.LoginNotices, c.SenderName, c.SenderEmail, c.encrypted)
	if e == nil {
		e = audit(tx, u.ID, "保存邮件设置", "Resend（无密钥内容）")
	}
	done(w, tx, e)
}

type mailExec interface {
	Exec(string, ...any) (sql.Result, error)
}

func enqueueMail(q mailExec, c mailConfig, email, purpose, subject, content string, expiration time.Time) (string, error) {
	id := hex.EncodeToString(random(16))
	m := mailDelivery{c.from(), []string{email}, subject, content}
	b, e := json.Marshal(m)
	if e != nil {
		return "", e
	}
	payload, e := sealMail(mailKey(), "outbox:"+id, b)
	if e != nil {
		return "", e
	}
	_, e = q.Exec("INSERT INTO mail_outbox(id,recipient,purpose,payload,expires_at) VALUES($1,$2,$3,$4,$5)", id, email, purpose, payload, expiration)
	return id, e
}
func (a *app) mailTest(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	var in struct{ Email string }
	if !decode(w, r, &in) {
		return
	}
	email := normalize(in.Email)
	if email == "" {
		fail(w, 400, "请输入有效收件邮箱")
		return
	}
	if !a.allow(w, "mail:test:"+fmt.Sprint(u.ID), 5) {
		return
	}
	c, e := loadMail(tx)
	if e != nil {
		internal(w, e)
		return
	}
	if !c.ready() {
		fail(w, 409, "请先保存有效发件配置")
		return
	}
	id, e := enqueueMail(tx, c, email, "test", "TokenShop 邮件发送测试", "这是一封 TokenShop Resend 邮件测试。若收到此邮件，表示发送配置有效。", time.Now().Add(10*time.Minute))
	if e == nil {
		e = audit(tx, u.ID, "测试邮件", "Resend")
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		internal(w, e)
		return
	}
	respond(w, map[string]string{"ID": id, "Status": "queued"})
}
func (a *app) mailLogs(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	rows, e := tx.Query("SELECT id,recipient,purpose,status,attempts,created_at,finished_at,provider_id,error_code FROM mail_outbox ORDER BY created_at DESC LIMIT 100")
	if e != nil {
		internal(w, e)
		return
	}
	defer rows.Close()
	type entry struct {
		ID, Recipient, Purpose, Status string
		Attempts                       int
		CreatedAt                      time.Time
		FinishedAt                     *time.Time
		ProviderID, ErrorCode          string
	}
	out := []entry{}
	for rows.Next() {
		var v entry
		if e = rows.Scan(&v.ID, &v.Recipient, &v.Purpose, &v.Status, &v.Attempts, &v.CreatedAt, &v.FinishedAt, &v.ProviderID, &v.ErrorCode); e != nil {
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
func (a *app) mailTick(ctx context.Context, provider func(string) mailProvider) error {
	_, e := a.db.ExecContext(ctx, "UPDATE mail_outbox SET status='failed',payload=NULL,finished_at=now(),error_code='expired' WHERE status='queued' AND (expires_at<=now() OR (attempts>=3 AND available_at<=now()))")
	if e != nil {
		return e
	}
	c, e := loadMail(a.db)
	if e != nil {
		return e
	}
	// Disabling mail stops queued account notifications; admin test still works.
	if !c.Enabled {
		_, e = a.db.ExecContext(ctx, "UPDATE mail_outbox SET status='failed',payload=NULL,finished_at=now(),error_code='disabled' WHERE status='queued' AND purpose<>'test'")
		if e != nil {
			return e
		}
	}
	if !c.ready() {
		return nil
	}
	var id string
	var blob []byte
	var tries int
	e = a.db.QueryRowContext(ctx, `WITH next AS (SELECT id FROM mail_outbox WHERE status='queued' AND available_at<=now() AND expires_at>now() AND attempts<3 AND ($1 OR purpose='test') ORDER BY available_at FOR UPDATE SKIP LOCKED LIMIT 1)
 UPDATE mail_outbox m SET attempts=m.attempts+1,available_at=now()+interval '45 seconds' FROM next WHERE m.id=next.id RETURNING m.id,m.payload,m.attempts`, c.Enabled).Scan(&id, &blob, &tries)
	if e == sql.ErrNoRows {
		return nil
	}
	if e != nil {
		return e
	}
	plain, e := openMail(mailKey(), "outbox:"+id, blob)
	var m mailDelivery
	code := "invalid_payload"
	pid := ""
	retry := false
	if e == nil && json.Unmarshal(plain, &m) == nil {
		pid, code, retry = provider(c.apiKey()).Send(ctx, id, m)
	}
	if retry && tries < 3 {
		_, e = a.db.ExecContext(ctx, "UPDATE mail_outbox SET available_at=now()+make_interval(secs=>$3),error_code=$4 WHERE id=$1 AND attempts=$2 AND status='queued'", id, tries, 15*tries, code)
	} else {
		status := "failed"
		if code == "" && pid != "" {
			status = "accepted"
		}
		_, e = a.db.ExecContext(ctx, "UPDATE mail_outbox SET status=$3,payload=NULL,finished_at=now(),provider_id=$4,error_code=$5 WHERE id=$1 AND attempts=$2 AND status='queued'", id, tries, status, pid, code)
	}
	return e
}
func (a *app) mailWorker() {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	lastClean := time.Time{}
	for range tick.C {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		_ = a.mailTick(ctx, productionResend)
		cancel()
		if time.Since(lastClean) > time.Hour {
			_, _ = a.db.Exec("DELETE FROM mail_outbox WHERE finished_at<now()-interval '30 days'; DELETE FROM mail_challenges WHERE expires_at<now()-interval '1 day'")
			lastClean = time.Now()
		}
	}
}
func makeMailCode() (string, error) {
	n, e := rand.Int(rand.Reader, big.NewInt(1000000))
	if e != nil {
		return "", e
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}
func mailMAC(email, purpose, code string) []byte {
	h := hmac.New(sha256.New, mailKey())
	h.Write([]byte("mail-code\x00" + email + "\x00" + purpose + "\x00" + code))
	return h.Sum(nil)
}
func credentialTag(hash []byte) []byte { b := sha256.Sum256(hash); return b[:] }
func (a *app) mailLimit(w http.ResponseWriter, r *http.Request, email, purpose string) bool {
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	return a.allow(w, "mail:global", 150) && a.allow(w, "mail:ip:"+ip, 25) && a.allow(w, "mail:send:"+purpose+":"+email, 3)
}
func issueMailCode(tx *sql.Tx, c mailConfig, email, purpose string, userID any, tag []byte) (bool, error) {
	code, e := makeMailCode()
	if e != nil {
		return false, e
	}
	expires := time.Now().Add(10 * time.Minute)
	res, e := tx.Exec(`INSERT INTO mail_challenges(email,purpose,user_id,credential_tag,code_mac,expires_at)
 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(email,purpose) DO UPDATE SET user_id=excluded.user_id,credential_tag=excluded.credential_tag,code_mac=excluded.code_mac,expires_at=excluded.expires_at,created_at=now(),attempts=0,consumed=false WHERE mail_challenges.created_at<now()-interval '60 seconds'`, email, purpose, userID, tag, mailMAC(email, purpose, code), expires)
	if e != nil {
		return false, e
	}
	n, e := res.RowsAffected()
	if e != nil || n == 0 {
		return false, e
	}
	if _, e = tx.Exec("UPDATE mail_outbox SET status='failed',payload=NULL,finished_at=now(),error_code='superseded' WHERE recipient=$1 AND purpose=$2 AND status='queued'", email, purpose); e != nil {
		return false, e
	}
	subject := map[string]string{"register": "TokenShop 注册验证码", "reset": "TokenShop 密码重置验证码", "verify": "TokenShop 邮箱验证"}[purpose]
	_, e = enqueueMail(tx, c, email, purpose, subject, "您的验证码为 "+code+"，10 分钟内有效。请勿向任何人提供验证码。若非本人操作，请忽略此邮件。", expires)
	return e == nil, e
}
func (a *app) publicCode(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email, Purpose string }
	if !decode(w, r, &in) {
		return
	}
	email := normalize(in.Email)
	if email == "" || (in.Purpose != "register" && in.Purpose != "reset") {
		fail(w, 400, "请填写有效邮箱和验证码用途")
		return
	}
	if !a.mailLimit(w, r, email, in.Purpose) {
		return
	}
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
	if !c.Enabled || !c.ready() {
		fail(w, 503, "邮件服务未启用或尚未配置")
		return
	}
	var id any
	var tag []byte
	if in.Purpose == "reset" {
		var uid int64
		var h []byte
		e = tx.QueryRow("SELECT id,password_hash FROM users WHERE email=$1 AND enabled AND role_id=1 AND email_verified_at IS NOT NULL", email).Scan(&uid, &h)
		if e == sql.ErrNoRows {
			w.WriteHeader(204)
			return
		}
		if e != nil {
			internal(w, e)
			return
		}
		id = uid
		tag = credentialTag(h)
	} else {
		var exists bool
		e = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM users WHERE email=$1)", email).Scan(&exists)
		if e != nil {
			internal(w, e)
			return
		}
		if exists {
			w.WriteHeader(204)
			return
		}
	}
	_, e = issueMailCode(tx, c, email, in.Purpose, id, tag)
	done(w, tx, e)
}
func consumeMailCode(tx *sql.Tx, email, purpose, code string, userID int64, tag []byte) (bool, error) {
	if len(mailKey()) != 32 || len(code) != 6 {
		return false, nil
	}
	var mac, storedTag []byte
	var uid sql.NullInt64
	var valid bool
	e := tx.QueryRow("SELECT code_mac,user_id,credential_tag,NOT consumed AND attempts<5 AND expires_at>now() FROM mail_challenges WHERE email=$1 AND purpose=$2 FOR UPDATE", email, purpose).Scan(&mac, &uid, &storedTag, &valid)
	if e == sql.ErrNoRows {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	if !valid {
		return false, nil
	}
	ok := uid.Int64 == userID && hmac.Equal(storedTag, tag) && hmac.Equal(mac, mailMAC(email, purpose, code))
	_, e = tx.Exec("UPDATE mail_challenges SET attempts=attempts+1,consumed=$3 WHERE email=$1 AND purpose=$2", email, purpose, ok)
	return ok, e
}
func rejectMailCode(w http.ResponseWriter, tx *sql.Tx, e error) {
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		internal(w, e)
		return
	}
	fail(w, 400, "验证码无效、已过期或尝试次数过多")
}
func (a *app) resetMailPassword(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email, Code, Password string }
	if !decode(w, r, &in) {
		return
	}
	email := normalize(in.Email)
	if email == "" || !validPassword(in.Password) {
		fail(w, 400, "填写有效邮箱和至少 12 位新密码")
		return
	}
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	if !a.allow(w, "mail:reset-ip:"+ip, 50) || !a.allow(w, "mail:reset:"+email, 12) {
		return
	}
	tx, e := a.db.BeginTx(r.Context(), nil)
	if e != nil {
		internal(w, e)
		return
	}
	defer tx.Rollback()
	if _, e = tx.Exec("SELECT pg_advisory_xact_lock(729119)"); e != nil {
		internal(w, e)
		return
	}
	c, e := loadMail(tx)
	if e != nil {
		internal(w, e)
		return
	}
	if !c.Enabled || !c.ready() {
		fail(w, 503, "邮件服务不可用")
		return
	}
	var id int64
	var h []byte
	e = tx.QueryRow("SELECT id,password_hash FROM users WHERE email=$1 AND enabled AND role_id=1 AND email_verified_at IS NOT NULL FOR UPDATE", email).Scan(&id, &h)
	if e == sql.ErrNoRows {
		rejectMailCode(w, tx, nil)
		return
	}
	if e != nil {
		internal(w, e)
		return
	}
	ok, e := consumeMailCode(tx, email, "reset", in.Code, id, credentialTag(h))
	if !ok || e != nil {
		rejectMailCode(w, tx, e)
		return
	}
	_, e = tx.Exec("UPDATE users SET password_hash=$1 WHERE id=$2", hashPassword(in.Password), id)
	if e == nil {
		_, e = tx.Exec("DELETE FROM sessions WHERE user_id=$1", id)
	}
	if e == nil {
		e = audit(tx, id, "邮箱重置密码", "注销全部会话")
	}
	done(w, tx, e)
}
func (a *app) verifyOwnEmail(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	var in struct{ Current, Code string }
	if !decode(w, r, &in) {
		return
	}
	if !a.allow(w, "mail:verify:"+fmt.Sprint(u.ID), 10) {
		return
	}
	c, e := loadMail(tx)
	if e != nil {
		internal(w, e)
		return
	}
	if !c.Enabled || !c.ready() {
		fail(w, 503, "邮件服务不可用")
		return
	}
	var h []byte
	if e = tx.QueryRow("SELECT password_hash FROM users WHERE id=$1 FOR UPDATE", u.ID).Scan(&h); e != nil {
		internal(w, e)
		return
	}
	if !validPassword(in.Current) || !matches(in.Current, h) {
		fail(w, 400, "当前密码错误")
		return
	}
	if u.EmailVerified {
		w.WriteHeader(204)
		return
	}
	if in.Code == "" {
		if !a.mailLimit(w, r, u.Email, "verify") {
			return
		}
		_, e = issueMailCode(tx, c, u.Email, "verify", u.ID, credentialTag(h))
		done(w, tx, e)
		return
	}
	ok, e := consumeMailCode(tx, u.Email, "verify", in.Code, u.ID, credentialTag(h))
	if !ok || e != nil {
		rejectMailCode(w, tx, e)
		return
	}
	_, e = tx.Exec("UPDATE users SET email_verified_at=now() WHERE id=$1", u.ID)
	if e == nil {
		e = audit(tx, u.ID, "验证邮箱", u.Email)
	}
	done(w, tx, e)
}

// A notification is queued only after a successful password login and verified address.
func (a *app) loginMail(id int64, email string) {
	c, e := loadMail(a.db)
	if e != nil || !c.Enabled || !c.LoginNotices || !c.ready() {
		return
	}
	tx, e := a.db.Begin()
	if e != nil {
		return
	}
	defer tx.Rollback()
	var verified bool
	if e = tx.QueryRow("SELECT email_verified_at IS NOT NULL FROM users WHERE id=$1 AND email=$2 AND enabled", id, email).Scan(&verified); e != nil || !verified {
		return
	}
	// Debounce in DB under user-scoped lock to avoid notification flooding.
	if _, e = tx.Exec("SELECT pg_advisory_xact_lock($1,$2)", int32(729121), int32(id)); e != nil {
		return
	}
	var recent bool
	if e = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM mail_outbox WHERE recipient=$1 AND purpose='login' AND created_at>now()-interval '30 minutes')", email).Scan(&recent); e != nil || recent {
		return
	}
	_, e = enqueueMail(tx, c, email, "login", "TokenShop 登录安全提醒", "您的 TokenShop 账号刚刚通过密码登录。如果这不是您本人，请立即修改密码并退出其他会话。", time.Now().Add(10*time.Minute))
	if e == nil {
		_ = tx.Commit()
	}
}
