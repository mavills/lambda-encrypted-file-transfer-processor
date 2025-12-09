// Package secrets provides integration with AWS Secrets Manager.
package secrets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
)

// Common errors for secrets operations.
var (
	ErrSecretNotFound    = errors.New("secret not found")
	ErrInvalidSecretData = errors.New("invalid secret data")
)

// SecretsManagerClient defines the interface for Secrets Manager operations.
type SecretsManagerClient interface {
	GetSecretValue(ctx context.Context, params *secretsmanager.GetSecretValueInput, optFns ...func(*secretsmanager.Options)) (*secretsmanager.GetSecretValueOutput, error)
}

// Fetcher retrieves secrets from AWS Secrets Manager with caching.
type Fetcher struct {
	client SecretsManagerClient
	cache  map[string]string
	mu     sync.RWMutex
}

// NewFetcher creates a new Fetcher with the given Secrets Manager client.
func NewFetcher(client SecretsManagerClient) *Fetcher {
	return &Fetcher{
		client: client,
		cache:  make(map[string]string),
	}
}

// GetSecret retrieves a secret value by its ID (name or ARN).
// Results are cached for the lifetime of the Fetcher.
func (f *Fetcher) GetSecret(ctx context.Context, secretID string) (string, error) {
	// Check cache first
	f.mu.RLock()
	if value, ok := f.cache[secretID]; ok {
		f.mu.RUnlock()
		return value, nil
	}
	f.mu.RUnlock()

	// Fetch from Secrets Manager
	output, err := f.client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{
		SecretId: aws.String(secretID),
	})
	if err != nil {
		return "", fmt.Errorf("failed to get secret %s: %w", secretID, err)
	}

	var value string
	if output.SecretString != nil {
		value = *output.SecretString
	} else if output.SecretBinary != nil {
		value = string(output.SecretBinary)
	} else {
		return "", fmt.Errorf("%w: secret %s has no value", ErrInvalidSecretData, secretID)
	}

	// Cache the result
	f.mu.Lock()
	f.cache[secretID] = value
	f.mu.Unlock()

	return value, nil
}

// GetSecretJSON retrieves a secret and parses it as JSON into the given target.
func (f *Fetcher) GetSecretJSON(ctx context.Context, secretID string, target interface{}) error {
	value, err := f.GetSecret(ctx, secretID)
	if err != nil {
		return err
	}

	if err := json.Unmarshal([]byte(value), target); err != nil {
		return fmt.Errorf("%w: failed to parse secret %s as JSON: %v", ErrInvalidSecretData, secretID, err)
	}

	return nil
}

// ClearCache clears the secret cache.
func (f *Fetcher) ClearCache() {
	f.mu.Lock()
	f.cache = make(map[string]string)
	f.mu.Unlock()
}

// SFTPCredentials represents SFTP connection credentials stored in Secrets Manager.
type SFTPCredentials struct {
	Host                 string `json:"host"`
	Port                 int    `json:"port,omitempty"`
	Username             string `json:"username"`
	Password             string `json:"password,omitempty"`
	PrivateKey           string `json:"private_key,omitempty"`
	PrivateKeyPassphrase string `json:"private_key_passphrase,omitempty"`
}

// PGPKey represents a PGP key stored in Secrets Manager.
type PGPKey struct {
	// Key is the PGP key (armored or base64-encoded binary).
	Key string `json:"PGPPrivateKey"`
	// Passphrase is the passphrase for encrypted private keys.
	Passphrase string `json:"passphrase,omitempty"`
}

// GetSFTPCredentials retrieves SFTP credentials from Secrets Manager.
func (f *Fetcher) GetSFTPCredentials(ctx context.Context, secretID string) (*SFTPCredentials, error) {
	var creds SFTPCredentials
	if err := f.GetSecretJSON(ctx, secretID, &creds); err != nil {
		return nil, err
	}

	// Validate required fields
	if creds.Username == "" {
		return nil, fmt.Errorf("%w: username is required in SFTP credentials", ErrInvalidSecretData)
	}
	if creds.Password == "" && creds.PrivateKey == "" {
		return nil, fmt.Errorf("%w: either password or private_key is required in SFTP credentials", ErrInvalidSecretData)
	}

	return &creds, nil
}

// GetPGPKey retrieves a PGP key from Secrets Manager.
func (f *Fetcher) GetPGPKey(ctx context.Context, secretID string) (*PGPKey, error) {
	var key PGPKey
	if err := f.GetSecretJSON(ctx, secretID, &key); err != nil {
		return nil, err
	}

	if key.Key == "" {
		return nil, fmt.Errorf("%w: key field is required in PGP key secret", ErrInvalidSecretData)
	}

	return &key, nil
}

