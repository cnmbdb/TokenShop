package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNativeSaleStepViews(t *testing.T) {
	b := saleStepBinding{ID: 5, Owner: 2, Group: 11, Account: 12, Service: 13, Key: 14, Channel: 15, Provider: "openai", Enabled: true, Admitted: true, Ratio: 1.25}
	hits := map[string]int{}
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits[r.URL.Path]++
		switch r.URL.Path {
		case "/api/v1/admin/groups/11":
			fmt.Fprint(w, `{"code":0,"data":{"id":11,"name":"tokenshop-2-5","platform":"openai","description":"hello","is_exclusive":true,"status":"active","rate_multiplier":1,"subscription_type":"standard","private":"LEAK"}}`)
		case "/api/v1/admin/accounts/12":
			fmt.Fprint(w, `{"code":0,"data":{"id":12,"platform":"openai","group_ids":[11],"concurrency":10}}`)
		case "/api/v1/admin/users/13":
			fmt.Fprint(w, `{"code":0,"data":{"id":13,"role":"user","status":"active","balance":5,"concurrency":1,"allowed_groups":[11],"restrict_public_groups":true,"email":"LEAK","password":"LEAK"}}`)
		case "/api/v1/admin/users/13/api-keys":
			fmt.Fprint(w, `{"code":0,"data":{"items":[{"id":14,"user_id":13,"group_id":11,"name":"tokenshop-2-5","status":"active","key":"LEAK"},{"id":99,"user_id":13,"group_id":11,"name":"LEAK"}]}}`)
		case "/api/channel/15":
			fmt.Fprintf(w, `{"success":true,"data":{"id":15,"type":1,"name":"tokenshop-2-5","group":"ts_2_5","status":2,"models":"gpt-test","base_url":%q,"key":"LEAK"}}`, "http://"+r.Host)
		case "/api/option/":
			fmt.Fprint(w, `{"success":true,"data":[{"key":"GroupRatio","value":"{\"ts_2_5\":1.25,\"LEAK\":99}"}]}`)
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer mock.Close()
	t.Setenv("SUB2API_URL", mock.URL)
	t.Setenv("SUB2API_ADMIN_API_KEY", "admin-key")
	t.Setenv("NEW_API_URL", mock.URL)
	t.Setenv("NEW_API_USER_ID", "1")
	t.Setenv("NEW_API_ACCESS_TOKEN", "admin-token")
	for _, step := range []string{"group", "identity", "key", "channel", "price", "admission"} {
		view := nativeSaleStep(context.Background(), b, step)
		data, _ := json.Marshal(view)
		if view.State != "verified" || strings.Contains(string(data), "LEAK") || strings.Contains(string(data), mock.URL) {
			t.Fatalf("%s unsafe or unverified view: %s", step, data)
		}
	}
	bad := b
	bad.Owner = 99
	if view := nativeSaleStep(context.Background(), bad, "group"); view.State != "unverified" || view.Description != nil {
		t.Fatal("foreign group accepted", view)
	}
	if view := nativeSaleStep(context.Background(), bad, "channel"); view.State != "unverified" {
		t.Fatal("foreign channel accepted", view)
	}
	before := hits["/api/v1/admin/groups/11"]
	b.Group = 0
	if v := nativeSaleStep(context.Background(), b, "group"); v.State != "pending" || hits["/api/v1/admin/groups/11"] != before {
		t.Fatal("uncreated group called upstream")
	}
}

func TestNativeChannelModelPatch(t *testing.T) {
	var models = "old"
	calls := 0
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "PUT" && r.URL.Path == "/api/channel/":
			calls++
			var body map[string]any
			if json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 2 || body["id"] != float64(15) || body["models"] != "new,other" {
				t.Error("unexpected channel patch", body)
			}
			models = "new,other"
			fmt.Fprint(w, `{"success":true}`)
		case r.Method == "GET" && r.URL.Path == "/api/channel/15":
			fmt.Fprintf(w, `{"success":true,"data":{"id":15,"type":1,"name":"tokenshop-2-5","group":"ts_2_5","status":2,"models":%q,"base_url":%q,"key":"hidden"}}`, models, "http://"+r.Host)
		default:
			t.Error("unexpected native request")
			w.WriteHeader(404)
		}
	}))
	defer mock.Close()
	t.Setenv("SUB2API_URL", mock.URL)
	t.Setenv("NEW_API_URL", mock.URL)
	t.Setenv("NEW_API_USER_ID", "1")
	t.Setenv("NEW_API_ACCESS_TOKEN", "fake")
	n := node{ID: 5, Owner: 2, Channel: 15, Provider: "openai", Status: 1}
	if patchSaleModels(context.Background(), &n, "new,other") || calls != 0 {
		t.Fatal("active channel mutated")
	}
	n.Status = 2
	if !patchSaleModels(context.Background(), &n, "new,other") || calls != 1 {
		t.Fatal("paused channel patch failed")
	}
}
