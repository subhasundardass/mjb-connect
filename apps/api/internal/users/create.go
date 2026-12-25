package users

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"github.com/mjb-group/mjb-connect/internal/auth"
)

type CreateUserRequest struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
	RoleID   int64  `json:"role_id"`
}

func (h *Handler) CreateUser(w http.ResponseWriter, r *http.Request) {
	currentUser, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{
			"error": "Authentication required",
		})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	var input CreateUserRequest

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "Invalid request body",
		})
		return
	}

	var extra any
	if err := decoder.Decode(&extra); err != nil && !errors.Is(err, context.Canceled) {
		// A second JSON value is not allowed.
		if err.Error() != "EOF" {
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": "Request must contain only one JSON object",
			})
			return
		}
	} else {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "Request must contain only one JSON object",
		})
		return
	}

	input.Name = strings.TrimSpace(input.Name)
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))

	if input.Name == "" || utf8.RuneCountInString(input.Name) > 150 {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "Name is required and must not exceed 150 characters",
		})
		return
	}

	if !strings.Contains(input.Email, "@") ||
		strings.ContainsAny(input.Email, " \t\r\n") ||
		len(input.Email) > 254 {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "Enter a valid email address",
		})
		return
	}

	if utf8.RuneCountInString(input.Password) < 7 || len(input.Password) > 72 {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "Password must be at least 7 characters and no more than 72 bytes",
		})
		return
	}

	if input.RoleID <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "A valid organization role is required",
		})
		return
	}

	passwordHash, err := bcrypt.GenerateFromPassword(
		[]byte(input.Password),
		bcrypt.DefaultCost,
	)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "Could not secure password",
		})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	tx, err := h.db.Begin(ctx)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "Could not start user creation",
		})
		return
	}
	defer tx.Rollback(ctx)

	var roleName string

	err = tx.QueryRow(ctx, `
		SELECT name
		FROM roles
		WHERE id = $1
		  AND organization_id = $2
	`, input.RoleID, currentUser.OrganizationID).Scan(&roleName)

	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "Invalid organization role",
		})
		return
	}

	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "Could not validate role",
		})
		return
	}

	var userID int64

	err = tx.QueryRow(ctx, `
		INSERT INTO users (
			organization_id,
			name,
			email,
			password_hash,
			status
		)
		VALUES ($1, $2, $3, $4, 'active')
		RETURNING id
	`,
		currentUser.OrganizationID,
		input.Name,
		input.Email,
		string(passwordHash),
	).Scan(&userID)

	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeJSON(w, http.StatusConflict, map[string]string{
				"error": "A user with this email already exists",
			})
			return
		}

		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "Could not create user",
		})
		return
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO user_roles (user_id, role_id)
		VALUES ($1, $2)
	`, userID, input.RoleID)

	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "Could not assign role",
		})
		return
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO audit_logs (
			organization_id,
			actor_user_id,
			action,
			entity_type,
			entity_id,
			details
		)
		VALUES (
			$1, $2, 'user.created', 'user', $3,
			jsonb_build_object(
				'email', $4::text,
				'role', $5::text,
				'source', 'api'
			)
		)
	`,
		currentUser.OrganizationID,
		currentUser.ID,
		fmt.Sprint(userID),
		input.Email,
		roleName,
	)

	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "Could not record user creation",
		})
		return
	}

	if err := tx.Commit(ctx); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "Could not complete user creation",
		})
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"user": map[string]any{
			"id":      userID,
			"name":    input.Name,
			"email":   input.Email,
			"status":  "active",
			"role":    roleName,
			"role_id": input.RoleID,
		},
	})
}

// Keep the compile-time reference to the database pool explicit.
var _ *pgxpool.Pool
