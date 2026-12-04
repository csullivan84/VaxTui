// Package socketpath names the Unix socket `shelley client` uses when no
// other is given. It is its own package so the bash tool can block it
// without importing the client.
package socketpath

import (
	"os"
	"path/filepath"
)

// Default returns the default Unix socket path (~/.config/shelley/shelley.sock).
func Default() string {
	configDir := os.Getenv("XDG_CONFIG_HOME")
	if configDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = "/tmp"
		}
		configDir = filepath.Join(home, ".config")
	}
	return filepath.Join(configDir, "shelley", "shelley.sock")
}
