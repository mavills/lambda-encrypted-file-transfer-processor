package pipeline

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/mavills/sftp-pgp-go/pkg/crypto"
	"github.com/mavills/sftp-pgp-go/pkg/storage"
	"github.com/mavills/sftp-pgp-go/pkg/sync"
)

func TestProcessor_Process(t *testing.T) {
	ctx := context.Background()
	processor := NewProcessor()

	t.Run("successful transfer", func(t *testing.T) {
		sourceStore := storage.NewMockStore()
		destStore := storage.NewMockStore()

		content := []byte("test file content")
		sourceStore.AddFile(storage.FileInfo{
			Name: "test.csv",
			Path: "incoming/test.csv",
			Size: int64(len(content)),
		}, content)

		result := processor.Process(ctx, Job{
			SourceStore: sourceStore,
			SourcePath:  "incoming/test.csv",
			DestStore:   destStore,
			DestPath:    "processed/test.csv",
		})

		if result.Error != nil {
			t.Fatalf("unexpected error: %v", result.Error)
		}

		if result.BytesTransferred != int64(len(content)) {
			t.Errorf("expected %d bytes transferred, got %d", len(content), result.BytesTransferred)
		}

		// Verify file was written to destination
		destFile, ok := destStore.GetFile("processed/test.csv")
		if !ok {
			t.Fatal("file not found in destination store")
		}
		if string(destFile.Content) != string(content) {
			t.Errorf("content mismatch: expected %q, got %q", content, destFile.Content)
		}
	})

	t.Run("source file not found", func(t *testing.T) {
		sourceStore := storage.NewMockStore()
		destStore := storage.NewMockStore()

		result := processor.Process(ctx, Job{
			SourceStore: sourceStore,
			SourcePath:  "nonexistent.csv",
			DestStore:   destStore,
			DestPath:    "output.csv",
		})

		if result.Error == nil {
			t.Fatal("expected error, got nil")
		}
	})

	t.Run("with transform", func(t *testing.T) {
		sourceStore := storage.NewMockStore()
		destStore := storage.NewMockStore()

		content := []byte("original content")
		sourceStore.AddFile(storage.FileInfo{
			Name: "test.txt",
			Path: "test.txt",
			Size: int64(len(content)),
		}, content)

		// Use NoOpTransform for testing
		transform := &crypto.NoOpTransform{}

		result := processor.Process(ctx, Job{
			SourceStore: sourceStore,
			SourcePath:  "test.txt",
			DestStore:   destStore,
			DestPath:    "output.txt",
			Transform:   transform,
		})

		if result.Error != nil {
			t.Fatalf("unexpected error: %v", result.Error)
		}

		// Verify content is unchanged with NoOpTransform
		destFile, ok := destStore.GetFile("output.txt")
		if !ok {
			t.Fatal("file not found in destination store")
		}
		if string(destFile.Content) != string(content) {
			t.Errorf("content mismatch: expected %q, got %q", content, destFile.Content)
		}
	})

	t.Run("context cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel() // Cancel immediately

		sourceStore := storage.NewMockStore()
		destStore := storage.NewMockStore()

		result := processor.Process(ctx, Job{
			SourceStore: sourceStore,
			SourcePath:  "test.csv",
			DestStore:   destStore,
			DestPath:    "output.csv",
		})

		if result.Error == nil {
			t.Fatal("expected error due to cancelled context")
		}
	})
}

