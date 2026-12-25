package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestSalePrice(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("test PostgreSQL required")
	}
	db, e := sql.Open("postgres", dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	tx, e := db.Begin()
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	prices := `{"default":1,"vip":0.75,"ts_7_8":2}`
	writes := 0
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/option/" || r.Header.Get("New-Api-User") != "1" || r.Header.Get("Authorization") != "Bearer test" {
			t.Error("bad New API request")
		}
		if r.Method == "PUT" {
			var data struct{ Key, Value string }
			if json.NewDecoder(r.Body).Decode(&data) != nil || data.Key != "GroupRatio" {
				t.Error("bad option")
			}
			writes++
			prices = data.Value
			w.Write([]byte(`{"success":true}`))
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"success": true, "data": []any{map[string]string{"key": "GroupRatio", "value": prices}}})
	}))
	defer remote.Close()
	t.Setenv("NEW_API_URL", remote.URL)
	t.Setenv("NEW_API_USER_ID", "1")
	t.Setenv("NEW_API_ACCESS_TOKEN", "test")
	for _, v := range []float64{1.25, 1.25, 0.8} {
		if e := setSalePrice(context.Background(), tx, 2, 8, v); e != nil {
			t.Fatal(e)
		}
	}
	var table map[string]float64
	if json.Unmarshal([]byte(prices), &table) != nil || table["ts_2_8"] != 0.8 || table["ts_7_8"] != 2 || table["vip"] != 0.75 || writes != 2 {
		t.Fatal("pricing isolation or idempotency failure")
	}
}
