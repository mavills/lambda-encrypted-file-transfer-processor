package sync

import (
	"testing"
	"time"

	"github.com/mavills/sftp-pgp-go/pkg/storage"
)

func TestFilenameOnlyStrategy(t *testing.T) {
	strategy := &FilenameOnlyStrategy{}

	tests := []struct {
		name     string
		source   *storage.FileInfo
		dest     *storage.FileInfo
		expected bool
	}{
		{
			name:     "dest nil - should transfer",
			source:   &storage.FileInfo{Name: "test.csv", Size: 100},
			dest:     nil,
			expected: true,
		},
		{
			name:     "dest exists - should not transfer",
			source:   &storage.FileInfo{Name: "test.csv", Size: 100},
			dest:     &storage.FileInfo{Name: "test.csv", Size: 200},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := strategy.ShouldTransfer(tt.source, tt.dest)
			if result != tt.expected {
				t.Errorf("expected %v, got %v", tt.expected, result)
			}
		})
	}
}

func TestFilenameAndSizeStrategy(t *testing.T) {
	strategy := &FilenameAndSizeStrategy{}

	tests := []struct {
		name     string
		source   *storage.FileInfo
		dest     *storage.FileInfo
		expected bool
	}{
		{
			name:     "dest nil - should transfer",
			source:   &storage.FileInfo{Name: "test.csv", Size: 100},
			dest:     nil,
			expected: true,
		},
		{
			name:     "same size - should not transfer",
			source:   &storage.FileInfo{Name: "test.csv", Size: 100},
			dest:     &storage.FileInfo{Name: "test.csv", Size: 100},
			expected: false,
		},
		{
			name:     "different size - should transfer",
			source:   &storage.FileInfo{Name: "test.csv", Size: 100},
			dest:     &storage.FileInfo{Name: "test.csv", Size: 200},
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := strategy.ShouldTransfer(tt.source, tt.dest)
			if result != tt.expected {
				t.Errorf("expected %v, got %v", tt.expected, result)
			}
		})
	}
}

func TestFilenameAndMtimeStrategy(t *testing.T) {
	strategy := &FilenameAndMtimeStrategy{}
	now := time.Now()
	earlier := now.Add(-1 * time.Hour)
	later := now.Add(1 * time.Hour)

	tests := []struct {
		name     string
		source   *storage.FileInfo
		dest     *storage.FileInfo
		expected bool
	}{
		{
			name:     "dest nil - should transfer",
			source:   &storage.FileInfo{Name: "test.csv", ModTime: now},
			dest:     nil,
			expected: true,
		},
		{
			name:     "source newer - should transfer",
			source:   &storage.FileInfo{Name: "test.csv", ModTime: later},
			dest:     &storage.FileInfo{Name: "test.csv", ModTime: earlier},
			expected: true,
		},
		{
			name:     "source older - should not transfer",
			source:   &storage.FileInfo{Name: "test.csv", ModTime: earlier},
			dest:     &storage.FileInfo{Name: "test.csv", ModTime: later},
			expected: false,
		},
		{
			name:     "same time - should not transfer",
			source:   &storage.FileInfo{Name: "test.csv", ModTime: now},
			dest:     &storage.FileInfo{Name: "test.csv", ModTime: now},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := strategy.ShouldTransfer(tt.source, tt.dest)
			if result != tt.expected {
				t.Errorf("expected %v, got %v", tt.expected, result)
			}
		})
	}
}

func TestAlwaysStrategy(t *testing.T) {
	strategy := &AlwaysStrategy{}

	tests := []struct {
		name     string
		source   *storage.FileInfo
		dest     *storage.FileInfo
		expected bool
	}{
		{
			name:     "dest nil - should transfer",
			source:   &storage.FileInfo{Name: "test.csv"},
			dest:     nil,
			expected: true,
		},
		{
			name:     "dest exists - should transfer",
			source:   &storage.FileInfo{Name: "test.csv"},
			dest:     &storage.FileInfo{Name: "test.csv"},
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := strategy.ShouldTransfer(tt.source, tt.dest)
			if result != tt.expected {
				t.Errorf("expected %v, got %v", tt.expected, result)
			}
		})
	}
}

func TestNewStrategy(t *testing.T) {
	tests := []struct {
		strategyType StrategyType
		expectedType interface{}
	}{
		{StrategyFilenameOnly, &FilenameOnlyStrategy{}},
		{StrategyFilenameAndSize, &FilenameAndSizeStrategy{}},
		{StrategyFilenameAndMtime, &FilenameAndMtimeStrategy{}},
		{StrategyAlways, &AlwaysStrategy{}},
		{"unknown", &FilenameOnlyStrategy{}}, // Default
	}

	for _, tt := range tests {
		t.Run(string(tt.strategyType), func(t *testing.T) {
			strategy := NewStrategy(tt.strategyType)
			switch tt.expectedType.(type) {
			case *FilenameOnlyStrategy:
				if _, ok := strategy.(*FilenameOnlyStrategy); !ok {
					t.Errorf("expected FilenameOnlyStrategy, got %T", strategy)
				}
			case *FilenameAndSizeStrategy:
				if _, ok := strategy.(*FilenameAndSizeStrategy); !ok {
					t.Errorf("expected FilenameAndSizeStrategy, got %T", strategy)
				}
			case *FilenameAndMtimeStrategy:
				if _, ok := strategy.(*FilenameAndMtimeStrategy); !ok {
					t.Errorf("expected FilenameAndMtimeStrategy, got %T", strategy)
				}
			case *AlwaysStrategy:
				if _, ok := strategy.(*AlwaysStrategy); !ok {
					t.Errorf("expected AlwaysStrategy, got %T", strategy)
				}
			}
		})
	}
}

func TestCalculateDestPath(t *testing.T) {
	tests := []struct {
		name        string
		sourcePath  string
		stripPrefix string
		destPrefix  string
		extChange   *ExtensionChange
		expected    string
	}{
		{
			name:       "simple filename",
			sourcePath: "/incoming/test.csv",
			expected:   "test.csv",
		},
		{
			name:       "with dest prefix",
			sourcePath: "/incoming/test.csv",
			destPrefix: "data/processed",
			expected:   "data/processed/test.csv",
		},
		{
			name:        "with strip prefix",
			sourcePath:  "/incoming/subdir/test.csv",
			stripPrefix: "/incoming/",
			destPrefix:  "data",
			expected:    "data/subdir/test.csv",
		},
		{
			name:       "remove extension",
			sourcePath: "/incoming/test.csv.pgp",
			destPrefix: "data",
			extChange:  &ExtensionChange{Remove: ".pgp"},
			expected:   "data/test.csv",
		},
		{
			name:       "add extension",
			sourcePath: "/incoming/test.csv",
			destPrefix: "data",
			extChange:  &ExtensionChange{Add: ".pgp"},
			expected:   "data/test.csv.pgp",
		},
		{
			name:       "change extension",
			sourcePath: "/incoming/test.csv.gpg",
			destPrefix: "data",
			extChange:  &ExtensionChange{Remove: ".gpg", Add: ".decrypted"},
			expected:   "data/test.csv.decrypted",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := calculateDestPath(tt.sourcePath, tt.stripPrefix, tt.destPrefix, tt.extChange)
			if result != tt.expected {
				t.Errorf("expected %q, got %q", tt.expected, result)
			}
		})
	}
}

