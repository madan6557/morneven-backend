package botmanager

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

func deriveKey(secret string) ([]byte, error) {
	if secret == "" {
		return nil, fmt.Errorf("BOT_MANAGER_ENCRYPTION_KEY is not configured")
	}
	sum := sha256.Sum256([]byte(secret))
	return sum[:], nil
}

// EncryptJSON produces v1:<b64(iv)>:<b64(tag)>:<b64(ciphertext)> matching Node's encryptJson().
func EncryptJSON(secret string, value any) (string, error) {
	key, err := deriveKey(secret)
	if err != nil {
		return "", err
	}
	plain, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	iv := make([]byte, 12)
	if _, err := io.ReadFull(rand.Reader, iv); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nil, iv, plain, nil)
	tagSize := gcm.Overhead()
	ct := sealed[:len(sealed)-tagSize]
	tag := sealed[len(sealed)-tagSize:]
	return fmt.Sprintf("v1:%s:%s:%s",
		base64.StdEncoding.EncodeToString(iv),
		base64.StdEncoding.EncodeToString(tag),
		base64.StdEncoding.EncodeToString(ct),
	), nil
}

// DecryptJSON decrypts credentials written by TypeScript bot-manager/router.ts without re-encryption.
func DecryptJSON(secret, encoded string, dst any) error {
	parts := strings.Split(encoded, ":")
	if len(parts) != 4 || parts[0] != "v1" {
		return fmt.Errorf("invalid encrypted value")
	}
	iv, err := base64.StdEncoding.DecodeString(parts[1])
	if err != nil {
		return err
	}
	tag, err := base64.StdEncoding.DecodeString(parts[2])
	if err != nil {
		return err
	}
	ct, err := base64.StdEncoding.DecodeString(parts[3])
	if err != nil {
		return err
	}
	key, err := deriveKey(secret)
	if err != nil {
		return err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	combined := make([]byte, 0, len(ct)+len(tag))
	combined = append(combined, ct...)
	combined = append(combined, tag...)
	plain, err := gcm.Open(nil, iv, combined, nil)
	if err != nil {
		return err
	}
	return json.Unmarshal(plain, dst)
}
