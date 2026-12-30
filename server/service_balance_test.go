package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/lib/pq"
)

func TestServiceAllowanceDefaults(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  float64
	}{
		{"", 900}, {"900", 900}, {"0", 0}, {"42.50", 42.5}, {"-1", 0}, {"NaN", 0}, {"Inf", 0}, {"oops", 0}, {"1000001", 0},
	} {
		t.Setenv("TS_SERVICE_INITIAL_BALANCE", tc.value)
		if got := serviceInitialBalance(); got != tc.want {
			t.Fatalf("%q: %v != %v", tc.value, got, tc.want)
		}
	}
	t.Setenv("TS_SERVICE_INITIAL_BALANCE", "900")
	t.Setenv("TS_SERVICE_AUTO_REFILL", "false")
	if serviceAutoRefillEnabled() {
		t.Fatal("explicit opt out ignored")
	}
	t.Setenv("TS_SERVICE_AUTO_REFILL", "")
	if !serviceAutoRefillEnabled() {
		t.Fatal("default refill disabled")
	}
}

func TestServiceAllowanceReconcile(t *testing.T) {
	for _, tc := range []struct {
		name                                                                                          string
		balance                                                                                       float64
		active, approved, enabled, permitted, correctGroup, correctUser, correctPrice, auto, updateOK bool
		wantCalls                                                                                     int
		wantHealthy                                                                                   bool
	}{
		{"zero", 0, true, true, true, true, true, true, true, true, true, 1, true},
		{"near floor", 90, true, true, true, true, true, true, true, true, true, 1, true},
		{"enough", 100, true, true, true, true, true, true, true, true, true, 0, true},
		{"already funded", 1000, true, true, true, true, true, true, true, true, true, 0, true},
		{"paused", 0, false, true, true, true, true, true, true, true, true, 0, false},
		{"review pending", 0, true, false, true, true, true, true, true, true, true, 0, false},
		{"operator disabled", 0, true, true, false, true, true, true, true, true, true, 0, false},
		{"not synced", 0, true, true, true, false, true, true, true, true, true, 0, false},
		{"wrong group", 0, true, true, true, true, false, true, true, true, true, 0, false},
		{"wrong user", 0, true, true, true, true, true, false, true, true, true, 0, false},
		{"wrong pricing", 0, true, true, true, true, true, true, false, true, true, 0, false},
		{"refill disabled", 0, true, true, true, true, true, true, true, false, true, 0, false},
		{"write rejected", 0, true, true, true, true, true, true, true, true, false, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			balance, writes := tc.balance, 0
			t.Setenv("TS_SERVICE_INITIAL_BALANCE", "900")
			if tc.auto {
				t.Setenv("TS_SERVICE_AUTO_REFILL", "true")
			} else {
				t.Setenv("TS_SERVICE_AUTO_REFILL", "false")
			}
			sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				emit := func(data any) { _ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": data}) }
				switch r.URL.Path {
				case "/api/v1/admin/groups/5":
					name := "tokenshop-13-3"
					if !tc.correctGroup {
						name = "unrelated-group"
					}
					emit(map[string]any{"id": 5, "name": name, "platform": "anthropic", "is_exclusive": true})
				case "/api/v1/admin/users/4":
					email := "tokenshop-13-3-abcdefgh@example.invalid"
					if !tc.correctUser {
						email = "other@example.com"
					}
					emit(map[string]any{"id": 4, "email": email, "status": "active", "role": "user", "balance": balance, "allowed_groups": []int{5}, "restrict_public_groups": true})
				case "/api/v1/admin/users/4/balance":
					writes++
					var b struct {
						Operation string
						Balance   float64
					}
					if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&b) != nil || b.Operation != "set" || b.Balance != 900 {
						t.Error("unexpected balance mutation")
						w.WriteHeader(400)
						return
					}
					if !tc.updateOK {
						w.WriteHeader(500)
						return
					}
					balance = b.Balance
					emit(map[string]any{})
				default:
					t.Errorf("unexpected native request: %s", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer sub.Close()
			newAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/option/" {
					t.Error("unexpected pricing read")
					w.WriteHeader(404)
					return
				}
				value := "{\"ts_13_3\":1}"
				if !tc.correctPrice {
					value = "{\"ts_13_3\":2}"
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": []map[string]string{{"key": "GroupRatio", "value": value}}})
			}))
			defer newAPI.Close()
			t.Setenv("SUB2API_URL", sub.URL)
			t.Setenv("SUB2API_ADMIN_API_KEY", "qa")
			t.Setenv("NEW_API_URL", newAPI.URL)
			t.Setenv("NEW_API_USER_ID", "1")
			t.Setenv("NEW_API_ACCESS_TOKEN", "qa")
			n := node{ID: 3, Owner: 13, Group: 5, Provider: "anthropic", Active: tc.active, Approved: tc.approved, Enabled: tc.enabled, Models: pq.StringArray{"claude"}}
			s := saleRequirements{Service: 4, Ratio: 1, Models: "claude", Permitted: tc.permitted}
			got := n.saleHealth(context.Background(), s)
			if (got == "正常") != tc.wantHealthy || writes != tc.wantCalls {
				t.Fatalf("health=%s writes=%d, want healthy=%t writes=%d", got, writes, tc.wantHealthy, tc.wantCalls)
			}
			if tc.wantCalls == 1 && tc.updateOK {
				if balance != 900 {
					t.Fatal("not set to 900")
				}
				if n.saleHealth(context.Background(), s) != "正常" || writes != 1 {
					t.Fatal("repeated top up")
				}
			}
		})
	}
}

