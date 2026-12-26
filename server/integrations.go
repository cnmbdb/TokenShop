package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type upstream struct {
	base, key, user string
	sub             bool
}

func (s upstream) check(ctx context.Context) string {
	if s.base == "" || (s.key == "" && (!s.sub || s.user == "")) {
		return "未配置"
	}
	u, e := url.Parse(s.base)
	if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "地址无效"
	}
	path := "/api/v1/admin/groups/all"
	if !s.sub {
		id, e := strconv.ParseInt(s.user, 10, 64)
		if e != nil || id <= 0 {
			return "管理员 ID 无效"
		}
		path = "/api/channel/?p=1&page_size=1"
	}
	req, e := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(s.base, "/")+path, nil)
	if e != nil {
		return "地址无效"
	}
	if s.sub && s.key == "" && s.user != "" {
		req.Header.Set("Authorization", "Bearer "+s.user)
	} else if s.sub {
		req.Header.Set("x-api-key", s.key)
	} else {
		req.Header.Set("Authorization", "Bearer "+s.key)
		req.Header.Set("New-Api-User", s.user)
	}
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Do(req)
	if e != nil {
		return "连接失败或超时"
	}
	defer res.Body.Close()
	if res.StatusCode == 401 || res.StatusCode == 403 {
		return "鉴权失败"
	}
	if s.sub && res.StatusCode == 423 {
		var issue struct{ Code string }
		if json.NewDecoder(io.LimitReader(res.Body, 8192)).Decode(&issue) == nil && issue.Code == "ADMIN_COMPLIANCE_ACK_REQUIRED" {
			return "请在 Sub2API 确认合规承诺"
		}
	}
	if res.StatusCode != 200 {
		return "HTTP " + strconv.Itoa(res.StatusCode)
	}
	var body struct {
		Code    *int
		Success *bool
		Data    json.RawMessage
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if e != nil || json.Unmarshal(b, &body) != nil {
		return "响应格式异常"
	}
	if s.sub {
		if body.Code != nil && *body.Code == 0 && len(body.Data) > 0 && body.Data[0] == '[' {
			return "已连接"
		}
	} else if body.Success != nil && *body.Success {
		var page struct {
			Items []json.RawMessage
			Total *int
		}
		if json.Unmarshal(body.Data, &page) == nil && page.Items != nil && page.Total != nil {
			return "已连接"
		}
	}
	return "权限不足或接口不兼容"
}
func probeIntegration(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	name := r.PathValue("provider")
	var s upstream
	switch name {
	case "sub2api":
		s = upstream{os.Getenv("SUB2API_URL"), os.Getenv("SUB2API_ADMIN_API_KEY"), os.Getenv("SUB2API_ADMIN_JWT"), true}
	case "new-api":
		s = upstream{os.Getenv("NEW_API_URL"), os.Getenv("NEW_API_ACCESS_TOKEN"), os.Getenv("NEW_API_USER_ID"), false}
	default:
		fail(w, 404, "未知服务")
		return
	}
	if e := audit(tx, u.ID, "发起连接测试", name); e != nil {
		internal(w, e)
		return
	}
	if e := tx.Commit(); e != nil {
		internal(w, e)
		return
	}
	start := time.Now()
	status := s.check(r.Context())
	respond(w, map[string]any{"status": status, "ms": time.Since(start).Milliseconds()})
}

// Read-only supplier view. Never return upstream addresses or credentials.
func saleConnections(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	if !approved(w, tx, u) {
		return
	}
	type result struct {
		Status string
		Ms     int64
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	check := func(s upstream) result {
		start := time.Now()
		status := s.check(ctx)
		return result{status, time.Since(start).Milliseconds()}
	}
	sub := check(upstream{os.Getenv("SUB2API_URL"), os.Getenv("SUB2API_ADMIN_API_KEY"), os.Getenv("SUB2API_ADMIN_JWT"), true})
	net := check(upstream{os.Getenv("NEW_API_URL"), os.Getenv("NEW_API_ACCESS_TOKEN"), os.Getenv("NEW_API_USER_ID"), false})
	respond(w, map[string]result{"sub2api": sub, "newapi": net})
}
