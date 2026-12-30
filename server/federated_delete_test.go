package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestNativeDeleteProofAndPasswordEncryption(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	public := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	calls := 0
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer qa-only" || r.Header.Get("New-Api-User") != "1" {
			t.Error("wrong integration identity")
			w.WriteHeader(403)
			return
		}
		switch r.URL.Path {
		case "/api/user/login/encryption-key":
			if r.Header.Get("X-Security-Proof") != "" {
				t.Error("unexpected proof")
			}
			json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"enabled": true, "kid": "qa-key", "public_key": public}})
		case "/api/user/manage":
			calls++
			if r.Header.Get("X-Security-Proof") != "one-time-qa-proof" || r.Method != "POST" {
				t.Error("missing native proof")
			}
			var body map[string]any
			if json.NewDecoder(r.Body).Decode(&body) != nil || body["action"] != "delete" || body["id"] != float64(42) || len(body) != 2 {
				t.Error("unexpected delete payload")
			}
			json.NewEncoder(w).Encode(map[string]any{"success": true})
		default:
			t.Error("unexpected endpoint")
			w.WriteHeader(404)
		}
	}))
	defer mock.Close()
	t.Setenv("NEW_API_URL", mock.URL)
	t.Setenv("NEW_API_USER_ID", "1")
	t.Setenv("NEW_API_ACCESS_TOKEN", "qa-only")
	password := strings.Repeat("测试-🔐", 32)
	encrypted, kid, err := encryptedNativePassword(context.Background(), password)
	if err != nil || kid != "qa-key" || strings.Contains(encrypted, password) {
		t.Fatal("native encrypted password failed", err)
	}
	parts := strings.Split(encrypted, ".")
	if len(parts) != 4 || parts[0] != "v2" {
		t.Fatal("invalid envelope")
	}
	dec := func(s string) []byte {
		b, e := base64.StdEncoding.DecodeString(s)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	raw, err := rsa.DecryptOAEP(sha256.New(), rand.Reader, key, dec(parts[1]), []byte("password-v2"))
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	value, err := gcm.Open(nil, dec(parts[2]), dec(parts[3]), []byte("password-v2:"+kid))
	if err != nil || string(value) != password {
		t.Fatal("New API compatible envelope failed", err)
	}
	if err = newAPIRequestWithProof(context.Background(), "POST", "user/manage", map[string]any{"id": 42, "action": "delete"}, nil, "one-time-qa-proof"); err != nil || calls != 1 {
		t.Fatal("proof not delivered", err)
	}
}

