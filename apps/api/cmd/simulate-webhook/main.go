package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type webhookEvent struct {
	Event          string      `json:"event"`
	Timestamp      string      `json:"timestamp"`
	SessionID      string      `json:"sessionId"`
	IdempotencyKey string      `json:"idempotencyKey"`
	DeliveryID     string      `json:"deliveryId"`
	Data           messageData `json:"data"`
}

type messageData struct {
	ID        string `json:"id"`
	From      string `json:"from"`
	To        string `json:"to"`
	ChatID    string `json:"chatId"`
	Body      string `json:"body"`
	Type      string `json:"type"`
	Timestamp int64  `json:"timestamp"`
	FromMe    bool   `json:"fromMe"`
	IsGroup   bool   `json:"isGroup"`
	Kind      string `json:"kind"`
	Author    string `json:"author"`
	Contact   struct {
		Name     string `json:"name"`
		PushName string `json:"pushName"`
	} `json:"contact"`
}

func main() {
	_ = godotenv.Load()

	endpoint := flag.String("url", "http://localhost:8080/webhooks/openwa", "Webhook URL")
	sessionID := flag.String("session-id", "", "Existing OpenWA session ID stored on the WhatsApp account")
	chatID := flag.String("chat-id", "", "Chat JID, e.g. 919876543210@c.us or a group JID ending @g.us")
	sender := flag.String("sender-jid", "919876543210@c.us", "Sender JID")
	senderName := flag.String("sender-name", "Simulator Contact", "Sender display name")
	body := flag.String("body", "Hello from the MJB Connect simulator", "Message text")
	idempotencyKey := flag.String("idempotency-key", "", "Optional fixed key; reuse it to test duplicate delivery")
	messageID := flag.String("message-id", "", "Optional external message ID")
	flag.Parse()

	secret := os.Getenv("OPENWA_WEBHOOK_SECRET")
	if len(secret) < 16 {
		fail("OPENWA_WEBHOOK_SECRET must be set in apps/api/.env and contain at least 16 characters")
	}
	if strings.TrimSpace(*sessionID) == "" || strings.TrimSpace(*chatID) == "" {
		fail("both -session-id and -chat-id are required")
	}

	now := time.Now().UTC()
	key := strings.TrimSpace(*idempotencyKey)
	if key == "" {
		key = fmt.Sprintf("sim-%d", now.UnixNano())
	}
	externalID := strings.TrimSpace(*messageID)
	if externalID == "" {
		externalID = "sim-" + key
	}

	isGroup := strings.HasSuffix(*chatID, "@g.us")
	event := webhookEvent{
		Event:          "message.received",
		Timestamp:      now.Format(time.RFC3339Nano),
		SessionID:      *sessionID,
		IdempotencyKey: key,
		DeliveryID:     "delivery-" + key,
		Data: messageData{
			ID:        externalID,
			From:      *sender,
			To:        "mjb-connect-simulator@c.us",
			ChatID:    *chatID,
			Body:      *body,
			Type:      "text",
			Timestamp: now.Unix(),
			FromMe:    false,
			IsGroup:   isGroup,
			Kind:      map[bool]string{true: "group", false: "individual"}[isGroup],
			Author:    *sender,
		},
	}
	event.Data.Contact.Name = *senderName
	event.Data.Contact.PushName = *senderName

	raw, err := json.Marshal(event)
	if err != nil {
		fail("encode webhook event: " + err.Error())
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(raw)
	signature := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	req, err := http.NewRequest(http.MethodPost, *endpoint, bytes.NewReader(raw))
	if err != nil {
		fail("create request: " + err.Error())
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-OpenWA-Signature", signature)

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		fail("send webhook: " + err.Error())
	}
	defer resp.Body.Close()
	responseBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	fmt.Printf("HTTP %d\n%s\n", resp.StatusCode, strings.TrimSpace(string(responseBody)))
	fmt.Printf("Idempotency key: %s\n", key)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		os.Exit(1)
	}
}

func fail(message string) {
	fmt.Fprintln(os.Stderr, message)
	os.Exit(1)
}
