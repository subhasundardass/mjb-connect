package messaging

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mjb-group/mjb-connect/internal/auth"
	"github.com/mjb-group/mjb-connect/internal/openwa"
)

type OutboundHandler struct {
	db *pgxpool.Pool
	openwa *openwa.Client
}

func NewOutboundHandler(db *pgxpool.Pool, client *openwa.Client) *OutboundHandler {
	return &OutboundHandler{db: db, openwa: client}
}

type sendTextInput struct {
	AccountID int64 `json:"account_id"`
	ChatID string `json:"chat_id"`
	Text string `json:"text"`
}

type outboundMessage struct {
	ID int64 `json:"id"`
	AccountID int64 `json:"account_id"`
	ChatID string `json:"chat_id"`
	ExternalMessageID string `json:"external_message_id"`
	Direction string `json:"direction"`
	Type string `json:"type"`
	Body string `json:"body"`
	Status string `json:"status"`
	ErrorMessage string `json:"error_message,omitempty"`
	SentAt time.Time `json:"sent_at"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// SendText sends one text message to a direct chat or a synchronized group.
// Clients must reuse Idempotency-Key when retrying the same logical send.
func (h *OutboundHandler) SendText(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		messageJSON(w, http.StatusUnauthorized, map[string]string{"error":"Authentication required"})
		return
	}
	if h.openwa == nil {
		messageJSON(w, http.StatusServiceUnavailable, map[string]string{"error":"OpenWA integration is not configured"})
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if !validSendKey(key) {
		messageJSON(w, http.StatusBadRequest, map[string]string{"error":"A valid Idempotency-Key header is required (1-255 visible ASCII characters)"})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var in sendTextInput
	if err := decoder.Decode(&in); err != nil {
		messageJSON(w, http.StatusBadRequest, map[string]string{"error":"Invalid request body"})
		return
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		messageJSON(w, http.StatusBadRequest, map[string]string{"error":"Request must contain one JSON object"})
		return
	}
	in.ChatID = strings.ToLower(strings.TrimSpace(in.ChatID))
	in.Text = strings.TrimSpace(in.Text)
	if in.AccountID < 1 {
		messageJSON(w, http.StatusBadRequest, map[string]string{"error":"A valid account_id is required"})
		return
	}
	if !validChatID(in.ChatID) {
		messageJSON(w, http.StatusBadRequest, map[string]string{"error":"chat_id must be a valid WhatsApp direct or group JID"})
		return
	}
	if in.Text == "" || utf8.RuneCountInString(in.Text) > 4096 {
		messageJSON(w, http.StatusBadRequest, map[string]string{"error":"text is required and must not exceed 4096 characters"})
		return
	}

	ctx := r.Context()
	var sessionID, accountStatus string
	err := h.db.QueryRow(ctx, `SELECT COALESCE(openwa_session_id,''), status
		FROM whatsapp_accounts WHERE id=$1 AND organization_id=$2`, in.AccountID, user.OrganizationID).
		Scan(&sessionID, &accountStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		messageJSON(w, http.StatusNotFound, map[string]string{"error":"WhatsApp account not found"})
		return
	}
	if err != nil {
		messageJSON(w, http.StatusInternalServerError, map[string]string{"error":"Could not load WhatsApp account"})
		return
	}
	if sessionID == "" || accountStatus != "connected" {
		messageJSON(w, http.StatusConflict, map[string]string{"error":"WhatsApp account is not connected"})
		return
	}

	var groupID, contactID *int64
	if strings.HasSuffix(in.ChatID, "@g.us") {
		var id int64
		err = h.db.QueryRow(ctx, `SELECT id FROM chat_groups
			WHERE whatsapp_account_id=$1 AND organization_id=$2 AND external_id=$3 AND status='active'
			AND (EXISTS (SELECT 1 FROM user_roles ur JOIN roles ro ON ro.id=ur.role_id JOIN role_permissions rp ON rp.role_id=ro.id JOIN permissions p ON p.id=rp.permission_id WHERE ur.user_id=$4 AND p.code='groups.access_all' AND (ro.organization_id IS NULL OR ro.organization_id=$2))
			OR EXISTS (SELECT 1 FROM user_group_access uga WHERE uga.group_id=chat_groups.id AND uga.user_id=$4))`,
			in.AccountID, user.OrganizationID, in.ChatID, user.ID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			messageJSON(w, http.StatusNotFound, map[string]string{"error":"Group not found for this WhatsApp account; sync groups first"})
			return
		}
		if err != nil {
			messageJSON(w, http.StatusInternalServerError, map[string]string{"error":"Could not verify group"})
			return
		}
		groupID = &id
	} else {
		phone := strings.TrimSuffix(in.ChatID, "@c.us")
		var id int64
		err = h.db.QueryRow(ctx, `SELECT id FROM contacts
			WHERE organization_id=$1 AND phone_e164='+'||$2`, user.OrganizationID, phone).Scan(&id)
		if err == nil {
			contactID = &id
		} else if !errors.Is(err, pgx.ErrNoRows) {
			messageJSON(w, http.StatusInternalServerError, map[string]string{"error":"Could not resolve contact"})
			return
		}
	}

	// Reuse an existing request row on retries. OpenWA receives the same key,
	// providing a second idempotency boundary at the gateway.
	var msg outboundMessage
	var existingBody string
	err = h.db.QueryRow(ctx, `SELECT id, chat_id, body, status, COALESCE(external_message_id,''),
		sent_at, created_at, updated_at
		FROM messages WHERE whatsapp_account_id=$1 AND client_request_id=$2`,
		in.AccountID, key).Scan(&msg.ID, &msg.ChatID, &existingBody, &msg.Status,
		&msg.ExternalMessageID, &msg.SentAt, &msg.CreatedAt, &msg.UpdatedAt)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		messageJSON(w, http.StatusInternalServerError, map[string]string{"error":"Could not check message idempotency"})
		return
	}
	if err == nil {
		if msg.ChatID != in.ChatID || existingBody != in.Text {
			messageJSON(w, http.StatusConflict, map[string]string{"error":"Idempotency-Key was already used with a different message"})
			return
		}
		if msg.Status == "sent" || msg.Status == "delivered" || msg.Status == "read" {
			msg.AccountID, msg.Direction, msg.Type, msg.Body = in.AccountID, "outbound", "text", existingBody
			messageJSON(w, http.StatusOK, map[string]any{"message":msg, "replayed":true})
			return
		}
		if msg.Status == "failed" {
			messageJSON(w, http.StatusConflict, map[string]string{"error":"This message failed; use a new Idempotency-Key for a new send"})
			return
		}
		if msg.Status == "pending" && time.Since(msg.CreatedAt) > 23*time.Hour {
			messageJSON(w, http.StatusConflict, map[string]string{"error":"The send outcome is too old to retry safely; check the WhatsApp chat before creating a new request"})
			return
		}
	} else {
		err = h.db.QueryRow(ctx, `INSERT INTO messages (
			organization_id, whatsapp_account_id, group_id, contact_id,
			external_message_id, idempotency_key, client_request_id, chat_id,
			direction, message_type, body, sent_at, status, metadata, raw_payload
		) VALUES ($1,$2,$3,$4,'','api:'||$5,$5,$6,'outbound','text',$7,NOW(),'pending','{}'::jsonb,'{}'::jsonb)
		ON CONFLICT (whatsapp_account_id, client_request_id) WHERE client_request_id IS NOT NULL DO NOTHING
		RETURNING id, chat_id, body, status, external_message_id, sent_at, created_at, updated_at`,
			user.OrganizationID, in.AccountID, groupID, contactID, key, in.ChatID, in.Text).
			Scan(&msg.ID, &msg.ChatID, &existingBody, &msg.Status, &msg.ExternalMessageID, &msg.SentAt, &msg.CreatedAt, &msg.UpdatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			messageJSON(w, http.StatusConflict, map[string]string{"error":"A send with this Idempotency-Key is already in progress; retry with the same key"})
			return
		}
		if err != nil {
			messageJSON(w, http.StatusInternalServerError, map[string]string{"error":"Could not create outbound message"})
			return
		}
	}

	// Use a bounded context. If the network outcome is uncertain, leave the row
	// pending and let a retry with the same key ask OpenWA for its original result.
	sendCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	result, err := h.openwa.SendText(sendCtx, sessionID, in.ChatID, in.Text, key)
	if err != nil {
		var apiErr *openwa.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode >= 400 && apiErr.StatusCode < 500 && apiErr.StatusCode != http.StatusConflict {
			_, _ = h.db.Exec(ctx, `UPDATE messages SET status='failed', error_message=$1, updated_at=NOW() WHERE id=$2`, err.Error(), msg.ID)
			messageJSON(w, http.StatusBadGateway, map[string]any{"error":"OpenWA rejected the message","status":"failed","message_id":msg.ID})
			return
		}
		_, _ = h.db.Exec(ctx, `UPDATE messages SET error_message=$1, updated_at=NOW() WHERE id=$2`, err.Error(), msg.ID)
		messageJSON(w, http.StatusBadGateway, map[string]any{"error":"Could not confirm the send result; retry with the same Idempotency-Key","status":"pending","message_id":msg.ID})
		return
	}

	err = h.db.QueryRow(ctx, `UPDATE messages SET external_message_id=$1, status='sent',
		sent_at=to_timestamp($2), error_message=NULL, updated_at=NOW()
		WHERE id=$3
		RETURNING id, whatsapp_account_id, chat_id, external_message_id, direction,
		message_type, body, status, COALESCE(error_message,''), sent_at, created_at, updated_at`,
		result.MessageID, result.Timestamp, msg.ID).Scan(
		&msg.ID, &msg.AccountID, &msg.ChatID, &msg.ExternalMessageID, &msg.Direction,
		&msg.Type, &msg.Body, &msg.Status, &msg.ErrorMessage, &msg.SentAt, &msg.CreatedAt, &msg.UpdatedAt)
	if err != nil {
		messageJSON(w, http.StatusInternalServerError, map[string]string{"error":"WhatsApp accepted the message but MJB Connect could not update its record; retry with the same Idempotency-Key"})
		return
	}
	_, err = h.db.Exec(ctx, `INSERT INTO conversations (
		organization_id,whatsapp_account_id,chat_id,group_id,contact_id,
		last_message_id,last_message_at,unread_count,status
	) SELECT $1,$2,$3,g.id,ct.id,m.id,m.sent_at,0,'open'
	FROM messages m
	LEFT JOIN chat_groups g ON g.whatsapp_account_id=$2 AND g.external_id=$3
	LEFT JOIN contacts ct ON ct.organization_id=$1 AND ct.phone_e164='+'||split_part($3,'@',1)
	WHERE m.id=$4
	ON CONFLICT (whatsapp_account_id,chat_id) DO UPDATE SET
		group_id=COALESCE(EXCLUDED.group_id,conversations.group_id),
		contact_id=COALESCE(EXCLUDED.contact_id,conversations.contact_id),
		last_message_id=CASE WHEN conversations.last_message_at IS NULL OR EXCLUDED.last_message_at>=conversations.last_message_at THEN EXCLUDED.last_message_id ELSE conversations.last_message_id END,
		last_message_at=GREATEST(COALESCE(conversations.last_message_at,EXCLUDED.last_message_at),EXCLUDED.last_message_at),
		status='open',updated_at=NOW()`,user.OrganizationID,in.AccountID,in.ChatID,msg.ID)
	if err != nil {
		messageJSON(w, http.StatusInternalServerError, map[string]string{"error":"Message was sent but the conversation inbox could not be updated"})
		return
	}
	messageJSON(w, http.StatusCreated, map[string]any{"message":msg})
}

func (h *OutboundHandler) Get(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		messageJSON(w, http.StatusUnauthorized, map[string]string{"error":"Authentication required"})
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "messageID"), 10, 64)
	if err != nil || id < 1 {
		messageJSON(w, http.StatusBadRequest, map[string]string{"error":"Invalid message ID"})
		return
	}
	var msg outboundMessage
	err = h.db.QueryRow(r.Context(), `SELECT id, whatsapp_account_id, chat_id, external_message_id,
		direction, message_type, body, status, COALESCE(error_message,''), sent_at, created_at, updated_at
		FROM messages WHERE id=$1 AND organization_id=$2
		AND ((messages.group_id IS NULL AND chat_id NOT LIKE '%@g.us') OR EXISTS (
			SELECT 1 FROM chat_groups gx WHERE gx.id=COALESCE(messages.group_id,(SELECT gg.id FROM chat_groups gg WHERE gg.whatsapp_account_id=messages.whatsapp_account_id AND gg.external_id=messages.chat_id LIMIT 1))
			AND gx.organization_id=messages.organization_id
			AND (EXISTS (SELECT 1 FROM user_roles ur JOIN roles ro ON ro.id=ur.role_id JOIN role_permissions rp ON rp.role_id=ro.id JOIN permissions p ON p.id=rp.permission_id WHERE ur.user_id=$3 AND p.code='groups.access_all' AND (ro.organization_id IS NULL OR ro.organization_id=messages.organization_id))
			OR EXISTS (SELECT 1 FROM user_group_access uga WHERE uga.group_id=gx.id AND uga.user_id=$3))
		))`, id, user.OrganizationID, user.ID).Scan(
		&msg.ID, &msg.AccountID, &msg.ChatID, &msg.ExternalMessageID, &msg.Direction,
		&msg.Type, &msg.Body, &msg.Status, &msg.ErrorMessage, &msg.SentAt, &msg.CreatedAt, &msg.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		messageJSON(w, http.StatusNotFound, map[string]string{"error":"Message not found"})
		return
	}
	if err != nil {
		messageJSON(w, http.StatusInternalServerError, map[string]string{"error":"Could not load message"})
		return
	}
	messageJSON(w, http.StatusOK, map[string]any{"message":msg})
}

func validSendKey(value string) bool {
	if len(value) < 1 || len(value) > 255 { return false }
	for i := 0; i < len(value); i++ {
		if value[i] < 0x21 || value[i] > 0x7e { return false }
	}
	return true
}

func validChatID(value string) bool {
	if len(value) > 255 { return false }
	if strings.HasSuffix(value, "@g.us") {
		local := strings.TrimSuffix(value, "@g.us")
		return len(local) >= 5 && len(local) <= 40 && digitsOnly(local)
	}
	if strings.HasSuffix(value, "@c.us") {
		local := strings.TrimSuffix(value, "@c.us")
		return len(local) >= 5 && len(local) <= 20 && digitsOnly(local)
	}
	return false
}

func digitsOnly(value string) bool {
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' { return false }
	}
	return value != ""
}


// handleOutboundSent persists sends made through the API, dashboard or linked phone.
// It first matches an API-created pending row so the webhook and HTTP response do not
// create two records for the same send.
func (h *Handler) handleOutboundSent(r *http.Request, event delivery) error {
	var msg struct {
		ID string `json:"id"`
		ChatID string `json:"chatId"`
		Body string `json:"body"`
		Type string `json:"type"`
		Timestamp int64 `json:"timestamp"`
		FromMe bool `json:"fromMe"`
	}
	if err := json.Unmarshal(event.Data, &msg); err != nil { return err }
	if !msg.FromMe || msg.ID == "" || msg.ChatID == "" || msg.Timestamp <= 0 { return nil }
	ctx := r.Context()
	var accountID, organizationID int64
	if err := h.db.QueryRow(ctx, `SELECT id, organization_id FROM whatsapp_accounts WHERE openwa_session_id=$1`, event.SessionID).Scan(&accountID, &organizationID); err != nil {
		return err
	}
	if msg.Type == "" { msg.Type = "unknown" }
	if len(msg.Type) > 30 { msg.Type = "unknown" }
	raw, _ := json.Marshal(msg)
	tag, err := h.db.Exec(ctx, `WITH candidate AS (
		SELECT id FROM messages
		WHERE whatsapp_account_id=$1 AND chat_id=$2 AND body=$3
		  AND direction='outbound' AND status='pending' AND external_message_id=''
		ORDER BY id ASC LIMIT 1 FOR UPDATE
	)
	UPDATE messages SET external_message_id=$4, status='sent', sent_at=to_timestamp($5),
		raw_payload=$6::jsonb, error_message=NULL, updated_at=NOW()
	WHERE id=(SELECT id FROM candidate)`,
		accountID, msg.ChatID, msg.Body, msg.ID, msg.Timestamp, string(raw))
	if err != nil { return err }
	if tag.RowsAffected() == 0 {
		_, err = h.db.Exec(ctx, `INSERT INTO messages (
			organization_id, whatsapp_account_id, external_message_id, idempotency_key,
			chat_id, direction, message_type, body, sent_at, status, metadata, raw_payload
		) VALUES ($1,$2,$3,$4,$5,'outbound',$6,$7,to_timestamp($8),'sent','{}'::jsonb,$9::jsonb)
		ON CONFLICT (whatsapp_account_id, external_message_id)
		WHERE external_message_id <> '' DO NOTHING`,
			organizationID, accountID, msg.ID, webhookIdempotencyKey(event), msg.ChatID,
			msg.Type, msg.Body, msg.Timestamp, string(raw))
		if err != nil { return err }
	}
	var messageRowID int64
	err = h.db.QueryRow(ctx, `SELECT id FROM messages WHERE whatsapp_account_id=$1 AND external_message_id=$2 AND direction='outbound'`,accountID,msg.ID).Scan(&messageRowID)
	if err != nil { return err }
	_, err = h.db.Exec(ctx, `INSERT INTO conversations (
		organization_id,whatsapp_account_id,chat_id,group_id,contact_id,
		last_message_id,last_message_at,unread_count,status
	) SELECT $1,$2,$3,g.id,ct.id,m.id,m.sent_at,0,'open'
	FROM messages m
	LEFT JOIN chat_groups g ON g.whatsapp_account_id=$2 AND g.external_id=$3
	LEFT JOIN contacts ct ON ct.organization_id=$1 AND ct.phone_e164='+'||split_part($3,'@',1)
	WHERE m.id=$4
	ON CONFLICT (whatsapp_account_id,chat_id) DO UPDATE SET
		group_id=COALESCE(EXCLUDED.group_id,conversations.group_id),
		contact_id=COALESCE(EXCLUDED.contact_id,conversations.contact_id),
		last_message_id=CASE WHEN conversations.last_message_at IS NULL OR EXCLUDED.last_message_at>=conversations.last_message_at THEN EXCLUDED.last_message_id ELSE conversations.last_message_id END,
		last_message_at=GREATEST(COALESCE(conversations.last_message_at,EXCLUDED.last_message_at),EXCLUDED.last_message_at),
		status='open',updated_at=NOW()`,organizationID,accountID,msg.ChatID,messageRowID)
	return err
}

func (h *Handler) handleOutboundStatus(r *http.Request, event delivery) error {
	var data struct {
		ID string `json:"id"`
		MessageID string `json:"messageId"`
		ChatID string `json:"chatId"`
		Status string `json:"status"`
		Ack int `json:"ack"`
	}
	if err := json.Unmarshal(event.Data, &data); err != nil { return err }
	messageID := data.MessageID
	if messageID == "" { messageID = data.ID }
	if messageID == "" { return nil }
	status := strings.ToLower(strings.TrimSpace(data.Status))
	if event.Event == "message.failed" { status = "failed" }
	if status == "" {
		switch data.Ack {
		case 1: status = "sent"
		case 2: status = "delivered"
		case 3, 4: status = "read"
		}
	}
	switch status {
	case "sent", "server_ack": status = "sent"
	case "delivered", "delivery": status = "delivered"
	case "read", "played": status = "read"
	case "failed": status = "failed"
	default: return nil
	}
	_, err := h.db.Exec(r.Context(), `UPDATE messages SET
		status=CASE
			WHEN $4='failed' AND status NOT IN ('delivered','read') THEN 'failed'
			WHEN status='read' THEN 'read'
			WHEN $4='read' THEN 'read'
			WHEN status='delivered' AND $4='sent' THEN 'delivered'
			WHEN $4='delivered' THEN 'delivered'
			WHEN status='pending' AND $4='sent' THEN 'sent'
			ELSE status
		END,
		updated_at=NOW()
		WHERE whatsapp_account_id=(SELECT id FROM whatsapp_accounts WHERE openwa_session_id=$1)
		  AND (external_message_id=$2 OR split_part(external_message_id,'_',3)=$2) AND direction='outbound'
		  AND ($3='' OR chat_id=$3)`,
		event.SessionID, messageID, data.ChatID, status)
	return err
}
