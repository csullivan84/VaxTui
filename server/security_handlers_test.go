package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"shelley.exe.dev/claudetool/browse"
	"shelley.exe.dev/db"
)

func TestGetSettingsFiltersInternalKeys(t *testing.T) {
	t.Parallel()
	srv, database, _ := newTestServer(t)

	// Populate both public and internal/secret settings.
	if err := database.SetSetting(t.Context(), "auto_upgrade", "true"); err != nil {
		t.Fatal(err)
	}
	if err := database.SetSetting(t.Context(), cacheMasterSecretKey, "top-secret-master-key-material"); err != nil {
		t.Fatal(err)
	}
	if err := database.SetSetting(t.Context(), "internal.daily_spend", `{"day":"2026-01-01","spent_usd":1}`); err != nil {
		t.Fatal(err)
	}
	if err := database.SetSetting(t.Context(), db.ResumeAfterUpgradeSettingKey, "1"); err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	srv.handleGetSettings(w, httptest.NewRequest(http.MethodGet, "/settings", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET /settings: status %d: %s", w.Code, w.Body.String())
	}

	var got map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode settings: %v", err)
	}
	if got["auto_upgrade"] != "true" {
		t.Errorf("auto_upgrade = %q, want true", got["auto_upgrade"])
	}
	for _, forbidden := range []string{cacheMasterSecretKey, "internal.daily_spend", db.ResumeAfterUpgradeSettingKey} {
		if _, exists := got[forbidden]; exists {
			t.Errorf("GET /settings leaked internal key %q", forbidden)
		}
	}
	if strings.Contains(w.Body.String(), "top-secret-master-key-material") {
		t.Errorf("GET /settings body leaked master secret: %s", w.Body.String())
	}
}

func TestHandleReadPrivateCacheControl(t *testing.T) {
	t.Parallel()
	srv, _, _ := newTestServer(t)

	if err := os.MkdirAll(browse.UploadDir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.CreateTemp(browse.UploadDir, "read-cache-test-*.png")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(f.Name()) })
	if _, err := f.Write([]byte{0x89, 0x50, 0x4E, 0x47}); err != nil {
		t.Fatal(err)
	}
	f.Close()

	w := httptest.NewRecorder()
	srv.handleRead(w, httptest.NewRequest(http.MethodGet, "/api/read?path="+url.QueryEscape(f.Name()), nil))
	if w.Code != http.StatusOK {
		t.Fatalf("handleRead: status %d: %s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Cache-Control"); got != "private, max-age=300" {
		t.Errorf("Cache-Control = %q, want %q", got, "private, max-age=300")
	}
}

func TestHandleReadFileRejectsNonRegularFiles(t *testing.T) {
	t.Parallel()
	srv, _, _ := newTestServer(t)

	fifoPath := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(fifoPath, 0o600); err != nil {
		t.Fatal(err)
	}

	for _, p := range []string{fifoPath, "/dev/null"} {
		w := httptest.NewRecorder()
		srv.handleReadFile(w, httptest.NewRequest(http.MethodGet, "/api/read-file?path="+url.QueryEscape(p), nil))
		if w.Code != http.StatusBadRequest {
			t.Errorf("handleReadFile(%q): status %d, want 400 (%s)", p, w.Code, w.Body.String())
		}
	}

	// Regular files still work.
	regPath := filepath.Join(t.TempDir(), "hello.txt")
	if err := os.WriteFile(regPath, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	srv.handleReadFile(w, httptest.NewRequest(http.MethodGet, "/api/read-file?path="+url.QueryEscape(regPath), nil))
	if w.Code != http.StatusOK {
		t.Fatalf("handleReadFile(%q): status %d: %s", regPath, w.Code, w.Body.String())
	}
	var resp map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp["content"] != "hello" {
		t.Errorf("content = %q, want hello", resp["content"])
	}
}

func TestHandleWriteFileBodyLimit(t *testing.T) {
	t.Parallel()
	srv, _, _ := newTestServer(t)

	target := filepath.Join(t.TempDir(), "too-big.txt")
	oversized := `{"path":` + `"` + target + `","content":"` + strings.Repeat("a", maxEditableFileBytes+128*1024) + `"}`

	w := httptest.NewRecorder()
	srv.handleWriteFile(w, httptest.NewRequest(http.MethodPost, "/api/write-file", strings.NewReader(oversized)))
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for oversized write-file body, got %d: %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("oversized write should not create target file, err=%v", err)
	}
}

func TestSlashCommandHookEmptyStdoutShortCircuits(t *testing.T) {
	t.Parallel()
	srv, database, llmSvc := newTestServer(t)
	defer stopActiveConversationLoops(srv)

	slashDir := filepath.Join(srv.hooksDir, "slash")
	if err := os.MkdirAll(slashDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(slashDir, "quiet"), []byte("#!/bin/sh\n# Handle silently with empty stdout\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Existing conversation via handleChatConversation.
	conv, err := database.CreateConversation(t.Context(), nil, true, nil, nil, db.ConversationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(ChatRequest{Message: "/quiet do something", Model: "predictable"})
	w := httptest.NewRecorder()
	srv.handleChatConversation(w, httptest.NewRequest(http.MethodPost, "/api/conversation/"+conv.ConversationID+"/chat", strings.NewReader(string(body))), conv.ConversationID)
	if w.Code != http.StatusAccepted {
		t.Fatalf("handleChatConversation: status %d: %s", w.Code, w.Body.String())
	}
	var chatResp map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &chatResp); err != nil {
		t.Fatal(err)
	}
	if chatResp["status"] != "handled" {
		t.Errorf("chat status = %q, want handled", chatResp["status"])
	}
	msgs, err := database.ListMessages(t.Context(), conv.ConversationID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		if m.Type == string(db.MessageTypeUser) {
			t.Fatalf("empty-stdout slash hook should not record a user message: %+v", m)
		}
	}
	if reqs := llmSvc.GetRecentRequests(); len(reqs) != 0 {
		t.Fatalf("empty-stdout slash hook should not call LLM, got %d requests", len(reqs))
	}

	// 2. New conversation via handleNewConversation.
	newBody, _ := json.Marshal(ChatRequest{Message: "/quiet start", Model: "predictable", Cwd: t.TempDir()})
	w2 := httptest.NewRecorder()
	srv.handleNewConversation(w2, httptest.NewRequest(http.MethodPost, "/api/conversations/new", strings.NewReader(string(newBody))))
	if w2.Code != http.StatusCreated {
		t.Fatalf("handleNewConversation: status %d: %s", w2.Code, w2.Body.String())
	}
	var newResp map[string]string
	if err := json.Unmarshal(w2.Body.Bytes(), &newResp); err != nil {
		t.Fatal(err)
	}
	if newResp["status"] != "handled" || newResp["conversation_id"] == "" {
		t.Fatalf("newResp = %+v, want status=handled and conversation_id", newResp)
	}
	msgs2, err := database.ListMessages(t.Context(), newResp["conversation_id"])
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs2 {
		if m.Type == string(db.MessageTypeUser) {
			t.Fatalf("empty-stdout slash hook on new conversation should not record a user message: %+v", m)
		}
	}
	if reqs := llmSvc.GetRecentRequests(); len(reqs) != 0 {
		t.Fatalf("empty-stdout slash hook on new conversation should not call LLM, got %d requests", len(reqs))
	}
}
