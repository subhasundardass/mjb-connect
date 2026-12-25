package contacts

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mjb-group/mjb-connect/internal/auth"
)

type Handler struct{ db *pgxpool.Pool }

func NewHandler(db *pgxpool.Pool) *Handler { return &Handler{db: db} }

type Contact struct {
	ID             int64     `json:"id"`
	OrganizationID int64     `json:"organization_id"`
	DisplayName    string    `json:"display_name"`
	PhoneE164      string    `json:"phone_e164,omitempty"`
	Email          string    `json:"email,omitempty"`
	CompanyName    string    `json:"company_name,omitempty"`
	Notes          string    `json:"notes,omitempty"`
	Status         string    `json:"status"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type contactInput struct {
	DisplayName string `json:"display_name"`
	PhoneE164   string `json:"phone_e164"`
	Email       string `json:"email"`
	CompanyName string `json:"company_name"`
	Notes       string `json:"notes"`
}
type contactStatusInput struct {
	Status string `json:"status"`
}
type contactScanner interface{ Scan(...any) error }

const contactSelect = `id, organization_id, display_name,
	COALESCE(phone_e164, ''), COALESCE(email, ''),
	COALESCE(company_name, ''), COALESCE(notes, ''),
	status, created_at, updated_at`

var e164Pattern = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)

func scanContact(row contactScanner) (Contact, error) {
	var c Contact
	err := row.Scan(&c.ID, &c.OrganizationID, &c.DisplayName, &c.PhoneE164,
		&c.Email, &c.CompanyName, &c.Notes, &c.Status, &c.CreatedAt, &c.UpdatedAt)
	return c, err
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		contactJSON(w, 401, map[string]string{"error": "Authentication required"})
		return
	}
	status := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("status")))
	if status == "" {
		status = "active"
	}
	if status != "all" && status != "active" && status != "inactive" {
		contactJSON(w, 400, map[string]string{"error": "Status must be active, inactive, or all"})
		return
	}
	search := strings.TrimSpace(r.URL.Query().Get("search"))
	if utf8.RuneCountInString(search) > 100 {
		contactJSON(w, 400, map[string]string{"error": "Search must not exceed 100 characters"})
		return
	}
	limit := 25
	if raw := r.URL.Query().Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 100 {
			contactJSON(w, 400, map[string]string{"error": "Limit must be between 1 and 100"})
			return
		}
		limit = value
	}
	offset := 0
	if raw := r.URL.Query().Get("offset"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 {
			contactJSON(w, 400, map[string]string{"error": "Offset must be zero or greater"})
			return
		}
		offset = value
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	rows, err := h.db.Query(ctx, `SELECT `+contactSelect+`
		FROM contacts WHERE organization_id=$1
		  AND ($2='all' OR status=$2)
		  AND ($3='' OR display_name ILIKE '%' || $3 || '%'
		       OR COALESCE(phone_e164,'') ILIKE '%' || $3 || '%'
		       OR COALESCE(email,'') ILIKE '%' || $3 || '%'
		       OR COALESCE(company_name,'') ILIKE '%' || $3 || '%')
		ORDER BY LOWER(display_name), id LIMIT $4 OFFSET $5`,
		user.OrganizationID, status, search, limit, offset)
	if err != nil {
		contactJSON(w, 500, map[string]string{"error": "Could not load contacts"})
		return
	}
	defer rows.Close()
	items := make([]Contact, 0)
	for rows.Next() {
		c, err := scanContact(rows)
		if err != nil {
			contactJSON(w, 500, map[string]string{"error": "Could not read contacts"})
			return
		}
		items = append(items, c)
	}
	if rows.Err() != nil {
		contactJSON(w, 500, map[string]string{"error": "Could not read contacts"})
		return
	}
	contactJSON(w, 200, map[string]any{"contacts": items, "pagination": map[string]int{"limit": limit, "offset": offset}})
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		contactJSON(w, 401, map[string]string{"error": "Authentication required"})
		return
	}
	id, ok := parseContactID(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	c, err := scanContact(h.db.QueryRow(ctx, `SELECT `+contactSelect+`
		FROM contacts WHERE id=$1 AND organization_id=$2`, id, user.OrganizationID))
	if errors.Is(err, pgx.ErrNoRows) {
		contactJSON(w, 404, map[string]string{"error": "Contact not found"})
		return
	}
	if err != nil {
		contactJSON(w, 500, map[string]string{"error": "Could not load contact"})
		return
	}
	contactJSON(w, 200, map[string]any{"contact": c})
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		contactJSON(w, 401, map[string]string{"error": "Authentication required"})
		return
	}
	var in contactInput
	if !decodeContact(w, r, &in) || !validateContact(w, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := h.db.Begin(ctx)
	if err != nil {
		contactJSON(w, 500, map[string]string{"error": "Could not start contact creation"})
		return
	}
	defer tx.Rollback(ctx)
	c, err := scanContact(tx.QueryRow(ctx, `INSERT INTO contacts
		(organization_id,display_name,phone_e164,email,company_name,notes)
		VALUES ($1,$2,NULLIF($3,''),NULLIF($4,''),NULLIF($5,''),NULLIF($6,''))
		RETURNING `+contactSelect, user.OrganizationID, in.DisplayName, in.PhoneE164, in.Email, in.CompanyName, in.Notes))
	if err != nil {
		if isDuplicatePhone(err) {
			contactJSON(w, 409, map[string]string{"error": "A contact with this phone number already exists"})
		} else {
			contactJSON(w, 500, map[string]string{"error": "Could not create contact"})
		}
		return
	}
	if err := auditContact(ctx, tx, user, "contact.created", c.ID, map[string]string{"display_name": c.DisplayName}); err != nil {
		contactJSON(w, 500, map[string]string{"error": "Could not record contact creation"})
		return
	}
	if err := tx.Commit(ctx); err != nil {
		contactJSON(w, 500, map[string]string{"error": "Could not complete contact creation"})
		return
	}
	contactJSON(w, 201, map[string]any{"contact": c})
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		contactJSON(w, 401, map[string]string{"error": "Authentication required"})
		return
	}
	id, ok := parseContactID(w, r)
	if !ok {
		return
	}
	var in contactInput
	if !decodeContact(w, r, &in) || !validateContact(w, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := h.db.Begin(ctx)
	if err != nil {
		contactJSON(w, 500, map[string]string{"error": "Could not start contact update"})
		return
	}
	defer tx.Rollback(ctx)
	c, err := scanContact(tx.QueryRow(ctx, `UPDATE contacts SET display_name=$1,phone_e164=NULLIF($2,''),
		email=NULLIF($3,''),company_name=NULLIF($4,''),notes=NULLIF($5,''),updated_at=NOW()
		WHERE id=$6 AND organization_id=$7 RETURNING `+contactSelect,
		in.DisplayName, in.PhoneE164, in.Email, in.CompanyName, in.Notes, id, user.OrganizationID))
	if errors.Is(err, pgx.ErrNoRows) {
		contactJSON(w, 404, map[string]string{"error": "Contact not found"})
		return
	}
	if err != nil {
		if isDuplicatePhone(err) {
			contactJSON(w, 409, map[string]string{"error": "A contact with this phone number already exists"})
		} else {
			contactJSON(w, 500, map[string]string{"error": "Could not update contact"})
		}
		return
	}
	if err := auditContact(ctx, tx, user, "contact.updated", c.ID, map[string]string{"display_name": c.DisplayName}); err != nil {
		contactJSON(w, 500, map[string]string{"error": "Could not record contact update"})
		return
	}
	if err := tx.Commit(ctx); err != nil {
		contactJSON(w, 500, map[string]string{"error": "Could not complete contact update"})
		return
	}
	contactJSON(w, 200, map[string]any{"contact": c})
}

func (h *Handler) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		contactJSON(w, 401, map[string]string{"error": "Authentication required"})
		return
	}
	id, ok := parseContactID(w, r)
	if !ok {
		return
	}
	var in contactStatusInput
	if !decodeContact(w, r, &in) {
		return
	}
	in.Status = strings.ToLower(strings.TrimSpace(in.Status))
	if in.Status != "active" && in.Status != "inactive" {
		contactJSON(w, 400, map[string]string{"error": "Status must be active or inactive"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := h.db.Begin(ctx)
	if err != nil {
		contactJSON(w, 500, map[string]string{"error": "Could not start contact status update"})
		return
	}
	defer tx.Rollback(ctx)
	c, err := scanContact(tx.QueryRow(ctx, `UPDATE contacts SET status=$1,updated_at=NOW()
		WHERE id=$2 AND organization_id=$3 RETURNING `+contactSelect, in.Status, id, user.OrganizationID))
	if errors.Is(err, pgx.ErrNoRows) {
		contactJSON(w, 404, map[string]string{"error": "Contact not found"})
		return
	}
	if err != nil {
		contactJSON(w, 500, map[string]string{"error": "Could not update contact status"})
		return
	}
	if err := auditContact(ctx, tx, user, "contact.status_changed", c.ID, map[string]string{"status": c.Status}); err != nil {
		contactJSON(w, 500, map[string]string{"error": "Could not record contact status change"})
		return
	}
	if err := tx.Commit(ctx); err != nil {
		contactJSON(w, 500, map[string]string{"error": "Could not complete contact status update"})
		return
	}
	contactJSON(w, 200, map[string]any{"contact": c})
}

func parseContactID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "contactID"), 10, 64)
	if err != nil || id < 1 {
		contactJSON(w, 400, map[string]string{"error": "Invalid contact ID"})
		return 0, false
	}
	return id, true
}

func decodeContact(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		contactJSON(w, 400, map[string]string{"error": "Invalid request body"})
		return false
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		contactJSON(w, 400, map[string]string{"error": "Request must contain one JSON object"})
		return false
	}
	return true
}

func validateContact(w http.ResponseWriter, in *contactInput) bool {
	in.DisplayName = strings.TrimSpace(in.DisplayName)
	in.PhoneE164 = normalizePhone(in.PhoneE164)
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	in.CompanyName = strings.TrimSpace(in.CompanyName)
	in.Notes = strings.TrimSpace(in.Notes)
	if in.DisplayName == "" || utf8.RuneCountInString(in.DisplayName) > 200 {
		contactJSON(w, 400, map[string]string{"error": "Display name is required and must not exceed 200 characters"})
		return false
	}
	if in.PhoneE164 != "" && !e164Pattern.MatchString(in.PhoneE164) {
		contactJSON(w, 400, map[string]string{"error": "Phone number must use international E.164 format, for example +919876543210"})
		return false
	}
	if in.Email != "" {
		address, err := mail.ParseAddress(in.Email)
		if err != nil || address.Address != in.Email || utf8.RuneCountInString(in.Email) > 255 {
			contactJSON(w, 400, map[string]string{"error": "Email address is invalid or too long"})
			return false
		}
	}
	if utf8.RuneCountInString(in.CompanyName) > 200 {
		contactJSON(w, 400, map[string]string{"error": "Company name must not exceed 200 characters"})
		return false
	}
	if utf8.RuneCountInString(in.Notes) > 10000 {
		contactJSON(w, 400, map[string]string{"error": "Notes must not exceed 10000 characters"})
		return false
	}
	return true
}

func normalizePhone(value string) string {
	value = strings.TrimSpace(value)
	return strings.NewReplacer(" ", "", "-", "", "(", "", ")", "", ".", "").Replace(value)
}

func auditContact(ctx context.Context, tx pgx.Tx, user auth.User, action string, id int64, details map[string]string) error {
	payload, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO audit_logs
		(organization_id,actor_user_id,action,entity_type,entity_id,details)
		VALUES ($1,$2,$3,'contact',$4,$5::jsonb)`,
		user.OrganizationID, user.ID, action, strconv.FormatInt(id, 10), string(payload))
	return err
}

func isDuplicatePhone(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "contacts_org_phone_unique"
}

func contactJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
