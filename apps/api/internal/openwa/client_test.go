package openwa

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCreateSessionUsesGatewayAPI(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost { t.Errorf("method = %s, want POST", r.Method) }
		if r.URL.Path != "/api/sessions" { t.Errorf("path = %s, want /api/sessions", r.URL.Path) }
		if r.Header.Get("X-API-Key") != "test-key" { t.Error("missing OpenWA API key") }
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"session-123"}`))
	}))
	defer server.Close()

	client := NewClient(server.URL+"/api", "test-key")
	id, err := client.CreateSession(context.Background(), "mjb-test")
	if err != nil { t.Fatalf("CreateSession() error = %v", err) }
	if id != "session-123" { t.Fatalf("session ID = %q, want session-123", id) }
}

func TestCreateSessionRejectsGatewayError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	defer server.Close()

	client := NewClient(server.URL, "bad-key")
	if _, err := client.CreateSession(context.Background(), "mjb-test"); err == nil {
		t.Fatal("CreateSession() expected an error")
	}
}
