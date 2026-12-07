package exescroll

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestClientProtocol(t *testing.T) {
	server, clientConn := net.Pipe()
	exitFile := filepath.Join(t.TempDir(), "exit")
	client := &Client{conn: clientConn, exitFile: exitFile}
	defer clientConn.Close()

	done := make(chan error, 1)
	go func() {
		defer server.Close()
		typ, payload, err := readFrame(server)
		if err != nil {
			done <- err
			return
		}
		if typ != messageData || !bytes.Equal(payload, []byte("hello")) {
			done <- io.ErrUnexpectedEOF
			return
		}
		var header [5]byte
		header[0] = messageData
		binary.LittleEndian.PutUint32(header[1:], 5)
		if err := writeAll(server, append(header[:], []byte("world")...)); err != nil {
			done <- err
			return
		}
		if err := os.WriteFile(exitFile, []byte("42\n"), 0o600); err != nil {
			done <- err
			return
		}
		done <- nil
	}()

	if err := client.SendInput([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	msg, err := client.Recv()
	if err != nil {
		t.Fatal(err)
	}
	if msg.Kind != MessageOutput || string(msg.Data) != "world" {
		t.Fatalf("output message = %+v", msg)
	}
	msg, err = client.Recv()
	if err != nil {
		t.Fatal(err)
	}
	if msg.Kind != MessageExit || msg.ExitCode != 42 {
		t.Fatalf("exit message = %+v", msg)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestResizePayloadUsesWinsizeLayout(t *testing.T) {
	server, clientConn := net.Pipe()
	client := &Client{conn: clientConn}
	defer clientConn.Close()

	done := make(chan []byte, 1)
	go func() {
		defer server.Close()
		typ, payload, err := readFrame(server)
		if err != nil || typ != messageWinch {
			done <- nil
			return
		}
		done <- payload
	}()
	if err := client.SendResize(120, 40); err != nil {
		t.Fatal(err)
	}
	payload := <-done
	if len(payload) != 8 || binary.LittleEndian.Uint16(payload[0:2]) != 40 || binary.LittleEndian.Uint16(payload[2:4]) != 120 {
		t.Fatalf("winsize payload = %v", payload)
	}
}

func TestSnapshotConnReadsScreenWithoutResizing(t *testing.T) {
	server, clientConn := net.Pipe()
	defer clientConn.Close()

	done := make(chan error, 1)
	go func() {
		defer server.Close()
		typ, payload, err := readFrame(server)
		if err != nil || typ != messageAttach || !bytes.Equal(payload, []byte{replayScreen}) {
			done <- io.ErrUnexpectedEOF
			return
		}
		typ, payload, err = readFrame(server)
		if err != nil || typ != messageDetach || len(payload) != 0 {
			done <- io.ErrUnexpectedEOF
			return
		}
		for _, chunk := range [][]byte{[]byte(clearScreenPreamble), []byte("Building\r\nContinue? [y/N] ")} {
			var header [5]byte
			header[0] = messageData
			binary.LittleEndian.PutUint32(header[1:], uint32(len(chunk)))
			if err := writeAll(server, append(header[:], chunk...)); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()

	got, err := snapshotConn(clientConn)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	want := clearScreenPreamble + "Building\r\nContinue? [y/N] "
	if string(got) != want {
		t.Fatalf("snapshot = %q, want %q", got, want)
	}
}

func TestSnapshotConnReturnsAfterDrainTimeoutWhenServerStaysOpen(t *testing.T) {
	server, clientConn := net.Pipe()
	defer clientConn.Close()
	release := make(chan struct{})
	defer close(release)

	go func() {
		defer server.Close()
		_, _, _ = readFrame(server) // attach
		_, _, _ = readFrame(server) // detach
		for _, chunk := range [][]byte{[]byte(clearScreenPreamble), []byte("Password: ")} {
			var header [5]byte
			header[0] = messageData
			binary.LittleEndian.PutUint32(header[1:], uint32(len(chunk)))
			_ = writeAll(server, append(header[:], chunk...))
		}
		<-release
	}()

	got, err := snapshotConn(clientConn)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(got, []byte("Password: ")) {
		t.Fatalf("snapshot = %q, want Password prompt", got)
	}
}
