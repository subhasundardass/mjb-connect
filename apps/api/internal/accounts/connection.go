package accounts

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mjb-group/mjb-connect/internal/auth"
	"github.com/mjb-group/mjb-connect/internal/openwa"
)

type ConnectionHandler struct {
	db *pgxpool.Pool
	openwa *openwa.Client
	webhookURL string
	webhookSecret string
}

func NewConnectionHandler(db *pgxpool.Pool, client *openwa.Client, webhookURL, webhookSecret string) *ConnectionHandler {
	return &ConnectionHandler{db: db, openwa: client, webhookURL: webhookURL, webhookSecret: webhookSecret}
}

type accountConnection struct {
	id int64
	sessionID string
	webhookID string
	organizationID int64
}

func (h *ConnectionHandler) loadAccount(r *http.Request) (accountConnection, error) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok { return accountConnection{}, errors.New("unauthorized") }
	id, err := strconv.ParseInt(chi.URLParam(r, "accountID"), 10, 64)
	if err != nil || id < 1 { return accountConnection{}, errors.New("invalid account ID") }
	var a accountConnection
	err = h.db.QueryRow(r.Context(), `SELECT id,
		COALESCE(openwa_session_id, ''), COALESCE(openwa_webhook_id, ''), organization_id
		FROM whatsapp_accounts WHERE id=$1 AND organization_id=$2`, id, user.OrganizationID).
		Scan(&a.id, &a.sessionID, &a.webhookID, &a.organizationID)
	return a, err
}

func (h *ConnectionHandler) configured() bool {
	return h.openwa != nil && h.webhookURL != "" && h.webhookSecret != ""
}

func (h *ConnectionHandler) startSessionForLogout(ctx context.Context, sessionID string) error {
	if err := h.openwa.StartSession(ctx, sessionID); err != nil {
		return err
	}

	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.NewTimer(30 * time.Second)
	defer timeout.Stop()

	for {
		status, err := h.openwa.GetSessionStatus(ctx, sessionID)
		if err != nil {
			return err
		}
		switch status {
		case "initializing", "qr_ready", "authenticating", "ready", "action_required":
			return nil
		case "failed", "error":
			return fmt.Errorf("OpenWA session entered %q while restarting", status)
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timeout.C:
			return fmt.Errorf("timed out waiting for OpenWA session to start")
		case <-ticker.C:
		}
	}
}

