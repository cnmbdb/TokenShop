package main

import (
	"encoding/json"
	"log"
	"net/http"
	"time"
)

type Trace struct {
	Request                 string
	Account, Group, Channel int64
	Model                   string
	Input, Output           int64
}

func verify(expected, actual Trace) string {
	if expected.Request == "" || expected.Account <= 0 || expected.Group <= 0 || expected.Channel <= 0 || expected.Model == "" || expected.Input < 0 || expected.Output < 0 || (expected.Input == 0 && expected.Output == 0) {
		return "invalid"
	}
	if actual.Request == "" || actual.Account <= 0 || actual.Group <= 0 || actual.Channel <= 0 || actual.Model == "" || actual.Input < 0 || actual.Output < 0 || (actual.Input == 0 && actual.Output == 0) {
		return "pending"
	}
	if expected != actual {
		return "mismatch"
	}
	return "matched"
}

// Synthetic receipts only. No wallet or settlement writes.
func preview(w http.ResponseWriter, r *http.Request) {
	expected := Trace{"demo-001", 101, 201, 301, "demo-text", 800, 120}
	actual := expected
	switch r.URL.Query().Get("scenario") {
	case "normal":
	case "wrong-account":
		actual.Account = 102
	case "wrong-channel":
		actual.Channel = 302
	case "missing":
		actual = Trace{}
	case "usage":
		actual.Output++
	default:
		http.Error(w, "unknown scenario", 400)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"expected": expected, "actual": actual, "status": verify(expected, actual)})
}
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/demo/verify", preview)
	s := http.Server{Addr: "127.0.0.1:8080", Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(s.ListenAndServe())
}
