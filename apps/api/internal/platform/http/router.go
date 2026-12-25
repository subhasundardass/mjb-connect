package httpserver

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mjb-group/mjb-connect/internal/accounts"
	"github.com/mjb-group/mjb-connect/internal/auth"
	"github.com/mjb-group/mjb-connect/internal/contacts"
	"github.com/mjb-group/mjb-connect/internal/conversations"
	"github.com/mjb-group/mjb-connect/internal/groups"
	"github.com/mjb-group/mjb-connect/internal/messaging"
	"github.com/mjb-group/mjb-connect/internal/organization"
	"github.com/mjb-group/mjb-connect/internal/openwa"
	"github.com/mjb-group/mjb-connect/internal/users"
	goredis "github.com/redis/go-redis/v9"
)

func NewRouter(
	db *pgxpool.Pool,
	redis *goredis.Client,
	secureCookies bool,
	openWAClient *openwa.Client,
	openWAWebhookURL string,
	openWAWebhookSecret string,
) http.Handler {
	router := chi.NewRouter()

	authHandler := auth.NewHandler(db, secureCookies)
	userHandler := users.NewHandler(db)
	departmentHandler := organization.NewDepartmentHandler(db)
	contactHandler := contacts.NewHandler(db)
	conversationHandler := conversations.NewHandler(db)
	groupHandler := groups.NewHandler(db, openWAClient)
	messageHandler := messaging.NewHandler(db, openWAWebhookSecret)
	outboundMessageHandler := messaging.NewOutboundHandler(db, openWAClient)
	accountHandler := accounts.NewHandler(db)
	connectionHandler := accounts.NewConnectionHandler(db, openWAClient, openWAWebhookURL, openWAWebhookSecret)

	router.Post("/webhooks/openwa", messageHandler.Webhook)

	router.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	router.Get("/ready", func(w http.ResponseWriter, r *http.Request) {
		if err := db.Ping(r.Context()); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not_ready", "reason": "database unavailable"})
			return
		}
		if err := redis.Ping(r.Context()).Err(); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not_ready", "reason": "redis unavailable"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})

	router.Route("/auth", func(r chi.Router) {
		r.Post("/login", authHandler.Login)
		r.Post("/logout", authHandler.Logout)
		r.Group(func(r chi.Router) {
			r.Use(authHandler.RequireAuth)
			r.Get("/me", authHandler.Me)
			r.Get("/permissions", authHandler.Permissions)
			r.With(authHandler.RequirePermission("users.read")).Get("/users", userHandler.ListUsers)
			r.With(authHandler.RequirePermission("users.manage")).Get("/roles", userHandler.ListRoles)
			r.With(authHandler.RequirePermission("users.manage")).Post("/users", userHandler.CreateUser)
		})
	})

	router.Route("/organization", func(r chi.Router) {
		r.Use(authHandler.RequireAuth)
		r.With(authHandler.RequirePermission("departments.read")).Get("/departments", departmentHandler.ListDepartments)
		r.With(authHandler.RequirePermission("departments.read")).Get("/departments/{departmentID}", departmentHandler.GetDepartment)
		r.With(authHandler.RequirePermission("departments.manage")).Post("/departments", departmentHandler.CreateDepartment)
		r.With(authHandler.RequirePermission("departments.manage")).Put("/departments/{departmentID}", departmentHandler.UpdateDepartment)
		r.With(authHandler.RequirePermission("departments.manage")).Patch("/departments/{departmentID}/status", departmentHandler.UpdateDepartmentStatus)
	})

	router.Route("/contacts", func(r chi.Router) {
		r.Use(authHandler.RequireAuth)
		r.With(authHandler.RequirePermission("contacts.read")).Get("/", contactHandler.List)
		r.With(authHandler.RequirePermission("contacts.read")).Get("/{contactID}", contactHandler.Get)
		r.With(authHandler.RequirePermission("contacts.manage")).Post("/", contactHandler.Create)
		r.With(authHandler.RequirePermission("contacts.manage")).Put("/{contactID}", contactHandler.Update)
		r.With(authHandler.RequirePermission("contacts.manage")).Patch("/{contactID}/status", contactHandler.UpdateStatus)
	})

	router.Route("/messages", func(r chi.Router) {
		r.Use(authHandler.RequireAuth)
		r.With(authHandler.RequirePermission("messaging.read")).Get("/", messageHandler.List)
		r.With(authHandler.RequirePermission("messaging.read")).Get("/wall", messageHandler.Wall)
		r.With(authHandler.RequirePermission("messaging.read")).Get("/{messageID}", outboundMessageHandler.Get)
		r.With(authHandler.RequirePermission("messaging.send")).Post("/", outboundMessageHandler.SendText)
	})

	router.Route("/conversations", func(r chi.Router) {
		r.Use(authHandler.RequireAuth)
		r.With(authHandler.RequirePermission("conversations.read")).Get("/", conversationHandler.List)
		r.With(authHandler.RequirePermission("conversations.read")).Get("/{conversationID}", conversationHandler.Get)
		r.With(authHandler.RequirePermission("conversations.manage")).Patch("/{conversationID}/assignment", conversationHandler.Assign)
		r.With(authHandler.RequirePermission("conversations.read")).Post("/{conversationID}/read", conversationHandler.MarkRead)
		r.With(authHandler.RequirePermission("conversations.manage")).Patch("/{conversationID}/archive", conversationHandler.SetArchive)
	})

	router.Route("/groups", func(r chi.Router) {
		r.Use(authHandler.RequireAuth)
		r.With(authHandler.RequirePermission("groups.categories.manage")).Get("/categories", groupHandler.ListCategories)
		r.With(authHandler.RequirePermission("groups.categories.manage")).Post("/categories", groupHandler.CreateCategory)
		r.With(authHandler.RequirePermission("groups.categories.manage")).Put("/categories/{categoryID}", groupHandler.UpdateCategory)
		r.With(authHandler.RequirePermission("groups.categories.manage")).Delete("/categories/{categoryID}", groupHandler.DeleteCategory)
		r.With(authHandler.RequirePermission("groups.categories.manage")).Patch("/{groupID}/category", groupHandler.SetCategory)
		r.With(authHandler.RequirePermission("groups.read")).Get("/", groupHandler.List)
		r.With(authHandler.RequirePermission("groups.read")).Get("/{groupID}", groupHandler.Get)
		r.With(authHandler.RequirePermission("groups.read")).Get("/{groupID}/members", groupHandler.Members)
		r.With(authHandler.RequirePermission("groups.assign")).Get("/{groupID}/access", groupHandler.Access)
		r.With(authHandler.RequirePermission("groups.assign")).Put("/{groupID}/access", groupHandler.SetAccess)
		r.With(authHandler.RequirePermission("groups.manage")).Post("/{groupID}/sync-members", groupHandler.SyncMembers)
	})

	router.Route("/accounts", func(r chi.Router) {
		r.Use(authHandler.RequireAuth)
		r.With(authHandler.RequirePermission("accounts.read")).Get("/", accountHandler.List)
		r.With(authHandler.RequirePermission("accounts.read")).Get("/{accountID}", accountHandler.Get)
		r.With(authHandler.RequirePermission("accounts.manage")).Post("/", accountHandler.Create)
		r.With(authHandler.RequirePermission("accounts.manage")).Put("/{accountID}", accountHandler.Update)
		r.With(authHandler.RequirePermission("accounts.manage")).Post("/{accountID}/connect", connectionHandler.Connect)
		r.With(authHandler.RequirePermission("accounts.manage")).Get("/{accountID}/qr", connectionHandler.QR)
		r.With(authHandler.RequirePermission("accounts.read")).Get("/{accountID}/connection", connectionHandler.Status)
		r.With(authHandler.RequirePermission("accounts.manage")).Post("/{accountID}/disconnect", connectionHandler.Disconnect)
		r.With(authHandler.RequirePermission("groups.manage")).Post("/{accountID}/groups/sync", groupHandler.Sync)
	})

	return router
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
