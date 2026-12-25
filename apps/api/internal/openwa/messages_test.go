package openwa

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSendTextUsesGatewayAndIdempotencyKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/sessions/session-1/messages/send-text" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("X-API-Key") != "test-key" { t.Error("missing OpenWA API key") }
		if r.Header.Get("Idempotency-Key") != "send-001" { t.Error("missing idempotency key") }
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil { t.Fatal(err) }
		if body["chatId"] != "919876543210@c.us" || body["text"] != "Hello" {
			t.Errorf("unexpected body: %#v", body)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"messageId":"true_919876543210@c.us_ABC123","timestamp":1798189200}`))
	}))
	defer server.Close()

	client := NewClient(server.URL, "test-key")
	result, err := client.SendText(context.Background(), "session-1", "919876543210@c.us", "Hello", "send-001")
	if err != nil { t.Fatal(err) }
	if result.MessageID != "true_919876543210@c.us_ABC123" || result.Timestamp != 1798189200 {
		t.Fatalf("unexpected result: %#v", result)
	}
}

func TestSendTextReturnsHTTPStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not ready", http.StatusConflict)
	}))
	defer server.Close()
	client := NewClient(server.URL, "test-key")
	_, err := client.SendText(context.Background(), "session-1", "919876543210@c.us", "Hello", "send-002")
	apiErr, ok := err.(*APIError)
	if !ok || apiErr.StatusCode != http.StatusConflict {
		t.Fatalf("expected APIError 409, got %v", err)
	}
}
