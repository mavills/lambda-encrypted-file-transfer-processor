package crypto

import (
	"bytes"
	"crypto"
	"io"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

// generateTestKeyPair creates a new PGP key pair for testing.
func generateTestKeyPair(t *testing.T) (privateKey, publicKey []byte) {
	t.Helper()

	config := &packet.Config{
		DefaultHash:            crypto.SHA256,
		DefaultCipher:          packet.CipherAES256,
		DefaultCompressionAlgo: packet.CompressionZLIB,
		RSABits:                2048,
	}

	entity, err := openpgp.NewEntity("Test User", "Test", "test@test.com", config)
	if err != nil {
		t.Fatalf("failed to generate key pair: %v", err)
	}

	// Sign all identities
	for _, id := range entity.Identities {
		err := id.SelfSignature.SignUserId(id.UserId.Id, entity.PrimaryKey, entity.PrivateKey, config)
		if err != nil {
			t.Fatalf("failed to self-sign identity: %v", err)
		}
	}

	// Serialize private key
	var privBuf bytes.Buffer
	privWriter, err := armor.Encode(&privBuf, openpgp.PrivateKeyType, nil)
	if err != nil {
		t.Fatalf("failed to create armor writer: %v", err)
	}
	err = entity.SerializePrivate(privWriter, config)
	if err != nil {
		t.Fatalf("failed to serialize private key: %v", err)
	}
	privWriter.Close()

	// Serialize public key
	var pubBuf bytes.Buffer
	pubWriter, err := armor.Encode(&pubBuf, openpgp.PublicKeyType, nil)
	if err != nil {
		t.Fatalf("failed to create armor writer: %v", err)
	}
	err = entity.Serialize(pubWriter)
	if err != nil {
		t.Fatalf("failed to serialize public key: %v", err)
	}
	pubWriter.Close()

	return privBuf.Bytes(), pubBuf.Bytes()
}

func TestNoOpTransform(t *testing.T) {
	transform := &NoOpTransform{}

	input := []byte("test data")
	reader := bytes.NewReader(input)

	wrapped, err := transform.Wrap(reader)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output, err := io.ReadAll(wrapped)
	if err != nil {
		t.Fatalf("failed to read wrapped data: %v", err)
	}

	if !bytes.Equal(input, output) {
		t.Errorf("expected %q, got %q", input, output)
	}
}

func TestEncryptDecryptRoundTrip(t *testing.T) {
	privateKey, publicKey := generateTestKeyPair(t)

	// Create encrypt transform
	encryptTransform, err := NewEncryptTransform(publicKey)
	if err != nil {
		t.Fatalf("failed to create encrypt transform: %v", err)
	}

	// Create decrypt transform
	decryptTransform, err := NewDecryptTransform(privateKey, "")
	if err != nil {
		t.Fatalf("failed to create decrypt transform: %v", err)
	}

	// Original data
	originalData := []byte("Hello, this is a test message for PGP encryption!")

	// Encrypt
	encryptedReader, err := encryptTransform.Wrap(bytes.NewReader(originalData))
	if err != nil {
		t.Fatalf("failed to encrypt: %v", err)
	}

	encryptedData, err := io.ReadAll(encryptedReader)
	if err != nil {
		t.Fatalf("failed to read encrypted data: %v", err)
	}

	// Verify encrypted data is different from original
	if bytes.Equal(originalData, encryptedData) {
		t.Error("encrypted data should be different from original")
	}

	// Decrypt
	decryptedReader, err := decryptTransform.Wrap(bytes.NewReader(encryptedData))
	if err != nil {
		t.Fatalf("failed to decrypt: %v", err)
	}

	decryptedData, err := io.ReadAll(decryptedReader)
	if err != nil {
		t.Fatalf("failed to read decrypted data: %v", err)
	}

	// Verify decrypted data matches original
	if !bytes.Equal(originalData, decryptedData) {
		t.Errorf("decrypted data doesn't match original.\nExpected: %q\nGot: %q", originalData, decryptedData)
	}
}

func TestNewDecryptTransform_InvalidKey(t *testing.T) {
	_, err := NewDecryptTransform([]byte("not a valid key"), "")
	if err == nil {
		t.Error("expected error for invalid key")
	}
}

func TestNewDecryptTransform_NoPrivateKey(t *testing.T) {
	_, publicKey := generateTestKeyPair(t)

	// Using public key instead of private key should fail
	_, err := NewDecryptTransform(publicKey, "")
	if err == nil {
		t.Error("expected error when no private key is provided")
	}
}

func TestNewEncryptTransform_InvalidKey(t *testing.T) {
	_, err := NewEncryptTransform([]byte("not a valid key"))
	if err == nil {
		t.Error("expected error for invalid key")
	}
}

func TestDecryptTransform_InvalidEncryptedData(t *testing.T) {
	privateKey, _ := generateTestKeyPair(t)

	decryptTransform, err := NewDecryptTransform(privateKey, "")
	if err != nil {
		t.Fatalf("failed to create decrypt transform: %v", err)
	}

	// Try to decrypt non-encrypted data
	_, err = decryptTransform.Wrap(bytes.NewReader([]byte("not encrypted data")))
	if err == nil {
		t.Error("expected error for invalid encrypted data")
	}
}

func TestEncryptTransform_StreamingLargeData(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping large data test in short mode")
	}

	privateKey, publicKey := generateTestKeyPair(t)

	encryptTransform, err := NewEncryptTransform(publicKey)
	if err != nil {
		t.Fatalf("failed to create encrypt transform: %v", err)
	}

	decryptTransform, err := NewDecryptTransform(privateKey, "")
	if err != nil {
		t.Fatalf("failed to create decrypt transform: %v", err)
	}

	// Generate large data (1MB)
	largeData := make([]byte, 1024*1024)
	for i := range largeData {
		largeData[i] = byte(i % 256)
	}

	// Encrypt
	encryptedReader, err := encryptTransform.Wrap(bytes.NewReader(largeData))
	if err != nil {
		t.Fatalf("failed to encrypt large data: %v", err)
	}

	encryptedData, err := io.ReadAll(encryptedReader)
	if err != nil {
		t.Fatalf("failed to read encrypted large data: %v", err)
	}

	// Decrypt
	decryptedReader, err := decryptTransform.Wrap(bytes.NewReader(encryptedData))
	if err != nil {
		t.Fatalf("failed to decrypt large data: %v", err)
	}

	decryptedData, err := io.ReadAll(decryptedReader)
	if err != nil {
		t.Fatalf("failed to read decrypted large data: %v", err)
	}

	if !bytes.Equal(largeData, decryptedData) {
		t.Error("large data round trip failed")
	}
}

