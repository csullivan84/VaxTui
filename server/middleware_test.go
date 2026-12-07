package server

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

func TestRequireHeaderMiddleware_BlocksAPIWithoutHeader(t *testing.T) {
	t.Parallel()
	handler := RequireHeaderMiddleware("X-Exedev-Userid")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("GET", "/api/conversations", nil)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("expected status 403 for API request without required header, got %d", w.Code)
	}
}

func TestRequireHeaderMiddleware_AllowsAPIWithHeader(t *testing.T) {
	t.Parallel()
	handler := RequireHeaderMiddleware("X-Exedev-Userid")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("GET", "/api/conversations", nil)
	req.Header.Set("X-Exedev-Userid", "user123")
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200 for API request with required header, got %d", w.Code)
	}
}

func TestRequireHeaderMiddleware_AllowsNonAPIWithoutHeader(t *testing.T) {
	t.Parallel()
	handler := RequireHeaderMiddleware("X-Exedev-Userid")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200 for non-API request without required header, got %d", w.Code)
	}
}

func TestRequireHeaderMiddleware_AllowsVersionEndpointWithoutHeader(t *testing.T) {
	t.Parallel()
	handler := RequireHeaderMiddleware("X-Exedev-Userid")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("GET", "/version", nil)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200 for /version without required header, got %d", w.Code)
	}
}

func TestRequireHeaderMiddleware_ProtectsPrivilegedEndpoints(t *testing.T) {
	t.Parallel()
	handler := RequireHeaderMiddleware("X-Exedev-Userid")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	blocked := []struct{ method, path string }{
		{"POST", "/exit"},
		{"POST", "/upgrade"},
		{"POST", "/upgrade-headless-shell"},
		{"GET", "/settings"},
		{"POST", "/settings"},
		{"GET", "/feature-flags"},
		{"POST", "/feature-flags"},
		{"DELETE", "/feature-flags"},
		{"GET", "/version-check"},
		{"GET", "/version-changelog"},
		{"GET", "/debug/"},
		{"GET", "/debug/index.html"},
		{"GET", "/debug/pprof/"},
		{"GET", "/debug/pprof/cmdline"},
		{"GET", "/debug/conversation-stream"},
		{"GET", "/debug/stylebook"},
		{"GET", "/debug/histograms"},
		{"GET", "/debug/mcp"},
		{"POST", "/debug/loremipsum"},
		{"GET", "/mcp/login/linear"},
		{"HEAD", "/mcp/login/linear"},
		{"GET", "/mcp/oauth/callback"},
		{"GET", "/api/conversations"},
		{"POST", "/api/conversations/new"},
		{"POST", "/version"},
		{"POST", "/"},
		{"GET", "/assets/../settings"},
		{"GET", "/unknown-dynamic-endpoint"},
	}
	for _, tc := range blocked {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != http.StatusForbidden {
			t.Errorf("%s %s without header: got %d, want 403", tc.method, tc.path, w.Code)
		}

		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set("X-Exedev-Userid", "user123")
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Errorf("%s %s with header: got %d, want 200", tc.method, tc.path, w.Code)
		}
	}

	allowed := []struct{ method, path string }{
		{"GET", "/version"},
		{"HEAD", "/version"},
		{"GET", "/"},
		{"GET", "/index.html"},
		{"GET", "/assets/app-123.js"},
		{"GET", "/static/icon.png"},
		{"GET", "/main.js"},
		{"GET", "/styles.css"},
		{"GET", "/manifest.json"},
		{"GET", "/icon-192.png"},
		{"GET", "/c/my-convo"},
		{"GET", "/new"},
		{"GET", "/herds"},
	}
	for _, tc := range allowed {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != http.StatusOK {
			t.Errorf("%s %s without header: got %d, want 200", tc.method, tc.path, w.Code)
		}
	}
}