func (h *ConnectionHandler) Connect(w http.ResponseWriter, r *http.Request) {
	if !h.configured() {
		accountJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "OpenWA integration is not configured"})
		return
	}
	a, err := h.loadAccount(r)
	if errors.Is(err, pgx.ErrNoRows) {
		accountJSON(w, http.StatusNotFound, map[string]string{"error": "WhatsApp account not found"})
		return
	}
	if err != nil {
		accountJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	if a.sessionID == "" {
		a.sessionID, err = h.openwa.CreateSession(r.Context(), "mjb-account-"+strconv.FormatInt(a.id, 10))
		if err != nil {
			log.Printf("OpenWA CreateSession failed (account_id=%d): %v", a.id, err)
			accountJSON(w, http.StatusBadGateway, map[string]string{"error": "Could not create OpenWA session"})
			return
		}
		if _, err = h.db.Exec(r.Context(), `UPDATE whatsapp_accounts SET openwa_session_id=$1, updated_at=NOW() WHERE id=$2 AND organization_id=$3`, a.sessionID, a.id, a.organizationID); err != nil {
			accountJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not save OpenWA session"})
			return
		}
	}

	sessionStatus, err := h.openwa.GetSessionStatus(r.Context(), a.sessionID)
	if err != nil {
		log.Printf("OpenWA GetSessionStatus failed (account_id=%d, session_id=%q): %v", a.id, a.sessionID, err)
		accountJSON(w, http.StatusBadGateway, map[string]string{"error": "Could not read OpenWA session status"})
		return
	}
	running := sessionStatus == "initializing" || sessionStatus == "qr_ready" ||
		sessionStatus == "authenticating" || sessionStatus == "ready" ||
		sessionStatus == "action_required"
	if !running {
		if _, err = h.db.Exec(r.Context(), `UPDATE whatsapp_accounts SET status='connecting', updated_at=NOW() WHERE id=$1 AND organization_id=$2`, a.id, a.organizationID); err != nil {
			accountJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not update account status"})
			return
		}
		if err = h.openwa.StartSession(r.Context(), a.sessionID); err != nil {
			log.Printf("OpenWA StartSession failed (account_id=%d, session_id=%q): %v", a.id, a.sessionID, err)
			_, _ = h.db.Exec(r.Context(), `UPDATE whatsapp_accounts SET status='error', updated_at=NOW() WHERE id=$1`, a.id)
			accountJSON(w, http.StatusBadGateway, map[string]string{"error": "Could not start OpenWA session"})
			return
		}
		sessionStatus = "initializing"
	}

	// OpenWA requires a running session before its webhook can be registered.
	if a.webhookID == "" {
		a.webhookID, err = h.openwa.RegisterWebhook(r.Context(), a.sessionID, h.webhookURL, h.webhookSecret)
		if err != nil {
			log.Printf("OpenWA RegisterWebhook failed (account_id=%d, session_id=%q): %v", a.id, a.sessionID, err)
			accountJSON(w, http.StatusBadGateway, map[string]string{"error": "Could not register OpenWA webhook"})
			return
		}
		if _, err = h.db.Exec(r.Context(), `UPDATE whatsapp_accounts SET openwa_webhook_id=$1, updated_at=NOW() WHERE id=$2 AND organization_id=$3`, a.webhookID, a.id, a.organizationID); err != nil {
			accountJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not save OpenWA webhook"})
			return
		}
	} else {
		if err = h.openwa.UpdateWebhook(r.Context(), a.sessionID, a.webhookID, h.webhookURL, h.webhookSecret); err != nil {
			log.Printf("OpenWA UpdateWebhook failed (account_id=%d, session_id=%q): %v", a.id, a.sessionID, err)
			accountJSON(w, http.StatusBadGateway, map[string]string{"error": "Could not update OpenWA webhook subscriptions"})
			return
		}
	}

	if sessionStatus == "ready" {
		_, err = h.db.Exec(r.Context(), `UPDATE whatsapp_accounts SET status='connected', last_connected_at=NOW(), updated_at=NOW() WHERE id=$1 AND organization_id=$2`, a.id, a.organizationID)
	} else {
		_, err = h.db.Exec(r.Context(), `UPDATE whatsapp_accounts SET status='connecting', updated_at=NOW() WHERE id=$1 AND organization_id=$2`, a.id, a.organizationID)
	}
	if err != nil {
		accountJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not update account status"})
		return
	}
	accountJSON(w, http.StatusAccepted, map[string]any{"account_id": a.id, "status": sessionStatus})
}

func (h *ConnectionHandler) QR(w http.ResponseWriter, r *http.Request) {
	if !h.configured() {
		accountJSON(w, http.StatusServiceUnavailable, map[string]string{"error":"OpenWA integration is not configured"})
		return
	}
	a, err := h.loadAccount(r)
	if errors.Is(err, pgx.ErrNoRows) { accountJSON(w, http.StatusNotFound, map[string]string{"error":"WhatsApp account not found"}); return }
	if err != nil { accountJSON(w, http.StatusBadRequest, map[string]string{"error":err.Error()}); return }
	if a.sessionID == "" { accountJSON(w, http.StatusConflict, map[string]string{"error":"Connect the account first"}); return }
	qr, err := h.openwa.GetQR(r.Context(), a.sessionID)
	if err != nil { accountJSON(w, http.StatusBadGateway, map[string]string{"error":"Could not retrieve QR code"}); return }
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(qr)
}

func (h *ConnectionHandler) Status(w http.ResponseWriter, r *http.Request) {
	if !h.configured() {
		accountJSON(w, http.StatusServiceUnavailable, map[string]string{"error":"OpenWA integration is not configured"})
		return
	}
	a, err := h.loadAccount(r)
	if errors.Is(err, pgx.ErrNoRows) { accountJSON(w, http.StatusNotFound, map[string]string{"error":"WhatsApp account not found"}); return }
	if err != nil { accountJSON(w, http.StatusBadRequest, map[string]string{"error":err.Error()}); return }
	if a.sessionID == "" { accountJSON(w, http.StatusOK, map[string]string{"status":"disconnected"}); return }
	status, err := h.openwa.GetSession(r.Context(), a.sessionID)
	if err != nil { accountJSON(w, http.StatusBadGateway, map[string]string{"error":"Could not retrieve OpenWA session status"}); return }
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(status)
}

