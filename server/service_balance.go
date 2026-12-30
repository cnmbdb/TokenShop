package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
)

const defaultServiceBalance = 900.0

// An unset value defaults to the platform's internal service allowance. An
// explicit zero or invalid value fails closed, preserving the manual workflow.
func serviceInitialBalance() float64 {
	raw := strings.TrimSpace(os.Getenv("TS_SERVICE_INITIAL_BALANCE"))
	if raw == "" {
		return defaultServiceBalance
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || !(value > 0 && value <= 1000000) {
		return 0
	}
	return value
}

func serviceAutoRefillEnabled() bool {
	raw := strings.TrimSpace(os.Getenv("TS_SERVICE_AUTO_REFILL"))
	return serviceInitialBalance() > 0 && (raw == "" || strings.EqualFold(raw, "true"))
}

func (v node) refillServiceBalance(ctx context.Context, userID int64) bool {
	if !serviceAutoRefillEnabled() || !v.Active || !v.Approved || !v.Enabled || userID <= 0 || v.Group <= 0 {
		return false
	}
	target := serviceInitialBalance()
	b := saleStepBinding{ID: v.ID, Owner: v.Owner, Group: v.Group, Provider: v.Provider, Service: userID}
	// Only an actual dedicated internal identity created for this resource
	// qualifies. Do not grant balances to arbitrary Sub2API users.
	valid := func(u saleNativeUser) bool {
		prefix := stepName(b) + "-"
		email := u.Email
		if !strings.HasPrefix(email, prefix) || !strings.HasSuffix(email, "@example.invalid") {
			return false
		}
		suffix := strings.TrimSuffix(strings.TrimPrefix(email, prefix), "@example.invalid")
		return len(suffix) == 8 && u.Status == "active"
	}
	u, ok := readSaleUser(ctx, b)
	if !ok || !valid(u) {
		return false
	}
	if u.Balance > target/10 {
		return true
	}
	// The resource advisory lock serializes monitor and manual checks. A set
	// operation is deliberately used instead of "add" to prevent double grants
	// if a previous upstream response was lost.
	var reply struct{ Code *int }
	if err := adminPost(ctx, fmt.Sprintf("users/%d/balance", userID), map[string]any{
		"operation": "set", "balance": target, "notes": "TokenShop automatic dedicated service allowance",
	}, &reply, &reply.Code); err != nil {
		log.Printf("resource %d internal service allowance update failed", v.ID)
		return false
	}
	got, ok := readSaleUser(ctx, b)
	if !ok || !valid(got) || !(got.Balance > target/10) {
		log.Printf("resource %d internal service allowance readback failed", v.ID)
		return false
	}
	log.Printf("resource %d internal service allowance replenished (service user %d)", v.ID, userID)
	return true
}
