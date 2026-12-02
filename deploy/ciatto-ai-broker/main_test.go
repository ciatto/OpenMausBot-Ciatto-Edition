package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestScopedBroker(t *testing.T) {
	var minted, called atomic.Int32
	identity := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		minted.Add(1)
		id, secret, ok := r.BasicAuth()
		if !ok || id != clientID || secret != "synthetic-only" {
			t.Error("unexpected fixture authentication")
			w.WriteHeader(401)
			return
		}
		if r.ParseForm() != nil || r.Form.Get("grant_type") != "client_credentials" || r.Form.Get("audience") != aiOrigin || !strings.Contains(r.Form.Get("scope"), "ai:generate") || !strings.Contains(r.Form.Get("scope"), "ai:models:read") {
			t.Error("wrong token grant")
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "synthetic-access-token", "token_type": "Bearer", "expires_in": 600, "scope": "ai:models:read ai:generate"})
	}))
	defer identity.Close()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called.Add(1)
		if r.Header.Get("Authorization") != "Bearer synthetic-access-token" || r.Header.Get("X-Injected") != "" || r.Header.Get("Cookie") != "" {
			t.Error("header boundary failed")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/openai/models":
			fmt.Fprint(w, `{"object":"list","data":[]}`)
		case "/v1/openai/chat/completions":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: [DONE]\n\n")
		default:
			t.Error("unexpected upstream route")
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	b, err := newBroker("synthetic-only", identity.URL, upstream.URL, httpClient())
	if err != nil {
		t.Fatal(err)
	}
	invoke := func(method, path, body string, auth bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Injected", "no-forward")
		if auth {
			r.Header.Set("Authorization", "Bearer caller")
		}
		w := httptest.NewRecorder()
		b.ServeHTTP(w, r)
		return w
	}
	for _, tc := range []struct {
		method, path, body string
		auth               bool
		want               int
	}{
		{"GET", "/v1/models", "", false, 404},
		{"GET", "/v1/openai/models?arbitrary=1", "", false, 400},
		{"GET", "/v1/openai/models", "", true, 400},
		{"POST", "/v1/openai/chat/completions", "not-json", false, 400},
		{"POST", "/v1/openai/chat/completions", strings.Repeat("x", maxBody+1), false, 413},
	} {
		if got := invoke(tc.method, tc.path, tc.body, tc.auth).Code; got != tc.want {
			t.Fatalf("status %d want %d", got, tc.want)
		}
	}
	if minted.Load() != 0 || called.Load() != 0 {
		t.Fatal("invalid calls reached identity or gateway")
	}
	if w := invoke("GET", "/v1/openai/models", "", false); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if w := invoke("POST", "/v1/openai/chat/completions", `{"model":"qa","messages":[{"role":"user","content":"hello"}],"stream":true}`, false); w.Code != 200 || w.Body.String() != "data: [DONE]\n\n" {
		t.Fatal(w.Code)
	}
	if minted.Load() != 1 || called.Load() != 2 {
		t.Fatalf("minted=%d called=%d", minted.Load(), called.Load())
	}
}

func TestRejectRedirectAndInvalidateOnUnauthorized(t *testing.T) {
	var minted, calls, redirected atomic.Int32
	identity := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		minted.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "synthetic-token", "token_type": "Bearer", "expires_in": 600, "scope": "ai:models:read ai:generate"})
	}))
	defer identity.Close()
	redirectTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirected.Add(1); w.WriteHeader(200) }))
	defer redirectTarget.Close()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			http.Redirect(w, r, redirectTarget.URL, http.StatusTemporaryRedirect)
		case 2:
			w.WriteHeader(http.StatusUnauthorized)
		default:
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"object":"list","data":[]}`)
		}
	}))
	defer upstream.Close()
	b, err := newBroker("synthetic-only", identity.URL, upstream.URL, httpClient())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []int{502, 502, 200} {
		w := httptest.NewRecorder()
		b.ServeHTTP(w, httptest.NewRequest("GET", "/v1/openai/models", nil))
		if w.Code != want {
			t.Fatalf("got %d want %d", w.Code, want)
		}
	}
	if redirected.Load() != 0 || calls.Load() != 3 || minted.Load() != 2 {
		t.Fatalf("redirected=%d calls=%d minted=%d", redirected.Load(), calls.Load(), minted.Load())
	}
}
