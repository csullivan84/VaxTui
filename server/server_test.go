package server

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestServerCleanupPrunesStaleTempFiles(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)

	staleDir := filepath.Join(tmp, "shelley-output-stale1")
	if err := os.MkdirAll(staleDir, 0o700); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-10 * 24 * time.Hour)
	if err := os.Chtimes(staleDir, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	srv, _, _ := newTestServer(t)

	// First Cleanup prunes stale temp files.
	srv.Cleanup()
	if _, err := os.Stat(staleDir); !os.IsNotExist(err) {
		t.Fatalf("expected stale temp dir to be pruned on first Cleanup, err=%v", err)
	}

	// Create another stale dir; an immediate second Cleanup should be throttled.
	staleDir2 := filepath.Join(tmp, "shelley-output-stale2")
	if err := os.MkdirAll(staleDir2, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(staleDir2, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	srv.Cleanup()
	if _, err := os.Stat(staleDir2); err != nil {
		t.Fatalf("expected second Cleanup within 1h to skip temp pruning, err=%v", err)
	}

	// Once lastTempPrune is more than an hour old, Cleanup prunes again.
	srv.mu.Lock()
	srv.lastTempPrune = time.Now().Add(-2 * time.Hour)
	srv.mu.Unlock()

	srv.Cleanup()
	if _, err := os.Stat(staleDir2); !os.IsNotExist(err) {
		t.Fatalf("expected stale temp dir to be pruned after interval elapsed, err=%v", err)
	}
}
