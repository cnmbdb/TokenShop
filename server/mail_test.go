package main

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestResendDriver(t *testing.T) {
	tries := 0
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tries++
		if r.Method != "POST" || r.URL.Path != "/emails" || r.Header.Get("Authorization") != "Bearer re_testing_only" || r.Header.Get("Idempotency-Key") != "tokenshop/unique" {
			t.Error("wrong request")
		}
		var m mailDelivery
		if json.NewDecoder(r.Body).Decode(&m) != nil || m.From != "sender@example.test" || m.To[0] != "user@example.test" || m.Text != "test body" {
			t.Error("invalid mail")
		}
		if tries == 1 {
			http.Error(w, "rate limit", 429)
			return
		}
		if tries == 3 {
			http.Error(w, "secret content", 403)
			return
		}
		w.Write([]byte(`{"id":"resend-id"}`))
	}))
	defer stub.Close()
	p := resendProvider{"re_testing_only", stub.Client(), stub.URL + "/emails"}
	m := mailDelivery{"sender@example.test", []string{"user@example.test"}, "subject", "test body"}
	if _, code, retry := p.Send(context.Background(), "unique", m); code != "http_429" || !retry {
		t.Fatal("429 not retryable")
	}
	if id, code, retry := p.Send(context.Background(), "unique", m); id != "resend-id" || code != "" || retry {
		t.Fatal("not accepted")
	}
	if _, code, retry := p.Send(context.Background(), "unique", m); code != "http_403" || retry {
		t.Fatal("authorization failure retried")
	}
}
func TestMailAccountFlows(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("test database required")
	}
	db, e := sql.Open("postgres", dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	schema := "mail_" + hex.EncodeToString(random(8))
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
	t.Setenv("MAIL_ENCRYPTION_KEY", hex.EncodeToString(random(32)))
	t.Setenv("RESEND_API_KEY", "")
	if e = bootstrap(scoped, "owner@example.test", "owner-test-pass"); e != nil {
		t.Fatal(e)
	}
	a := app{scoped, "https://shop.example", true}
	handler := a.handler()
	call := func(cookie *http.Cookie, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, "/api/"+path, strings.NewReader(body))
		r.Header.Set("Origin", a.origin)
		r.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %d != %d (%s)", path, w.Code, want, w.Body.String())
		}
		return w
	}
	login := func(email, pw string) *http.Cookie {
		t.Helper()
		return call(nil, "login", `{"Email":"`+email+`","Password":"`+pw+`"}`, 204).Result().Cookies()[0]
	}
	admin := login("owner@example.test", "owner-test-pass")
	call(nil, "register", `{"Email":"old@example.test","Password":"member-old-pass"}`, 201)
	old := login("old@example.test", "member-old-pass")
	call(old, "mail/settings", "", 403)
	call(old, "mail/logs", "", 403)
	call(old, "mail/test", `{"Email":"old@example.test"}`, 403)
	settings := `{"Enabled":true,"RequireRegistration":true,"LoginNotices":true,"SenderName":"TokenShop QA","SenderEmail":"sender@example.test","APIKey":"re_qa_only_fake_key"}`
	call(admin, "mail/settings", settings, 204)
	w := call(admin, "mail/settings", "", 200)
	if strings.Contains(w.Body.String(), "re_qa_only_fake_key") || !strings.Contains(w.Body.String(), `"Configured":true`) {
		t.Fatal("configuration disclosure or invalid config")
	}
	var ciphertext []byte
	if e = scoped.QueryRow("SELECT resend_key FROM mail_settings").Scan(&ciphertext); e != nil || strings.Contains(string(ciphertext), "re_qa_only") {
		t.Fatal("secret stored in plaintext")
	}
	call(nil, "mail/config", "", 200)
	call(nil, "register", `{"Email":"new@example.test","Password":"member-new-pass"}`, 400)
	call(nil, "mail/code", `{"Email":"new@example.test","Purpose":"register"}`, 204)
	getCode := func(email, purpose string) string {
		t.Helper()
		var id string
		var b []byte
		if e := scoped.QueryRow("SELECT id,payload FROM mail_outbox WHERE recipient=$1 AND purpose=$2 ORDER BY created_at DESC LIMIT 1", email, purpose).Scan(&id, &b); e != nil {
			t.Fatal(e)
		}
		plain, e := openMail(mailKey(), "outbox:"+id, b)
		if e != nil {
			t.Fatal(e)
		}
		var m mailDelivery
		if json.Unmarshal(plain, &m) != nil {
			t.Fatal("invalid encrypted payload")
		}
		parts := strings.Split(m.Text, " ")
		if len(parts) < 2 || len(parts[1]) < 6 {
			t.Fatal("invalid code template")
		}
		return parts[1][:6]
	}
	code := getCode("new@example.test", "register")
	call(nil, "register", `{"Email":"new@example.test","Password":"member-new-pass","Code":"`+code+`"}`, 201)
	call(nil, "register", `{"Email":"new2@example.test","Password":"member-new-pass","Code":"`+code+`"}`, 400)
	member := login("new@example.test", "member-new-pass")
	if !strings.Contains(call(member, "me", "", 200).Body.String(), `"EmailVerified":true`) {
		t.Fatal("registration did not verify email")
	}
	call(nil, "mail/code", `{"Email":"missing@example.test","Purpose":"reset"}`, 204)
	call(nil, "mail/code", `{"Email":"owner@example.test","Purpose":"reset"}`, 204)
	call(nil, "mail/code", `{"Email":"old@example.test","Purpose":"reset"}`, 204)
	var count int
	if e = scoped.QueryRow("SELECT count(*) FROM mail_outbox WHERE purpose='reset'").Scan(&count); e != nil || count != 0 {
		t.Fatal("reset sent to ineligible address")
	}
	call(old, "mail/verify", `{"Current":"member-old-pass"}`, 204)
	vc := getCode("old@example.test", "verify")
	call(old, "mail/verify", `{"Current":"member-old-pass","Code":"`+vc+`"}`, 204)
	if !strings.Contains(call(old, "me", "", 200).Body.String(), `"EmailVerified":true`) {
		t.Fatal("existing verification not persisted")
	}
	call(nil, "mail/code", `{"Email":"new@example.test","Purpose":"reset"}`, 204)
	rc := getCode("new@example.test", "reset")
	wrong := "000000"
	if rc == wrong {
		wrong = "111111"
	}
	call(nil, "mail/reset", `{"Email":"new@example.test","Code":"`+wrong+`","Password":"new-recovery-pass"}`, 400)
	call(nil, "mail/reset", `{"Email":"new@example.test","Code":"`+rc+`","Password":"new-recovery-pass"}`, 204)
	call(member, "me", "", 401)
	call(nil, "login", `{"Email":"new@example.test","Password":"member-new-pass"}`, 401)
	call(nil, "mail/reset", `{"Email":"new@example.test","Code":"`+rc+`","Password":"another-long-pass"}`, 400)
	login("new@example.test", "new-recovery-pass")
	call(admin, "mail/test", `{"Email":"test@example.test"}`, 200)
	// Drain a real queue into a mock Resend HTTP endpoint, including transient retry.
	requests := 0
	seen := map[string]bool{}
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Header.Get("Authorization") != "Bearer re_qa_only_fake_key" || !strings.HasPrefix(r.Header.Get("Idempotency-Key"), "tokenshop/") {
			t.Error("provider authentication/idempotency")
		}
		key := r.Header.Get("Idempotency-Key")
		if !seen[key] {
			seen[key] = true
			http.Error(w, "too many", 429)
			return
		}
		w.Write([]byte(`{"id":"mock-resend-id"}`))
	}))
	defer stub.Close()
	factory := func(key string) mailProvider { return resendProvider{key, stub.Client(), stub.URL} }
	for i := 0; i < 30; i++ {
		if e = a.mailTick(context.Background(), factory); e != nil {
			t.Fatal(e)
		}
		if _, e = scoped.Exec("UPDATE mail_outbox SET available_at=now() WHERE status='queued'"); e != nil {
			t.Fatal(e)
		}
	}
	if e = scoped.QueryRow("SELECT count(*) FROM mail_outbox WHERE status<>'accepted' OR payload IS NOT NULL OR attempts<>2").Scan(&count); e != nil || count != 0 || requests < 4 {
		t.Fatalf("queue drain failed %d %d %v", count, requests, e)
	}
	w = call(admin, "mail/logs", "", 200)
	if strings.Contains(w.Body.String(), "验证码") || strings.Contains(w.Body.String(), "re_qa_only") || !strings.Contains(w.Body.String(), "accepted") {
		t.Fatal("invalid safe log")
	}
	// Disable configuration; registration remains backwards compatible, no reset available.
	call(admin, "mail/settings", strings.Replace(settings, `"Enabled":true`, `"Enabled":false`, 1), 204)
	call(nil, "register", `{"Email":"disabled@example.test","Password":"member-new-pass"}`, 201)
	call(nil, "mail/code", `{"Email":"new@example.test","Purpose":"reset"}`, 503)
	// Expired messages cannot be sent.
	if _, e = scoped.Exec("INSERT INTO mail_outbox(id,recipient,purpose,expires_at) VALUES('expired','test@example.test','test',$1)", time.Now().Add(-time.Minute)); e != nil {
		t.Fatal(e)
	}
	if e = a.mailTick(context.Background(), factory); e != nil {
		t.Fatal(e)
	}
}
