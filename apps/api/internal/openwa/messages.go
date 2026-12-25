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
)

type SendTextResult struct {
	MessageID string `json:"messageId"`
	Timestamp int64  `json:"timestamp"`
}

type APIError struct {
	StatusCode int
}

func (e *APIError) Error() string {
	return fmt.Sprintf("OpenWA returned HTTP %d", e.StatusCode)
}

// SendText sends a text message. The idempotency key is passed through to OpenWA
// so a retry after a timeout cannot create a second WhatsApp message.
func (c *Client) SendText(ctx context.Context, sessionID, chatID, message, idempotencyKey string) (SendTextResult, error) {
	body, err := json.Marshal(map[string]string{"chatId": chatID, "text": message})
	if err != nil {
		return SendTextResult{}, err
	}
	path := "/sessions/" + url.PathEscape(sessionID) + "/messages/send-text"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api"+path, bytes.NewReader(body))
	if err != nil {
		return SendTextResult{}, err
	}
	req.Header.Set("X-API-Key", c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", idempotencyKey)

	resp, err := c.http.Do(req)
	if err != nil {
		return SendTextResult{}, fmt.Errorf("OpenWA send request failed: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return SendTextResult{}, fmt.Errorf("read OpenWA send response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return SendTextResult{}, &APIError{StatusCode: resp.StatusCode}
	}
	var result SendTextResult
	if err := json.Unmarshal(data, &result); err != nil {
		return SendTextResult{}, fmt.Errorf("decode OpenWA send response: %w", err)
	}
	if strings.TrimSpace(result.MessageID) == "" || result.Timestamp <= 0 {
		return SendTextResult{}, fmt.Errorf("OpenWA returned an incomplete send response")
	}
	return result, nil
}
