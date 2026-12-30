package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

var errNewConfig = errors.New("请配置 New API 管理员 ID、访问令牌和服务地址")
var errNewAuth = errors.New("New API 管理令牌失效或权限不足")
var errNewPricing = errors.New("New API 定价写入或回读失败，渠道保持下架")

func newAPIRequest(ctx context.Context, method, path string, body, out any) error {
	return newAPIRequestWithProof(ctx, method, path, body, out, "")
}

func newAPIRequestWithProof(ctx context.Context, method, path string, body, out any, proof string) error {
	base := strings.TrimRight(os.Getenv("NEW_API_URL"), "/")
	id, err := strconv.ParseInt(os.Getenv("NEW_API_USER_ID"), 10, 64)
	token := strings.TrimSpace(os.Getenv("NEW_API_ACCESS_TOKEN"))
	if err != nil || id <= 0 || base == "" || token == "" {
		return errNewConfig
	}
	var reader io.Reader
	if body != nil {
		b, e := json.Marshal(body)
		if e != nil {
			return e
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+"/api/"+path, reader)
	if err != nil {
		return errNewConfig
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("New-Api-User", strconv.FormatInt(id, 10))
	req.Header.Set("Content-Type", "application/json")
	if proof != "" {
		req.Header.Set("X-Security-Proof", proof)
	}
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return unavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return errNewAuth
	}
	var envelope struct {
		Success bool
		Data    json.RawMessage
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&envelope) != nil || !envelope.Success {
		return unavailable
	}
	if out != nil && json.Unmarshal(envelope.Data, out) != nil {
		return unavailable
	}
	return nil
}

func saleGroup(owner, id int64) string { return fmt.Sprintf("ts_%d_%d", owner, id) }

// New API stores the entire group price table in one option. Serialize changes
// across TokenShop instances and preserve every unrelated group.
func readRatios(ctx context.Context) (map[string]json.RawMessage, error) {
	return readOptionMap(ctx, "GroupRatio")
}
func readOptionMap(ctx context.Context, key string) (map[string]json.RawMessage, error) {
	var opts []struct {
		Key   string
		Value json.RawMessage
	}
	if e := newAPIRequest(ctx, "GET", "option/", nil, &opts); e != nil {
		return nil, e
	}
	for _, o := range opts {
		if o.Key != key {
			continue
		}
		var raw string
		var ratios map[string]json.RawMessage
		if json.Unmarshal(o.Value, &raw) != nil || json.Unmarshal([]byte(raw), &ratios) != nil || ratios == nil {
			return nil, errNewPricing
		}
		return ratios, nil
	}
	return nil, errNewPricing
}
func setSalePrice(ctx context.Context, tx *sql.Tx, owner, id int64, ratio float64) error {
	if owner <= 0 || id <= 0 || ratio < 0.01 || ratio > 100 {
		return errNewPricing
	}
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(821574, 1)"); err != nil {
		return err
	}
	group := saleGroup(owner, id)
	prices, err := readRatios(ctx)
	if err != nil {
		return err
	}
	var current float64
	if json.Unmarshal(prices[group], &current) == nil && current == ratio {
		return nil
	}
	val, err := json.Marshal(ratio)
	if err != nil {
		return errNewPricing
	}
	prices[group] = val
	data, err := json.Marshal(prices)
	if err != nil {
		return errNewPricing
	}
	if err = newAPIRequest(ctx, "PUT", "option/", map[string]string{"key": "GroupRatio", "value": string(data)}, nil); err != nil {
		return err
	}
	saved, err := readRatios(ctx)
	if err != nil {
		return err
	}
	if json.Unmarshal(saved[group], &current) != nil || current != ratio {
		return errNewPricing
	}
	for key, old := range prices {
		if key == group {
			continue
		}
		var a, b float64
		if json.Unmarshal(old, &a) != nil || json.Unmarshal(saved[key], &b) != nil || a != b {
			return errNewPricing
		}
	}
	return nil
}

// Publish only the dedicated group. Never expose supplier-provided names.
func saleVisibility(ctx context.Context, tx *sql.Tx, owner, id int64, provider string, enabled bool) error {
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(821574, 1)"); err != nil {
		return err
	}
	const option = "UserUsableGroups"
	groups, err := readOptionMap(ctx, option)
	if err != nil {
		return err
	}
	key := saleGroup(owner, id)
	label := fmt.Sprintf("TokenShop · %s #%d", provider, id)
	if raw, exists := groups[key]; exists {
		var old string
		if json.Unmarshal(raw, &old) != nil || old != label {
			return errors.New("New API 分组名称冲突")
		}
		if enabled {
			return nil
		}
		delete(groups, key)
	} else {
		if !enabled {
			return nil
		}
		groups[key], _ = json.Marshal(label)
	}
	encoded, err := json.Marshal(groups)
	if err != nil {
		return err
	}
	if err = newAPIRequest(ctx, "PUT", "option/", map[string]string{"key": option, "value": string(encoded)}, nil); err != nil {
		return err
	}
	saved, err := readOptionMap(ctx, option)
	if err != nil {
		return err
	}
	if _, exists := saved[key]; exists != enabled {
		return unavailable
	}
	for k, raw := range groups {
		var a, b string
		if json.Unmarshal(raw, &a) != nil || json.Unmarshal(saved[k], &b) != nil || a != b {
			return unavailable
		}
	}
	return nil
}
