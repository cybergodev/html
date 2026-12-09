//go:build unix

package html

// file_io_unix_internal_test.go — real non-regular-file behavior on Unix.
// Character devices and FIFOs are rejected by the pre-open type gate
// (ErrNotRegularFile): a FIFO blocks in open(2) until a writer appears, so
// reading it must fail before open, not during a capped read.

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// fifoGuardTimeout bounds each FIFO call below; if the pre-open type gate
// regresses and open(2) blocks on a writerless FIFO, the test fails fast
// instead of hanging CI. The blocked goroutine is abandoned — the test
// process exits after the failure.
const fifoGuardTimeout = 10 * time.Second

// callWithTimeoutGuard runs fn and fails the test if fn has not returned
// within fifoGuardTimeout. The timeout case runs on the test goroutine, so
// t.Fatalf is legal there; fn keeps running on its own goroutine.
func callWithTimeoutGuard(t *testing.T, fn func() error) error {
	t.Helper()
	errCh := make(chan error, 1)
	go func() { errCh <- fn() }()
	select {
	case err := <-errCh:
		return err
	case <-time.After(fifoGuardTimeout):
		t.Fatalf("call did not return within %s — non-regular-file open blocking regression", fifoGuardTimeout)
		return nil
	}
}

// createTestFIFO makes a writerless named pipe and returns its path,
// skipping platforms/filesystems where mkfifo is unavailable.
func createTestFIFO(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pipe.html")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skipf("mkfifo unavailable on this system: %v", err)
	}
	return path
}

// TestExtractFromFileRejectsNonRegularFiles covers the type gate for both
// non-regular shapes: character devices (/dev/zero) and FIFOs, on the plain
// validateAndReadFile path.
func TestExtractFromFileRejectsNonRegularFiles(t *testing.T) {
	t.Parallel()

	if _, err := os.Stat("/dev/zero"); err == nil {
		cfg := DefaultConfig()
		p, err := New(cfg)
		if err != nil {
			t.Fatalf("New() failed: %v", err)
		}
		defer func() { _ = p.Close() }()

		err = callWithTimeoutGuard(t, func() error {
			_, err := p.ExtractFromFile("/dev/zero")
			return err
		})
		if !errors.Is(err, ErrNotRegularFile) {
			t.Fatalf("ExtractFromFile(/dev/zero) error = %v, want ErrNotRegularFile", err)
		}
	} else {
		t.Log("/dev/zero not available; skipping the character-device case")
	}

	fifo := createTestFIFO(t)
	cfg := DefaultConfig()
	p, err := New(cfg)
	if err != nil {
		t.Fatalf("New() failed: %v", err)
	}
	defer func() { _ = p.Close() }()

	err = callWithTimeoutGuard(t, func() error {
		_, err := p.ExtractFromFile(fifo)
		return err
	})
	if !errors.Is(err, ErrNotRegularFile) {
		t.Fatalf("ExtractFromFile(fifo) error = %v, want ErrNotRegularFile", err)
	}
	var fileErr *FileError
	if !errors.As(err, &fileErr) {
		t.Fatalf("ExtractFromFile(fifo) error = %T, want *FileError", err)
	}
}

// TestReadContainedRejectsFIFOBeforeOpen pins the AllowedBaseDir path: a FIFO
// inside the allowed tree must be rejected by the pre-open Stat type gate,
// because readContained opens the target before resolving the base.
func TestReadContainedRejectsFIFOBeforeOpen(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	fifo := filepath.Join(base, "pipe.html")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("mkfifo unavailable on this system: %v", err)
	}

	cfg := DefaultConfig()
	cfg.AllowedBaseDir = base
	p, err := New(cfg)
	if err != nil {
		t.Fatalf("New() failed: %v", err)
	}
	defer func() { _ = p.Close() }()

	err = callWithTimeoutGuard(t, func() error {
		_, err := p.ExtractFromFile(fifo)
		return err
	})
	if !errors.Is(err, ErrNotRegularFile) {
		t.Fatalf("ExtractFromFile(fifo in base) error = %v, want ErrNotRegularFile", err)
	}
}
