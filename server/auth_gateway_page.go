package main

import (
	_ "embed"
	"html/template"
	"net/http"
	"strconv"
)

// The gateway runs independently of the SPA and New API, so its loading
// screen must have local assets even before a native login has started.
// These are the same brand assets used by apps/admin/components/brand-mark.tsx.
//
//go:embed gateway_assets/tokenshop-telegram-duck.gif
var gatewayDuckGIF []byte

//go:embed gateway_assets/tokenshop-telegram-duck.webp
var gatewayDuckStill []byte

const gatewayDuckGIFPath = "/_tokenshop-auth/duck.gif"
const gatewayDuckStillPath = "/_tokenshop-auth/duck.webp"

func gatewayBrandAsset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	body, mime := gatewayDuckGIF, "image/gif"
	if r.URL.Path == gatewayDuckStillPath {
		body, mime = gatewayDuckStill, "image/webp"
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.Header().Set("Cache-Control", "public, max-age=86400")
	if r.Method == http.MethodGet {
		_, _ = w.Write(body)
	}
}

type gatewayLoadingData struct {
	Checking bool
	CSRF     string
}

// Progress is indeterminate: never represent network latency as a measured
// percentage. Both browser transitions use the same visual shell.
var gatewayLoadingPage = template.Must(template.New("gateway-loading").Parse(`<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
{{if .Checking}}<meta http-equiv="refresh" content="1;url=/api/user/auth/tokenshop-gateway/resume?entered=1">{{end}}
<title>TokenShop · {{if .Checking}}检查登录状态{{else}}正在登录{{end}}</title>
<style>
:root{color-scheme:light dark;--bg:#fff;--fg:#182232;--muted:#69788c;--track:#e9f3fb;--accent:#00a1ff}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--fg);font:14px/1.55 system-ui,-apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif}
main{min-height:100vh;min-height:100dvh;display:grid;place-items:center;padding:24px;text-align:center}
.panel{display:flex;flex-direction:column;align-items:center;max-width:100%}
.loader{position:relative;width:clamp(112px,25vw,144px);aspect-ratio:1;display:grid;place-items:center}
.ring{position:absolute;inset:0;width:100%;height:100%;overflow:visible;transform:rotate(-90deg)}
.track{fill:none;stroke:var(--track);stroke-width:4}
.arc{fill:none;stroke:var(--accent);stroke-width:4;stroke-linecap:round;stroke-dasharray:52 252;transform-origin:50% 50%;animation:spin 1.65s linear infinite,stretch 1.8s cubic-bezier(.45,0,.55,1) infinite}
.logo{display:grid;place-items:center;width:72%;height:72%}
.logo img{display:block;width:78%;height:78%;object-fit:contain}
@keyframes spin{to{transform:rotate(360deg)}}
@keyframes stretch{0%,100%{stroke-dasharray:30 274}50%{stroke-dasharray:160 144}}
h1{font-size:19px;letter-spacing:-.025em;margin:22px 0 4px;font-weight:650}
p{margin:0;color:var(--muted);font-size:13px}
.continue{display:inline-block;margin-top:20px;background:none;border:0;padding:8px 12px;color:var(--muted);font:inherit;text-decoration:none;cursor:pointer}
.continue:hover,.continue:focus-visible{color:var(--accent);text-decoration:underline}
form{margin:0}
@media(prefers-color-scheme:dark){:root{--bg:#10141b;--fg:#f2f5fa;--muted:#a1aec0;--track:#203048;--accent:#2eb0ff}}
@media(prefers-reduced-motion:reduce){.arc{animation:none;stroke-dasharray:105 199}}
</style>
</head>
<body>
<main>
<section class="panel" aria-label="TokenShop 登录">
<div class="loader" role="progressbar" aria-label="{{if .Checking}}检查登录状态{{else}}正在连接 TokenShop{{end}}">
<svg class="ring" viewBox="0 0 100 100" aria-hidden="true"><circle class="track" cx="50" cy="50" r="48"/><circle class="arc" cx="50" cy="50" r="48"/></svg>
<picture class="logo"><source media="(prefers-reduced-motion: reduce)" srcset="/_tokenshop-auth/duck.webp"><img src="/_tokenshop-auth/duck.gif" alt="" width="80" height="80"></picture>
</div>
<h1>TokenShop</h1>
<p role="status">{{if .Checking}}正在检查登录状态…{{else}}正在连接您的账号…{{end}}</p>
{{if .Checking}}<a class="continue" href="/api/user/auth/tokenshop-gateway/resume?entered=1">继续</a>{{else}}
<form method="post" action="/api/user/auth/tokenshop-gateway/continue"><input type="hidden" name="csrf" value="{{.CSRF}}"><button type="submit" class="continue">继续登录 TokenShop</button></form>
<script nonce="{{.CSRF}}">document.forms[0].requestSubmit()</script>
{{end}}
</section>
</main>
</body>
</html>`))
