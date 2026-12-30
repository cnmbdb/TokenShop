package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFindNativeUsername(t *testing.T) {
	var items []directoryUser
	native := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/user/search" || r.URL.Query().Get("keyword") != "qa_member" || r.Header.Get("New-Api-User") != "7" || r.Header.Get("Authorization") != "Bearer qa-only" {
			t.Error("unexpected native search request")
			w.WriteHeader(403)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"page": 1, "page_size": 100, "total": len(items), "items": items}})
	}))
	defer native.Close()
	t.Setenv("NEW_API_URL", native.URL)
	t.Setenv("NEW_API_USER_ID", "7")
	t.Setenv("NEW_API_ACCESS_TOKEN", "qa-only")
	items = []directoryUser{{ID: 3, Username: "qa_member_other", Role: 1, Status: 1}, {ID: 4, Username: "qa_member", Role: 1, Status: 1}}
	got, err := findNativeUsername(context.Background(), "qa_member")
	if err != nil || got == nil || got.ID != 4 {
		t.Fatalf("exact identity not found: %v", err)
	}
	items = items[:1]
	got, err = findNativeUsername(context.Background(), "qa_member")
	if err != nil || got != nil {
		t.Fatal("fuzzy result accepted")
	}
	items = append(items, directoryUser{ID: 4, Username: "qa_member"}, directoryUser{ID: 5, Username: "QA_MEMBER"})
	if _, err = findNativeUsername(context.Background(), "qa_member"); err == nil {
		t.Fatal("ambiguous identity accepted")
	}
}
