package openwa

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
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

func (c *Client) RegisterWebhook(ctx context.Context, sessionID, url, secret string) (string, error) {
	var result struct { ID string `json:"id"` }
	body := map[string]any{
		"url": url,
		"events": []string{"session.status", "session.authenticated", "session.disconnected", "session.qr"},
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

func (c *Client) StartSession(ctx context.Context, sessionID string) error {
	return c.request(ctx, http.MethodPost, "/sessions/"+sessionID+"/start", nil, nil)
}

func (c *Client) StopSession(ctx context.Context, sessionID string) error {
	return c.request(ctx, http.MethodPost, "/sessions/"+sessionID+"/stop", nil, nil)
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
