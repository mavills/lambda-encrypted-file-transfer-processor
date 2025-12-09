// Package crypto provides PGP encryption and decryption utilities.
package crypto

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

// Common errors for crypto operations.
var (
	ErrInvalidKey        = errors.New("invalid PGP key")
	ErrDecryptionFailed  = errors.New("decryption failed")
	ErrEncryptionFailed  = errors.New("encryption failed")
	ErrNoPrivateKey      = errors.New("no private key found")
	ErrKeyNotDecrypted   = errors.New("private key is encrypted, passphrase required")
	ErrWrongPassphrase   = errors.New("wrong passphrase for private key")
)

// Transform defines the interface for stream transformers.
type Transform interface {
	// Wrap wraps a reader with the transformation (encrypt or decrypt).
	// The returned reader will produce transformed data.
	Wrap(reader io.Reader) (io.Reader, error)
}

// DecryptTransform implements Transform for PGP decryption.
type DecryptTransform struct {
	keyring openpgp.EntityList
}

// EncryptTransform implements Transform for PGP encryption.
type EncryptTransform struct {
	recipients openpgp.EntityList
	config     *packet.Config
}

// NewDecryptTransform creates a new decryption transform with the given private key.
// The key can be armored (ASCII) or binary format.
// If the key is passphrase-protected, provide the passphrase.
func NewDecryptTransform(privateKey []byte, passphrase string) (*DecryptTransform, error) {
	keyring, err := readKeyring(privateKey)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidKey, err)
	}

	// Check that we have at least one private key and decrypt if needed
	hasPrivate := false
	for _, entity := range keyring {
		if entity.PrivateKey != nil {
			hasPrivate = true
			if entity.PrivateKey.Encrypted {
				if passphrase == "" {
					return nil, ErrKeyNotDecrypted
				}
				if err := entity.PrivateKey.Decrypt([]byte(passphrase)); err != nil {
					return nil, fmt.Errorf("%w: %v", ErrWrongPassphrase, err)
				}
			}
		}
		// Also decrypt subkeys
		for _, subkey := range entity.Subkeys {
			if subkey.PrivateKey != nil && subkey.PrivateKey.Encrypted {
				if passphrase == "" {
					return nil, ErrKeyNotDecrypted
				}
				if err := subkey.PrivateKey.Decrypt([]byte(passphrase)); err != nil {
					return nil, fmt.Errorf("%w: %v", ErrWrongPassphrase, err)
				}
			}
		}
	}

	if !hasPrivate {
		return nil, ErrNoPrivateKey
	}

	return &DecryptTransform{keyring: keyring}, nil
}

// Wrap wraps the reader with PGP decryption.
// The returned reader will produce decrypted data.
func (d *DecryptTransform) Wrap(reader io.Reader) (io.Reader, error) {
	// Try to read and detect if it's armored
	armorReader, err := tryDearmor(reader)
	if err != nil {
		return nil, fmt.Errorf("failed to process input: %w", err)
	}

	md, err := openpgp.ReadMessage(armorReader, d.keyring, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDecryptionFailed, err)
	}

	return md.UnverifiedBody, nil
}

// NewEncryptTransform creates a new encryption transform with the given public key(s).
// The key can be armored (ASCII) or binary format.
func NewEncryptTransform(publicKey []byte) (*EncryptTransform, error) {
	keyring, err := readKeyring(publicKey)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidKey, err)
	}

	if len(keyring) == 0 {
		return nil, fmt.Errorf("%w: no keys found", ErrInvalidKey)
	}

	return &EncryptTransform{
		recipients: keyring,
		config:     nil, // Use default config
	}, nil
}

// Wrap wraps the reader with PGP encryption.
// The returned reader will produce encrypted data.
// Note: For encryption, we use io.Pipe to convert the WriteCloser to a Reader.
func (e *EncryptTransform) Wrap(reader io.Reader) (io.Reader, error) {
	pr, pw := io.Pipe()

	go func() {
		// Create the encrypted writer
		w, err := openpgp.Encrypt(pw, e.recipients, nil, nil, e.config)
		if err != nil {
			pw.CloseWithError(fmt.Errorf("%w: %v", ErrEncryptionFailed, err))
			return
		}

		// Copy the input to the encrypted writer
		_, err = io.Copy(w, reader)
		if err != nil {
			w.Close()
			pw.CloseWithError(fmt.Errorf("failed to encrypt data: %w", err))
			return
		}

		// Close the encrypted writer to flush any buffered data
		if err := w.Close(); err != nil {
			pw.CloseWithError(fmt.Errorf("failed to finalize encryption: %w", err))
			return
		}

		// Close the pipe writer to signal EOF
		pw.Close()
	}()

	return pr, nil
}

// readKeyring reads PGP keys from the given data.
// Supports both armored and binary formats.
func readKeyring(data []byte) (openpgp.EntityList, error) {
	reader := bytes.NewReader(data)

	// Try to read as armored first
	block, err := armor.Decode(reader)
	if err == nil {
		// It's armored, read the entities
		return openpgp.ReadKeyRing(block.Body)
	}

	// Not armored, try binary format
	reader.Reset(data)
	return openpgp.ReadKeyRing(reader)
}

// tryDearmor attempts to detect and decode armored PGP data.
// If the data is not armored, returns a reader over the original data.
func tryDearmor(reader io.Reader) (io.Reader, error) {
	// Read enough to detect armor header
	buf := make([]byte, 1024)
	n, err := reader.Read(buf)
	if err != nil && err != io.EOF {
		return nil, err
	}

	// Create a reader that includes what we already read
	combined := io.MultiReader(bytes.NewReader(buf[:n]), reader)

	// Check if it looks like armored data
	if n > 0 && strings.Contains(string(buf[:n]), "-----BEGIN PGP") {
		block, err := armor.Decode(combined)
		if err != nil {
			return nil, fmt.Errorf("failed to decode armor: %w", err)
		}
		return block.Body, nil
	}

	// Not armored, return the combined reader
	return combined, nil
}

// NoOpTransform is a transform that does nothing (pass-through).
type NoOpTransform struct{}

// Wrap returns the reader unchanged.
func (n *NoOpTransform) Wrap(reader io.Reader) (io.Reader, error) {
	return reader, nil
}

