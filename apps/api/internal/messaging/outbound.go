package messaging

import (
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
			WHERE whatsapp_account_id=$1 AND organization_id=$2 AND external_id=$3 AND status='active'`,
			in.AccountID, user.OrganizationID, in.ChatID).Scan(&id)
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
	sendCtx, cancel := contextWithSendTimeout(ctx)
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
		FROM messages WHERE id=$1 AND organization_id=$2`, id, user.OrganizationID).Scan(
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
