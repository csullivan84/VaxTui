package client

import (
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
)

const secretUsage = `Usage:
  shelley secret [-url URL] ID      Write a secret to a temporary file (mode 0600) and print its path
  shelley secret [-url URL] ls      List stored secrets as JSON lines (metadata only, never values)
  shelley secret [-url URL] rm ID   Delete a stored secret

Secrets expire a day after they were sent.

-url defaults to unix://$SHELLEY_SOCKET, which Shelley sets for the
commands it runs.
`

// RunSecret is the entry point for "shelley secret [args...]".
func RunSecret(args []string) {
	os.Exit(runSecret(args, os.Stdout, os.Stderr))
}

func runSecret(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("secret", flag.ContinueOnError)
	serverURL := fs.String("url", defaultClientURL(), "")
	pos, err := parse(fs, args, 1, 2)
	if err == nil {
		switch pos[0] {
		case "ls":
			if len(pos) != 1 {
				err = usageError("ls takes no arguments")
			} else if err = listSecrets(*serverURL, stdout); err == nil {
				return 0
			}
		case "rm":
			if len(pos) != 2 {
				err = usageError("rm requires a secret ID")
			} else if err = deleteSecret(*serverURL, pos[1]); err == nil {
				return 0
			}
		default:
			if len(pos) != 1 {
				err = usageError("wrong number of arguments")
			} else {
				var path string
				if path, err = readSecret(*serverURL, pos[0]); err == nil {
					fmt.Fprintln(stdout, path)
					return 0
				}
			}
		}
	}
	var ue usageError
	switch {
	case errors.Is(err, flag.ErrHelp):
		fmt.Fprint(stdout, secretUsage)
		return 0
	case errors.As(err, &ue):
		fmt.Fprintf(stderr, "shelley secret: %v\n\n%s", err, secretUsage)
		return 2
	}
	fmt.Fprintf(stderr, "shelley secret: %v\n", err)
	return 1
}

func listSecrets(serverURL string, stdout io.Writer) error {
	hc, base, err := (&clientConfig{serverURL: serverURL}).newHTTPClient()
	if err != nil {
		return err
	}
	resp, err := hc.Get(base + "/api/secrets")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		return errors.New(cmp.Or(strings.TrimSpace(string(b)), resp.Status))
	}
	var secrets []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&secrets); err != nil {
		return err
	}
	enc := json.NewEncoder(stdout)
	for _, s := range secrets {
		if err := enc.Encode(s); err != nil {
			return err
		}
	}
	return nil
}

func deleteSecret(serverURL, id string) error {
	hc, base, err := (&clientConfig{serverURL: serverURL}).newHTTPClient()
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodDelete, base+"/api/secrets/"+url.PathEscape(id), nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Shelley-Request", "1")
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		return errors.New(cmp.Or(strings.TrimSpace(string(b)), resp.Status))
	}
	return nil
}

// readSecret writes secret id to a new temporary file and returns its path.
func readSecret(serverURL, id string) (path string, err error) {
	hc, base, err := (&clientConfig{serverURL: serverURL}).newHTTPClient()
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp("", "shelley-secret-*")
	if err != nil {
		return "", err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(f.Name())
		}
	}()
	req, err := http.NewRequest(http.MethodPost, base+"/api/secrets/"+url.PathEscape(id)+"/reveal", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("X-Shelley-Request", "1")
	resp, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		return "", errors.New(cmp.Or(strings.TrimSpace(string(b)), resp.Status))
	}
	var out struct {
		Value string `json:"value"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	if _, err := f.WriteString(out.Value); err != nil {
		return "", err
	}
	return f.Name(), nil
}
