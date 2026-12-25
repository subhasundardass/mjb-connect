package messaging

import (
	"crypto/hmac"
	"crypto/sha256"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mjb-group/mjb-connect/internal/auth"
)

type Handler struct {
	db *pgxpool.Pool
	webhookSecret string
}

func NewHandler(db *pgxpool.Pool, secret string) *Handler {
	return &Handler{db: db, webhookSecret: secret}
}

type delivery struct {
	Event string `json:"event"`
	SessionID string `json:"sessionId"`
	IdempotencyKey string `json:"idempotencyKey"`
	DeliveryID string `json:"deliveryId"`
	Data json.RawMessage `json:"data"`
}

type inboundMessage struct {
	ID string `json:"id"`
	From string `json:"from"`
	To string `json:"to"`
	ChatID string `json:"chatId"`
	Body string `json:"body"`
	Type string `json:"type"`
	Timestamp int64 `json:"timestamp"`
	FromMe bool `json:"fromMe"`
	IsGroup bool `json:"isGroup"`
	Kind string `json:"kind"`
	Author string `json:"author"`
	Contact struct {
		Name string `json:"name"`
		PushName string `json:"pushName"`
	} `json:"contact"`
	Media json.RawMessage `json:"media"`
	Caption string `json:"caption"`
}

