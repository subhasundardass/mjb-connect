package messaging

import "testing"

func TestValidSendKey(t *testing.T) {
	for _, key := range []string{"request-1", "mjb_2026_001", "A"} {
		if !validSendKey(key) { t.Errorf("valid key %q rejected", key) }
	}
	for _, key := range []string{"", "contains space", "line\nbreak", string(make([]byte, 256))} {
		if validSendKey(key) { t.Errorf("invalid key %q accepted", key) }
	}
}

func TestValidChatID(t *testing.T) {
	valid := []string{"919876543210@c.us", "120363000000000000@g.us"}
	for _, id := range valid {
		if !validChatID(id) { t.Errorf("valid chat id %q rejected", id) }
	}
	invalid := []string{"", "919876543210", "+919876543210@c.us", "abc@g.us", "1234@c.us", "12345@newsletter"}
	for _, id := range invalid {
		if validChatID(id) { t.Errorf("invalid chat id %q accepted", id) }
	}
}
