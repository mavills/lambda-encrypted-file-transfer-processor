// Package sync provides strategies for comparing files between storage backends.
package sync

import (
	"context"
	"path"
	"strings"

	"github.com/mavills/sftp-pgp-go/pkg/storage"
)

// Strategy defines the interface for file comparison strategies.
type Strategy interface {
	// ShouldTransfer returns true if the source file should be transferred.
	// destInfo may be nil if the file doesn't exist at the destination.
	ShouldTransfer(source, dest *storage.FileInfo) bool
}

// StrategyType represents the type of sync strategy.
type StrategyType string

const (
	// StrategyFilenameOnly transfers if the file doesn't exist at destination.
	StrategyFilenameOnly StrategyType = "filename_only"
	// StrategyFilenameAndSize transfers if file doesn't exist or size differs.
	StrategyFilenameAndSize StrategyType = "filename_and_size"
	// StrategyFilenameAndMtime transfers if file doesn't exist or source is newer.
	StrategyFilenameAndMtime StrategyType = "filename_and_mtime"
	// StrategyAlways always transfers the file.
	StrategyAlways StrategyType = "always"
)

// NewStrategy creates a new strategy based on the given type.
func NewStrategy(strategyType StrategyType) Strategy {
	switch strategyType {
	case StrategyFilenameAndSize:
		return &FilenameAndSizeStrategy{}
	case StrategyFilenameAndMtime:
		return &FilenameAndMtimeStrategy{}
	case StrategyAlways:
		return &AlwaysStrategy{}
	default:
		return &FilenameOnlyStrategy{}
	}
}

// FilenameOnlyStrategy transfers if the file doesn't exist at destination.
type FilenameOnlyStrategy struct{}

// ShouldTransfer returns true if dest is nil (file doesn't exist).
func (s *FilenameOnlyStrategy) ShouldTransfer(source, dest *storage.FileInfo) bool {
	return dest == nil
}

// FilenameAndSizeStrategy transfers if file doesn't exist or size differs.
type FilenameAndSizeStrategy struct{}

// ShouldTransfer returns true if dest is nil or sizes differ.
func (s *FilenameAndSizeStrategy) ShouldTransfer(source, dest *storage.FileInfo) bool {
	if dest == nil {
		return true
	}
	return source.Size != dest.Size
}

// FilenameAndMtimeStrategy transfers if file doesn't exist or source is newer.
type FilenameAndMtimeStrategy struct{}

// ShouldTransfer returns true if dest is nil or source is newer.
func (s *FilenameAndMtimeStrategy) ShouldTransfer(source, dest *storage.FileInfo) bool {
	if dest == nil {
		return true
	}
	return source.ModTime.After(dest.ModTime)
}

// AlwaysStrategy always transfers the file.
type AlwaysStrategy struct{}

// ShouldTransfer always returns true.
func (s *AlwaysStrategy) ShouldTransfer(source, dest *storage.FileInfo) bool {
	return true
}

// FileDiff represents a file that should be transferred.
type FileDiff struct {
	// Source is the source file info.
	Source storage.FileInfo
	// SourcePath is the full path on the source store.
	SourcePath string
	// DestPath is the target path on the destination store.
	DestPath string
}

// Differ compares files between source and destination stores.
type Differ struct {
	strategy Strategy
}

// NewDiffer creates a new Differ with the given strategy.
func NewDiffer(strategy Strategy) *Differ {
	return &Differ{strategy: strategy}
}

// DiffConfig contains configuration for the Diff operation.
type DiffConfig struct {
	// SourceStore is the source storage backend.
	SourceStore storage.Store
	// DestStore is the destination storage backend.
	DestStore storage.Store
	// SourcePath is the path pattern to list on the source (may contain globs).
	SourcePath string
	// DestPrefix is the prefix for destination paths.
	DestPrefix string
	// StripSourcePrefix removes this prefix from source paths before adding to dest.
	StripSourcePrefix string
	// FileExtensionChange changes the file extension (e.g., from ".pgp" to "").
	// This is useful when decrypting files.
	FileExtensionChange *ExtensionChange
}

// ExtensionChange defines how to modify file extensions.
type ExtensionChange struct {
	// Remove is the extension to remove (e.g., ".pgp", ".gpg").
	Remove string
	// Add is the extension to add (e.g., ".csv").
	Add string
}

// Diff compares source and destination and returns files that should be transferred.
func (d *Differ) Diff(ctx context.Context, cfg DiffConfig) ([]FileDiff, error) {
	// List source files
	sourceFiles, err := cfg.SourceStore.List(ctx, cfg.SourcePath)
	if err != nil {
		return nil, err
	}

	var diffs []FileDiff

	for _, sourceFile := range sourceFiles {
		// Calculate destination path
		destPath := calculateDestPath(sourceFile.Path, cfg.StripSourcePrefix, cfg.DestPrefix, cfg.FileExtensionChange)

		// Try to get destination file info
		var destInfo *storage.FileInfo
		destFileInfo, err := cfg.DestStore.Stat(ctx, destPath)
		if err == nil {
			destInfo = &destFileInfo
		} else if err != storage.ErrNotFound {
			// Real error, not just file not found
			return nil, err
		}

		// Check if we should transfer
		if d.strategy.ShouldTransfer(&sourceFile, destInfo) {
			diffs = append(diffs, FileDiff{
				Source:     sourceFile,
				SourcePath: sourceFile.Path,
				DestPath:   destPath,
			})
		}
	}

	return diffs, nil
}

// calculateDestPath calculates the destination path for a source file.
func calculateDestPath(sourcePath, stripPrefix, destPrefix string, extChange *ExtensionChange) string {
	// Strip the source prefix if specified
	relPath := sourcePath
	if stripPrefix != "" {
		relPath = strings.TrimPrefix(sourcePath, stripPrefix)
		relPath = strings.TrimPrefix(relPath, "/")
	} else {
		// Just use the filename
		relPath = path.Base(sourcePath)
	}

	// Apply extension changes
	if extChange != nil {
		if extChange.Remove != "" && strings.HasSuffix(relPath, extChange.Remove) {
			relPath = strings.TrimSuffix(relPath, extChange.Remove)
		}
		if extChange.Add != "" {
			relPath = relPath + extChange.Add
		}
	}

	// Add destination prefix
	if destPrefix != "" {
		return path.Join(destPrefix, relPath)
	}
	return relPath
}

