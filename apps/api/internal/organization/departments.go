package organization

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
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mjb-group/mjb-connect/internal/auth"
)

type DepartmentHandler struct{ db *pgxpool.Pool }

func NewDepartmentHandler(db *pgxpool.Pool) *DepartmentHandler {
	return &DepartmentHandler{db: db}
}

type Department struct {
	ID             int64     `json:"id"`
	OrganizationID int64     `json:"organization_id"`
	Name           string    `json:"name"`
	Description    string    `json:"description"`
	Status         string    `json:"status"`
	CreatedBy      *int64    `json:"created_by,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type departmentInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type departmentStatusInput struct {
	Status string `json:"status"`
}

type departmentScanner interface{ Scan(...any) error }

const departmentSelect = `id, organization_id, name, COALESCE(description, ''),
	status, created_by, created_at, updated_at`

func scanDepartment(row departmentScanner) (Department, error) {
	var d Department
	err := row.Scan(&d.ID, &d.OrganizationID, &d.Name, &d.Description,
		&d.Status, &d.CreatedBy, &d.CreatedAt, &d.UpdatedAt)
	return d, err
}

func (h *DepartmentHandler) ListDepartments(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		departmentJSON(w, 401, map[string]string{"error": "Authentication required"})
		return
	}
	status := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("status")))
	if status == "" {
		status = "all"
	}
	if status != "all" && status != "active" && status != "inactive" {
		departmentJSON(w, 400, map[string]string{"error": "Status must be active, inactive, or all"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	rows, err := h.db.Query(ctx, `SELECT `+departmentSelect+`
		FROM departments WHERE organization_id=$1 AND ($2='all' OR status=$2)
		ORDER BY name, id`, user.OrganizationID, status)
	if err != nil {
		departmentJSON(w, 500, map[string]string{"error": "Could not load departments"})
		return
	}
	defer rows.Close()
	items := make([]Department, 0)
	for rows.Next() {
		d, err := scanDepartment(rows)
		if err != nil {
			departmentJSON(w, 500, map[string]string{"error": "Could not read departments"})
			return
		}
		items = append(items, d)
	}
	if rows.Err() != nil {
		departmentJSON(w, 500, map[string]string{"error": "Could not read departments"})
		return
	}
	departmentJSON(w, 200, map[string]any{"departments": items})
}

func (h *DepartmentHandler) GetDepartment(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		departmentJSON(w, 401, map[string]string{"error": "Authentication required"})
		return
	}
	id, ok := parseDepartmentID(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	d, err := scanDepartment(h.db.QueryRow(ctx, `SELECT `+departmentSelect+`
		FROM departments WHERE id=$1 AND organization_id=$2`, id, user.OrganizationID))
	if errors.Is(err, pgx.ErrNoRows) {
		departmentJSON(w, 404, map[string]string{"error": "Department not found"})
		return
	}
	if err != nil {
		departmentJSON(w, 500, map[string]string{"error": "Could not load department"})
		return
	}
	departmentJSON(w, 200, map[string]any{"department": d})
}

func (h *DepartmentHandler) CreateDepartment(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		departmentJSON(w, 401, map[string]string{"error": "Authentication required"})
		return
	}
	var in departmentInput
	if !decodeDepartment(w, r, &in) || !validateDepartment(w, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := h.db.Begin(ctx)
	if err != nil {
		departmentJSON(w, 500, map[string]string{"error": "Could not start department creation"})
		return
	}
	defer tx.Rollback(ctx)
	d, err := scanDepartment(tx.QueryRow(ctx, `INSERT INTO departments
		(organization_id,name,description,created_by) VALUES ($1,$2,$3,$4)
		RETURNING `+departmentSelect, user.OrganizationID, in.Name, in.Description, user.ID))
	if err != nil {
		if uniqueDepartmentError(err) {
			departmentJSON(w, 409, map[string]string{"error": "A department with this name already exists"})
		} else {
			departmentJSON(w, 500, map[string]string{"error": "Could not create department"})
		}
		return
	}
	if err := auditDepartment(ctx, tx, user, "department.created", d.ID, map[string]string{"name": d.Name}); err != nil {
		departmentJSON(w, 500, map[string]string{"error": "Could not record department creation"})
		return
	}
	if err := tx.Commit(ctx); err != nil {
		departmentJSON(w, 500, map[string]string{"error": "Could not complete department creation"})
		return
	}
	departmentJSON(w, 201, map[string]any{"department": d})
}

func (h *DepartmentHandler) UpdateDepartment(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		departmentJSON(w, 401, map[string]string{"error": "Authentication required"})
		return
	}
	id, ok := parseDepartmentID(w, r)
	if !ok {
		return
	}
	var in departmentInput
	if !decodeDepartment(w, r, &in) || !validateDepartment(w, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := h.db.Begin(ctx)
	if err != nil {
		departmentJSON(w, 500, map[string]string{"error": "Could not start department update"})
		return
	}
	defer tx.Rollback(ctx)
	d, err := scanDepartment(tx.QueryRow(ctx, `UPDATE departments SET name=$1, description=$2, updated_at=NOW()
		WHERE id=$3 AND organization_id=$4 RETURNING `+departmentSelect, in.Name, in.Description, id, user.OrganizationID))
	if errors.Is(err, pgx.ErrNoRows) {
		departmentJSON(w, 404, map[string]string{"error": "Department not found"})
		return
	}
	if err != nil {
		if uniqueDepartmentError(err) {
			departmentJSON(w, 409, map[string]string{"error": "A department with this name already exists"})
		} else {
			departmentJSON(w, 500, map[string]string{"error": "Could not update department"})
		}
		return
	}
	if err := auditDepartment(ctx, tx, user, "department.updated", d.ID, map[string]string{"name": d.Name}); err != nil {
		departmentJSON(w, 500, map[string]string{"error": "Could not record department update"})
		return
	}
	if err := tx.Commit(ctx); err != nil {
		departmentJSON(w, 500, map[string]string{"error": "Could not complete department update"})
		return
	}
	departmentJSON(w, 200, map[string]any{"department": d})
}

func (h *DepartmentHandler) UpdateDepartmentStatus(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		departmentJSON(w, 401, map[string]string{"error": "Authentication required"})
		return
	}
	id, ok := parseDepartmentID(w, r)
	if !ok {
		return
	}
	var in departmentStatusInput
	if !decodeDepartment(w, r, &in) {
		return
	}
	in.Status = strings.ToLower(strings.TrimSpace(in.Status))
	if in.Status != "active" && in.Status != "inactive" {
		departmentJSON(w, 400, map[string]string{"error": "Status must be active or inactive"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := h.db.Begin(ctx)
	if err != nil {
		departmentJSON(w, 500, map[string]string{"error": "Could not start department status update"})
		return
	}
	defer tx.Rollback(ctx)
	d, err := scanDepartment(tx.QueryRow(ctx, `UPDATE departments SET status=$1, updated_at=NOW()
		WHERE id=$2 AND organization_id=$3 RETURNING `+departmentSelect, in.Status, id, user.OrganizationID))
	if errors.Is(err, pgx.ErrNoRows) {
		departmentJSON(w, 404, map[string]string{"error": "Department not found"})
		return
	}
	if err != nil {
		departmentJSON(w, 500, map[string]string{"error": "Could not update department status"})
		return
	}
	if err := auditDepartment(ctx, tx, user, "department.status_changed", d.ID, map[string]string{"status": d.Status}); err != nil {
		departmentJSON(w, 500, map[string]string{"error": "Could not record department status change"})
		return
	}
	if err := tx.Commit(ctx); err != nil {
		departmentJSON(w, 500, map[string]string{"error": "Could not complete department status update"})
		return
	}
	departmentJSON(w, 200, map[string]any{"department": d})
}

func parseDepartmentID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "departmentID"), 10, 64)
	if err != nil || id < 1 {
		departmentJSON(w, 400, map[string]string{"error": "Invalid department ID"})
		return 0, false
	}
	return id, true
}

func decodeDepartment(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		departmentJSON(w, 400, map[string]string{"error": "Invalid request body"})
		return false
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		departmentJSON(w, 400, map[string]string{"error": "Request must contain one JSON object"})
		return false
	}
	return true
}

func validateDepartment(w http.ResponseWriter, in *departmentInput) bool {
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 150 {
		departmentJSON(w, 400, map[string]string{"error": "Name is required and must not exceed 150 characters"})
		return false
	}
	if utf8.RuneCountInString(in.Description) > 5000 {
		departmentJSON(w, 400, map[string]string{"error": "Description must not exceed 5000 characters"})
		return false
	}
	return true
}

func auditDepartment(ctx context.Context, tx pgx.Tx, user auth.User, action string, id int64, details map[string]string) error {
	payload, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO audit_logs
		(organization_id,actor_user_id,action,entity_type,entity_id,details)
		VALUES ($1,$2,$3,'department',$4,$5::jsonb)`,
		user.OrganizationID, user.ID, action, strconv.FormatInt(id, 10), string(payload))
	return err
}

func uniqueDepartmentError(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func departmentJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
