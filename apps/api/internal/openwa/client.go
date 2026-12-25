package openwa

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Client struct {
	baseURL string
	apiKey  string
	http    *http.Client
}

func NewClient(baseURL, apiKey string) *Client {
	return &Client{
		baseURL: strings.TrimRight(strings.TrimSuffix(strings.TrimRight(baseURL, "/"), "/api"), "/"),
		apiKey: apiKey,
		http: &http.Client{Timeout: 35 * time.Second},
	}
}

func (c *Client) CreateSession(ctx context.Context, name string) (string, error) {
	var result struct { ID string `json:"id"` }
	if err := c.request(ctx, http.MethodPost, "/sessions", map[string]string{"name": name}, &result); err != nil {
		return "", err
	}
	if result.ID == "" {
		return "", fmt.Errorf("OpenWA returned an empty session ID")
	}
	return result.ID, nil
}

func (c *Client) RegisterWebhook(ctx context.Context, sessionID, webhookURL, secret string) (string, error) {
	var result struct { ID string `json:"id"` }
	body := map[string]any{
		"url": webhookURL,
		"events": []string{"session.status", "session.authenticated", "session.disconnected", "session.qr", "message.received", "message.sent", "message.ack", "message.failed", "message.receipt"},
		"secret": secret,
		"retryCount": 3,
	}
	if err := c.request(ctx, http.MethodPost, "/sessions/"+sessionID+"/webhooks", body, &result); err != nil {
		return "", err
	}
	if result.ID == "" {
		return "", fmt.Errorf("OpenWA returned an empty webhook ID")
	}
	return result.ID, nil
}


func (c *Client) UpdateWebhook(ctx context.Context, sessionID, webhookID, webhookURL, secret string) error {
	body := map[string]any{
		"url": webhookURL,
		"events": []string{"session.status", "session.authenticated", "session.disconnected", "session.qr", "message.received", "message.sent", "message.ack", "message.failed", "message.receipt"},
		"secret": secret,
		"retryCount": 3,
	}
	path := "/sessions/" + url.PathEscape(sessionID) + "/webhooks/" + url.PathEscape(webhookID)
	return c.request(ctx, http.MethodPut, path, body, nil)
}

func (c *Client) StartSession(ctx context.Context, sessionID string) error {
	return c.request(ctx, http.MethodPost, "/sessions/"+sessionID+"/start", nil, nil)
}

func (c *Client) StopSession(ctx context.Context, sessionID string) error {
	return c.request(ctx, http.MethodPost, "/sessions/"+url.PathEscape(sessionID)+"/stop", nil, nil)
}

// LogoutSession unlinks the WhatsApp companion device and clears OpenWA's saved
// authentication. Unlike StopSession, the next start requires a fresh QR scan.
func (c *Client) LogoutSession(ctx context.Context, sessionID string) error {
	return c.request(ctx, http.MethodPost, "/sessions/"+url.PathEscape(sessionID)+"/logout", nil, nil)
}

func (c *Client) GetQR(ctx context.Context, sessionID string) (json.RawMessage, error) {
	var result json.RawMessage
	if err := c.request(ctx, http.MethodGet, "/sessions/"+sessionID+"/qr", nil, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func (c *Client) GetSession(ctx context.Context, sessionID string) (json.RawMessage, error) {
	var result json.RawMessage
	if err := c.request(ctx, http.MethodGet, "/sessions/"+sessionID, nil, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func (c *Client) GetSessionStatus(ctx context.Context, sessionID string) (string, error) {
	var result struct { Status string `json:"status"` }
	if err := c.request(ctx, http.MethodGet, "/sessions/"+sessionID, nil, &result); err != nil { return "", err }
	return strings.ToLower(result.Status), nil
}

func (c *Client) request(ctx context.Context, method, path string, body any, result any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil { return err }
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+"/api"+path, reader)
	if err != nil { return err }
	req.Header.Set("X-API-Key", c.apiKey)
	if body != nil { req.Header.Set("Content-Type", "application/json") }
	resp, err := c.http.Do(req)
	if err != nil { return fmt.Errorf("OpenWA request failed: %w", err) }
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil { return fmt.Errorf("read OpenWA response: %w", err) }
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("OpenWA returned HTTP %d", resp.StatusCode)
	}
	if result != nil && len(data) > 0 {
		if err := json.Unmarshal(data, result); err != nil {
			return fmt.Errorf("decode OpenWA response: %w", err)
		}
	}
	return nil
}


type GroupSummary struct {
	ID string `json:"id"`
	Name string `json:"name"`
	LinkedParentJID *string `json:"linkedParentJID"`
}

type GroupParticipant struct {
	ID string `json:"id"`
	Name string `json:"name"`
	IsAdmin bool `json:"isAdmin"`
	IsSuperAdmin bool `json:"isSuperAdmin"`
}

type GroupDetails struct {
	ID string `json:"id"`
	Name string `json:"name"`
	Description string `json:"description"`
	IsAnnounce bool `json:"isAnnounce"`
	LinkedParentJID *string `json:"linkedParentJID"`
	Participants []GroupParticipant `json:"participants"`
}

// ListGroups reads all groups in pages of up to 1000.
func (c *Client) ListGroups(ctx context.Context, sessionID string) ([]GroupSummary, error) {
	groups := make([]GroupSummary, 0)
	for offset := 0; ; offset += 1000 {
		path := "/sessions/" + url.PathEscape(sessionID) + "/groups?limit=1000&offset=" + fmt.Sprint(offset)
		var page []GroupSummary
		if err := c.request(ctx, http.MethodGet, path, nil, &page); err != nil {
			return nil, err
		}
		groups = append(groups, page...)
		if len(page) < 1000 {
			break
		}
	}
	return groups, nil
}

// GetGroup reads group metadata and participants from OpenWA.
func (c *Client) GetGroup(ctx context.Context, sessionID, groupID string) (GroupDetails, error) {
	var result GroupDetails
	path := "/sessions/" + url.PathEscape(sessionID) + "/groups/" + url.PathEscape(groupID)
	if err := c.request(ctx, http.MethodGet, path, nil, &result); err != nil {
		return GroupDetails{}, err
	}
	return result, nil
}
