package main

// Browser fixture compiled only by go test. No test route or provider URL in the production binary.
import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMailBrowserFixture(t *testing.T) {
	if os.Getenv("MAIL_BROWSER_QA") != "1" {
		t.Skip("run deploy/qa/mail.sh")
	}
	db, e := sql.Open("postgres", os.Getenv("TEST_DATABASE_URL"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if e = migrate(db); e != nil {
		t.Fatal(e)
	}
	if e = bootstrap(db, "qa-admin@example.test", "qa-local-admin-password"); e != nil {
		t.Fatal(e)
	}
	app := app{db, "http://127.0.0.1:15173", false}
	var mu sync.Mutex
	inbox := map[string]mailDelivery{}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m mailDelivery
		if r.Header.Get("Authorization") != "Bearer re_browser_qa_fake" || json.NewDecoder(r.Body).Decode(&m) != nil || len(m.To) != 1 {
			http.Error(w, "invalid", 400)
			return
		}
		mu.Lock()
		inbox[m.To[0]+"/"+m.Subject] = m
		mu.Unlock()
		w.Write([]byte(`{"id":"local-browser-qa"}`))
	}))
	defer provider.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				_ = app.mailTick(ctx, func(key string) mailProvider { return resendProvider{key, provider.Client(), provider.URL} })
			}
		}
	}()
	mux := http.NewServeMux()
	mux.Handle("/api/", app.handler())
	mux.HandleFunc("GET /__mail_qa", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		m, ok := inbox[r.URL.Query().Get("email")+"/"+r.URL.Query().Get("subject")]
		mu.Unlock()
		if !ok {
			w.WriteHeader(404)
			return
		}
		respond(w, m)
	})
	mux.HandleFunc("POST /__mail_qa_done", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204); go cancel() })
	mux.Handle("/", http.FileServer(http.Dir("/web")))
	server := &http.Server{Addr: ":8080", Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		stop, finish := context.WithTimeout(context.Background(), 3*time.Second)
		defer finish()
		_ = server.Shutdown(stop)
	}()
	if e = server.ListenAndServe(); e != nil && !strings.Contains(e.Error(), "Server closed") {
		t.Fatal(e)
	}
}
