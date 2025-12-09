// Package pipeline provides streaming file transfer with optional transformation.
package pipeline

import (
	"context"
	"fmt"
	"io"

	"github.com/mavills/sftp-pgp-go/pkg/crypto"
	"github.com/mavills/sftp-pgp-go/pkg/storage"
	"github.com/mavills/sftp-pgp-go/pkg/sync"
)

// Job represents a single file transfer job.
type Job struct {
	// SourceStore is the source storage backend.
	SourceStore storage.Store
	// SourcePath is the path to read from.
	SourcePath string
	// DestStore is the destination storage backend.
	DestStore storage.Store
	// DestPath is the path to write to.
	DestPath string
	// Transform is the optional transformation to apply (encrypt/decrypt).
	Transform crypto.Transform
}

// Result represents the result of a single file transfer.
type Result struct {
	// SourcePath is the source file path.
	SourcePath string
	// DestPath is the destination file path.
	DestPath string
	// BytesTransferred is the number of bytes written to destination.
	BytesTransferred int64
	// Error is non-nil if the transfer failed.
	Error error
}

// Processor handles streaming file transfers.
type Processor struct{}

// NewProcessor creates a new Processor.
func NewProcessor() *Processor {
	return &Processor{}
}

// Process executes a single file transfer job using streaming.
// This keeps memory usage constant regardless of file size by using io.Copy
// which maintains only a ~32KB internal buffer.
func (p *Processor) Process(ctx context.Context, job Job) Result {
	result := Result{
		SourcePath: job.SourcePath,
		DestPath:   job.DestPath,
	}

	// Get reader from source
	reader, err := job.SourceStore.Reader(ctx, job.SourcePath)
	if err != nil {
		result.Error = fmt.Errorf("failed to open source %s: %w", job.SourcePath, err)
		return result
	}
	defer reader.Close()

	// Apply transformation if specified
	var transformedReader io.Reader = reader
	if job.Transform != nil {
		transformedReader, err = job.Transform.Wrap(reader)
		if err != nil {
			result.Error = fmt.Errorf("failed to apply transform: %w", err)
			return result
		}
	}

	// Get writer to destination
	writer, err := job.DestStore.Writer(ctx, job.DestPath)
	if err != nil {
		result.Error = fmt.Errorf("failed to create destination %s: %w", job.DestPath, err)
		return result
	}

	// Stream the data using io.Copy (uses ~32KB buffer)
	bytesWritten, err := io.Copy(writer, transformedReader)
	if err != nil {
		writer.Close() // Best effort close
		result.Error = fmt.Errorf("failed to copy data: %w", err)
		return result
	}

	// Close the writer to complete the upload
	if err := writer.Close(); err != nil {
		result.Error = fmt.Errorf("failed to finalize destination: %w", err)
		return result
	}

	result.BytesTransferred = bytesWritten
	return result
}

// BatchResult contains the results of a batch transfer operation.
type BatchResult struct {
	// Successful is the list of successful transfers.
	Successful []Result
	// Failed is the list of failed transfers.
	Failed []Result
	// TotalBytes is the total bytes transferred across all successful transfers.
	TotalBytes int64
}

// ProcessBatch executes multiple file transfers, continuing on error.
// Returns results for all transfers, both successful and failed.
func (p *Processor) ProcessBatch(ctx context.Context, jobs []Job) BatchResult {
	var batch BatchResult

	for _, job := range jobs {
		// Check context before each job
		if err := ctx.Err(); err != nil {
			batch.Failed = append(batch.Failed, Result{
				SourcePath: job.SourcePath,
				DestPath:   job.DestPath,
				Error:      fmt.Errorf("context cancelled: %w", err),
			})
			continue
		}

		result := p.Process(ctx, job)
		if result.Error != nil {
			batch.Failed = append(batch.Failed, result)
		} else {
			batch.Successful = append(batch.Successful, result)
			batch.TotalBytes += result.BytesTransferred
		}
	}

	return batch
}

// SyncConfig contains configuration for a sync operation.
type SyncConfig struct {
	// SourceStore is the source storage backend.
	SourceStore storage.Store
	// DestStore is the destination storage backend.
	DestStore storage.Store
	// SourcePath is the path pattern on the source (may contain globs).
	SourcePath string
	// DestPrefix is the prefix for destination paths.
	DestPrefix string
	// StripSourcePrefix removes this prefix from source paths.
	StripSourcePrefix string
	// Transform is the optional transformation to apply.
	Transform crypto.Transform
	// Strategy is the sync strategy to use.
	Strategy sync.Strategy
	// FileExtensionChange defines extension changes (e.g., remove .pgp).
	FileExtensionChange *sync.ExtensionChange
}

// Sync compares source and destination, then transfers files that need updating.
// Uses streaming to keep memory usage constant.
func (p *Processor) Sync(ctx context.Context, cfg SyncConfig) (BatchResult, error) {
	// Create differ with the specified strategy
	differ := sync.NewDiffer(cfg.Strategy)

	// Calculate diffs
	diffs, err := differ.Diff(ctx, sync.DiffConfig{
		SourceStore:         cfg.SourceStore,
		DestStore:           cfg.DestStore,
		SourcePath:          cfg.SourcePath,
		DestPrefix:          cfg.DestPrefix,
		StripSourcePrefix:   cfg.StripSourcePrefix,
		FileExtensionChange: cfg.FileExtensionChange,
	})
	if err != nil {
		return BatchResult{}, fmt.Errorf("failed to calculate diff: %w", err)
	}

	// Convert diffs to jobs
	jobs := make([]Job, len(diffs))
	for i, diff := range diffs {
		jobs[i] = Job{
			SourceStore: cfg.SourceStore,
			SourcePath:  diff.SourcePath,
			DestStore:   cfg.DestStore,
			DestPath:    diff.DestPath,
			Transform:   cfg.Transform,
		}
	}

	// Process all jobs
	return p.ProcessBatch(ctx, jobs), nil
}

