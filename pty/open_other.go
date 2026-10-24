//go:build !linux

package pty

import (
	"os"

	creackpty "github.com/creack/pty"
)

// open allocates a PTY with github.com/creack/pty, whose masters block. On
// macOS its Open hands TIOCPTYGNAME a stack buffer much as on Linux it
// hands TIOCGPTN one (see open_linux.go); replacing it waits for a Mac to
// test on.
func open() (master, slave *os.File, err error) { return creackpty.Open() }
