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


func TestListGroups(t *testing.T) {
 server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
  if r.Method != http.MethodGet || r.URL.Path != "/api/sessions/session-1/groups" { t.Errorf("unexpected request: %s %s",r.Method,r.URL.String()) }
  if r.Header.Get("X-API-Key") != "test-key" { t.Error("missing OpenWA API key") }
  if r.URL.Query().Get("limit") != "1000" || r.URL.Query().Get("offset") != "0" { t.Errorf("unexpected pagination: %s",r.URL.RawQuery) }
  _, _ = w.Write([]byte(`[{"id":"12345@g.us","name":"Operations","linkedParentJID":null}]`))
 }))
 defer server.Close()
 client:=NewClient(server.URL,"test-key")
 groups,err:=client.ListGroups(context.Background(),"session-1")
 if err!=nil { t.Fatal(err) }
 if len(groups)!=1 || groups[0].ID!="12345@g.us" || groups[0].Name!="Operations" { t.Fatalf("unexpected groups: %#v",groups) }
}

func TestGetGroup(t *testing.T) {
 server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
  if r.Method != http.MethodGet || r.URL.Path != "/api/sessions/session-1/groups/12345@g.us" { t.Errorf("unexpected request: %s %s",r.Method,r.URL.String()) }
  _, _ = w.Write([]byte(`{"id":"12345@g.us","name":"Operations","description":"Team","isAnnounce":false,"participants":[{"id":"919876543210@c.us","name":"Staff","isAdmin":true}]}`))
 }))
 defer server.Close()
 client:=NewClient(server.URL,"test-key")
 group,err:=client.GetGroup(context.Background(),"session-1","12345@g.us")
 if err!=nil { t.Fatal(err) }
 if group.ID!="12345@g.us" || len(group.Participants)!=1 || !group.Participants[0].IsAdmin { t.Fatalf("unexpected group: %#v",group) }
}

func TestLogoutSessionUnlinksDevice(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if r.URL.Path != "/api/sessions/session-123/logout" {
			t.Errorf("path = %s, want /api/sessions/session-123/logout", r.URL.Path)
		}
		if r.Header.Get("X-API-Key") != "test-key" {
			t.Error("missing OpenWA API key")
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := NewClient(server.URL, "test-key")
	if err := client.LogoutSession(context.Background(), "session-123"); err != nil {
		t.Fatalf("LogoutSession() error = %v", err)
	}
}
