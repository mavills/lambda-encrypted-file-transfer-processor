package storage

import (
	"context"
	"fmt"
	"io"
	"net"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// SFTPStore implements the Store interface for SFTP servers.
type SFTPStore struct {
	client    *sftp.Client
	sshClient *ssh.Client
}

// SFTPConfig contains configuration for SFTPStore.
type SFTPConfig struct {
	// Host is the SFTP server hostname.
	Host string
	// Port is the SFTP server port (default: 22).
	Port int
	// Username is the SSH username.
	Username string
	// Password is the SSH password (optional if using key auth).
	Password string
	// PrivateKey is the PEM-encoded private key (optional if using password auth).
	PrivateKey []byte
	// PrivateKeyPassphrase is the passphrase for the private key (optional).
	PrivateKeyPassphrase string
	// HostKeyCallback is the callback for verifying the server's host key.
	// If nil, ssh.InsecureIgnoreHostKey() is used (not recommended for production).
	HostKeyCallback ssh.HostKeyCallback
	// Timeout is the connection timeout (default: 30 seconds).
	Timeout time.Duration
}

// NewSFTPStore creates a new SFTPStore with the given configuration.
func NewSFTPStore(cfg SFTPConfig) (*SFTPStore, error) {
	if cfg.Host == "" {
		return nil, fmt.Errorf("host is required")
	}
	if cfg.Username == "" {
		return nil, fmt.Errorf("username is required")
	}
	if cfg.Password == "" && len(cfg.PrivateKey) == 0 {
		return nil, fmt.Errorf("either password or private key is required")
	}

	// Set defaults
	if cfg.Port == 0 {
		cfg.Port = 22
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 30 * time.Second
	}
	if cfg.HostKeyCallback == nil {
		cfg.HostKeyCallback = ssh.InsecureIgnoreHostKey()
	}

	// Build auth methods
	var authMethods []ssh.AuthMethod

	if cfg.Password != "" {
		authMethods = append(authMethods, ssh.Password(cfg.Password))
	}

	if len(cfg.PrivateKey) > 0 {
		var signer ssh.Signer
		var err error

		if cfg.PrivateKeyPassphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase(cfg.PrivateKey, []byte(cfg.PrivateKeyPassphrase))
		} else {
			signer, err = ssh.ParsePrivateKey(cfg.PrivateKey)
		}
		if err != nil {
			return nil, fmt.Errorf("failed to parse private key: %w", err)
		}
		authMethods = append(authMethods, ssh.PublicKeys(signer))
	}

	// Create SSH client config
	sshConfig := &ssh.ClientConfig{
		User:            cfg.Username,
		Auth:            authMethods,
		HostKeyCallback: cfg.HostKeyCallback,
		Timeout:         cfg.Timeout,
	}

	// Connect to the server
	addr := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
	conn, err := net.DialTimeout("tcp", addr, cfg.Timeout)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to %s: %w", addr, err)
	}

	// Create SSH connection
	sshConn, chans, reqs, err := ssh.NewClientConn(conn, addr, sshConfig)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("failed to create SSH connection: %w", err)
	}

	sshClient := ssh.NewClient(sshConn, chans, reqs)

	// Create SFTP client
	sftpClient, err := sftp.NewClient(sshClient)
	if err != nil {
		sshClient.Close()
		return nil, fmt.Errorf("failed to create SFTP client: %w", err)
	}

	return &SFTPStore{
		client:    sftpClient,
		sshClient: sshClient,
	}, nil
}

