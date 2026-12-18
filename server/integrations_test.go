package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProbe(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/admin/groups/all":
			if r.Header.Get("x-api-key") != "secret" {
				t.Error("key")
			}
			io.WriteString(w, `{"code":0,"data":[]}`)
		case "/api/channel/":
			if r.Header.Get("Authorization") != "Bearer secret" || r.Header.Get("New-Api-User") != "7" {
				t.Error("headers")
			}
			io.WriteString(w, `{"success":true,"data":{"items":[],"total":0}}`)
		case "/redirect/api/channel/":
			http.Redirect(w, r, "/api/channel/", 302)
		default:
			io.WriteString(w, `{"success":false,"message":"secret"}`)
		}
	}))
	defer server.Close()
	for _, c := range []struct {
		s    upstream
		want string
	}{
		{upstream{}, "未配置"},
		{upstream{server.URL, "secret", "", true}, "已连接"},
		{upstream{server.URL, "secret", "7", false}, "已连接"},
		{upstream{server.URL + "/redirect", "secret", "7", false}, "HTTP 302"},
		{upstream{server.URL + "/bad", "secret", "7", false}, "权限不足或接口不兼容"},
	} {
		if got := c.s.check(context.Background()); got != c.want {
			t.Errorf("got %s want %s", got, c.want)
		}
	}
}
