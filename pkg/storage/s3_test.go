package storage

import (
	"bytes"
	"context"
	"io"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// MockS3Client implements S3Client for testing.
type MockS3Client struct {
	objects map[string]*mockObject
}

type mockObject struct {
	content     []byte
	contentType string
	lastMod     time.Time
}

func NewMockS3Client() *MockS3Client {
	return &MockS3Client{
		objects: make(map[string]*mockObject),
	}
}

func (m *MockS3Client) AddObject(key string, content []byte) {
	m.objects[key] = &mockObject{
		content: content,
		lastMod: time.Now(),
	}
}

func (m *MockS3Client) ListObjectsV2(ctx context.Context, params *s3.ListObjectsV2Input, optFns ...func(*s3.Options)) (*s3.ListObjectsV2Output, error) {
	prefix := aws.ToString(params.Prefix)

	var contents []types.Object
	for key, obj := range m.objects {
		if len(prefix) == 0 || len(key) >= len(prefix) && key[:len(prefix)] == prefix {
			size := int64(len(obj.content))
			contents = append(contents, types.Object{
				Key:          aws.String(key),
				Size:         &size,
				LastModified: aws.Time(obj.lastMod),
			})
		}
	}

	return &s3.ListObjectsV2Output{
		Contents: contents,
	}, nil
}

func (m *MockS3Client) GetObject(ctx context.Context, params *s3.GetObjectInput, optFns ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	key := aws.ToString(params.Key)
	obj, ok := m.objects[key]
	if !ok {
		return nil, &types.NoSuchKey{}
	}

	size := int64(len(obj.content))
	return &s3.GetObjectOutput{
		Body:          io.NopCloser(bytes.NewReader(obj.content)),
		ContentLength: &size,
		LastModified:  aws.Time(obj.lastMod),
	}, nil
}

func (m *MockS3Client) PutObject(ctx context.Context, params *s3.PutObjectInput, optFns ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	key := aws.ToString(params.Key)
	content, err := io.ReadAll(params.Body)
	if err != nil {
		return nil, err
	}

	m.objects[key] = &mockObject{
		content: content,
		lastMod: time.Now(),
	}

	return &s3.PutObjectOutput{}, nil
}

func (m *MockS3Client) HeadObject(ctx context.Context, params *s3.HeadObjectInput, optFns ...func(*s3.Options)) (*s3.HeadObjectOutput, error) {
	key := aws.ToString(params.Key)
	obj, ok := m.objects[key]
	if !ok {
		return nil, &types.NotFound{}
	}

	size := int64(len(obj.content))
	return &s3.HeadObjectOutput{
		ContentLength: &size,
		LastModified:  aws.Time(obj.lastMod),
	}, nil
}

func TestNewS3Store(t *testing.T) {
	// Note: These tests require a real *s3.Client.
	// For unit testing with mocks, consider using integration tests
	// or creating a test S3 client with localstack/minio.

	t.Run("missing client", func(t *testing.T) {
		_, err := NewS3Store(S3Config{
			Bucket: "test-bucket",
		})
		if err == nil {
			t.Error("expected error for missing client")
		}
	})

	t.Run("missing bucket", func(t *testing.T) {
		// Create a minimal S3 client for testing
		cfg, _ := config.LoadDefaultConfig(context.Background())
		client := s3.NewFromConfig(cfg)
		_, err := NewS3Store(S3Config{
			Client: client,
		})
		if err == nil {
			t.Error("expected error for missing bucket")
		}
	})
}

func TestS3Store_List(t *testing.T) {
	t.Skip("Requires real S3 client - use integration tests with localstack/minio")
	// Integration test example:
	// ctx := context.Background()
	// cfg, _ := config.LoadDefaultConfig(ctx)
	// client := s3.NewFromConfig(cfg)
	// store, _ := NewS3Store(S3Config{Client: client, Bucket: "test-bucket"})
	// files, err := store.List(ctx, "data/")
}

func TestS3Store_Stat(t *testing.T) {
	t.Skip("Requires real S3 client - use integration tests with localstack/minio")
}

func TestS3Store_Reader(t *testing.T) {
	t.Skip("Requires real S3 client - use integration tests with localstack/minio")
}

func TestS3Store_Writer(t *testing.T) {
	t.Skip("Requires real S3 client - use integration tests with localstack/minio")
	// This test is critical for verifying the upload manager works correctly.
	// The upload manager handles streaming uploads without requiring Content-Length.
}

func TestSplitGlobPattern(t *testing.T) {
	tests := []struct {
		input           string
		expectedPrefix  string
		expectedPattern string
	}{
		{"data/incoming/*.csv", "data/incoming/", "*.csv"},
		{"*.csv", "", "*.csv"},
		{"data/", "data/", ""},
		{"data/file.csv", "data/", "file.csv"},
		{"file.csv", "", "file.csv"},
		{"data/subdir/file?.txt", "data/subdir/", "file?.txt"},
		{"data/[abc].txt", "data/", "[abc].txt"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			prefix, pattern := splitGlobPattern(tt.input)
			if prefix != tt.expectedPrefix {
				t.Errorf("prefix: expected %q, got %q", tt.expectedPrefix, prefix)
			}
			if pattern != tt.expectedPattern {
				t.Errorf("pattern: expected %q, got %q", tt.expectedPattern, pattern)
			}
		})
	}
}

