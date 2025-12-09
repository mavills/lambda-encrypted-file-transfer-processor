package storage

import (
	"context"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/s3/manager"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// S3Client defines the interface for S3 operations.
// This allows for easier testing with mock implementations.
type S3Client interface {
	ListObjectsV2(ctx context.Context, params *s3.ListObjectsV2Input, optFns ...func(*s3.Options)) (*s3.ListObjectsV2Output, error)
	GetObject(ctx context.Context, params *s3.GetObjectInput, optFns ...func(*s3.Options)) (*s3.GetObjectOutput, error)
	PutObject(ctx context.Context, params *s3.PutObjectInput, optFns ...func(*s3.Options)) (*s3.PutObjectOutput, error)
	HeadObject(ctx context.Context, params *s3.HeadObjectInput, optFns ...func(*s3.Options)) (*s3.HeadObjectOutput, error)
}

// S3Store implements the Store interface for Amazon S3.
type S3Store struct {
	client   *s3.Client
	bucket   string
	uploader *manager.Uploader
}

// S3Config contains configuration for S3Store.
type S3Config struct {
	// Client is the S3 client to use (must be *s3.Client for uploads to work).
	Client *s3.Client
	// Bucket is the S3 bucket name.
	Bucket string
	// Uploader is optional. If nil, a new uploader will be created from Client.
	// This is useful for testing with custom uploaders.
	Uploader *manager.Uploader
}

// NewS3Store creates a new S3Store.
func NewS3Store(cfg S3Config) (*S3Store, error) {
	if cfg.Client == nil {
		return nil, fmt.Errorf("S3 client is required")
	}
	if cfg.Bucket == "" {
		return nil, fmt.Errorf("bucket name is required")
	}
	uploader := cfg.Uploader
	if uploader == nil {
		uploader = manager.NewUploader(cfg.Client)
	}
	return &S3Store{
		client:   cfg.Client,
		bucket:   cfg.Bucket,
		uploader: uploader,
	}, nil
}

// List returns all files matching the given path pattern.
// The path can include glob patterns like "prefix/*.csv".
func (s *S3Store) List(ctx context.Context, pathPattern string) ([]FileInfo, error) {
	// Extract the prefix (everything before the first glob character)
	prefix, pattern := splitGlobPattern(pathPattern)

	var files []FileInfo
	paginator := s3.NewListObjectsV2Paginator(s.client, &s3.ListObjectsV2Input{
		Bucket: aws.String(s.bucket),
		Prefix: aws.String(prefix),
	})

	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to list objects: %w", err)
		}

		for _, obj := range page.Contents {
			if obj.Key == nil {
				continue
			}
			key := *obj.Key

			// Skip "directories" (keys ending with /)
			if strings.HasSuffix(key, "/") {
				continue
			}

			// If we have a pattern, check if the file matches
			if pattern != "" {
				matched, err := filepath.Match(pattern, path.Base(key))
				if err != nil {
					return nil, fmt.Errorf("invalid pattern %q: %w", pattern, err)
				}
				if !matched {
					continue
				}
			}

			var size int64
			if obj.Size != nil {
				size = *obj.Size
			}

			files = append(files, FileInfo{
				Name:    path.Base(key),
				Path:    key,
				Size:    size,
				ModTime: aws.ToTime(obj.LastModified),
				IsDir:   false,
			})
		}
	}

	return files, nil
}

// Stat returns metadata for a single file.
func (s *S3Store) Stat(ctx context.Context, key string) (FileInfo, error) {
	output, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		// Check if it's a not found error
		if strings.Contains(err.Error(), "NotFound") || strings.Contains(err.Error(), "404") {
			return FileInfo{}, ErrNotFound
		}
		return FileInfo{}, fmt.Errorf("failed to stat object: %w", err)
	}

	var size int64
	if output.ContentLength != nil {
		size = *output.ContentLength
	}

	return FileInfo{
		Name:    path.Base(key),
		Path:    key,
		Size:    size,
		ModTime: aws.ToTime(output.LastModified),
		IsDir:   false,
	}, nil
}

// Reader returns a reader for the file at the given path.
func (s *S3Store) Reader(ctx context.Context, key string) (io.ReadCloser, error) {
	output, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		if strings.Contains(err.Error(), "NoSuchKey") || strings.Contains(err.Error(), "404") {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("failed to get object: %w", err)
	}

	return output.Body, nil
}

// Writer returns a writer for the file at the given path.
// Uses S3 upload manager which handles streaming uploads via multipart uploads
// when needed, avoiding the Content-Length requirement.
func (s *S3Store) Writer(ctx context.Context, key string) (io.WriteCloser, error) {
	pr, pw := io.Pipe()

	writer := &s3Writer{
		pw:       pw,
		done:     make(chan error, 1),
		ctx:      ctx,
		uploader: s.uploader,
		bucket:   s.bucket,
		key:      key,
	}

	// Start the upload in a goroutine using the upload manager
	go func() {
		_, err := s.uploader.Upload(ctx, &s3.PutObjectInput{
			Bucket: aws.String(s.bucket),
			Key:    aws.String(key),
			Body:   pr,
		})
		if err != nil {
			pr.CloseWithError(err)
		}
		writer.done <- err
	}()

	return writer, nil
}

// Close is a no-op for S3Store as it doesn't hold persistent connections.
func (s *S3Store) Close() error {
	return nil
}

// s3Writer wraps an io.PipeWriter and waits for the S3 upload to complete on Close.
type s3Writer struct {
	pw       *io.PipeWriter
	done     chan error
	ctx      context.Context
	uploader *manager.Uploader
	bucket   string
	key      string
}

func (w *s3Writer) Write(p []byte) (n int, err error) {
	return w.pw.Write(p)
}

func (w *s3Writer) Close() error {
	// Close the pipe writer to signal EOF to the PutObject
	if err := w.pw.Close(); err != nil {
		return err
	}

	// Wait for the upload to complete
	return <-w.done
}

// splitGlobPattern splits a path pattern into a prefix and a glob pattern.
// For example, "data/incoming/*.csv" returns ("data/incoming/", "*.csv").
func splitGlobPattern(pathPattern string) (prefix, pattern string) {
	// Find the first glob character
	for i, c := range pathPattern {
		if c == '*' || c == '?' || c == '[' {
			// Find the last separator before the glob
			lastSep := strings.LastIndex(pathPattern[:i], "/")
			if lastSep >= 0 {
				return pathPattern[:lastSep+1], pathPattern[lastSep+1:]
			}
			return "", pathPattern
		}
	}
	// No glob characters, return the whole path as prefix
	// But check if it's a "directory" prefix (for listing)
	if strings.HasSuffix(pathPattern, "/") {
		return pathPattern, ""
	}
	// It's a specific file path, use its directory as prefix
	dir := path.Dir(pathPattern)
	if dir == "." {
		return "", path.Base(pathPattern)
	}
	return dir + "/", path.Base(pathPattern)
}

