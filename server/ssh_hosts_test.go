package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// masterSSH stands in for ssh's control master handling: a control socket
// is a file saying "live" (a running master) or anything else (a socket
// left by a master that died). Like ssh, starting a master where a socket
// file exists starts a plain connection instead, and says so in its log.
// Each start is recorded in starts.
const masterSSH = `#!/bin/sh
ctl= log= op=
while [ $# -gt 0 ]; do
  case $1 in
    -o) case $2 in ControlPath=*) ctl=${2#ControlPath=} ;; esac; shift 2 ;;
    -E) log=$2; shift 2 ;;
    -O) op=$2; shift 2 ;;
    -N|-f|-T) shift ;;
    --) shift; break ;;
    *) break ;;
  esac
done
if [ "$op" = check ]; then
  [ "$(cat "$ctl" 2>/dev/null)" = live ] && exit 0
  echo "Control socket connect($ctl): Connection refused" >&2
  exit 255
fi
if [ -e "$ctl" ] || [ -e "$(dirname "$ctl")/force-plain" ]; then
  echo "ControlSocket $ctl already exists, disabling multiplexing" >>"$log"
  echo plain >>STARTS
  exit 0
fi
echo live >"$ctl"
echo master >>STARTS
`

func useMasterSSH(t *testing.T, s *Server) (starts string) {
	t.Helper()
	dir := t.TempDir()
	starts = filepath.Join(dir, "starts")
	program := filepath.Join(dir, "ssh")
	if err := os.WriteFile(program, []byte(strings.ReplaceAll(masterSSH, "STARTS", starts)), 0o755); err != nil {
		t.Fatal(err)
	}
	s.sshHosts.program = program
	t.Cleanup(func() { os.RemoveAll(s.sshHosts.dir) })
	return starts
}

// A control socket left by a master that died (a crash, a reboot) is
// replaced by a new master, once, rather than every command starting
// another plain connection that never exits.
func TestSSHHostStaleControlSocket(t *testing.T) {
	t.Parallel()
	s, _, _ := newTestServer(t)
	starts := useMasterSSH(t, s)
	dir, err := s.sshHostDir()
	if err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(dir, sshHostKey("devbox")+".ctl")
	if err := os.WriteFile(socket, []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}

	for range 2 {
		if err := s.prepareSSHHost(t.Context(), "devbox"); err != nil {
			t.Fatalf("prepare with a stale socket: %v", err)
		}
	}
	if got, _ := os.ReadFile(starts); string(got) != "master\n" {
		t.Fatalf("starts = %q, want one master", got)
	}

	// A master ssh would not start is an error, not a plain connection.
	os.Remove(socket)
	if err := os.WriteFile(filepath.Join(dir, "force-plain"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.prepareSSHHost(t.Context(), "devbox"); err == nil || !strings.Contains(err.Error(), "disabling multiplexing") {
		t.Fatalf("prepare when no master starts: %v, want the log's reason", err)
	}
}
