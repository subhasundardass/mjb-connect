package users

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mjb-group/mjb-connect/internal/auth"
)

type Handler struct {
	db *pgxpool.Pool
}

func NewHandler(db *pgxpool.Pool) *Handler {
	return &Handler{db: db}
}

type UserResponse struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	Status    string    `json:"status"`
	Roles     []string  `json:"roles"`
	CreatedAt time.Time `json:"created_at"`
}

type RoleResponse struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	IsSystem    bool   `json:"is_system"`
	Scope       string `json:"scope"`
}

func (h *Handler) ListUsers(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{
			"error": "Authentication required",
		})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	rows, err := h.db.Query(ctx, `
		SELECT
			u.id,
			u.name,
			u.email,
			u.status,
			COALESCE(
				array_agg(ro.name ORDER BY ro.name)
					FILTER (WHERE ro.id IS NOT NULL),
				ARRAY[]::text[]
			) AS roles,
			u.created_at
		FROM users u
		LEFT JOIN user_roles ur ON ur.user_id = u.id
		LEFT JOIN roles ro ON ro.id = ur.role_id
		WHERE u.organization_id = $1
		GROUP BY u.id
		ORDER BY u.name, u.id
	`, user.OrganizationID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "Could not load users",
		})
		return
	}
	defer rows.Close()

	result := make([]UserResponse, 0)

	for rows.Next() {
		var item UserResponse

		if err := rows.Scan(
			&item.ID,
			&item.Name,
			&item.Email,
			&item.Status,
			&item.Roles,
			&item.CreatedAt,
		); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{
				"error": "Could not read users",
			})
			return
		}

		result = append(result, item)
	}

	if err := rows.Err(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "Could not read users",
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"users": result,
	})
}

func (h *Handler) ListRoles(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{
			"error": "Authentication required",
		})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	rows, err := h.db.Query(ctx, `
		SELECT
			id,
			name,
			COALESCE(description, ''),
			is_system,
			CASE
				WHEN organization_id IS NULL THEN 'global'
				ELSE 'organization'
			END AS scope
		FROM roles
		WHERE organization_id IS NULL
		   OR organization_id = $1
		ORDER BY
			CASE WHEN organization_id IS NULL THEN 0 ELSE 1 END,
			name
	`, user.OrganizationID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "Could not load roles",
		})
		return
	}
	defer rows.Close()

	result := make([]RoleResponse, 0)

	for rows.Next() {
		var item RoleResponse

		if err := rows.Scan(
			&item.ID,
			&item.Name,
			&item.Description,
			&item.IsSystem,
			&item.Scope,
		); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{
				"error": "Could not read roles",
			})
			return
		}

		result = append(result, item)
	}

	if err := rows.Err(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "Could not read roles",
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"roles": result,
	})
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
