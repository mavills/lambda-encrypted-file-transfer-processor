// Package storage provides interfaces and implementations for file storage operations.
package storage

import (
	"context"
	"errors"
	"io"
	"time"
)

// Common errors for storage operations.
var (
	ErrNotFound      = errors.New("file not found")
	ErrAccessDenied  = errors.New("access denied")
	ErrInvalidPath   = errors.New("invalid path")
	ErrAlreadyExists = errors.New("file already exists")
)

// FileInfo contains metadata about a file.
type FileInfo struct {
	// Name is the base name of the file (without directory path).
	Name string
	// Path is the full path to the file.
	Path string
	// Size is the file size in bytes.
	Size int64
	// ModTime is the last modification time.
	ModTime time.Time
	// IsDir indicates if this is a directory.
	IsDir bool
}

// Store defines the interface for storage backends (S3, SFTP, etc.).
// All implementations must support streaming operations to minimize memory usage.
type Store interface {
	// List returns all files matching the given path pattern.
	// The path may contain glob patterns (e.g., "/incoming/*.csv").
	// Returns only files, not directories.
	List(ctx context.Context, path string) ([]FileInfo, error)

	// Stat returns metadata for a single file.
	// Returns ErrNotFound if the file does not exist.
	Stat(ctx context.Context, path string) (FileInfo, error)

	// Reader returns a reader for the file at the given path.
	// The caller is responsible for closing the reader.
	// Returns ErrNotFound if the file does not exist.
	Reader(ctx context.Context, path string) (io.ReadCloser, error)

	// Writer returns a writer for the file at the given path.
	// The caller is responsible for closing the writer to complete the upload.
	// If the file already exists, it will be overwritten.
	Writer(ctx context.Context, path string) (io.WriteCloser, error)

	// Close releases any resources held by the store.
	Close() error
}

