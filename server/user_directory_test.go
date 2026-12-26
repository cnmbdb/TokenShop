package main

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestDirectoryPreservesCompleteSnapshot(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("test database required")
	}
	db, e := sql.Open("postgres", dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	schema := "directory_" + hex.EncodeToString(random(8))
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
	failSnapshot := false
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/user/" || r.Header.Get("Authorization") != "Bearer test-admin" || r.Header.Get("New-Api-User") != "1" {
			w.WriteHeader(403)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if failSnapshot {
			fmt.Fprint(w, `{"success":true,"data":{"page":1,"page_size":100,"total":2,"items":[{"id":2,"username":"partial","status":1}]}}`)
			return
		}
		fmt.Fprint(w, `{"success":true,"data":{"page":1,"page_size":100,"total":1,"items":[{"id":1,"username":"original","status":1,"password":"do-not-copy","access_token":"do-not-copy"}]}}`)
	}))
	defer upstream.Close()
	t.Setenv("NEW_API_URL", upstream.URL)
	t.Setenv("NEW_API_USER_ID", "1")
	t.Setenv("NEW_API_ACCESS_TOKEN", "test-admin")
	a := app{scoped, "http://127.0.0.1:5173", false}
	if e = a.syncDirectory(context.Background()); e != nil {
		t.Fatal(e)
	}
	failSnapshot = true
	if e = a.syncDirectory(context.Background()); e == nil {
		t.Fatal("partial snapshot accepted")
	}
	var n int
	var name, msg string
	if e = scoped.QueryRow("SELECT count(*),min(username) FROM newapi_directory WHERE seen").Scan(&n, &name); e != nil || n != 1 || name != "original" {
		t.Fatal("snapshot overwritten", n, name, e)
	}
	if e = scoped.QueryRow("SELECT last_error FROM newapi_directory_sync WHERE singleton AND last_success IS NOT NULL").Scan(&msg); e != nil || msg == "" {
		t.Fatal("missing failure status", e)
	}
}
func TestSharedBrowserRequiresSameHostAndOptIn(t *testing.T) {
	t.Setenv("SSO_CLIENT_ID", "tokenshop")
	t.Setenv("SSO_CLIENT_SECRET", "01234567890123456789012345678901")
	t.Setenv("SSO_REDIRECT_URI", "http://127.0.0.1:13000/oauth/tokenshop")
	a := app{nil, "http://127.0.0.1:5173", false}
	if a.sharedBrowser() {
		t.Fatal("shared cookies not opted in")
	}
	t.Setenv("SSO_SHARED_BROWSER", "1")
	if !a.sharedBrowser() {
		t.Fatal("same loopback host rejected")
	}
	t.Setenv("SSO_REDIRECT_URI", "https://new.example/oauth/tokenshop")
	a.origin = "https://shop.example"
	a.secure = true
	if a.sharedBrowser() {
		t.Fatal("cross-host cookie bridge enabled")
	}
	t.Setenv("SSO_REDIRECT_URI", "http://new.example/oauth/tokenshop")
	if ssoConfigured() {
		t.Fatal("non-loopback HTTP OAuth allowed")
	}
}
