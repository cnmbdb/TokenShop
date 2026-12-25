package main

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type providerSpec struct {
	Auth, Token, Scope string
	Channel            int
}

var providers = map[string]providerSpec{
	"openai":    {Channel: 1},
	"anthropic": {"https://claude.com/cai/oauth/authorize", "https://platform.claude.com/v1/oauth/token", "user:profile user:inference", 14},
	"gemini":    {"https://accounts.google.com/o/oauth2/v2/auth", "https://oauth2.googleapis.com/token", "https://www.googleapis.com/auth/cloud-platform https://www.googleapis.com/auth/generative-language.retriever", 24},
}

func config(p, k string) string { return os.Getenv("TS_" + strings.ToUpper(p) + "_" + k) }
func automatic() bool           { return os.Getenv("TS_AUTO_PROVISION") == "true" }

var nativeHosts = map[string]string{"anthropic": "claude.com", "gemini": "accounts.google.com", "antigravity": "accounts.google.com", "grok": "auth.x.ai"}

func nativePath(p, method string, finish bool) string {
	if p == "anthropic" && method == "setup-token" {
		if finish {
			return "accounts/exchange-setup-token-code"
		}
		return "accounts/generate-setup-token-url"
	}
	if p == "anthropic" {
		if finish {
			return "accounts/exchange-code"
		}
		return "accounts/generate-auth-url"
	}
	if finish {
		return p + "/oauth/exchange-code"
	}
	return p + "/oauth/auth-url"
}
func ready(p string) bool {
	if !automatic() && nativeHosts[p] != "" {
		return true
	}
	if _, ok := providers[p]; !ok {
		return false
	}
	if groupID() <= 0 && !automatic() {
		return false
	}
	if p != "openai" && (config(p, "CLIENT_ID") == "" || config(p, "CLIENT_SECRET") == "") {
		return false
	}
	if !automatic() {
		return true
	}
	uid, _ := strconv.Atoi(os.Getenv("NEW_API_USER_ID"))
	return uid > 0 && config(p, "MODELS") != "" && os.Getenv("NEW_API_URL") != "" && os.Getenv("NEW_API_ACCESS_TOKEN") != ""
}
func nonce() string { return base64.RawURLEncoding.EncodeToString(random(32)) }
func authorize(ctx context.Context, p, redirect, method, project string) (string, string, string, error) {
	if !automatic() && nativeHosts[p] != "" {
		body := map[string]string{}
		if p == "gemini" {
			body["oauth_type"] = method
			if method == "code_assist" && project != "" {
				body["project_id"] = project
			}
		}
		out, e := oauthCall(ctx, nativePath(p, method, false), body)
		if e != nil {
			return "", "", "", e
		}
		u, err := url.Parse(out.Data.URL)
		if err != nil || u.Scheme != "https" || u.Host != nativeHosts[p] || u.User != nil || u.Query().Get("state") == "" || out.Data.Session == "" {
			return "", "", "", unavailable
		}
		return u.String(), u.Query().Get("state"), "sub:" + method + ":" + out.Data.Session, nil
	}
	if p == "openai" {
		out, e := oauthCall(ctx, "openai/generate-auth-url", map[string]string{"redirect_uri": redirect})
		if e != nil {
			return "", "", "", e
		}
		target, err := url.Parse(out.Data.URL)
		if err != nil || target.Scheme != "https" || target.Host != "auth.openai.com" || target.User != nil || target.Query().Get("state") == "" || target.Query().Get("redirect_uri") != redirect || out.Data.Session == "" {
			return "", "", "", errors.New("invalid authorization url")
		}
		return target.String(), target.Query().Get("state"), out.Data.Session, nil
	}
	state, verifier := nonce(), nonce()
	spec := providers[p]
	q := url.Values{"response_type": {"code"}, "client_id": {config(p, "CLIENT_ID")}, "redirect_uri": {redirect}, "state": {state}, "scope": {spec.Scope}, "code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(digest(verifier))}}
	if p == "gemini" {
		q.Set("access_type", "offline")
		q.Set("prompt", "consent")
	}
	return spec.Auth + "?" + q.Encode(), state, verifier, nil
}

var unavailable = errors.New("upstream did not confirm operation")

func post(ctx context.Context, endpoint, content, kind, auth string, out any) error {
	req, e := http.NewRequestWithContext(ctx, "POST", endpoint, strings.NewReader(content))
	if e != nil {
		return unavailable
	}
	req.Header.Set("Content-Type", kind)
	if auth != "" {
		req.Header.Set("Authorization", "Bearer "+auth)
	}
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Do(req)
	if e != nil {
		return unavailable
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out) != nil {
		return unavailable
	}
	return nil
}
func exchange(ctx context.Context, p, redirect, code, state, verifier string) (map[string]any, error) {
	fields := map[string]string{"grant_type": "authorization_code", "client_id": config(p, "CLIENT_ID"), "client_secret": config(p, "CLIENT_SECRET"), "redirect_uri": redirect, "code": code, "code_verifier": verifier}
	var token struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		TTL     int64  `json:"expires_in"`
	}
	var e error
	if p == "gemini" {
		form := url.Values{}
		for k, v := range fields {
			form.Set(k, v)
		}
		e = post(ctx, providers[p].Token, form.Encode(), "application/x-www-form-urlencoded", "", &token)
	} else {
		fields["state"] = state
		b, _ := json.Marshal(fields)
		e = post(ctx, providers[p].Token, string(b), "application/json", "", &token)
	}
	if e != nil || token.Access == "" || token.Refresh == "" || token.TTL <= 0 {
		return nil, unavailable
	}
	creds := map[string]any{"access_token": token.Access, "refresh_token": token.Refresh, "expires_at": strconv.FormatInt(time.Now().Unix()+token.TTL, 10), "client_id": fields["client_id"]}
	if p == "gemini" {
		creds["oauth_type"] = "ai_studio"
	}
	return creds, nil
}
func (a *app) provision(ctx context.Context, id, owner, group int64, p, alias, session, code, state, redirect string, auto bool, mapping map[string]string, options, fields map[string]any) error {
	name := fmt.Sprintf("tokenshop-%d-%d", owner, id)
	stage := func(step string) error {
		result, e := a.db.Exec("UPDATE supplier_resources SET stage=$1 WHERE id=$2 AND status='checking' AND EXISTS(SELECT FROM suppliers WHERE user_id=$3 AND status='approved')", step, id, owner)
		if e != nil {
			return e
		}
		if n, _ := result.RowsAffected(); n != 1 {
			return unavailable
		}
		return nil
	}
	path := "openai/create-from-oauth"
	input := map[string]any{"name": name, "concurrency": 1, "priority": 1}
	if !auto {
		input["name"] = fmt.Sprintf("ts-%d-%s", owner, alias)
	}
	if p == "openai" && len(mapping) == 0 && len(options) == 0 && len(fields) == 0 {
		input["code"] = code
		input["state"] = state
		input["session_id"] = session
		input["redirect_uri"] = redirect
	} else {
		if e := stage("exchange"); e != nil {
			return e
		}
		var creds map[string]any
		var e error
		method := "oauth"
		if strings.HasPrefix(session, "sub:") || p == "openai" {
			session = strings.TrimPrefix(session, "sub:")
			if m, sid, found := strings.Cut(session, ":"); found && p != "openai" {
				method, session = m, sid
			} else if p == "gemini" {
				method = "code_assist"
			}
			body := map[string]string{"session_id": session, "code": code}
			if p != "anthropic" {
				body["state"] = state
			}
			if p == "gemini" {
				body["oauth_type"] = method
			}
			var result struct {
				Code *int
				Data map[string]any
			}
			endpoint := nativePath(p, method, true)
			if p == "openai" {
				endpoint = "openai/exchange-code"
				body["redirect_uri"] = redirect
			}
			e = adminPost(ctx, endpoint, body, &result, &result.Code)
			creds = result.Data
			if token, _ := creds["access_token"].(string); token == "" {
				return unavailable
			}
			if expiry, ok := creds["expires_at"].(float64); ok && expiry > 0 {
				switch p {
				case "grok", "openai":
					creds["expires_at"] = time.Unix(int64(expiry), 0).UTC().Format(time.RFC3339)
				case "gemini", "antigravity":
					creds["expires_at"] = strconv.FormatInt(int64(expiry), 10)
				}
			}
			if extra, ok := creds["extra"]; ok {
				input["extra"] = extra
				delete(creds, "extra")
			}
		} else {
			creds, e = exchange(ctx, p, redirect, code, state, session)
		}
		if e != nil {
			return e
		}
		path = "accounts"
		input["platform"] = p
		if len(mapping) > 0 {
			creds["model_mapping"] = mapping
		}
		input["credentials"] = creds
		input["type"] = "oauth"
		if p == "anthropic" && method == "setup-token" {
			input["type"] = "setup-token"
		}
	}
	for k, v := range fields {
		input[k] = v
	}
	if len(options) > 0 {
		extra, _ := input["extra"].(map[string]any)
		if extra == nil {
			extra = map[string]any{}
		}
		for k, v := range options {
			extra[k] = v
		}
		input["extra"] = extra
	}
	if auto {
		if e := stage("group"); e != nil {
			return e
		}
		g, e := oauthCall(ctx, "groups", map[string]any{"name": name, "platform": p, "is_exclusive": true, "subscription_type": "standard", "rate_multiplier": 1})
		if e != nil || g.Data.ID <= 0 || g.Data.Platform != p || !g.Data.Exclusive {
			return unavailable
		}
		group = g.Data.ID
		if _, e = a.db.Exec("UPDATE supplier_resources SET group_id=$1 WHERE id=$2", group, id); e != nil {
			return e
		}
	}
	if e := stage("account"); e != nil {
		return e
	}
	if group > 0 {
		input["group_ids"] = []int64{group}
	}
	account, e := oauthCall(ctx, path, input)
	if e != nil || account.Data.ID <= 0 || account.Data.Platform != p {
		return unavailable
	}
	if _, e = a.db.Exec("UPDATE supplier_resources SET upstream_id=$1 WHERE id=$2", account.Data.ID, id); e != nil {
		return e
	}
	if !auto {
		if err := stage("pause"); err != nil {
			return err
		}
		return a.completePause(ctx, owner, id)
	}
	return a.createRoute(ctx, id, owner, group, p, name, config(p, "MODELS"), stage)
}
func channelType(p string) int {
	if spec, ok := providers[p]; ok {
		return spec.Channel
	}
	if p == "typesafe" || p == "antigravity" {
		return 14
	}
	return 1
}
func (a *app) createRoute(ctx context.Context, id, owner, group int64, p, name, models string, stage func(string) error) error {
	var e error
	var channel int64
	{
		if e := stage("identity"); e != nil {
			return e
		}
		email := name + "-" + nonce()[:8] + "@example.invalid"
		pass := nonce()
		balance, err := strconv.ParseFloat(os.Getenv("TS_SERVICE_INITIAL_BALANCE"), 64)
		if err != nil || !(balance > 0 && balance <= 1000000) {
			balance = 0
		}
		user, e := oauthCall(ctx, "users", map[string]any{"balance": balance, "email": email, "password": pass, "allowed_groups": []int64{group}, "restrict_public_groups": true, "concurrency": 1, "role": "user"})
		if e != nil || user.Data.ID <= 0 {
			return unavailable
		}
		if _, e = a.db.Exec("UPDATE supplier_resources SET service_user_id=$1 WHERE id=$2", user.Data.ID, id); e != nil {
			return e
		}
		if e = stage("key"); e != nil {
			return e
		}
		base := strings.TrimRight(os.Getenv("SUB2API_URL"), "/")
		var login struct {
			Data struct {
				Token string `json:"access_token"`
			}
		}
		b, _ := json.Marshal(map[string]string{"email": email, "password": pass})
		if post(ctx, base+"/api/v1/auth/login", string(b), "application/json", "", &login) != nil || login.Data.Token == "" {
			return unavailable
		}
		var key struct {
			Data struct {
				ID    int64
				Key   string
				Group int64 `json:"group_id"`
			}
		}
		b, _ = json.Marshal(map[string]any{"name": name, "group_id": group})
		if post(ctx, base+"/api/v1/keys", string(b), "application/json", login.Data.Token, &key) != nil || key.Data.ID <= 0 || key.Data.Group != group || key.Data.Key == "" {
			return unavailable
		}
		if _, e = a.db.Exec("UPDATE supplier_resources SET key_id=$1 WHERE id=$2", key.Data.ID, id); e != nil {
			return e
		}
		if e = stage("channel"); e != nil {
			return e
		}
		routeName := fmt.Sprintf("ts_%d_%d", owner, id)
		created, e := newChannel(ctx, map[string]any{"type": channelType(p), "name": name, "key": key.Data.Key, "models": models, "group": routeName, "base_url": base, "status": 2})
		if e != nil {
			return e
		}
		channel = created
	}
	_, e = a.db.Exec(`WITH bound AS (
 UPDATE supplier_resources SET channel_id=$1,status='paused',stage='ready' WHERE id=$2 RETURNING id
 )
 UPDATE sale_listings SET phase='queued',issue='',updated_at=now()
 WHERE resource_id IN (SELECT id FROM bound) AND phase='provisioning'`, channel, id)
	return e
}
func newChannel(ctx context.Context, ch map[string]any) (int64, error) {
	b, _ := json.Marshal(map[string]any{"mode": "single", "channel": ch})
	req, e := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(os.Getenv("NEW_API_URL"), "/")+"/api/channel/", strings.NewReader(string(b)))
	if e != nil {
		return 0, unavailable
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+os.Getenv("NEW_API_ACCESS_TOKEN"))
	req.Header.Set("New-Api-User", os.Getenv("NEW_API_USER_ID"))
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Do(req)
	if e != nil {
		return 0, unavailable
	}
	defer res.Body.Close()
	var result struct {
		Success bool
		Data    struct{ ID int64 }
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&result) != nil || !result.Success || result.Data.ID <= 0 {
		return 0, unavailable
	}
	return result.Data.ID, nil
}

// Only identifiers and progress are visible. Never return the routing key or OAuth session.
func provisioning(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	type binding struct {
		ID, Owner, Group, Account, Service, Key, Channel int64
		Provider, Stage                                  string
	}
	rows, e := tx.Query(`SELECT id,owner_id,group_id,coalesce(upstream_id,0),coalesce(service_user_id,0),coalesce(key_id,0),coalesce(channel_id,0),provider,stage FROM supplier_resources WHERE automatic AND status IN ('checking','active','paused') ORDER BY (status='checking') DESC,id DESC LIMIT 100`)
	if e != nil {
		internal(w, e)
		return
	}
	defer rows.Close()
	items := []binding{}
	for rows.Next() {
		var v binding
		if e = rows.Scan(&v.ID, &v.Owner, &v.Group, &v.Account, &v.Service, &v.Key, &v.Channel, &v.Provider, &v.Stage); e != nil {
			internal(w, e)
			return
		}
		items = append(items, v)
	}
	if e = rows.Err(); e != nil {
		internal(w, e)
		return
	}
	respond(w, items)
}
