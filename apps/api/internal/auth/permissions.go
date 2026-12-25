package auth

import (
	"context"
	"net/http"
	"sort"
	"time"
)

func (h *Handler) RequirePermission(code string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, ok := UserFromContext(r.Context())
			if !ok {
				writeJSON(w, http.StatusUnauthorized, map[string]string{
					"error": "Authentication required",
				})
				return
			}

			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			defer cancel()

			var allowed bool

			err := h.db.QueryRow(ctx, `
				SELECT EXISTS (
					SELECT 1
					FROM user_roles ur
					JOIN roles ro ON ro.id = ur.role_id
					JOIN role_permissions rp ON rp.role_id = ro.id
					JOIN permissions p ON p.id = rp.permission_id
					WHERE ur.user_id = $1
					  AND p.code = $2
					  AND (
						ro.organization_id IS NULL
						OR ro.organization_id = $3
					  )
				)
			`, user.ID, code, user.OrganizationID).Scan(&allowed)

			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{
					"error": "Could not verify permission",
				})
				return
			}

			if !allowed {
				writeJSON(w, http.StatusForbidden, map[string]string{
					"error": "Permission denied",
				})
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// Permissions returns the authenticated user's effective permissions.
func (h *Handler) Permissions(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{
			"error": "Authentication required",
		})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	rows, err := h.db.Query(ctx, `
		SELECT DISTINCT p.code
		FROM user_roles ur
		JOIN roles ro ON ro.id = ur.role_id
		JOIN role_permissions rp ON rp.role_id = ro.id
		JOIN permissions p ON p.id = rp.permission_id
		WHERE ur.user_id = $1
		  AND (
			ro.organization_id IS NULL
			OR ro.organization_id = $2
		  )
		ORDER BY p.code
	`, user.ID, user.OrganizationID)

	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "Could not load permissions",
		})
		return
	}
	defer rows.Close()

	permissions := make([]string, 0)

	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{
				"error": "Could not read permissions",
			})
			return
		}
		permissions = append(permissions, code)
	}

	if err := rows.Err(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "Could not read permissions",
		})
		return
	}

	sort.Strings(permissions)

	writeJSON(w, http.StatusOK, map[string]any{
		"permissions": permissions,
	})
}