func TestCompressionHandler_CompressesResponse(t *testing.T) {
	t.Parallel()
	handler := compressionHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"message": "hello world"}`))
	}))

	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Header().Get("Content-Encoding") != "gzip" {
		t.Errorf("expected Content-Encoding: gzip, got %q", w.Header().Get("Content-Encoding"))
	}

	// Verify we can decompress the response
	gr, err := gzip.NewReader(bytes.NewReader(w.Body.Bytes()))
	if err != nil {
		t.Fatalf("failed to create gzip reader: %v", err)
	}
	defer gr.Close()

	body, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("failed to read gzip body: %v", err)
	}

	if !bytes.Contains(body, []byte("hello world")) {
		t.Errorf("decompressed body doesn't contain expected content: %s", body)
	}
}

func TestCompressionHandler_PrefersZstd(t *testing.T) {
	t.Parallel()
	handler := compressionHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"message": "hello world"}`))
	}))

	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate, br, zstd")
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if got := w.Header().Get("Content-Encoding"); got != "zstd" {
		t.Fatalf("Content-Encoding: got %q want zstd", got)
	}
	if got := w.Header().Get("Vary"); got != "Accept-Encoding" {
		t.Errorf("Vary: got %q want Accept-Encoding", got)
	}

	zr, err := zstd.NewReader(bytes.NewReader(w.Body.Bytes()), zstd.WithDecoderConcurrency(1))
	if err != nil {
		t.Fatalf("zstd reader: %v", err)
	}
	defer zr.Close()

	body, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("read zstd body: %v", err)
	}
	if !bytes.Contains(body, []byte("hello world")) {
		t.Errorf("decompressed body doesn't contain expected content: %s", body)
	}
}

func TestRoutesPreferZstd(t *testing.T) {
	t.Parallel()
	srv, _, _ := newTestServer(t)
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	tests := []struct {
		path     string
		validate func([]byte) bool
	}{
		{"/api/models", json.Valid},
		{"/c/compressed-page", func(body []byte) bool {
			return bytes.Contains(body, []byte("window.__SHELLEY_INIT__"))
		}},
	}
	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.Header.Set("Accept-Encoding", "gzip, deflate, br, zstd")
			w := httptest.NewRecorder()

			mux.ServeHTTP(w, req)

			if got := w.Header().Get("Content-Encoding"); got != "zstd" {
				t.Fatalf("Content-Encoding: got %q want zstd", got)
			}
			zr, err := zstd.NewReader(bytes.NewReader(w.Body.Bytes()), zstd.WithDecoderConcurrency(1))
			if err != nil {
				t.Fatalf("zstd reader: %v", err)
			}
			defer zr.Close()
			body, err := io.ReadAll(zr)
			if err != nil {
				t.Fatalf("read zstd body: %v", err)
			}
			if !tc.validate(body) {
				t.Fatalf("unexpected decoded response: %.100s", body)
			}
		})
	}
}

func TestCompressionHandler_SkipsWhenNoAcceptEncoding(t *testing.T) {
	t.Parallel()
	handler := compressionHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"message": "hello"}`))
	}))

	req := httptest.NewRequest("GET", "/test", nil)
	// No Accept-Encoding header
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Header().Get("Content-Encoding") != "" {
		t.Errorf("expected no Content-Encoding, got %q", w.Header().Get("Content-Encoding"))
	}

	if !bytes.Contains(w.Body.Bytes(), []byte("hello")) {
		t.Errorf("body doesn't contain expected content: %s", w.Body.String())
	}
}

// A "!" terminal's command, in its websocket URL, isn't logged: it runs as
// typed, so it may hold a secret.
func TestLoggerMiddlewareLeavesOutTerminalCommands(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	handler := LoggerMiddleware(slog.New(slog.NewTextHandler(&logs, nil)))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/exec-ws?cmd=curl+-u+me%3Ahunter2", nil))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/conversations?q=kept", nil))
	if got := logs.String(); strings.Contains(got, "hunter2") || !strings.Contains(got, "q=kept") {
		t.Fatalf("logs:\n%s", got)
	}
}
