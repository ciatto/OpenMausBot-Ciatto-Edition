package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ciatto/ciatto-core/sdk/go/oauth"
)

const (
	issuerToken = "https://id.ciatto.app/oauth/token"
	aiOrigin    = "https://api.ai.ciatto.app"
	maxBody     = 1 << 20
	clientID    = "client_myaub53zjj4kmynbprpbpms4v4"
)

type broker struct {
	origin   string
	tokens   *oauth.TokenSource
	upstream *http.Client
	slots    chan struct{}
}

func fail(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": code}})
}

func (b *broker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" || r.URL.RawPath != "" || r.URL.IsAbs() || r.URL.ForceQuery {
		fail(w, 400, "INVALID_PATH")
		return
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/v1/openai/models":
		if r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
			fail(w, 400, "INVALID_BODY")
			return
		}
	case r.Method == http.MethodPost && r.URL.Path == "/v1/openai/chat/completions":
	default:
		fail(w, 404, "ROUTE_NOT_FOUND")
		return
	}
	// No caller-supplied bearer, cookies or proxy identity is accepted or forwarded.
	if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Proxy-Authorization") != "" {
		fail(w, 400, "CALLER_CREDENTIALS_NOT_SUPPORTED")
		return
	}
	var body []byte
	if r.Method == http.MethodPost {
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" {
			fail(w, 415, "UNSUPPORTED_MEDIA_TYPE")
			return
		}
		body, err = io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		if err != nil {
			fail(w, 413, "REQUEST_TOO_LARGE")
			return
		}
		if !json.Valid(body) || !bytes.HasPrefix(bytes.TrimSpace(body), []byte("{")) {
			fail(w, 400, "INVALID_JSON")
			return
		}
	}
	select {
	case b.slots <- struct{}{}:
		defer func() { <-b.slots }()
	default:
		fail(w, 429, "BROKER_BUSY")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	token, err := b.tokens.Token(ctx, "")
	if err != nil {
		fail(w, 502, "IDENTITY_UNAVAILABLE")
		return
	}
	req, err := http.NewRequestWithContext(ctx, r.Method, b.origin+r.URL.Path, bytes.NewReader(body))
	if err != nil {
		fail(w, 502, "GATEWAY_UNAVAILABLE")
		return
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("Accept", "application/json, text/event-stream")
	if r.Method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := b.upstream.Do(req)
	if err != nil {
		fail(w, 502, "GATEWAY_UNAVAILABLE")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 {
		b.tokens.Invalidate()
		fail(w, 502, "GATEWAY_IDENTITY_REJECTED")
		return
	}
	// Never follow redirects or retry a generation automatically.
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		fail(w, 502, "GATEWAY_REDIRECT_REJECTED")
		return
	}
	media, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || (media != "application/json" && media != "text/event-stream") {
		fail(w, 502, "INVALID_GATEWAY_RESPONSE")
		return
	}
	w.Header().Set("Content-Type", media)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)
	if media == "text/event-stream" {
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
			buf := make([]byte, 4096)
			for {
				n, err := resp.Body.Read(buf)
				if n > 0 {
					if _, we := w.Write(buf[:n]); we != nil {
						return
					}
					f.Flush()
				}
				if err != nil {
					return
				}
			}
		}
	}
	_, _ = io.Copy(w, resp.Body)
}

func httpClient() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	return &http.Client{Transport: t, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Timeout: 5 * time.Minute}
}

func newBroker(secret string, endpoint, origin string, client *http.Client) (*broker, error) {
	if strings.TrimSpace(secret) == "" {
		return nil, errors.New("missing credential")
	}
	source, err := oauth.NewTokenSource(&oauth.Client{TokenEndpoint: endpoint, ClientID: clientID, ClientSecret: secret, HTTPClient: client}, aiOrigin, []string{"ai:models:read", "ai:generate"})
	if err != nil {
		return nil, err
	}
	return &broker{origin: origin, tokens: source, upstream: client, slots: make(chan struct{}, 4)}, nil
}

func run() error {
	socket := flag.String("socket", "/run/ciatto-ai-broker/gateway.sock", "dedicated Unix socket")
	secretFile := flag.String("secret-file", "/run/ciatto-ai-identity/client-secret", "mounted broker-only credential file")
	flag.Parse()
	if !filepath.IsAbs(*socket) || !filepath.IsAbs(*secretFile) {
		return errors.New("absolute paths required")
	}
	f, err := os.Open(*secretFile)
	if err != nil {
		return errors.New("credential file unavailable")
	}
	raw, err := io.ReadAll(io.LimitReader(f, 4097))
	_ = f.Close()
	if err != nil || len(raw) > 4096 {
		return errors.New("invalid credential file")
	}
	b, err := newBroker(strings.TrimSpace(string(raw)), issuerToken, aiOrigin, httpClient())
	for i := range raw {
		raw[i] = 0
	}
	if err != nil {
		return errors.New("invalid broker configuration")
	}
	// Fail closed on existing socket; never unlink an unknown file.
	ln, err := net.Listen("unix", *socket)
	if err != nil {
		return errors.New("socket bind failed")
	}
	defer ln.Close()
	if err = os.Chmod(*socket, 0660); err != nil {
		return errors.New("socket permission failed")
	}
	srv := &http.Server{Handler: b, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	err = srv.Serve(ln)
	stop()
	<-done
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return errors.New("broker listener failed")
}

func main() {
	if err := run(); err != nil {
		log.Print("Ciatto AI broker: ", err)
		os.Exit(1)
	}
}
