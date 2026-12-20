package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"testing"
)

// Local-only opt-in test. Creates disposable accounts with dummy keys and
// deletes them after checking the unique owner-prefixed name.
func TestLocalSub2API(t *testing.T) {
	if os.Getenv("TS_TEST_LOCAL_SUB_JWT") == "" {
		t.Skip("requires a local Sub2API test instance")
	}
	testIdentity(t, true)
}
func checkSub2API(t *testing.T, db *sql.DB, call func(string, string) (int, string)) {
	t.Setenv("SUB2API_URL", "http://sub2api:8080")
	t.Setenv("SUB2API_ADMIN_JWT", os.Getenv("TS_TEST_LOCAL_SUB_JWT"))
	t.Setenv("SUB2API_ADMIN_API_KEY", "")
	t.Setenv("TS_AUTO_PROVISION", "false")
	t.Setenv("SUB2API_OAUTH_GROUP_ID", "2")
	for _, p := range []string{"openai", "anthropic", "gemini", "grok", "antigravity"} {
		data, _ := json.Marshal(map[string]string{"Name": "test-" + p, "Provider": p})
		status, body := call("start", string(data))
		var reply struct{ URL string }
		json.Unmarshal([]byte(body), &reply)
		u, e := url.Parse(reply.URL)
		if status != 200 || e != nil || u.Scheme != "https" || u.Query().Get("state") == "" {
			t.Errorf("%s start %d", p, status)
		} else {
			t.Log(p, u.Host)
		}
	}
	for p, modes := range routesByChannel {
		for mode := range modes {
			checkKey(t, p, mode, call)
		}
		if _, err := db.Exec("DELETE FROM attempts WHERE subject LIKE 'manual-account:%'"); err != nil {
			t.Fatal(err)
		}
	}
	// Reset only the ephemeral schema's per-supplier test window.
	if _, err := db.Exec("DELETE FROM attempts WHERE subject LIKE 'manual-account:%'"); err != nil {
		t.Fatal(err)
	}
	for p := range singleEndpoints {
		checkKey(t, p, "api_key", call)
	}
}
func checkKey(t *testing.T, p, mode string, call func(string, string) (int, string)) {
	name := "test-" + p + "-" + nonce()[:10]
	req, _ := json.Marshal(map[string]any{"Name": name, "Provider": p, "Credentials": map[string]string{"account_mode": mode, "api_key": "dummy-test-only-" + nonce()}, "Settings": accountSettings{Concurrency: 10, Priority: 1, AutoPauseOnExpiry: true}})
	status, body := call("manual", string(req))
	if status != 200 {
		t.Errorf("%s create %d %s", p, status, body)
		return
	}
	var created struct{ ID int64 }
	if json.Unmarshal([]byte(body), &created) != nil || created.ID <= 0 {
		t.Fatal("missing id")
	}
	path := fmt.Sprintf("accounts/%d", created.ID)
	reqGet, _ := http.NewRequest("GET", "http://sub2api:8080/api/v1/admin/"+path, nil)
	reqGet.Header.Set("Authorization", "Bearer "+os.Getenv("TS_TEST_LOCAL_SUB_JWT"))
	res, err := http.DefaultClient.Do(reqGet)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var result struct {
		Data struct{ Name, Platform, Status, Type string }
	}
	if json.NewDecoder(res.Body).Decode(&result) != nil || result.Data.Name != "ts-2-"+name {
		t.Errorf("could not verify test ownership: %s %d", p, created.ID)
		return
	}
	if err := sub2apiRequest(context.Background(), "DELETE", path, nil); err != nil {
		t.Error("cleanup", p, created.ID)
	}
	if result.Data.Status != "inactive" || result.Data.Platform != p || result.Data.Type != "apikey" {
		t.Error("unexpected state", p, result.Data.Status, result.Data.Platform, result.Data.Type)
		return
	}
	t.Log(p, mode, "created and verified inactive")
}
