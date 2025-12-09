package secrets

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
)

// MockSecretsManagerClient is a mock implementation of SecretsManagerClient.
type MockSecretsManagerClient struct {
	secrets map[string]string
	err     error
}

func NewMockSecretsManagerClient() *MockSecretsManagerClient {
	return &MockSecretsManagerClient{
		secrets: make(map[string]string),
	}
}

func (m *MockSecretsManagerClient) AddSecret(id, value string) {
	m.secrets[id] = value
}

func (m *MockSecretsManagerClient) SetError(err error) {
	m.err = err
}

func (m *MockSecretsManagerClient) GetSecretValue(ctx context.Context, params *secretsmanager.GetSecretValueInput, optFns ...func(*secretsmanager.Options)) (*secretsmanager.GetSecretValueOutput, error) {
	if m.err != nil {
		return nil, m.err
	}

	id := aws.ToString(params.SecretId)
	value, ok := m.secrets[id]
	if !ok {
		return nil, errors.New("secret not found")
	}

	return &secretsmanager.GetSecretValueOutput{
		SecretString: aws.String(value),
	}, nil
}

func TestFetcher_GetSecret(t *testing.T) {
	ctx := context.Background()
	client := NewMockSecretsManagerClient()
	client.AddSecret("my-secret", "secret-value")

	fetcher := NewFetcher(client)

	t.Run("get existing secret", func(t *testing.T) {
		value, err := fetcher.GetSecret(ctx, "my-secret")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if value != "secret-value" {
			t.Errorf("expected 'secret-value', got %q", value)
		}
	})

	t.Run("get cached secret", func(t *testing.T) {
		// Should return cached value even if we clear the mock
		client.secrets = make(map[string]string)

		value, err := fetcher.GetSecret(ctx, "my-secret")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if value != "secret-value" {
			t.Errorf("expected 'secret-value', got %q", value)
		}
	})

	t.Run("get non-existent secret", func(t *testing.T) {
		_, err := fetcher.GetSecret(ctx, "non-existent")
		if err == nil {
			t.Error("expected error for non-existent secret")
		}
	})
}

func TestFetcher_GetSecretJSON(t *testing.T) {
	ctx := context.Background()
	client := NewMockSecretsManagerClient()
	client.AddSecret("json-secret", `{"name": "test", "value": 42}`)
	client.AddSecret("invalid-json", `not json`)

	fetcher := NewFetcher(client)

	t.Run("parse valid JSON", func(t *testing.T) {
		var result struct {
			Name  string `json:"name"`
			Value int    `json:"value"`
		}

		err := fetcher.GetSecretJSON(ctx, "json-secret", &result)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.Name != "test" {
			t.Errorf("expected name 'test', got %q", result.Name)
		}
		if result.Value != 42 {
			t.Errorf("expected value 42, got %d", result.Value)
		}
	})

	t.Run("parse invalid JSON", func(t *testing.T) {
		var result struct{}
		err := fetcher.GetSecretJSON(ctx, "invalid-json", &result)
		if err == nil {
			t.Error("expected error for invalid JSON")
		}
	})
}

func TestFetcher_GetSFTPCredentials(t *testing.T) {
	ctx := context.Background()
	client := NewMockSecretsManagerClient()
	client.AddSecret("sftp-password", `{
		"host": "sftp.example.com",
		"port": 22,
		"username": "user",
		"password": "pass123"
	}`)
	client.AddSecret("sftp-key", `{
		"host": "sftp.example.com",
		"username": "user",
		"private_key": "-----BEGIN RSA PRIVATE KEY-----\n...",
		"private_key_passphrase": "keypass"
	}`)
	client.AddSecret("sftp-invalid", `{
		"host": "sftp.example.com"
	}`)

	fetcher := NewFetcher(client)

	t.Run("password auth credentials", func(t *testing.T) {
		creds, err := fetcher.GetSFTPCredentials(ctx, "sftp-password")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if creds.Host != "sftp.example.com" {
			t.Errorf("expected host 'sftp.example.com', got %q", creds.Host)
		}
		if creds.Username != "user" {
			t.Errorf("expected username 'user', got %q", creds.Username)
		}
		if creds.Password != "pass123" {
			t.Errorf("expected password 'pass123', got %q", creds.Password)
		}
	})

	t.Run("key auth credentials", func(t *testing.T) {
		creds, err := fetcher.GetSFTPCredentials(ctx, "sftp-key")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if creds.PrivateKey == "" {
			t.Error("expected private key to be set")
		}
		if creds.PrivateKeyPassphrase != "keypass" {
			t.Errorf("expected passphrase 'keypass', got %q", creds.PrivateKeyPassphrase)
		}
	})

	t.Run("invalid credentials - missing auth", func(t *testing.T) {
		_, err := fetcher.GetSFTPCredentials(ctx, "sftp-invalid")
		if err == nil {
			t.Error("expected error for missing auth")
		}
	})
}

func TestFetcher_GetPGPKey(t *testing.T) {
	ctx := context.Background()
	client := NewMockSecretsManagerClient()
	client.AddSecret("pgp-key", `{
		"key": "-----BEGIN PGP PRIVATE KEY BLOCK-----\n...",
		"passphrase": "keypass"
	}`)
	client.AddSecret("pgp-invalid", `{
		"passphrase": "keypass"
	}`)

	fetcher := NewFetcher(client)

	t.Run("valid PGP key", func(t *testing.T) {
		key, err := fetcher.GetPGPKey(ctx, "pgp-key")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if key.Key == "" {
			t.Error("expected key to be set")
		}
		if key.Passphrase != "keypass" {
			t.Errorf("expected passphrase 'keypass', got %q", key.Passphrase)
		}
	})

	t.Run("invalid PGP key - missing key field", func(t *testing.T) {
		_, err := fetcher.GetPGPKey(ctx, "pgp-invalid")
		if err == nil {
			t.Error("expected error for missing key field")
		}
	})
}

func TestFetcher_ClearCache(t *testing.T) {
	ctx := context.Background()
	client := NewMockSecretsManagerClient()
	client.AddSecret("my-secret", "value1")

	fetcher := NewFetcher(client)

	// Get secret (caches it)
	_, _ = fetcher.GetSecret(ctx, "my-secret")

	// Update the mock
	client.AddSecret("my-secret", "value2")

	// Should still return cached value
	value, _ := fetcher.GetSecret(ctx, "my-secret")
	if value != "value1" {
		t.Errorf("expected cached value 'value1', got %q", value)
	}

	// Clear cache
	fetcher.ClearCache()

	// Should now return new value
	value, _ = fetcher.GetSecret(ctx, "my-secret")
	if value != "value2" {
		t.Errorf("expected new value 'value2', got %q", value)
	}
}