// List returns all files matching the given path pattern.
// The path can include glob patterns like "/incoming/*.csv".
func (s *SFTPStore) List(ctx context.Context, pathPattern string) ([]FileInfo, error) {
	// Check context before starting
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Split the pattern into directory and file pattern
	dir, pattern := splitSFTPPattern(pathPattern)

	// List files in the directory
	entries, err := s.client.ReadDir(dir)
	if err != nil {
		if isNotFoundError(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("failed to list directory %s: %w", dir, err)
	}

	var files []FileInfo
	for _, entry := range entries {
		// Check context periodically
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		// Skip directories
		if entry.IsDir() {
			continue
		}

		name := entry.Name()

		// If we have a pattern, check if the file matches
		if pattern != "" {
			matched, err := filepath.Match(pattern, name)
			if err != nil {
				return nil, fmt.Errorf("invalid pattern %q: %w", pattern, err)
			}
			if !matched {
				continue
			}
		}

		files = append(files, FileInfo{
			Name:    name,
			Path:    path.Join(dir, name),
			Size:    entry.Size(),
			ModTime: entry.ModTime(),
			IsDir:   false,
		})
	}

	return files, nil
}

// Stat returns metadata for a single file.
func (s *SFTPStore) Stat(ctx context.Context, filePath string) (FileInfo, error) {
	if err := ctx.Err(); err != nil {
		return FileInfo{}, err
	}

	info, err := s.client.Stat(filePath)
	if err != nil {
		if isNotFoundError(err) {
			return FileInfo{}, ErrNotFound
		}
		return FileInfo{}, fmt.Errorf("failed to stat %s: %w", filePath, err)
	}

	return FileInfo{
		Name:    info.Name(),
		Path:    filePath,
		Size:    info.Size(),
		ModTime: info.ModTime(),
		IsDir:   info.IsDir(),
	}, nil
}

// Reader returns a reader for the file at the given path.
func (s *SFTPStore) Reader(ctx context.Context, filePath string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	file, err := s.client.Open(filePath)
	if err != nil {
		if isNotFoundError(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("failed to open %s: %w", filePath, err)
	}

	return file, nil
}

// Writer returns a writer for the file at the given path.
func (s *SFTPStore) Writer(ctx context.Context, filePath string) (io.WriteCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Ensure the directory exists
	dir := path.Dir(filePath)
	if dir != "" && dir != "." && dir != "/" {
		if err := s.client.MkdirAll(dir); err != nil {
			return nil, fmt.Errorf("failed to create directory %s: %w", dir, err)
		}
	}

	file, err := s.client.Create(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to create %s: %w", filePath, err)
	}

	return file, nil
}

// Close closes the SFTP and SSH connections.
func (s *SFTPStore) Close() error {
	var errs []error

	if s.client != nil {
		if err := s.client.Close(); err != nil {
			errs = append(errs, fmt.Errorf("failed to close SFTP client: %w", err))
		}
	}

	if s.sshClient != nil {
		if err := s.sshClient.Close(); err != nil {
			errs = append(errs, fmt.Errorf("failed to close SSH client: %w", err))
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("errors closing SFTP store: %v", errs)
	}
	return nil
}

// splitSFTPPattern splits a path pattern into a directory and a glob pattern.
func splitSFTPPattern(pathPattern string) (dir, pattern string) {
	// Find the first glob character
	for i, c := range pathPattern {
		if c == '*' || c == '?' || c == '[' {
			// Find the last separator before the glob
			lastSep := strings.LastIndex(pathPattern[:i], "/")
			if lastSep >= 0 {
				return pathPattern[:lastSep], pathPattern[lastSep+1:]
			}
			return ".", pathPattern
		}
	}

	// No glob characters
	// Check if it looks like a directory
	if strings.HasSuffix(pathPattern, "/") {
		return strings.TrimSuffix(pathPattern, "/"), ""
	}

	// Assume it's a directory to list
	return pathPattern, ""
}

// isNotFoundError checks if an error indicates a file not found.
func isNotFoundError(err error) bool {
	if err == nil {
		return false
	}
	errStr := err.Error()
	return strings.Contains(errStr, "not exist") ||
		strings.Contains(errStr, "no such file") ||
		strings.Contains(errStr, "not found")
}

