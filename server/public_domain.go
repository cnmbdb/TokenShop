package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Copy only path/query into a fixed validated origin. Do not resolve a
// request-controlled URL reference (which could start with //evil.example).
func redirectCanonical(w http.ResponseWriter, r *http.Request, origin *url.URL) {
	dest := *origin
	dest.Path = r.URL.Path
	dest.RawPath = r.URL.RawPath
	dest.RawQuery = r.URL.RawQuery
	dest.ForceQuery = r.URL.ForceQuery
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.Redirect(w, r, dest.String(), http.StatusTemporaryRedirect)
}
func legacyShopHandler(next http.Handler, canonical, legacy string) (http.Handler, error) {
	c, ok := exactOrigin(canonical)
	l, valid := exactOrigin(legacy)
	if !ok || !valid || c.Scheme != "https" || l.Scheme != "https" || strings.EqualFold(c.Host, l.Host) {
		return nil, fmt.Errorf("invalid legacy TokenShop origin")
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.EqualFold(r.Host, l.Host) {
			// Old links (including static navigation loader) migrate by GET. Never
			// forward or redirect a POST carrying a login or one-time authorization.
			if r.Method != "GET" && r.Method != "HEAD" {
				fail(w, 403, "请使用新的 TokenShop 地址")
				return
			}
			if r.URL.Path == "/api/federated/callback" {
				fail(w, 403, "授权入口已迁移，请重新登录")
				return
			}
			redirectCanonical(w, r, c)
			return
		}
		next.ServeHTTP(w, r)
	}), nil
}
