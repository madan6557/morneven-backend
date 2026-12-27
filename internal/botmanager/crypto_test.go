package botmanager

import (
	"os/exec"
	"strings"
	"testing"
)

func TestDecryptMatchesNodeAESGCM(t *testing.T) {
	secret := "test-bot-manager-encryption-key-32-chars-min"
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not available for cross-runtime crypto test")
	}
	script := `
const crypto = require('node:crypto');
const key = crypto.createHash('sha256').update(process.argv[1]).digest();
const iv = crypto.randomBytes(12);
const cipher = crypto.createCipheriv('aes-256-gcm', key, iv);
const enc = Buffer.concat([cipher.update(JSON.stringify({ apiKey: "sk-test-123", provider: "openrouter" }), 'utf8'), cipher.final()]);
const tag = cipher.getAuthTag();
console.log('v1:' + iv.toString('base64') + ':' + tag.toString('base64') + ':' + enc.toString('base64'));
`
	out, err := exec.Command("node", "-e", script, secret).Output()
	if err != nil {
		t.Fatalf("node encrypt failed: %v", err)
	}
	var decoded struct {
		APIKey   string `json:"apiKey"`
		Provider string `json:"provider"`
	}
	if err := DecryptJSON(secret, strings.TrimSpace(string(out)), &decoded); err != nil {
		t.Fatalf("Go DecryptJSON failed on Node ciphertext: %v", err)
	}
	if decoded.APIKey != "sk-test-123" || decoded.Provider != "openrouter" {
		t.Fatalf("unexpected decrypted payload: %+v", decoded)
	}

	reEnc, err := EncryptJSON(secret, decoded)
	if err != nil {
		t.Fatalf("EncryptJSON failed: %v", err)
	}
	var roundTrip map[string]string
	if err := DecryptJSON(secret, reEnc, &roundTrip); err != nil || roundTrip["apiKey"] != "sk-test-123" {
		t.Fatalf("round-trip failed: %v %+v", err, roundTrip)
	}
}