// Run only inside a disposable Sub2API test network, never the production service.
func TestNativeServiceAllowanceQA(t *testing.T) {
	if os.Getenv("TS_SERVICE_BALANCE_QA") != "1" {
		t.Skip("requires disposable native Sub2API")
	}
	if os.Getenv("SUB2API_URL") != "http://sub2api:8080" {
		t.Fatal("QA requires isolated Sub2API container")
	}
	t.Setenv("TS_SERVICE_INITIAL_BALANCE", "900")
	t.Setenv("TS_SERVICE_AUTO_REFILL", "true")
	ctx := context.Background()
	id := time.Now().UnixNano()
	n := node{ID: id, Owner: 13, Provider: "openai", Approved: true, Active: true, Enabled: true}
	name := fmt.Sprintf("tokenshop-%d-%d", n.Owner, n.ID)
	group, e := oauthCall(ctx, "groups", map[string]any{"name": name, "platform": n.Provider, "is_exclusive": true, "rate_multiplier": 1, "subscription_type": "standard"})
	if e != nil || group.Data.ID <= 0 {
		t.Fatalf("create QA group: %v", e)
	}
	n.Group = group.Data.ID
	user, e := oauthCall(ctx, "users", map[string]any{"balance": 0, "email": name + "-abcdefgh@example.invalid", "password": nonce(), "role": "user", "allowed_groups": []int64{n.Group}, "restrict_public_groups": true, "concurrency": 1})
	if e != nil || user.Data.ID <= 0 {
		t.Fatalf("create QA user: %v", e)
	}
	b := saleStepBinding{ID: n.ID, Owner: n.Owner, Group: n.Group, Provider: n.Provider, Service: user.Data.ID}
	before, ok := readSaleUser(ctx, b)
	if !ok || before.Balance != 0 {
		t.Fatal("initial native mapping/balance")
	}
	if !n.refillServiceBalance(ctx, user.Data.ID) {
		t.Fatal("native refill failed")
	}
	after, ok := readSaleUser(ctx, b)
	if !ok || after.Balance != 900 {
		t.Fatalf("native balance %v", after.Balance)
	}
	if !n.refillServiceBalance(ctx, user.Data.ID) {
		t.Fatal("repeat check failed")
	}
	after, ok = readSaleUser(ctx, b)
	if !ok || after.Balance != 900 {
		t.Fatal("repeat check changed allowance")
	}
	t.Log("Native Sub2API confirmed: zero to 900, repeated health check remains 900")
}