func (h *Handler) Webhook(w http.ResponseWriter, r *http.Request) {
	if h.webhookSecret == "" {
		http.Error(w, "Webhook is not configured", http.StatusServiceUnavailable)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "Invalid webhook body", http.StatusBadRequest)
		return
	}
	signature := strings.TrimSpace(r.Header.Get("X-OpenWA-Signature"))
	if !verifyOpenWASignature(raw, signature, h.webhookSecret) {
		http.Error(w, "Invalid webhook signature", http.StatusUnauthorized)
		return
	}

	var event delivery
	if err := json.Unmarshal(raw, &event); err != nil || event.Event == "" || event.SessionID == "" {
		http.Error(w, "Invalid webhook payload", http.StatusBadRequest)
		return
	}
	if strings.HasPrefix(event.Event, "message.") && (event.IdempotencyKey == "" || len(event.IdempotencyKey) > 512 || len(event.Data) == 0) {
		http.Error(w, "Invalid message event", http.StatusBadRequest)
		return
	}
	if event.Event == "message.sent" {
		if err := h.handleOutboundSent(r, event); err != nil {
			http.Error(w, "Could not store outbound message event", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
		return
	}
	if event.Event == "message.ack" || event.Event == "message.failed" || event.Event == "message.receipt" {
		if err := h.handleOutboundStatus(r, event); err != nil {
			http.Error(w, "Could not update outbound message status", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
		return
	}
	if event.Event != "message.received" {
		status := ""
		switch event.Event {
		case "session.authenticated":
			status = "connected"
		case "session.disconnected":
			status = "disconnected"
		case "session.qr":
			status = "connecting"
		case "session.status":
			var state struct { Status string `json:"status"` }
			_ = json.Unmarshal(event.Data, &state)
			switch strings.ToLower(state.Status) {
			case "ready", "connected", "authenticated": status = "connected"
			case "disconnected", "stopped": status = "disconnected"
			case "initializing", "qr_ready", "authenticating", "qr", "connecting", "starting": status = "connecting"
			case "failed", "error", "action_required": status = "error"
			}
		}
		if status != "" {
			if status == "connected" {
				_, err = h.db.Exec(r.Context(), `UPDATE whatsapp_accounts SET status=$1,last_connected_at=NOW(),updated_at=NOW() WHERE openwa_session_id=$2`, status, event.SessionID)
			} else {
				_, err = h.db.Exec(r.Context(), `UPDATE whatsapp_accounts SET status=$1,updated_at=NOW() WHERE openwa_session_id=$2`, status, event.SessionID)
			}
			if err != nil { http.Error(w, "Could not update account status", http.StatusInternalServerError); return }
		}
		w.WriteHeader(http.StatusOK)
		return
	}
	if event.IdempotencyKey == "" || len(event.IdempotencyKey) > 512 || len(event.Data) == 0 {
		http.Error(w, "Invalid message event", http.StatusBadRequest)
		return
	}
	var msg inboundMessage
	if err := json.Unmarshal(event.Data, &msg); err != nil {
		http.Error(w, "Invalid message data", http.StatusBadRequest)
		return
	}
	chatID := strings.TrimSpace(msg.ChatID)
	if chatID == "" || msg.FromMe {
		// Only inbound events are persisted by this module.
		w.WriteHeader(http.StatusOK)
		return
	}
	if msg.Timestamp <= 0 || msg.Timestamp > time.Now().Add(24*time.Hour).Unix() {
		http.Error(w, "Invalid message timestamp", http.StatusBadRequest)
		return
	}
	if msg.Type == "" {
		msg.Type = "unknown"
	}
	if len(msg.Type) > 30 {
		http.Error(w, "Invalid message type", http.StatusBadRequest)
		return
	}
	senderJID := strings.TrimSpace(msg.Author)
	if senderJID == "" {
		senderJID = strings.TrimSpace(msg.From)
	}
	senderName := strings.TrimSpace(msg.Contact.PushName)
	if senderName == "" {
		senderName = strings.TrimSpace(msg.Contact.Name)
	}
	if senderName == "" {
		senderName = senderJID
		if strings.HasSuffix(senderName, "@c.us") || strings.HasSuffix(senderName, "@s.whatsapp.net") {
			senderName = "+" + strings.SplitN(senderName, "@", 2)[0]
		}
	}
	if len([]rune(senderName)) > 200 {
		senderName = string([]rune(senderName)[:200])
	}
	body := msg.Body
	if body == "" && msg.Caption != "" {
		body = msg.Caption
	}

	ctx := r.Context()
	var accountID, organizationID int64
	err = h.db.QueryRow(ctx, `SELECT id, organization_id FROM whatsapp_accounts WHERE openwa_session_id=$1`, event.SessionID).
		Scan(&accountID, &organizationID)
	if errors.Is(err, pgx.ErrNoRows) {
		// Unknown sessions must not be acknowledged: OpenWA should retry after configuration is fixed.
		http.Error(w, "Unknown WhatsApp session", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "Could not resolve WhatsApp account", http.StatusInternalServerError)
		return
	}

	var groupID *int64
	if strings.HasSuffix(chatID, "@g.us") {
		var id int64
		err = h.db.QueryRow(ctx, `SELECT id FROM chat_groups WHERE whatsapp_account_id=$1 AND external_id=$2`, accountID, chatID).Scan(&id)
		if err == nil {
			groupID = &id
		} else if !errors.Is(err, pgx.ErrNoRows) {
			http.Error(w, "Could not resolve group", http.StatusInternalServerError)
			return
		}
	}

	var contactID *int64
	if senderJID != "" && strings.HasSuffix(senderJID, "@c.us") {
		var id int64
		err = h.db.QueryRow(ctx, `SELECT id FROM contacts WHERE organization_id=$1 AND phone_e164='+'||split_part($2,'@',1)`, organizationID, senderJID).Scan(&id)
		if err == nil {
			contactID = &id
		} else if !errors.Is(err, pgx.ErrNoRows) {
			http.Error(w, "Could not resolve sender contact", http.StatusInternalServerError)
			return
		}
	}

	metadata, _ := json.Marshal(map[string]json.RawMessage{"media": msg.Media})
	var messageID int64
	err = h.db.QueryRow(ctx, `INSERT INTO messages (
		organization_id, whatsapp_account_id, group_id, contact_id,
		external_message_id, idempotency_key, chat_id, sender_jid, sender_name,
		direction, message_type, body, sent_at, metadata, raw_payload
	) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'inbound',$10,$11,$12,$13::jsonb,$14::jsonb)
	ON CONFLICT (whatsapp_account_id, idempotency_key) DO NOTHING
	RETURNING id`,
		organizationID, accountID, groupID, contactID, msg.ID, webhookIdempotencyKey(event),
		chatID, nullString(senderJID), nullString(senderName), msg.Type, body,
		time.Unix(msg.Timestamp, 0).UTC(), string(metadata), string(event.Data)).Scan(&messageID)
	if errors.Is(err, pgx.ErrNoRows) {
		w.WriteHeader(http.StatusOK)
		return
	}
	if err != nil {
		http.Error(w, "Could not store inbound message", http.StatusInternalServerError)
		return
	}
	_, err = h.db.Exec(ctx, `INSERT INTO conversations (
		organization_id,whatsapp_account_id,chat_id,group_id,contact_id,
		last_message_id,last_message_at,unread_count,status
	) VALUES ($1,$2,$3,$4,$5,$6,to_timestamp($7),1,'open')
	ON CONFLICT (whatsapp_account_id,chat_id) DO UPDATE SET
		group_id=COALESCE(EXCLUDED.group_id,conversations.group_id),
		contact_id=COALESCE(EXCLUDED.contact_id,conversations.contact_id),
		last_message_id=CASE WHEN conversations.last_message_at IS NULL OR EXCLUDED.last_message_at>=conversations.last_message_at THEN EXCLUDED.last_message_id ELSE conversations.last_message_id END,
		last_message_at=GREATEST(COALESCE(conversations.last_message_at,EXCLUDED.last_message_at),EXCLUDED.last_message_at),
		unread_count=conversations.unread_count+1,status='open',updated_at=NOW()`,
		organizationID,accountID,chatID,groupID,contactID,messageID,msg.Timestamp)
	if err != nil {
		http.Error(w, "Could not update conversation inbox", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		messageJSON(w, http.StatusUnauthorized, map[string]string{"error":"Authentication required"})
		return
	}
	chatID := strings.TrimSpace(r.URL.Query().Get("chat_id"))
	if chatID == "" || len(chatID) > 255 {
		messageJSON(w, http.StatusBadRequest, map[string]string{"error":"A valid chat_id is required"})
		return
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 100 {
			messageJSON(w, http.StatusBadRequest, map[string]string{"error":"Limit must be between 1 and 100"})
			return
		}
		limit = n
	}
	before := strings.TrimSpace(r.URL.Query().Get("before"))
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	query := `SELECT id, whatsapp_account_id, group_id, contact_id, external_message_id,
		chat_id, sender_jid, sender_name, direction, message_type, body, sent_at, metadata, status, COALESCE(error_message,'')
		FROM messages WHERE organization_id=$1 AND chat_id=$2 ` + `AND ((messages.group_id IS NULL AND messages.chat_id NOT LIKE '%@g.us') OR EXISTS (
		SELECT 1 FROM chat_groups gx
		WHERE gx.id=COALESCE(messages.group_id,(SELECT gg.id FROM chat_groups gg WHERE gg.whatsapp_account_id=messages.whatsapp_account_id AND gg.external_id=messages.chat_id LIMIT 1))
		AND gx.organization_id=messages.organization_id
		AND (
			EXISTS (SELECT 1 FROM user_roles ur JOIN roles ro ON ro.id=ur.role_id JOIN role_permissions rp ON rp.role_id=ro.id JOIN permissions p ON p.id=rp.permission_id WHERE ur.user_id=$3 AND p.code='groups.access_all' AND (ro.organization_id IS NULL OR ro.organization_id=messages.organization_id))
			OR EXISTS (SELECT 1 FROM user_group_access uga WHERE uga.group_id=gx.id AND uga.user_id=$3)
		)
	))`
	args := []any{user.OrganizationID, chatID, user.ID}
	if before != "" {
		cursor, err := strconv.ParseInt(before, 10, 64)
		if err != nil || cursor < 1 {
			messageJSON(w, http.StatusBadRequest, map[string]string{"error":"Invalid before cursor"})
			return
		}
		query += " AND id < $4"
		args = append(args, cursor)
	}
	query += " ORDER BY id DESC LIMIT $" + strconv.Itoa(len(args)+1)
	args = append(args, limit)
	rows, err := h.db.Query(ctx, query, args...)
	if err != nil {
		messageJSON(w, http.StatusInternalServerError, map[string]string{"error":"Could not load messages"})
		return
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var id, accountID int64
		var groupID, contactID *int64
		var externalID, chat, senderJID, senderName, direction, typ, body, status, errorMessage string
		var sentAt time.Time
		var metadata []byte
		if err := rows.Scan(&id,&accountID,&groupID,&contactID,&externalID,&chat,&senderJID,&senderName,&direction,&typ,&body,&sentAt,&metadata,&status,&errorMessage); err != nil {
			messageJSON(w, http.StatusInternalServerError, map[string]string{"error":"Could not read messages"})
			return
		}
		var decoded any
		_ = json.Unmarshal(metadata, &decoded)
		items = append(items, map[string]any{
			"id":id,"account_id":accountID,"group_id":groupID,"contact_id":contactID,
			"external_message_id":externalID,"chat_id":chat,"sender_jid":senderJID,
			"sender_name":senderName,"direction":direction,"type":typ,"body":body,
			"sent_at":sentAt,"metadata":decoded,"status":status,"error_message":errorMessage,
		})
	}
	if rows.Err() != nil {
		messageJSON(w, http.StatusInternalServerError, map[string]string{"error":"Could not read messages"})
		return
	}
	messageJSON(w, http.StatusOK, map[string]any{"messages":items,"limit":limit})
}

// Wall returns organization-wide messages in reverse chronological order.
func (h *Handler) Wall(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		messageJSON(w, http.StatusUnauthorized, map[string]string{"error": "Authentication required"})
		return
	}
	chatID := strings.TrimSpace(r.URL.Query().Get("chat_id"))
	direction := strings.TrimSpace(r.URL.Query().Get("direction"))
	search := strings.TrimSpace(r.URL.Query().Get("search"))
	if len(chatID) > 255 || (direction != "" && direction != "inbound" && direction != "outbound") || len([]rune(search)) > 100 {
		messageJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid message wall filters"})
		return
	}
	accountID := int64(0)
	if raw := r.URL.Query().Get("account_id"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 1 {
			messageJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid account_id"})
			return
		}
		accountID = n
	}
	var beforeSentAt *time.Time
	var beforeID int64
	rawBeforeTime := r.URL.Query().Get("before_sent_at")
	rawBeforeID := r.URL.Query().Get("before_id")
	if (rawBeforeTime == "") != (rawBeforeID == "") {
		messageJSON(w, http.StatusBadRequest, map[string]string{"error": "Both before_sent_at and before_id are required"})
		return
	}
	if rawBeforeTime != "" {
		parsed, err := time.Parse(time.RFC3339Nano, rawBeforeTime)
		if err != nil {
			messageJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid before_sent_at cursor"})
			return
		}
		id, err := strconv.ParseInt(rawBeforeID, 10, 64)
		if err != nil || id < 1 {
			messageJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid before_id cursor"})
			return
		}
		beforeSentAt = &parsed
		beforeID = id
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 100 {
			messageJSON(w, http.StatusBadRequest, map[string]string{"error": "Limit must be between 1 and 100"})
			return
		}
		limit = n
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	rows, err := h.db.Query(ctx, `SELECT m.id,m.whatsapp_account_id,a.name,m.chat_id,
		COALESCE(g.subject,c.display_name,NULLIF(split_part(m.sender_name,'@',1),''),NULLIF(split_part(m.chat_id,'@',1),''),m.chat_id),
		m.group_id,m.contact_id,m.sender_jid,COALESCE(m.sender_name,''),m.direction,m.message_type,m.body,m.status,m.sent_at
		FROM messages m
		JOIN whatsapp_accounts a ON a.id=m.whatsapp_account_id
		LEFT JOIN chat_groups g ON g.id=m.group_id
		LEFT JOIN contacts c ON c.id=m.contact_id
		WHERE m.organization_id=$1
		AND ($2='' OR m.chat_id=$2)
		AND ($3=0 OR m.whatsapp_account_id=$3)
		AND ($4='' OR m.direction=$4)
		AND ($5='' OR m.body ILIKE '%'||$5||'%' OR m.sender_name ILIKE '%'||$5||'%' OR m.sender_jid ILIKE '%'||$5||'%' OR m.chat_id ILIKE '%'||$5||'%' OR g.subject ILIKE '%'||$5||'%' OR c.display_name ILIKE '%'||$5||'%')
		AND ($6::timestamptz IS NULL OR (m.sent_at,m.id)<($6::timestamptz,$7::bigint))
		AND ((m.group_id IS NULL AND m.chat_id NOT LIKE '%@g.us') OR EXISTS (
			SELECT 1 FROM chat_groups gx
			WHERE gx.id=COALESCE(m.group_id,(SELECT gg.id FROM chat_groups gg WHERE gg.whatsapp_account_id=m.whatsapp_account_id AND gg.external_id=m.chat_id LIMIT 1))
			AND gx.organization_id=m.organization_id
			AND (
				EXISTS (SELECT 1 FROM user_roles ur JOIN roles ro ON ro.id=ur.role_id JOIN role_permissions rp ON rp.role_id=ro.id JOIN permissions p ON p.id=rp.permission_id WHERE ur.user_id=$9 AND p.code='groups.access_all' AND (ro.organization_id IS NULL OR ro.organization_id=m.organization_id))
				OR EXISTS (SELECT 1 FROM user_group_access uga WHERE uga.group_id=gx.id AND uga.user_id=$8)
			)
		))
		ORDER BY m.sent_at DESC,m.id DESC LIMIT $8`,
		user.OrganizationID, chatID, accountID, direction, search, beforeSentAt, beforeID, limit, user.ID)
	if err != nil {
		messageJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not load message wall"})
		return
	}
	defer rows.Close()
	items := make([]map[string]any, 0, limit)
	var nextBeforeSentAt *time.Time
	var nextBeforeID int64
	for rows.Next() {
		var id, accID int64
		var groupID, contactID *int64
		var accountName, chat, title, senderJID, senderName, dir, typ, body, status string
		var sentAt time.Time
		if err := rows.Scan(&id,&accID,&accountName,&chat,&title,&groupID,&contactID,&senderJID,&senderName,&dir,&typ,&body,&status,&sentAt); err != nil {
			messageJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not read message wall"})
			return
		}
		items = append(items, map[string]any{
			"id":id,"account_id":accID,"account_name":accountName,"chat_id":chat,"chat_title":title,
			"group_id":groupID,"contact_id":contactID,"sender_jid":senderJID,"sender_name":senderName,
			"direction":dir,"type":typ,"body":body,"status":status,"sent_at":sentAt,
		})
		nextBeforeSentAt = &sentAt
		nextBeforeID = id
	}
	if rows.Err() != nil {
		messageJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not read message wall"})
		return
	}
	messageJSON(w, http.StatusOK, map[string]any{"messages":items,"limit":limit,"next_before_sent_at":nextBeforeSentAt,"next_before_id":nextBeforeID})
}

func nullString(value string) any {
	if value == "" { return nil }
	return value
}

func messageJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}


func verifyOpenWASignature(raw []byte, signature, secret string) bool {
	if signature == "" || secret == "" { return false }
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(raw)
	expected := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(signature), []byte(expected))
}

func webhookIdempotencyKey(event delivery) string {
	sum := sha256.Sum256([]byte(event.Event + "\x00" + event.IdempotencyKey))
	return event.Event + ":" + hex.EncodeToString(sum[:])
}