func (h *ConnectionHandler) Disconnect(w http.ResponseWriter, r *http.Request) {
	if !h.configured() {
		accountJSON(w, http.StatusServiceUnavailable, map[string]string{"error":"OpenWA integration is not configured"})
		return
	}
	a, err := h.loadAccount(r)
	if errors.Is(err, pgx.ErrNoRows) { accountJSON(w, http.StatusNotFound, map[string]string{"error":"WhatsApp account not found"}); return }
	if err != nil { accountJSON(w, http.StatusBadRequest, map[string]string{"error":err.Error()}); return }
	if a.sessionID != "" {
		// A stopped session still retains its WhatsApp credentials. Start it first
		// when needed so OpenWA can perform the protocol-level device unlink.
		sessionStatus, statusErr := h.openwa.GetSessionStatus(r.Context(), a.sessionID)
		if statusErr != nil {
			log.Printf("OpenWA GetSessionStatus before logout failed (account_id=%d, session_id=%q): %v", a.id, a.sessionID, statusErr)
			accountJSON(w, http.StatusBadGateway, map[string]string{"error": "Could not read OpenWA session before unlinking"})
			return
		}
		if sessionStatus == "disconnected" || sessionStatus == "created" || sessionStatus == "failed" || sessionStatus == "error" {
			if err := h.startSessionForLogout(r.Context(), a.sessionID); err != nil {
				log.Printf("OpenWA StartSession before logout failed (account_id=%d, session_id=%q): %v", a.id, a.sessionID, err)
				accountJSON(w, http.StatusBadGateway, map[string]string{"error": "Could not restart the old WhatsApp session to unlink its device"})
				return
			}
		}
		if err := h.openwa.LogoutSession(r.Context(), a.sessionID); err != nil {
			log.Printf("OpenWA LogoutSession failed (account_id=%d, session_id=%q): %v", a.id, a.sessionID, err)
			accountJSON(w, http.StatusBadGateway, map[string]string{"error": "Could not unlink the old WhatsApp device. The account has not been marked disconnected; retry after checking the OpenWA session."})
			return
		}
	}
	_, err = h.db.Exec(r.Context(), `UPDATE whatsapp_accounts SET status='disconnected', updated_at=NOW() WHERE id=$1 AND organization_id=$2`, a.id, a.organizationID)
	if err != nil { accountJSON(w, http.StatusInternalServerError, map[string]string{"error":"Could not update account status"}); return }
	accountJSON(w, http.StatusOK, map[string]string{"status":"disconnected"})
}

func (h *ConnectionHandler) Webhook(w http.ResponseWriter, r *http.Request) {
	if h.webhookSecret == "" { http.Error(w, "Webhook is not configured", http.StatusServiceUnavailable); return }
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	raw, err := io.ReadAll(r.Body)
	if err != nil { http.Error(w, "Invalid webhook body", http.StatusBadRequest); return }
	signature := strings.TrimSpace(r.Header.Get("X-OpenWA-Signature"))
	mac := hmac.New(sha256.New, []byte(h.webhookSecret))
	_, _ = mac.Write(raw)
	expected := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if signature == "" || !hmac.Equal([]byte(signature), []byte(expected)) {
		http.Error(w, "Invalid webhook signature", http.StatusUnauthorized); return
	}
	var delivery struct {
		Event string `json:"event"`
		SessionID string `json:"sessionId"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &delivery); err != nil || delivery.SessionID == "" {
		http.Error(w, "Invalid webhook payload", http.StatusBadRequest); return
	}
	status := ""
	switch delivery.Event {
	case "session.authenticated":
		status = "connected"
	case "session.disconnected":
		status = "disconnected"
	case "session.qr":
		status = "connecting"
	case "session.status":
		var data struct { Status string `json:"status"` }
		_ = json.Unmarshal(delivery.Data, &data)
		switch strings.ToLower(data.Status) {
		case "ready", "connected", "authenticated": status = "connected"
		case "disconnected", "stopped": status = "disconnected"
		case "initializing", "qr_ready", "authenticating", "qr", "connecting", "starting": status = "connecting"
		case "failed", "error", "action_required": status = "error"
		}
	}
	if status != "" {
		if status == "connected" {
			_, err = h.db.Exec(r.Context(), `UPDATE whatsapp_accounts SET status=$1, last_connected_at=NOW(), updated_at=NOW() WHERE openwa_session_id=$2`, status, delivery.SessionID)
		} else {
			_, err = h.db.Exec(r.Context(), `UPDATE whatsapp_accounts SET status=$1, updated_at=NOW() WHERE openwa_session_id=$2`, status, delivery.SessionID)
		}
		if err != nil { http.Error(w, "Could not update account", http.StatusInternalServerError); return }
	}
	w.WriteHeader(http.StatusOK)
}
