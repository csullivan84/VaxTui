package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"shelley.exe.dev/db"
	"shelley.exe.dev/db/generated"
)

func newOAuthTestDB(t *testing.T) *db.DB {
	t.Helper()
	database, err := db.New(db.Config{DSN: filepath.Join(t.TempDir(), "test.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if err := database.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	return database
}

func insertTestMCPServer(t *testing.T, database *db.DB, name string) {
	t.Helper()
	err := database.QueriesTx(t.Context(), func(q *generated.Queries) error {
		_, err := q.CreateMCPServer(t.Context(), generated.CreateMCPServerParams{
			Name: name, Url: "https://example.test/mcp", Headers: "{}",
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestMCPOAuthEncryptedAtRest(t *testing.T) {
	t.Parallel()
	database := newOAuthTestDB(t)
	insertTestMCPServer(t, database, "srv-a")
	insertTestMCPServer(t, database, "srv-b")

	m := NewManager(database, func(s string) string { return "/mcp/login/" + s })
	t.Cleanup(m.Close)

	client := &oauth2.Config{
		ClientID:     "client-id-123",
		ClientSecret: "super-secret-client-secret",
		Endpoint: oauth2.Endpoint{
			AuthURL:  "https://auth.example.test/authorize",
			TokenURL: "https://auth.example.test/token",
		},
	}
	tok := &oauth2.Token{
		AccessToken:  "access-secret-xyz",
		RefreshToken: "refresh-secret-abc",
		TokenType:    "Bearer",
		Expiry:       time.Now().Add(time.Hour).UTC().Truncate(time.Second),
	}

	if err := m.save("srv-a", nil, client, tok); err != nil {
		t.Fatalf("save: %v", err)
	}

	// Key file sits beside the database with 0600 permissions.
	keyPath := filepath.Join(filepath.Dir(database.Path()), "mcp-oauth.key")
	fi, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("key file: %v", err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("key file perm = %o, want 0600", fi.Mode().Perm())
	}

	// Raw database row must be encrypted and not contain any plaintext secrets.
	var row generated.McpOauth
	if err := database.Queries(t.Context(), func(q *generated.Queries) (err error) {
		row, err = q.GetMCPOAuth(t.Context(), "srv-a")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(row.Client, oauthEncPrefix) {
		t.Errorf("stored client missing prefix %q: %q", oauthEncPrefix, row.Client)
	}
	if !strings.HasPrefix(row.Token, oauthEncPrefix) {
		t.Errorf("stored token missing prefix %q: %q", oauthEncPrefix, row.Token)
	}
	for _, secret := range []string{client.ClientSecret, tok.AccessToken, tok.RefreshToken} {
		if strings.Contains(row.Client, secret) || strings.Contains(row.Token, secret) {
			t.Errorf("plaintext secret %q leaked into mcp_oauth row", secret)
		}
	}

	// A new Manager on the same DB decrypts the stored login cleanly.
	m2 := NewManager(database, func(s string) string { return "/mcp/login/" + s })
	t.Cleanup(m2.Close)
	gotClient, gotTok, err := m2.storedLogin(t.Context(), "srv-a")
	if err != nil {
		t.Fatalf("storedLogin: %v", err)
	}
	if gotClient.ClientID != client.ClientID || gotClient.ClientSecret != client.ClientSecret {
		t.Errorf("decrypted client = %+v, want %+v", gotClient, client)
	}
	if gotTok.AccessToken != tok.AccessToken || gotTok.RefreshToken != tok.RefreshToken {
		t.Errorf("decrypted token = %+v, want %+v", gotTok, tok)
	}

	// Copying ciphertext to another server name fails AAD verification.
	if err := database.QueriesTx(t.Context(), func(q *generated.Queries) error {
		return q.UpsertMCPOAuth(t.Context(), generated.UpsertMCPOAuthParams{
			ServerName: "srv-b", Client: row.Client, Token: row.Token,
		})
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m2.storedLogin(t.Context(), "srv-b"); err == nil {
		t.Error("expected AAD mismatch error when ciphertext is moved to another server")
	}

	// Swapping client and token columns fails AAD verification.
	if err := database.QueriesTx(t.Context(), func(q *generated.Queries) error {
		return q.UpsertMCPOAuth(t.Context(), generated.UpsertMCPOAuthParams{
			ServerName: "srv-a", Client: row.Token, Token: row.Client,
		})
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m2.storedLogin(t.Context(), "srv-a"); err == nil {
		t.Error("expected AAD mismatch error when client and token ciphertexts are swapped")
	}
}

func TestMCPOAuthLegacyPlaintextMigration(t *testing.T) {
	t.Parallel()
	database := newOAuthTestDB(t)
	insertTestMCPServer(t, database, "legacy")

	plainClient, _ := json.Marshal(&oauth2.Config{ClientID: "legacy-client", ClientSecret: "legacy-secret"})
	plainTok, _ := json.Marshal(&oauth2.Token{AccessToken: "legacy-access", RefreshToken: "legacy-refresh"})
	if err := database.QueriesTx(t.Context(), func(q *generated.Queries) error {
		return q.UpsertMCPOAuth(t.Context(), generated.UpsertMCPOAuthParams{
			ServerName: "legacy", Client: string(plainClient), Token: string(plainTok),
		})
	}); err != nil {
		t.Fatal(err)
	}

	m := NewManager(database, func(s string) string { return "/mcp/login/" + s })
	t.Cleanup(m.Close)

	gotClient, gotTok, err := m.storedLogin(t.Context(), "legacy")
	if err != nil {
		t.Fatalf("reading legacy plaintext row: %v", err)
	}
	if gotClient.ClientSecret != "legacy-secret" || gotTok.AccessToken != "legacy-access" {
		t.Fatalf("unexpected legacy login: client=%+v tok=%+v", gotClient, gotTok)
	}

	// Next save writes the row back encrypted.
	if err := m.save("legacy", nil, gotClient, gotTok); err != nil {
		t.Fatalf("re-saving legacy row: %v", err)
	}
	var row generated.McpOauth
	if err := database.Queries(t.Context(), func(q *generated.Queries) (err error) {
		row, err = q.GetMCPOAuth(t.Context(), "legacy")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(row.Client, oauthEncPrefix) || !strings.HasPrefix(row.Token, oauthEncPrefix) {
		t.Errorf("expected encrypted row after re-save, got client=%q token=%q", row.Client, row.Token)
	}
}