func TestProcessor_ProcessBatch(t *testing.T) {
	ctx := context.Background()
	processor := NewProcessor()

	t.Run("multiple files with mixed results", func(t *testing.T) {
		sourceStore := storage.NewMockStore()
		destStore := storage.NewMockStore()

		// Add one file that exists
		content1 := []byte("content 1")
		sourceStore.AddFile(storage.FileInfo{
			Name: "exists.csv",
			Path: "exists.csv",
			Size: int64(len(content1)),
		}, content1)

		jobs := []Job{
			{
				SourceStore: sourceStore,
				SourcePath:  "exists.csv",
				DestStore:   destStore,
				DestPath:    "output1.csv",
			},
			{
				SourceStore: sourceStore,
				SourcePath:  "missing.csv",
				DestStore:   destStore,
				DestPath:    "output2.csv",
			},
		}

		result := processor.ProcessBatch(ctx, jobs)

		if len(result.Successful) != 1 {
			t.Errorf("expected 1 successful, got %d", len(result.Successful))
		}
		if len(result.Failed) != 1 {
			t.Errorf("expected 1 failed, got %d", len(result.Failed))
		}
		if result.TotalBytes != int64(len(content1)) {
			t.Errorf("expected %d total bytes, got %d", len(content1), result.TotalBytes)
		}
	})

	t.Run("all successful", func(t *testing.T) {
		sourceStore := storage.NewMockStore()
		destStore := storage.NewMockStore()

		for i := 0; i < 3; i++ {
			content := []byte("content")
			sourceStore.AddFile(storage.FileInfo{
				Name: "file" + string(rune('0'+i)) + ".csv",
				Path: "file" + string(rune('0'+i)) + ".csv",
				Size: int64(len(content)),
			}, content)
		}

		jobs := []Job{
			{SourceStore: sourceStore, SourcePath: "file0.csv", DestStore: destStore, DestPath: "out0.csv"},
			{SourceStore: sourceStore, SourcePath: "file1.csv", DestStore: destStore, DestPath: "out1.csv"},
			{SourceStore: sourceStore, SourcePath: "file2.csv", DestStore: destStore, DestPath: "out2.csv"},
		}

		result := processor.ProcessBatch(ctx, jobs)

		if len(result.Successful) != 3 {
			t.Errorf("expected 3 successful, got %d", len(result.Successful))
		}
		if len(result.Failed) != 0 {
			t.Errorf("expected 0 failed, got %d", len(result.Failed))
		}
	})
}

func TestProcessor_Sync(t *testing.T) {
	ctx := context.Background()
	processor := NewProcessor()

	t.Run("sync with filename only strategy", func(t *testing.T) {
		sourceStore := storage.NewMockStore()
		destStore := storage.NewMockStore()

		// Add files to source
		content1 := []byte("new file content")
		content2 := []byte("existing file content")
		sourceStore.AddFile(storage.FileInfo{
			Name:    "new.csv",
			Path:    "new.csv",
			Size:    int64(len(content1)),
			ModTime: time.Now(),
		}, content1)
		sourceStore.AddFile(storage.FileInfo{
			Name:    "existing.csv",
			Path:    "existing.csv",
			Size:    int64(len(content2)),
			ModTime: time.Now(),
		}, content2)

		// Add existing file to destination
		destStore.AddFile(storage.FileInfo{
			Name:    "existing.csv",
			Path:    "dest/existing.csv",
			Size:    100,
			ModTime: time.Now(),
		}, []byte("old content"))

		result, err := processor.Sync(ctx, SyncConfig{
			SourceStore: sourceStore,
			DestStore:   destStore,
			SourcePath:  "",
			DestPrefix:  "dest",
			Strategy:    sync.NewStrategy(sync.StrategyFilenameOnly),
		})

		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// Only new.csv should be transferred (existing.csv already exists)
		if len(result.Successful) != 1 {
			t.Errorf("expected 1 successful transfer, got %d", len(result.Successful))
		}
	})

	t.Run("sync with extension change", func(t *testing.T) {
		sourceStore := storage.NewMockStore()
		destStore := storage.NewMockStore()

		content := []byte("encrypted content")
		sourceStore.AddFile(storage.FileInfo{
			Name:    "data.csv.pgp",
			Path:    "data.csv.pgp",
			Size:    int64(len(content)),
			ModTime: time.Now(),
		}, content)

		result, err := processor.Sync(ctx, SyncConfig{
			SourceStore: sourceStore,
			DestStore:   destStore,
			SourcePath:  "",
			DestPrefix:  "decrypted",
			Strategy:    sync.NewStrategy(sync.StrategyFilenameOnly),
			FileExtensionChange: &sync.ExtensionChange{
				Remove: ".pgp",
			},
		})

		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if len(result.Successful) != 1 {
			t.Fatalf("expected 1 successful transfer, got %d", len(result.Successful))
		}

		// Verify the destination path has .pgp removed
		if result.Successful[0].DestPath != "decrypted/data.csv" {
			t.Errorf("expected dest path 'decrypted/data.csv', got %q", result.Successful[0].DestPath)
		}
	})
}

// MockTransform is a simple transform for testing.
type MockTransform struct {
	prefix []byte
}

func (m *MockTransform) Wrap(reader io.Reader) (io.Reader, error) {
	return &prefixReader{prefix: m.prefix, reader: reader}, nil
}

type prefixReader struct {
	prefix      []byte
	reader      io.Reader
	prefixSent  bool
}

func (p *prefixReader) Read(buf []byte) (int, error) {
	if !p.prefixSent {
		p.prefixSent = true
		n := copy(buf, p.prefix)
		return n, nil
	}
	return p.reader.Read(buf)
}

