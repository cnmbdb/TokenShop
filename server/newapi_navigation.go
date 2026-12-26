package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"
)

type navItem struct {
	Title     string
	URL       string
	Enabled   bool
	NewTab    bool
	LoginOnly bool
}
type navConfig struct {
	Enabled  bool
	Items    []navItem
	Revision int64
}
type extensionInfo struct {
	Config       navConfig
	ProxyURL     string
	ShopURL      string
	ScriptOrigin string
	ScriptURL    string
}

func navOrigin() (*url.URL, bool) {
	raw := os.Getenv("NEW_API_WEB_ORIGIN")
	u, e := url.Parse(raw)
	return u, e == nil && validBrowserURL(u) && raw == u.Scheme+"://"+u.Host
}
func validateNav(c *navConfig, local bool) bool {
	if c.Revision < 0 || len(c.Items) > 12 {
		return false
	}
	if c.Items == nil {
		c.Items = []navItem{}
	}
	for i := range c.Items {
		item := &c.Items[i]
		item.Title = strings.TrimSpace(item.Title)
		item.URL = strings.TrimSpace(item.URL)
		if item.Title == "" || utf8.RuneCountInString(item.Title) > 40 || len(item.URL) > 2048 || strings.IndexFunc(item.Title, unicode.IsControl) >= 0 || strings.IndexFunc(item.URL, unicode.IsControl) >= 0 {
			return false
		}
		u, e := url.Parse(item.URL)
		if e != nil || !validBrowserURL(u) || u.Hostname() == "" || u.Opaque != "" || strings.Contains(item.URL, "\\") || (!local && u.Scheme != "https") {
			return false
		}
	}
	return true
}
func (a *app) loadNav(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (navConfig, error) {
	c := navConfig{Items: []navItem{}}
	var raw []byte
	e := q.QueryRowContext(ctx, "SELECT enabled,items,revision FROM newapi_navigation WHERE singleton").Scan(&c.Enabled, &raw, &c.Revision)
	if e == nil {
		e = json.Unmarshal(raw, &c.Items)
	}
	if e == nil && c.Revision == 0 {
		c.Items = []navItem{{Title: "加入托售 Token", URL: a.origin, Enabled: true}}
	}
	return c, e
}

var errNavConflict = errors.New("navigation configuration changed")

func saveNav(ctx context.Context, tx *sql.Tx, c navConfig, source string, id int64) error {
	b, e := json.Marshal(c.Items)
	if e != nil {
		return e
	}
	r, e := tx.ExecContext(ctx, "UPDATE newapi_navigation SET enabled=$1,items=$2::jsonb,revision=revision+1,updated_at=now() WHERE singleton AND revision=$3", c.Enabled, string(b), c.Revision)
	if e != nil {
		return e
	}
	n, e := r.RowsAffected()
	if e != nil {
		return e
	}
	if n != 1 {
		return errNavConflict
	}
	_, e = tx.ExecContext(ctx, "INSERT INTO newapi_navigation_audit(source,actor_id,revision) VALUES($1,$2,$3)", source, id, c.Revision+1)
	return e
}
func navSaveError(w http.ResponseWriter, e error) {
	if errors.Is(e, errNavConflict) {
		fail(w, 409, "配置已在另一后台修改，请刷新后重试")
		return
	}
	internal(w, e)
}
func (a *app) navSettings(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	if r.Method == "GET" {
		c, e := a.loadNav(r.Context(), tx)
		if e != nil {
			internal(w, e)
			return
		}
		out := extensionInfo{Config: c, ShopURL: a.origin}
		if o, ok := a.scriptOrigin(); ok {
			out.ScriptOrigin = o.String()
			out.ScriptURL = a.origin + navScriptBase + "index.js"
		}
		if o, ok := navOrigin(); ok && navProxyReady.Load() {
			out.ProxyURL = o.String()
		}
		respond(w, out)
		return
	}
	var c navConfig
	if !decodeNav(w, r, &c) {
		return
	}
	if !validateNav(&c, !a.secure) {
		fail(w, 400, "最多12个菜单，每项需要有效名称和 HTTPS 链接（本机可用回环 HTTP）")
		return
	}
	if e := saveNav(r.Context(), tx, c, "tokenshop", u.ID); e != nil {
		navSaveError(w, e)
		return
	}
	done(w, tx, nil)
}
func decodeNav(w http.ResponseWriter, r *http.Request, c *navConfig) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	d.DisallowUnknownFields()
	var in struct {
		Enabled  *bool
		Items    *[]navItem
		Revision *int64
	}
	if e := d.Decode(&in); e != nil || in.Enabled == nil || in.Items == nil || in.Revision == nil {
		fail(w, 400, "请求格式错误")
		return false
	}
	var extra any
	if e := d.Decode(&extra); e == nil {
		fail(w, 400, "请求格式错误")
		return false
	} else if !errors.Is(e, io.EOF) {
		fail(w, 400, "请求格式错误")
		return false
	}
	*c = navConfig{Enabled: *in.Enabled, Items: *in.Items, Revision: *in.Revision}
	return true
}
