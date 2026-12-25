package groups

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/mjb-group/mjb-connect/internal/auth"
)

type groupAccessInput struct {
	UserIDs []int64 `json:"user_ids"`
}

// Access lists the users explicitly assigned to a group.
func (h *Handler) Access(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		respond(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	groupID, ok := idParam(w, chi.URLParam(r, "groupID"))
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	var exists bool
	err := h.db.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM chat_groups WHERE id=$1 AND organization_id=$2
	)`, groupID, u.OrganizationID).Scan(&exists)
	if err != nil {
		respond(w, http.StatusInternalServerError, "Could not verify group")
		return
	}
	if !exists {
		respond(w, http.StatusNotFound, "Group not found")
		return
	}

	rows, err := h.db.Query(ctx, `SELECT uga.user_id, u.name, u.email
		FROM user_group_access uga
		JOIN users u ON u.id=uga.user_id
		WHERE uga.group_id=$1 AND u.organization_id=$2
		ORDER BY u.name,u.id`, groupID, u.OrganizationID)
	if err != nil {
		respond(w, http.StatusInternalServerError, "Could not load group access")
		return
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var userID int64
		var name, email string
		if err := rows.Scan(&userID, &name, &email); err != nil {
			respond(w, http.StatusInternalServerError, "Could not read group access")
			return
		}
		items = append(items, map[string]any{"user_id": userID, "name": name, "email": email})
	}
	if rows.Err() != nil {
		respond(w, http.StatusInternalServerError, "Could not read group access")
		return
	}
	jsonResponse(w, http.StatusOK, map[string]any{"assignments": items})
}

// SetAccess replaces the complete user assignment list for a group.
func (h *Handler) SetAccess(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		respond(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	groupID, ok := idParam(w, chi.URLParam(r, "groupID"))
	if !ok {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var input groupAccessInput
	if err := decoder.Decode(&input); err != nil {
		respond(w, http.StatusBadRequest, "Invalid group access payload")
		return
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		respond(w, http.StatusBadRequest, "Request must contain one JSON object")
		return
	}
	if input.UserIDs == nil {
		respond(w, http.StatusBadRequest, "user_ids must be an array; use an empty array to remove all assignments")
		return
	}

	seen := make(map[int64]struct{}, len(input.UserIDs))
	for _, id := range input.UserIDs {
		if id < 1 {
			respond(w, http.StatusBadRequest, "User IDs must be positive")
			return
		}
		if _, exists := seen[id]; exists {
			respond(w, http.StatusBadRequest, "Duplicate user IDs are not allowed")
			return
		}
		seen[id] = struct{}{}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := h.db.Begin(ctx)
	if err != nil {
		respond(w, http.StatusInternalServerError, "Could not start group access update")
		return
	}
	defer tx.Rollback(ctx)

	var exists bool
	err = tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM chat_groups WHERE id=$1 AND organization_id=$2
	)`, groupID, u.OrganizationID).Scan(&exists)
	if err != nil {
		respond(w, http.StatusInternalServerError, "Could not verify group")
		return
	}
	if !exists {
		respond(w, http.StatusNotFound, "Group not found")
		return
	}

	if len(input.UserIDs) > 0 {
		var validCount int
		err = tx.QueryRow(ctx, `SELECT COUNT(*) FROM users
			WHERE organization_id=$1 AND status='active' AND id=ANY($2::bigint[])`,
			u.OrganizationID, input.UserIDs).Scan(&validCount)
		if err != nil {
			respond(w, http.StatusInternalServerError, "Could not validate users")
			return
		}
		if validCount != len(input.UserIDs) {
			respond(w, http.StatusBadRequest, "Every assigned user must be active and belong to this organization")
			return
		}
	}

	_, err = tx.Exec(ctx, `DELETE FROM user_group_access WHERE group_id=$1`, groupID)
	if err != nil {
		respond(w, http.StatusInternalServerError, "Could not replace group access")
		return
	}
	for _, userID := range input.UserIDs {
		_, err = tx.Exec(ctx, `INSERT INTO user_group_access(user_id,group_id,assigned_by)
			VALUES($1,$2,$3)`, userID, groupID, u.ID)
		if err != nil {
			respond(w, http.StatusInternalServerError, "Could not save group access")
			return
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO audit_logs(
		organization_id,actor_user_id,action,entity_type,entity_id,details
	) VALUES($1,$2,'group.access.updated','chat_group',$3,
		jsonb_build_object('assigned_user_count',$4::int))`,
		u.OrganizationID, u.ID, strconv.FormatInt(groupID, 10), len(input.UserIDs))
	if err != nil {
		respond(w, http.StatusInternalServerError, "Could not record group access change")
		return
	}
	if err = tx.Commit(ctx); err != nil {
		respond(w, http.StatusInternalServerError, "Could not save group access")
		return
	}
	jsonResponse(w, http.StatusOK, map[string]any{"group_id": groupID, "assigned_users": len(input.UserIDs)})
}

