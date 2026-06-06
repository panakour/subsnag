// Package hash implements the OpenSubtitles "moviehash" algorithm used to
// match local video files against subtitles in the OpenSubtitles database.
package hash

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
)

// ChunkSize is the number of bytes read from the start and end of a file when
// computing its moviehash (64 KiB).
const ChunkSize = 65536

// ErrFileTooSmall is returned by Compute when the input file is smaller than
// ChunkSize, in which case the moviehash is undefined.
var ErrFileTooSmall = errors.New("hash: file smaller than 64 KiB")

// Compute returns the OpenSubtitles "moviehash" of the file at path as a
// 16-character lowercase hexadecimal string.
//
// The hash is the lower 64 bits of the sum of the file size and every little
// endian 64-bit word in the first and last ChunkSize bytes of the file. Files
// smaller than ChunkSize cannot be hashed and yield ErrFileTooSmall.
func Compute(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("hash: open file: %w", err)
	}
	defer func() { _ = f.Close() }()

	fi, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("hash: stat file: %w", err)
	}

	size := fi.Size()
	if size < ChunkSize {
		return "", ErrFileTooSmall
	}

	sum := uint64(size)

	buf := make([]byte, ChunkSize)

	// First ChunkSize bytes.
	if _, err := io.ReadFull(f, buf); err != nil {
		return "", fmt.Errorf("hash: read head chunk: %w", err)
	}
	sum += sumWords(buf)

	// Last ChunkSize bytes.
	if _, err := f.Seek(size-ChunkSize, io.SeekStart); err != nil {
		return "", fmt.Errorf("hash: seek to tail chunk: %w", err)
	}
	if _, err := io.ReadFull(f, buf); err != nil {
		return "", fmt.Errorf("hash: read tail chunk: %w", err)
	}
	sum += sumWords(buf)

	return fmt.Sprintf("%016x", sum), nil
}

// sumWords returns the sum of every little-endian 64-bit word in buf. A trailing
// partial word (fewer than 8 bytes) is ignored.
func sumWords(buf []byte) uint64 {
	var s uint64
	for i := 0; i+8 <= len(buf); i += 8 {
		s += binary.LittleEndian.Uint64(buf[i : i+8])
	}
	return s
}
