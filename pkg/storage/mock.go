package storage

import (
	"bytes"
	"context"
	"io"
	"sync"
)

// MockStore is a mock implementation of Store for testing.
type MockStore struct {
	mu    sync.RWMutex
	files map[string]*MockFile
}

// MockFile represents a file in the mock store.
type MockFile struct {
	Info    FileInfo
	Content []byte
}

// NewMockStore creates a new MockStore.
func NewMockStore() *MockStore {
	return &MockStore{
		files: make(map[string]*MockFile),
	}
}

// AddFile adds a file to the mock store.
func (m *MockStore) AddFile(info FileInfo, content []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.files[info.Path] = &MockFile{
		Info:    info,
		Content: content,
	}
}

// GetFile retrieves a file from the mock store.
func (m *MockStore) GetFile(path string) (*MockFile, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	f, ok := m.files[path]
	return f, ok
}

// List implements Store.List.
func (m *MockStore) List(ctx context.Context, pathPattern string) ([]FileInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	var files []FileInfo
	for _, f := range m.files {
		if !f.Info.IsDir {
			files = append(files, f.Info)
		}
	}
	return files, nil
}

// Stat implements Store.Stat.
func (m *MockStore) Stat(ctx context.Context, path string) (FileInfo, error) {
	if err := ctx.Err(); err != nil {
		return FileInfo{}, err
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	f, ok := m.files[path]
	if !ok {
		return FileInfo{}, ErrNotFound
	}
	return f.Info, nil
}

// Reader implements Store.Reader.
func (m *MockStore) Reader(ctx context.Context, path string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	f, ok := m.files[path]
	if !ok {
		return nil, ErrNotFound
	}
	return io.NopCloser(bytes.NewReader(f.Content)), nil
}

// Writer implements Store.Writer.
func (m *MockStore) Writer(ctx context.Context, path string) (io.WriteCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return &mockWriter{
		store: m,
		path:  path,
		buf:   &bytes.Buffer{},
	}, nil
}

// Close implements Store.Close.
func (m *MockStore) Close() error {
	return nil
}

// mockWriter is a writer that stores content in the mock store on close.
type mockWriter struct {
	store *MockStore
	path  string
	buf   *bytes.Buffer
}

func (w *mockWriter) Write(p []byte) (n int, err error) {
	return w.buf.Write(p)
}

func (w *mockWriter) Close() error {
	w.store.mu.Lock()
	defer w.store.mu.Unlock()

	content := w.buf.Bytes()
	w.store.files[w.path] = &MockFile{
		Info: FileInfo{
			Name:  w.path,
			Path:  w.path,
			Size:  int64(len(content)),
			IsDir: false,
		},
		Content: content,
	}
	return nil
}

