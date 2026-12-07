package db

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// A deferred foreign-key violation succeeds in the callback but fails COMMIT.
// Callers (including persisted disk-notice dismissal) must see that failure.
func TestPoolTxCommitError(t *testing.T) {
	t.Parallel()
	database := setupTestDB(t)
	p := database.Pool()
	ctx := context.Background()
	if err := p.Exec(ctx, `
		CREATE TABLE commit_parent (id INTEGER PRIMARY KEY);
		CREATE TABLE commit_child (parent_id INTEGER REFERENCES commit_parent(id) DEFERRABLE INITIALLY DEFERRED);
	`); err != nil {
		t.Fatal(err)
	}
	commits := 0
	p.OnCommit(func() { commits++ })
	err := p.Tx(ctx, func(ctx context.Context, tx *Tx) error {
		_, err := tx.Conn().ExecContext(ctx, "INSERT INTO commit_child VALUES (42)")
		if err != nil {
			t.Fatalf("insert should succeed until commit: %v", err)
		}
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "commit") {
		t.Fatalf("Tx error = %v, want commit error", err)
	}
	if commits != 0 {
		t.Fatalf("failed commit fired %d hooks", commits)
	}
	var count int
	if err := p.Rx(ctx, func(ctx context.Context, rx *Rx) error {
		return rx.Conn().QueryRowContext(ctx, "SELECT count(*) FROM commit_child").Scan(&count)
	}); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("failed commit left %d rows", count)
	}
	if err := p.Tx(ctx, func(ctx context.Context, tx *Tx) error {
		_, err := tx.Conn().ExecContext(ctx, "INSERT INTO commit_parent VALUES (42); INSERT INTO commit_child VALUES (42)")
		return err
	}); err != nil {
		t.Fatalf("connection was not usable after rollback: %v", err)
	}
	if commits != 1 {
		t.Fatalf("successful commit fired %d hooks, want 1", commits)
	}
}

func TestPoolTxPanicRollsBack(t *testing.T) {
	t.Parallel()
	database := setupTestDB(t)
	p := database.Pool()
	ctx := context.Background()
	if err := p.Exec(ctx, "CREATE TABLE panic_items (id INTEGER PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	commits := 0
	p.OnCommit(func() { commits++ })

	var recovered any
	func() {
		defer func() { recovered = recover() }()
		_ = p.Tx(ctx, func(ctx context.Context, tx *Tx) error {
			if _, err := tx.Conn().ExecContext(ctx, "INSERT INTO panic_items VALUES (1)"); err != nil {
				t.Fatalf("insert failed: %v", err)
			}
			panic("boom")
		})
	}()
	if recovered != "boom" {
		t.Fatalf("recovered = %v, want %q", recovered, "boom")
	}
	if commits != 0 {
		t.Fatalf("panicking Tx fired %d commit hooks, want 0", commits)
	}
	var count int
	if err := p.Rx(ctx, func(ctx context.Context, rx *Rx) error {
		return rx.Conn().QueryRowContext(ctx, "SELECT count(*) FROM panic_items").Scan(&count)
	}); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("panicking Tx left %d committed rows, want 0", count)
	}
	// Writer connection must be returned and usable for subsequent transactions.
	if err := p.Tx(ctx, func(ctx context.Context, tx *Tx) error {
		_, err := tx.Conn().ExecContext(ctx, "INSERT INTO panic_items VALUES (2)")
		return err
	}); err != nil {
		t.Fatalf("writer unusable after panic rollback: %v", err)
	}
	if commits != 1 {
		t.Fatalf("subsequent commit fired %d hooks, want 1", commits)
	}
}

func TestPoolRxRollbackErrorReturned(t *testing.T) {
	t.Parallel()
	p, err := NewPool(filepath.Join(t.TempDir(), "rx_rollback.db"), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	err = p.Rx(context.Background(), func(ctx context.Context, rx *Rx) error {
		// Closing the underlying conn forces the deferred ROLLBACK to fail.
		return rx.Conn().Close()
	})
	if !errors.Is(err, sql.ErrConnDone) || !strings.Contains(err.Error(), "rollback failed") {
		t.Fatalf("Rx error = %v, want rollback failed wrapping sql.ErrConnDone", err)
	}
}

func TestPoolBeginFailureDoesNotLeakConn(t *testing.T) {
	t.Parallel()
	p, err := NewPool(filepath.Join(t.TempDir(), "begin_fail.db"), 1)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// Force a non-SQLITE_BUSY error on BEGIN IMMEDIATE in Tx by opening a
	// transaction on the writer outside Tx.
	if err := p.Exec(ctx, "BEGIN;"); err != nil {
		t.Fatal(err)
	}
	err = p.Tx(ctx, func(ctx context.Context, tx *Tx) error {
		t.Fatal("Tx callback should not run when BEGIN fails")
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "Tx begin:") {
		t.Fatalf("Tx error = %v, want Tx begin error", err)
	}
	if len(p.writer) != 1 {
		t.Fatalf("writer channel len = %d after failed BEGIN, want 1", len(p.writer))
	}
	if err := p.Exec(ctx, "ROLLBACK;"); err != nil {
		t.Fatalf("writer unusable after failed BEGIN: %v", err)
	}
	if err := p.Tx(ctx, func(ctx context.Context, tx *Tx) error {
		_, err := tx.Conn().ExecContext(ctx, "CREATE TABLE ok (id INTEGER)")
		return err
	}); err != nil {
		t.Fatalf("subsequent Tx failed: %v", err)
	}

	// Force a non-SQLITE_BUSY error on BEGIN in Rx by opening a transaction on
	// the single reader connection.
	rconn := <-p.readers
	if _, err := rconn.ExecContext(ctx, "BEGIN;"); err != nil {
		p.readers <- rconn
		t.Fatal(err)
	}
	p.readers <- rconn

	err = p.Rx(ctx, func(ctx context.Context, rx *Rx) error {
		t.Fatal("Rx callback should not run when BEGIN fails")
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "Rx begin:") {
		t.Fatalf("Rx error = %v, want Rx begin error", err)
	}
	if len(p.readers) != 1 {
		t.Fatalf("readers channel len = %d after failed BEGIN, want 1", len(p.readers))
	}
	rconn = <-p.readers
	if _, err := rconn.ExecContext(ctx, "ROLLBACK;"); err != nil {
		p.readers <- rconn
		t.Fatal(err)
	}
	p.readers <- rconn

	if err := p.Rx(ctx, func(ctx context.Context, rx *Rx) error {
		var n int
		return rx.Conn().QueryRowContext(ctx, "SELECT count(*) FROM ok").Scan(&n)
	}); err != nil {
		t.Fatalf("subsequent Rx failed: %v", err)
	}

	if err := p.Close(); err != nil {
		t.Fatalf("Pool.Close: %v", err)
	}
}

func TestMigratePropagatesCheckError(t *testing.T) {
	t.Parallel()
	database, err := New(Config{DSN: filepath.Join(t.TempDir(), "migrate_err.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	err = database.Migrate(canceledCtx)
	if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "check migrations table") {
		t.Fatalf("Migrate(canceled) = %v, want check migrations table wrapping context.Canceled", err)
	}

	// Fresh DB without migrations table (sql.ErrNoRows) should migrate cleanly.
	if err := database.Migrate(context.Background()); err != nil {
		t.Fatalf("Migrate(fresh) = %v, want nil", err)
	}
}