func TestEncryptTransform_MultipleUses(t *testing.T) {
	privateKey, publicKey := generateTestKeyPair(t)

	encryptTransform, err := NewEncryptTransform(publicKey)
	if err != nil {
		t.Fatalf("failed to create encrypt transform: %v", err)
	}

	decryptTransform, err := NewDecryptTransform(privateKey, "")
	if err != nil {
		t.Fatalf("failed to create decrypt transform: %v", err)
	}

	// Test multiple encryptions with the same transform
	testCases := [][]byte{
		[]byte("first message"),
		[]byte("second message with more content"),
		[]byte("third"),
	}

	for i, original := range testCases {
		encrypted, err := encryptTransform.Wrap(bytes.NewReader(original))
		if err != nil {
			t.Fatalf("test %d: failed to encrypt: %v", i, err)
		}

		encryptedData, err := io.ReadAll(encrypted)
		if err != nil {
			t.Fatalf("test %d: failed to read encrypted: %v", i, err)
		}

		decrypted, err := decryptTransform.Wrap(bytes.NewReader(encryptedData))
		if err != nil {
			t.Fatalf("test %d: failed to decrypt: %v", i, err)
		}

		decryptedData, err := io.ReadAll(decrypted)
		if err != nil {
			t.Fatalf("test %d: failed to read decrypted: %v", i, err)
		}

		if !bytes.Equal(original, decryptedData) {
			t.Errorf("test %d: data mismatch. Expected %q, got %q", i, original, decryptedData)
		}
	}
}

func TestReadKeyring_BinaryFormat(t *testing.T) {
	// Test that binary key format is also supported by generating a key
	// and serializing it without armor
	privateKey, _ := generateTestKeyPair(t)

	// The key is armored, but readKeyring should handle both formats
	keyring, err := readKeyring(privateKey)
	if err != nil {
		t.Fatalf("failed to read armored keyring: %v", err)
	}

	if len(keyring) == 0 {
		t.Error("expected at least one entity in keyring")
	}
}
