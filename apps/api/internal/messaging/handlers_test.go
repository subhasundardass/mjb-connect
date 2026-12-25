package messaging

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestVerifyOpenWASignature(t *testing.T) {
	raw := []byte(`{"event":"message.received","sessionId":"session-1"}`)
	secret := "test-webhook-secret-at-least-16"
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(raw)
	signature := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	if !verifyOpenWASignature(raw, signature, secret) {
		t.Fatal("valid signature was rejected")
	}
	if verifyOpenWASignature([]byte(`{"event":"message.sent"}`), signature, secret) {
		t.Fatal("signature accepted for modified body")
	}
	if verifyOpenWASignature(raw, "", secret) {
		t.Fatal("missing signature was accepted")
	}
	if verifyOpenWASignature(raw, signature, "") {
		t.Fatal("empty secret was accepted")
	}
}
