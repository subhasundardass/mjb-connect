package accounts

import (
	"context"
	"crypto/rand"
	"encoding/base64"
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
)

type Handler struct{ db *pgxpool.Pool }

func NewHandler(db *pgxpool.Pool) *Handler { return &Handler{db: db} }

type Account struct {
	ID              int64      `json:"id"`
	OrganizationID  int64      `json:"organization_id"`
	Name            string     `json:"name"`
	Provider        string     `json:"provider"`
	PhoneNumber     string     `json:"phone_number,omitempty"`
	Status          string     `json:"status"`
	LastConnectedAt *time.Time `json:"last_connected_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type accountInput struct {
	Name string `json:"name"`
}

const accountSelect = `id, organization_id, name, provider,
	COALESCE(phone_number, ''), status, last_connected_at, created_at, updated_at`

type accountScanner interface{ Scan(...any) error }

func scanAccount(row accountScanner) (Account, error) {
	var account Account
	err := row.Scan(&account.ID, &account.OrganizationID, &account.Name,
		&account.Provider, &account.PhoneNumber, &account.Status,
		&account.LastConnectedAt, &account.CreatedAt, &account.UpdatedAt)
	return account, err
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		accountJSON(w, http.StatusUnauthorized, map[string]string{"error": "Authentication required"})
		return
	}
	search := strings.TrimSpace(r.URL.Query().Get("search"))
	if utf8.RuneCountInString(search) > 100 {
		accountJSON(w, http.StatusBadRequest, map[string]string{"error": "Search must not exceed 100 characters"})
		return
	}
	limit, offset := 25, 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 100 {
			accountJSON(w, http.StatusBadRequest, map[string]string{"error": "Limit must be between 1 and 100"})
			return
		}
		limit = value
	}
	if raw := r.URL.Query().Get("offset"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 {
			accountJSON(w, http.StatusBadRequest, map[string]string{"error": "Offset must be zero or greater"})
			return
		}
		offset = value
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	rows, err := h.db.Query(ctx, `SELECT `+accountSelect+`
		FROM whatsapp_accounts
		WHERE organization_id=$1
		  AND ($2='' OR name ILIKE '%' || $2 || '%' OR COALESCE(phone_number,'') ILIKE '%' || $2 || '%')
		ORDER BY created_at DESC, id DESC LIMIT $3 OFFSET $4`,
		user.OrganizationID, search, limit, offset)
	if err != nil {
		accountJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not load WhatsApp accounts"})
		return
	}
	defer rows.Close()
	items := make([]Account, 0)
	for rows.Next() {
		account, err := scanAccount(rows)
		if err != nil {
			accountJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not read WhatsApp accounts"})
			return
		}
		items = append(items, account)
	}
	if rows.Err() != nil {
		accountJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not read WhatsApp accounts"})
		return
	}
	accountJSON(w, http.StatusOK, map[string]any{
		"accounts": items,
		"pagination": map[string]int{"limit": limit, "offset": offset},
	})
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		accountJSON(w, http.StatusUnauthorized, map[string]string{"error": "Authentication required"})
		return
	}
	id, ok := parseAccountID(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	account, err := scanAccount(h.db.QueryRow(ctx, `SELECT `+accountSelect+`
		FROM whatsapp_accounts WHERE id=$1 AND organization_id=$2`, id, user.OrganizationID))
	if errors.Is(err, pgx.ErrNoRows) {
		accountJSON(w, http.StatusNotFound, map[string]string{"error": "WhatsApp account not found"})
		return
	}
	if err != nil {
		accountJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not load WhatsApp account"})
		return
	}
	accountJSON(w, http.StatusOK, map[string]any{"account": account})
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		accountJSON(w, http.StatusUnauthorized, map[string]string{"error": "Authentication required"})
		return
	}
	var in accountInput
	if !decodeAccount(w, r, &in) || !validateAccount(w, &in) {
		return
	}
	random := make([]byte, 24)
	if _, err := rand.Read(random); err != nil {
		accountJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not generate account session key"})
		return
	}
	sessionKey := base64.RawURLEncoding.EncodeToString(random)
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := h.db.Begin(ctx)
	if err != nil {
		accountJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not start account creation"})
		return
	}
	defer tx.Rollback(ctx)
	account, err := scanAccount(tx.QueryRow(ctx, `INSERT INTO whatsapp_accounts
		(organization_id, name, provider, session_key)
		VALUES ($1, $2, 'openwa', $3)
		RETURNING `+accountSelect, user.OrganizationID, in.Name, sessionKey))
	if err != nil {
		accountJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not create WhatsApp account"})
		return
	}
	if err := auditAccount(ctx, tx, user, "whatsapp_account.created", account.ID, map[string]string{"name": account.Name}); err != nil {
		accountJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not record account creation"})
		return
	}
	if err := tx.Commit(ctx); err != nil {
		accountJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not complete account creation"})
		return
	}
	accountJSON(w, http.StatusCreated, map[string]any{"account": account})
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		accountJSON(w, http.StatusUnauthorized, map[string]string{"error": "Authentication required"})
		return
	}
	id, ok := parseAccountID(w, r)
	if !ok {
		return
	}
	var in accountInput
	if !decodeAccount(w, r, &in) || !validateAccount(w, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := h.db.Begin(ctx)
	if err != nil {
		accountJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not start account update"})
		return
	}
	defer tx.Rollback(ctx)
	account, err := scanAccount(tx.QueryRow(ctx, `UPDATE whatsapp_accounts
		SET name=$1, updated_at=NOW()
		WHERE id=$2 AND organization_id=$3
		RETURNING `+accountSelect, in.Name, id, user.OrganizationID))
	if errors.Is(err, pgx.ErrNoRows) {
		accountJSON(w, http.StatusNotFound, map[string]string{"error": "WhatsApp account not found"})
		return
	}
	if err != nil {
		accountJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not update WhatsApp account"})
		return
	}
	if err := auditAccount(ctx, tx, user, "whatsapp_account.updated", account.ID, map[string]string{"name": account.Name}); err != nil {
		accountJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not record account update"})
		return
	}
	if err := tx.Commit(ctx); err != nil {
		accountJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not complete account update"})
		return
	}
	accountJSON(w, http.StatusOK, map[string]any{"account": account})
}

func parseAccountID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "accountID"), 10, 64)
	if err != nil || id < 1 {
		accountJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid account ID"})
		return 0, false
	}
	return id, true
}

func decodeAccount(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		accountJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid request body"})
		return false
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		accountJSON(w, http.StatusBadRequest, map[string]string{"error": "Request must contain one JSON object"})
		return false
	}
	return true
}

func validateAccount(w http.ResponseWriter, in *accountInput) bool {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 150 {
		accountJSON(w, http.StatusBadRequest, map[string]string{"error": "Name is required and must not exceed 150 characters"})
		return false
	}
	return true
}

func auditAccount(ctx context.Context, tx pgx.Tx, user auth.User, action string, id int64, details map[string]string) error {
	payload, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO audit_logs
		(organization_id, actor_user_id, action, entity_type, entity_id, details)
		VALUES ($1, $2, $3, 'whatsapp_account', $4, $5::jsonb)`,
		user.OrganizationID, user.ID, action, strconv.FormatInt(id, 10), string(payload))
	return err
}

func accountJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
