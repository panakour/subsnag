package hash

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func writeTempFile(t *testing.T, data []byte) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "video.bin")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write temp file: %v", err)
	}
	return path
}

func TestComputeAllZero(t *testing.T) {
	path := writeTempFile(t, make([]byte, 200000))

	got, err := Compute(path)
	if err != nil {
		t.Fatalf("Compute returned error: %v", err)
	}

	want := fmt.Sprintf("%016x", 200000)
	if got != want {
		t.Fatalf("Compute = %q, want %q", got, want)
	}
	if want != "0000000000030d40" {
		t.Fatalf("sanity check failed: want literal 0000000000030d40, got %q", want)
	}
}

func TestComputeFileTooSmall(t *testing.T) {
	path := writeTempFile(t, make([]byte, 1000))

	_, err := Compute(path)
	if !errors.Is(err, ErrFileTooSmall) {
		t.Fatalf("Compute error = %v, want ErrFileTooSmall", err)
	}
}

func TestComputeFirstWordSet(t *testing.T) {
	data := make([]byte, 200000)
	data[0] = 1 // little-endian uint64 = 1 in the first 8-byte word.

	path := writeTempFile(t, data)

	got, err := Compute(path)
	if err != nil {
		t.Fatalf("Compute returned error: %v", err)
	}

	want := fmt.Sprintf("%016x", uint64(200001))
	if got != want {
		t.Fatalf("Compute = %q, want %q", got, want)
	}
}