func TestNativeDeleteArchivesOnlyAfterProof(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("isolated database required")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schema := fmt.Sprintf("native_delete_%x", random(8))
	if _, err = db.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	scoped, err := sql.Open("postgres", dsn+" search_path="+schema)
	if err != nil {
		t.Fatal(err)
	}
	defer scoped.Close()
	if err = migrate(scoped); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AUTH_MODE", "newapi")
	t.Setenv("AUTH_GATEWAY_ORIGIN", "https://new.example.test")
	t.Setenv("AUTH_GATEWAY_IDENTITY_ORIGIN", "https://new.example.test")
	t.Setenv("NEW_API_USER_ID", "1")
	t.Setenv("NEW_API_ACCESS_TOKEN", "qa-only")
	execute := func(query string, args ...any) {
		t.Helper()
		if _, e := scoped.Exec(query, args...); e != nil {
			t.Fatal(e)
		}
	}
	execute("INSERT INTO users(id,email,password_hash,role_id) VALUES(1,'root@example.test',$1,2),(2,'member@example.test',$1,1),(3,'other@example.test',$1,1)", []byte{1})
	for _, v := range []struct {
		id   int64
		name string
		role int
	}{{1, "root", 100}, {2, "member", 1}, {3, "other", 1}} {
		execute("INSERT INTO newapi_links(issuer,newapi_id,user_id,oauth_bound) VALUES($1,$2,$2,true)", federationIssuer(), v.id)
		execute("INSERT INTO newapi_directory(id,username,email,status,seen,upstream_role) VALUES($1,$2,'',1,true,$3)", v.id, v.name, v.role)
		execute("INSERT INTO sessions(digest,user_id,expires,auth_source) VALUES($1,$2,now()+interval '1 hour','newapi')", digest(v.name), v.id)
	}
	execute("INSERT INTO suppliers(user_id,name,description,status) VALUES(2,'member','history','approved')")
	execute("INSERT INTO supplier_resources(id,owner_id,name,group_id,status) VALUES(10,2,'historical resource',1,'active')")
	execute("INSERT INTO supplier_earnings(event_id,owner_id,resource_id,amount,status,earned_at) VALUES('delete-proof-history',2,10,8.8,'settled',now())")
	deleted := false
	deletes := 0
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer qa-only" {
			t.Error("wrong credential")
			w.WriteHeader(403)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/user/2":
			fmt.Fprint(w, `{"success":true,"data":{"id":2,"username":"member","role":1,"status":1}}`)
		case "/api/verify/methods":
			fmt.Fprint(w, `{"success":true,"data":{"scope":"admin.user.delete","methods":[{"method":"password","available":true}]}}`)
		case "/api/verify":
			var in map[string]any
			json.NewDecoder(r.Body).Decode(&in)
			if in["password"] != "qa-correct-password" {
				fmt.Fprint(w, `{"success":false}`)
				return
			}
			fmt.Fprint(w, `{"success":true,"data":{"proof_token":"qa-delete-proof","scope":"admin.user.delete","method":"password","expires_at":4102444800}}`)
		case "/api/user/manage":
			if r.Header.Get("X-Security-Proof") != "qa-delete-proof" {
				t.Error("unverified deletion")
				w.WriteHeader(403)
				return
			}
			deletes++
			deleted = true
			fmt.Fprint(w, `{"success":true}`)
		case "/api/user/search":
			if !deleted {
				t.Error("readback before verified delete")
			}
			fmt.Fprint(w, `{"success":true,"data":{"page":1,"page_size":100,"total":1,"items":[{"id":2,"username":"member","role":1,"status":1,"DeletedAt":"2026-12-30T07:00:00Z"}]}}`)
		default:
			t.Error("unexpected native request", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer mock.Close()
	t.Setenv("NEW_API_URL", mock.URL)
	a := app{scoped, "https://shop.example.test", true}
	attempt := func(user, password string) int {
		b, _ := json.Marshal(map[string]any{"NewAPIID": 2, "Username": "member", "Confirm": "member", "Method": "password", "Password": password})
		r := httptest.NewRequest("POST", a.origin+"/api/users/native-delete", strings.NewReader(string(b)))
		r.Header.Set("Origin", a.origin)
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(&http.Cookie{Name: "ts_session", Value: user})
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, r)
		return w.Code
	}
	if code := attempt("other", "qa-correct-password"); code != 403 {
		t.Fatal("member permitted", code)
	}
	if code := attempt("root", "qa-correct-password"); code != 409 || deletes != 0 {
		t.Fatal("active resource not protected", code)
	}
	execute("UPDATE supplier_resources SET status='paused' WHERE id=10")
	if code := attempt("root", "wrong"); code != 403 || deletes != 0 {
		t.Fatal("wrong proof accepted", code)
	}
	if code := attempt("root", "qa-correct-password"); code != 204 || deletes != 1 {
		t.Fatal("soft delete failed", code)
	}
	var enabled, seen bool
	var sessions int
	var amount string
	if e := scoped.QueryRow("SELECT enabled FROM users WHERE id=2").Scan(&enabled); e != nil || enabled {
		t.Fatal("account not archived", e)
	}
	if e := scoped.QueryRow("SELECT seen FROM newapi_directory WHERE id=2").Scan(&seen); e != nil || seen {
		t.Fatal("directory not archived", e)
	}
	if e := scoped.QueryRow("SELECT count(*) FROM sessions WHERE user_id=2").Scan(&sessions); e != nil || sessions != 0 {
		t.Fatal("session not revoked", e)
	}
	if e := scoped.QueryRow("SELECT amount::text FROM supplier_earnings WHERE event_id='delete-proof-history'").Scan(&amount); e != nil || amount != "8.800000" {
		t.Fatal("earnings not preserved", e)
	}
}
