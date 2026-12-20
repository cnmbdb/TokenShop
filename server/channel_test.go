package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNativeChannels(t *testing.T) {
	t.Setenv("TS_AUTO_PROVISION", "false")
	t.Setenv("SUB2API_ADMIN_API_KEY", "test-key")
	for _, c := range []struct{ provider, method, host, start, finish string }{
		{"anthropic", "oauth", "claude.com", "accounts/generate-auth-url", "accounts/exchange-code"},
		{"anthropic", "setup-token", "claude.com", "accounts/generate-setup-token-url", "accounts/exchange-setup-token-code"},
		{"gemini", "google_one", "accounts.google.com", "gemini/oauth/auth-url", "gemini/oauth/exchange-code"},
		{"gemini", "code_assist", "accounts.google.com", "gemini/oauth/auth-url", "gemini/oauth/exchange-code"},
		{"gemini", "ai_studio", "accounts.google.com", "gemini/oauth/auth-url", "gemini/oauth/exchange-code"},
		{"antigravity", "oauth", "accounts.google.com", "antigravity/oauth/auth-url", "antigravity/oauth/exchange-code"},
		{"grok", "oauth", "auth.x.ai", "grok/oauth/auth-url", "grok/oauth/exchange-code"},
	} {
		t.Run(c.provider+"/"+c.method, func(t *testing.T) {
			remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/api/v1/admin/"+c.start || r.Header.Get("x-api-key") != "test-key" {
					t.Error("incorrect OAuth request")
				}
				var body map[string]string
				if json.NewDecoder(r.Body).Decode(&body) != nil {
					t.Error("invalid body")
				}
				if c.provider == "gemini" && body["oauth_type"] != c.method {
					t.Error("wrong Gemini mode")
				}
				if (body["project_id"] == "demo") != (c.method == "code_assist") {
					t.Error("unexpected project")
				}
				fmt.Fprintf(w, `{"code":0,"data":{"auth_url":"https://%s/authorize?state=nonce","session_id":"private"}}`, c.host)
			}))
			defer remote.Close()
			t.Setenv("SUB2API_URL", remote.URL)
			link, state, sid, err := authorize(context.Background(), c.provider, "", c.method, "demo")
			if err != nil || link != "https://"+c.host+"/authorize?state=nonce" || state != "nonce" || sid != "sub:"+c.method+":private" || nativePath(c.provider, c.method, true) != c.finish {
				t.Fatal("invalid session binding or exchange endpoint")
			}
		})
	}
}

func TestKeyRouting(t *testing.T) {
	for p, modes := range routesByChannel {
		for m, urls := range modes {
			creds, ok := keyCredentials(p, m, "adaptive", "demo")
			if !ok || creds["base_url"] != urls["chat_completions"] || creds["account_mode"] != m || creds["api_base_urls"] == nil {
				t.Fatalf("adaptive %s %s", p, m)
			}
			for protocol, url := range urls {
				creds, ok := keyCredentials(p, m, protocol, "demo")
				if !ok || creds["base_url"] != url || creds["api_base_urls"] != nil {
					t.Fatalf("fixed %s %s %s", p, m, protocol)
				}
			}
		}
	}
	for _, v := range [][3]string{{"deepseek", "coding", "adaptive"}, {"cline", "payg", "responses"}, {"zhipu", "payg", "responses"}, {"unknown", "", ""}} {
		if _, ok := keyCredentials(v[0], v[1], v[2], "demo"); ok {
			t.Fatal(v)
		}
	}
}

func TestOpenAISettings(t *testing.T) {
	defaults, ok := (openAISettings{Video: "inherit", Compact: "auto", Fingerprint: "off", Sizes: []string{"1K", "2K", "4K"}}).extra(true)
	if !ok || len(defaults) != 0 {
		t.Fatal("defaults override upstream")
	}
	opts := openAISettings{Video: "disabled", Compact: "force_on", Fingerprint: "session", Sizes: []string{"2K", "4K"}}
	extra, ok := opts.extra(true)
	if !ok || extra["codex_video_read_bridge"] != false || extra["codex_fingerprint_mode"] != "session" || extra["openai_compact_mode"] != "force_on" || fmt.Sprint(extra["openai_image_size_tiers"]) != "[2K 4K]" {
		t.Fatal(extra)
	}
	if _, ok = opts.extra(false); ok {
		t.Fatal("OAuth settings on API key")
	}
	for _, v := range []openAISettings{{Sizes: []string{}}, {Sizes: []string{"8K"}}, {Sizes: []string{"1K", "1K"}}, {Video: "bad"}, {Fingerprint: "bad"}, {Compact: "bad"}} {
		if _, ok = v.extra(true); ok {
			t.Fatal(v)
		}
	}
}

func TestOAuthUpstreamFailure(t *testing.T) {
	t.Setenv("TS_AUTO_PROVISION", "false")
	for _, status := range []int{401, 403, 423, 429} {
		remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "private", status) }))
		t.Setenv("SUB2API_URL", remote.URL)
		for _, p := range []string{"openai", "gemini", "anthropic", "antigravity", "grok"} {
			_, _, _, err := authorize(context.Background(), p, oauthRedirectURI(), "oauth", "")
			if err != upstreamStatus(status) || upstreamHint(err, "fallback") == "fallback" {
				t.Error(p, status, err)
			}
		}
		remote.Close()
	}
}
