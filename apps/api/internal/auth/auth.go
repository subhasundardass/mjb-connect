package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

const (
	sessionCookie = "mjb_session"
	sessionTTL    = 7 * 24 * time.Hour
)

type Handler struct {
	db           *pgxpool.Pool
	secureCookie bool
}

type User struct {
	ID             int64  `json:"id"`
	OrganizationID int64  `json:"organization_id"`
	Name           string `json:"name"`
	Email          string `json:"email"`
}

type contextKey string

const userContextKey contextKey = "authenticated_user"

func NewHandler(db *pgxpool.Pool, secureCookie bool) *Handler {
	return &Handler{
		db:           db,
		secureCookie: secureCookie,
	}
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "Invalid request body",
		})
		return
	}

	email := strings.ToLower(strings.TrimSpace(input.Email))
	if email == "" || input.Password == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "Email and password are required",
		})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	var user User
	var passwordHash string

	err := h.db.QueryRow(ctx, `
		SELECT u.id, u.organization_id, u.name, u.email, u.password_hash
		FROM users u
		JOIN organizations o ON o.id = u.organization_id
		WHERE LOWER(u.email) = $1
		  AND o.slug = 'mjb-group'
		  AND o.status = 'active'
		  AND u.status = 'active'
	`, email).Scan(
		&user.ID,
		&user.OrganizationID,
		&user.Name,
		&user.Email,
		&passwordHash,
	)

	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{
			"error": "Invalid email or password",
		})
		return
	}

	if err := bcrypt.CompareHashAndPassword(
		[]byte(passwordHash),
		[]byte(input.Password),
	); err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{
			"error": "Invalid email or password",
		})
		return
	}

	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "Could not create session",
		})
		return
	}

	token := hex.EncodeToString(tokenBytes)
	tokenHash := hashToken(token)
	expiresAt := time.Now().Add(sessionTTL)

	ipAddress := clientIP(r)

	_, err = h.db.Exec(ctx, `
		INSERT INTO user_sessions (
			user_id, token_hash, expires_at, user_agent, ip_address
		)
		VALUES ($1, $2, $3, $4, $5)
	`,
		user.ID,
		tokenHash,
		expiresAt,
		r.UserAgent(),
		ipAddress,
	)

	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "Could not create session",
		})
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   h.secureCookie,
		SameSite: http.SameSiteLaxMode,
		Expires:  expiresAt,
		MaxAge:   int(sessionTTL.Seconds()),
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"user": user,
	})
}

func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{
			"error": "Authentication required",
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"user": user,
	})
}

func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(sessionCookie)
	if err == nil && cookie.Value != "" {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()

		_, _ = h.db.Exec(ctx, `
			UPDATE user_sessions
			SET revoked_at = NOW()
			WHERE token_hash = $1 AND revoked_at IS NULL
		`, hashToken(cookie.Value))
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   h.secureCookie,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(1, 0),
	})

	writeJSON(w, http.StatusOK, map[string]string{
		"status": "logged_out",
	})
}

func (h *Handler) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookie)
		if err != nil || cookie.Value == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]string{
				"error": "Authentication required",
			})
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()

		var user User

		err = h.db.QueryRow(ctx, `
			SELECT u.id, u.organization_id, u.name, u.email
			FROM user_sessions s
			JOIN users u ON u.id = s.user_id
			JOIN organizations o ON o.id = u.organization_id
			WHERE s.token_hash = $1
			  AND s.expires_at > NOW()
			  AND s.revoked_at IS NULL
			  AND u.status = 'active'
			  AND o.status = 'active'
		`, hashToken(cookie.Value)).Scan(
			&user.ID,
			&user.OrganizationID,
			&user.Name,
			&user.Email,
		)

		if errors.Is(err, pgx.ErrNoRows) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{
				"error": "Session expired or invalid",
			})
			return
		}

		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{
				"error": "Could not validate session",
			})
			return
		}

		ctxWithUser := context.WithValue(r.Context(), userContextKey, user)
		next.ServeHTTP(w, r.WithContext(ctxWithUser))
	})
}

func UserFromContext(ctx context.Context) (User, bool) {
	user, ok := ctx.Value(userContextKey).(User)
	return user, ok
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func clientIP(r *http.Request) any {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}

	if net.ParseIP(host) == nil {
		return nil
	}

	return host
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
