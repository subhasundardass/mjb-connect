package conversations

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mjb-group/mjb-connect/internal/auth"
)

type Handler struct { db *pgxpool.Pool }

func NewHandler(db *pgxpool.Pool) *Handler { return &Handler{db: db} }

type Conversation struct {
	ID int64 `json:"id"`
	AccountID int64 `json:"account_id"`
	AccountName string `json:"account_name"`
	ChatID string `json:"chat_id"`
	Title string `json:"title"`
	GroupID *int64 `json:"group_id,omitempty"`
	ContactID *int64 `json:"contact_id,omitempty"`
	AssignedUserID *int64 `json:"assigned_user_id,omitempty"`
	AssignedUserName string `json:"assigned_user_name,omitempty"`
	DepartmentID *int64 `json:"department_id,omitempty"`
	DepartmentName string `json:"department_name,omitempty"`
	Status string `json:"status"`
	UnreadCount int `json:"unread_count"`
	LastMessageID *int64 `json:"last_message_id,omitempty"`
	LastMessageBody string `json:"last_message_body"`
	LastMessageDirection string `json:"last_message_direction"`
	LastMessageAt *time.Time `json:"last_message_at,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

const selectConversation = `c.id,c.whatsapp_account_id,a.name,c.chat_id,
	COALESCE(g.subject,ct.display_name,
		(SELECT NULLIF(split_part(mn.sender_name, '@', 1), '') FROM messages mn
		 WHERE mn.whatsapp_account_id=c.whatsapp_account_id AND mn.chat_id=c.chat_id AND mn.direction='inbound'
		 ORDER BY mn.sent_at DESC,mn.id DESC LIMIT 1),
		NULLIF(split_part(c.chat_id, '@', 1), ''),c.chat_id),c.group_id,c.contact_id,
	c.assigned_user_id,COALESCE(u.name,''),c.department_id,COALESCE(d.name,''),
	c.status,c.unread_count,c.last_message_id,COALESCE(m.body,''),COALESCE(m.direction,''),
	c.last_message_at,c.updated_at`

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context()); if !ok { respond(w,401,"Authentication required"); return }
	status := strings.TrimSpace(r.URL.Query().Get("status")); if status=="" { status="open" }
	if status!="open" && status!="archived" && status!="all" { respond(w,400,"Invalid status filter"); return }
	search := strings.TrimSpace(r.URL.Query().Get("search")); if len([]rune(search))>100 { respond(w,400,"Search must not exceed 100 characters"); return }
	limit,offset:=25,0
	if v:=r.URL.Query().Get("limit");v!="" { n,e:=strconv.Atoi(v);if e!=nil||n<1||n>100 {respond(w,400,"Limit must be between 1 and 100");return};limit=n }
	if v:=r.URL.Query().Get("offset");v!="" { n,e:=strconv.Atoi(v);if e!=nil||n<0 {respond(w,400,"Offset must be zero or greater");return};offset=n }
	accountID:=int64(0);if v:=r.URL.Query().Get("account_id");v!="" {n,e:=strconv.ParseInt(v,10,64);if e!=nil||n<1 {respond(w,400,"Invalid account_id");return};accountID=n}
	assignee:=strings.TrimSpace(r.URL.Query().Get("assigned_to"))
	unread:=r.URL.Query().Get("unread")=="true"
	ctx,cancel:=context.WithTimeout(r.Context(),10*time.Second);defer cancel()
	rows,err:=h.db.Query(ctx,`SELECT `+selectConversation+`
		FROM conversations c JOIN whatsapp_accounts a ON a.id=c.whatsapp_account_id
		LEFT JOIN chat_groups g ON g.id=c.group_id
		LEFT JOIN contacts ct ON ct.id=c.contact_id
		LEFT JOIN users u ON u.id=c.assigned_user_id
		LEFT JOIN departments d ON d.id=c.department_id
		LEFT JOIN messages m ON m.id=c.last_message_id
		WHERE c.organization_id=$1 AND ($2='all' OR c.status=$2)
		AND ($3=0 OR c.whatsapp_account_id=$3)
		AND ($4='' OR c.chat_id ILIKE '%'||$4||'%' OR COALESCE(g.subject,ct.display_name,'') ILIKE '%'||$4||'%')
		AND (NOT $5 OR c.unread_count>0)
		AND ($6='' OR ($6='me' AND c.assigned_user_id=$7) OR ($6='unassigned' AND c.assigned_user_id IS NULL) OR ($6 NOT IN ('me','unassigned') AND c.assigned_user_id::text=$6))
		ORDER BY c.last_message_at DESC NULLS LAST,c.id DESC LIMIT $8 OFFSET $9`,
		user.OrganizationID,status,accountID,search,unread,assignee,user.ID,limit,offset)
	if err!=nil {respond(w,500,"Could not load conversations");return};defer rows.Close()
	items:=make([]Conversation,0)
	for rows.Next(){var c Conversation;if err:=rows.Scan(&c.ID,&c.AccountID,&c.AccountName,&c.ChatID,&c.Title,&c.GroupID,&c.ContactID,&c.AssignedUserID,&c.AssignedUserName,&c.DepartmentID,&c.DepartmentName,&c.Status,&c.UnreadCount,&c.LastMessageID,&c.LastMessageBody,&c.LastMessageDirection,&c.LastMessageAt,&c.UpdatedAt);err!=nil{respond(w,500,"Could not read conversations");return};items=append(items,c)}
	if rows.Err()!=nil{respond(w,500,"Could not read conversations");return}
	var total int
	err=h.db.QueryRow(ctx,`SELECT COUNT(*) FROM conversations c WHERE c.organization_id=$1 AND ($2='all' OR c.status=$2) AND ($3=0 OR c.whatsapp_account_id=$3) AND ($4='' OR c.chat_id ILIKE '%'||$4||'%') AND (NOT $5 OR c.unread_count>0) AND ($6='' OR ($6='me' AND c.assigned_user_id=$7) OR ($6='unassigned' AND c.assigned_user_id IS NULL) OR ($6 NOT IN ('me','unassigned') AND c.assigned_user_id::text=$6))`,user.OrganizationID,status,accountID,search,unread,assignee,user.ID).Scan(&total)
	if err!=nil{respond(w,500,"Could not count conversations");return}
	jsonResponse(w,200,map[string]any{"conversations":items,"pagination":map[string]int{"limit":limit,"offset":offset,"total":total}})
}

func (h *Handler) Get(w http.ResponseWriter,r *http.Request) {
	user,ok:=auth.UserFromContext(r.Context());if !ok{respond(w,401,"Authentication required");return}
	id,ok:=parseID(w,chi.URLParam(r,"conversationID"));if !ok{return}
	ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
	var c Conversation
	err:=h.db.QueryRow(ctx,`SELECT `+selectConversation+` FROM conversations c JOIN whatsapp_accounts a ON a.id=c.whatsapp_account_id LEFT JOIN chat_groups g ON g.id=c.group_id LEFT JOIN contacts ct ON ct.id=c.contact_id LEFT JOIN users u ON u.id=c.assigned_user_id LEFT JOIN departments d ON d.id=c.department_id LEFT JOIN messages m ON m.id=c.last_message_id WHERE c.id=$1 AND c.organization_id=$2`,id,user.OrganizationID).
		Scan(&c.ID,&c.AccountID,&c.AccountName,&c.ChatID,&c.Title,&c.GroupID,&c.ContactID,&c.AssignedUserID,&c.AssignedUserName,&c.DepartmentID,&c.DepartmentName,&c.Status,&c.UnreadCount,&c.LastMessageID,&c.LastMessageBody,&c.LastMessageDirection,&c.LastMessageAt,&c.UpdatedAt)
	if errors.Is(err,pgx.ErrNoRows){respond(w,404,"Conversation not found");return};if err!=nil{respond(w,500,"Could not load conversation");return}
	jsonResponse(w,200,map[string]any{"conversation":c})
}

type assignmentInput struct { UserID *int64 `json:"assigned_user_id"`; DepartmentID *int64 `json:"department_id"` }
func (h *Handler) Assign(w http.ResponseWriter,r *http.Request) {
	user,ok:=auth.UserFromContext(r.Context());if !ok{respond(w,401,"Authentication required");return}
	id,ok:=parseID(w,chi.URLParam(r,"conversationID"));if !ok{return}
	var in assignmentInput
	dec:=json.NewDecoder(http.MaxBytesReader(w,r.Body,4096));dec.DisallowUnknownFields()
	if err:=dec.Decode(&in);err!=nil{respond(w,400,"Invalid assignment payload");return}
	ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
	tx,err:=h.db.Begin(ctx);if err!=nil{respond(w,500,"Could not start assignment");return};defer tx.Rollback(ctx)
	var exists bool
	if err=tx.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM conversations WHERE id=$1 AND organization_id=$2)`,id,user.OrganizationID).Scan(&exists);err!=nil{respond(w,500,"Could not verify conversation");return}
	if !exists{respond(w,404,"Conversation not found");return}
	if in.UserID!=nil {if *in.UserID<1{respond(w,400,"Invalid assigned_user_id");return};var valid bool;err=tx.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM users WHERE id=$1 AND organization_id=$2 AND status='active')`,*in.UserID,user.OrganizationID).Scan(&valid);if err!=nil{respond(w,500,"Could not verify assignee");return};if !valid{respond(w,400,"Assignee must be an active user in this organization");return}}
	if in.DepartmentID!=nil {if *in.DepartmentID<1{respond(w,400,"Invalid department_id");return};var valid bool;err=tx.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM departments WHERE id=$1 AND organization_id=$2 AND status='active')`,*in.DepartmentID,user.OrganizationID).Scan(&valid);if err!=nil{respond(w,500,"Could not verify department");return};if !valid{respond(w,400,"Department must be active in this organization");return}}
	_,err=tx.Exec(ctx,`UPDATE conversations SET assigned_user_id=$1,department_id=$2,updated_at=NOW() WHERE id=$3 AND organization_id=$4`,in.UserID,in.DepartmentID,id,user.OrganizationID)
	if err!=nil{respond(w,500,"Could not assign conversation");return}
	_,err=tx.Exec(ctx,`INSERT INTO audit_logs(organization_id,actor_user_id,action,entity_type,entity_id,details) VALUES($1,$2,'conversation.assigned','conversation',$3,jsonb_build_object('assigned_user_id',$4,'department_id',$5))`,user.OrganizationID,user.ID,strconv.FormatInt(id,10),in.UserID,in.DepartmentID)
	if err!=nil{respond(w,500,"Could not record assignment");return}
	if err=tx.Commit(ctx);err!=nil{respond(w,500,"Could not save assignment");return}
	jsonResponse(w,200,map[string]any{"status":"assigned","conversation_id":id})
}

func (h *Handler) MarkRead(w http.ResponseWriter,r *http.Request) {
	user,ok:=auth.UserFromContext(r.Context());if !ok{respond(w,401,"Authentication required");return}
	id,ok:=parseID(w,chi.URLParam(r,"conversationID"));if !ok{return}
	ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
	tag,err:=h.db.Exec(ctx,`UPDATE conversations SET unread_count=0,last_read_at=NOW(),updated_at=NOW() WHERE id=$1 AND organization_id=$2`,id,user.OrganizationID)
	if err!=nil{respond(w,500,"Could not mark conversation as read");return};if tag.RowsAffected()==0{respond(w,404,"Conversation not found");return}
	jsonResponse(w,200,map[string]any{"status":"read","conversation_id":id})
}

func (h *Handler) SetArchive(w http.ResponseWriter,r *http.Request) {
	user,ok:=auth.UserFromContext(r.Context());if !ok{respond(w,401,"Authentication required");return}
	id,ok:=parseID(w,chi.URLParam(r,"conversationID"));if !ok{return}
	var in struct{Archived bool `json:"archived"`}
	dec:=json.NewDecoder(http.MaxBytesReader(w,r.Body,2048));if err:=dec.Decode(&in);err!=nil{respond(w,400,"Invalid archive payload");return}
	status:="open";if in.Archived{status="archived"}
	ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
	tag,err:=h.db.Exec(ctx,`UPDATE conversations SET status=$1,updated_at=NOW() WHERE id=$2 AND organization_id=$3`,status,id,user.OrganizationID)
	if err!=nil{respond(w,500,"Could not update conversation");return};if tag.RowsAffected()==0{respond(w,404,"Conversation not found");return}
	jsonResponse(w,200,map[string]any{"status":status,"conversation_id":id})
}

func parseID(w http.ResponseWriter,s string)(int64,bool){id,err:=strconv.ParseInt(s,10,64);if err!=nil||id<1{respond(w,400,"Invalid conversation ID");return 0,false};return id,true}
func respond(w http.ResponseWriter,status int,message string){jsonResponse(w,status,map[string]string{"error":message})}
func jsonResponse(w http.ResponseWriter,status int,data any){w.Header().Set("Content-Type","application/json");w.WriteHeader(status);_ = json.NewEncoder(w).Encode(data)}
, ''), '') FROM messages mn WHERE mn.whatsapp_account_id=c.whatsapp_account_id AND mn.chat_id=c.chat_id AND mn.direction='inbound' ORDER BY mn.sent_at DESC,mn.id DESC LIMIT 1),regexp_replace(c.chat_id, '@(c\\.us|s\\.whatsapp\\.net)
	c.assigned_user_id,COALESCE(u.name,''),c.department_id,COALESCE(d.name,''),
	c.status,c.unread_count,c.last_message_id,COALESCE(m.body,''),COALESCE(m.direction,''),
	c.last_message_at,c.updated_at`

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context()); if !ok { respond(w,401,"Authentication required"); return }
	status := strings.TrimSpace(r.URL.Query().Get("status")); if status=="" { status="open" }
	if status!="open" && status!="archived" && status!="all" { respond(w,400,"Invalid status filter"); return }
	search := strings.TrimSpace(r.URL.Query().Get("search")); if len([]rune(search))>100 { respond(w,400,"Search must not exceed 100 characters"); return }
	limit,offset:=25,0
	if v:=r.URL.Query().Get("limit");v!="" { n,e:=strconv.Atoi(v);if e!=nil||n<1||n>100 {respond(w,400,"Limit must be between 1 and 100");return};limit=n }
	if v:=r.URL.Query().Get("offset");v!="" { n,e:=strconv.Atoi(v);if e!=nil||n<0 {respond(w,400,"Offset must be zero or greater");return};offset=n }
	accountID:=int64(0);if v:=r.URL.Query().Get("account_id");v!="" {n,e:=strconv.ParseInt(v,10,64);if e!=nil||n<1 {respond(w,400,"Invalid account_id");return};accountID=n}
	assignee:=strings.TrimSpace(r.URL.Query().Get("assigned_to"))
	unread:=r.URL.Query().Get("unread")=="true"
	ctx,cancel:=context.WithTimeout(r.Context(),10*time.Second);defer cancel()
	rows,err:=h.db.Query(ctx,`SELECT `+selectConversation+`
		FROM conversations c JOIN whatsapp_accounts a ON a.id=c.whatsapp_account_id
		LEFT JOIN chat_groups g ON g.id=c.group_id
		LEFT JOIN contacts ct ON ct.id=c.contact_id
		LEFT JOIN users u ON u.id=c.assigned_user_id
		LEFT JOIN departments d ON d.id=c.department_id
		LEFT JOIN messages m ON m.id=c.last_message_id
		WHERE c.organization_id=$1 AND ($2='all' OR c.status=$2)
		AND ($3=0 OR c.whatsapp_account_id=$3)
		AND ($4='' OR c.chat_id ILIKE '%'||$4||'%' OR COALESCE(g.subject,ct.display_name,'') ILIKE '%'||$4||'%')
		AND (NOT $5 OR c.unread_count>0)
		AND ($6='' OR ($6='me' AND c.assigned_user_id=$7) OR ($6='unassigned' AND c.assigned_user_id IS NULL) OR ($6 NOT IN ('me','unassigned') AND c.assigned_user_id::text=$6))
		ORDER BY c.last_message_at DESC NULLS LAST,c.id DESC LIMIT $8 OFFSET $9`,
		user.OrganizationID,status,accountID,search,unread,assignee,user.ID,limit,offset)
	if err!=nil {respond(w,500,"Could not load conversations");return};defer rows.Close()
	items:=make([]Conversation,0)
	for rows.Next(){var c Conversation;if err:=rows.Scan(&c.ID,&c.AccountID,&c.AccountName,&c.ChatID,&c.Title,&c.GroupID,&c.ContactID,&c.AssignedUserID,&c.AssignedUserName,&c.DepartmentID,&c.DepartmentName,&c.Status,&c.UnreadCount,&c.LastMessageID,&c.LastMessageBody,&c.LastMessageDirection,&c.LastMessageAt,&c.UpdatedAt);err!=nil{respond(w,500,"Could not read conversations");return};items=append(items,c)}
	if rows.Err()!=nil{respond(w,500,"Could not read conversations");return}
	var total int
	err=h.db.QueryRow(ctx,`SELECT COUNT(*) FROM conversations c WHERE c.organization_id=$1 AND ($2='all' OR c.status=$2) AND ($3=0 OR c.whatsapp_account_id=$3) AND ($4='' OR c.chat_id ILIKE '%'||$4||'%') AND (NOT $5 OR c.unread_count>0) AND ($6='' OR ($6='me' AND c.assigned_user_id=$7) OR ($6='unassigned' AND c.assigned_user_id IS NULL) OR ($6 NOT IN ('me','unassigned') AND c.assigned_user_id::text=$6))`,user.OrganizationID,status,accountID,search,unread,assignee,user.ID).Scan(&total)
	if err!=nil{respond(w,500,"Could not count conversations");return}
	jsonResponse(w,200,map[string]any{"conversations":items,"pagination":map[string]int{"limit":limit,"offset":offset,"total":total}})
}

func (h *Handler) Get(w http.ResponseWriter,r *http.Request) {
	user,ok:=auth.UserFromContext(r.Context());if !ok{respond(w,401,"Authentication required");return}
	id,ok:=parseID(w,chi.URLParam(r,"conversationID"));if !ok{return}
	ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
	var c Conversation
	err:=h.db.QueryRow(ctx,`SELECT `+selectConversation+` FROM conversations c JOIN whatsapp_accounts a ON a.id=c.whatsapp_account_id LEFT JOIN chat_groups g ON g.id=c.group_id LEFT JOIN contacts ct ON ct.id=c.contact_id LEFT JOIN users u ON u.id=c.assigned_user_id LEFT JOIN departments d ON d.id=c.department_id LEFT JOIN messages m ON m.id=c.last_message_id WHERE c.id=$1 AND c.organization_id=$2`,id,user.OrganizationID).
		Scan(&c.ID,&c.AccountID,&c.AccountName,&c.ChatID,&c.Title,&c.GroupID,&c.ContactID,&c.AssignedUserID,&c.AssignedUserName,&c.DepartmentID,&c.DepartmentName,&c.Status,&c.UnreadCount,&c.LastMessageID,&c.LastMessageBody,&c.LastMessageDirection,&c.LastMessageAt,&c.UpdatedAt)
	if errors.Is(err,pgx.ErrNoRows){respond(w,404,"Conversation not found");return};if err!=nil{respond(w,500,"Could not load conversation");return}
	jsonResponse(w,200,map[string]any{"conversation":c})
}

type assignmentInput struct { UserID *int64 `json:"assigned_user_id"`; DepartmentID *int64 `json:"department_id"` }
func (h *Handler) Assign(w http.ResponseWriter,r *http.Request) {
	user,ok:=auth.UserFromContext(r.Context());if !ok{respond(w,401,"Authentication required");return}
	id,ok:=parseID(w,chi.URLParam(r,"conversationID"));if !ok{return}
	var in assignmentInput
	dec:=json.NewDecoder(http.MaxBytesReader(w,r.Body,4096));dec.DisallowUnknownFields()
	if err:=dec.Decode(&in);err!=nil{respond(w,400,"Invalid assignment payload");return}
	ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
	tx,err:=h.db.Begin(ctx);if err!=nil{respond(w,500,"Could not start assignment");return};defer tx.Rollback(ctx)
	var exists bool
	if err=tx.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM conversations WHERE id=$1 AND organization_id=$2)`,id,user.OrganizationID).Scan(&exists);err!=nil{respond(w,500,"Could not verify conversation");return}
	if !exists{respond(w,404,"Conversation not found");return}
	if in.UserID!=nil {if *in.UserID<1{respond(w,400,"Invalid assigned_user_id");return};var valid bool;err=tx.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM users WHERE id=$1 AND organization_id=$2 AND status='active')`,*in.UserID,user.OrganizationID).Scan(&valid);if err!=nil{respond(w,500,"Could not verify assignee");return};if !valid{respond(w,400,"Assignee must be an active user in this organization");return}}
	if in.DepartmentID!=nil {if *in.DepartmentID<1{respond(w,400,"Invalid department_id");return};var valid bool;err=tx.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM departments WHERE id=$1 AND organization_id=$2 AND status='active')`,*in.DepartmentID,user.OrganizationID).Scan(&valid);if err!=nil{respond(w,500,"Could not verify department");return};if !valid{respond(w,400,"Department must be active in this organization");return}}
	_,err=tx.Exec(ctx,`UPDATE conversations SET assigned_user_id=$1,department_id=$2,updated_at=NOW() WHERE id=$3 AND organization_id=$4`,in.UserID,in.DepartmentID,id,user.OrganizationID)
	if err!=nil{respond(w,500,"Could not assign conversation");return}
	_,err=tx.Exec(ctx,`INSERT INTO audit_logs(organization_id,actor_user_id,action,entity_type,entity_id,details) VALUES($1,$2,'conversation.assigned','conversation',$3,jsonb_build_object('assigned_user_id',$4,'department_id',$5))`,user.OrganizationID,user.ID,strconv.FormatInt(id,10),in.UserID,in.DepartmentID)
	if err!=nil{respond(w,500,"Could not record assignment");return}
	if err=tx.Commit(ctx);err!=nil{respond(w,500,"Could not save assignment");return}
	jsonResponse(w,200,map[string]any{"status":"assigned","conversation_id":id})
}

func (h *Handler) MarkRead(w http.ResponseWriter,r *http.Request) {
	user,ok:=auth.UserFromContext(r.Context());if !ok{respond(w,401,"Authentication required");return}
	id,ok:=parseID(w,chi.URLParam(r,"conversationID"));if !ok{return}
	ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
	tag,err:=h.db.Exec(ctx,`UPDATE conversations SET unread_count=0,last_read_at=NOW(),updated_at=NOW() WHERE id=$1 AND organization_id=$2`,id,user.OrganizationID)
	if err!=nil{respond(w,500,"Could not mark conversation as read");return};if tag.RowsAffected()==0{respond(w,404,"Conversation not found");return}
	jsonResponse(w,200,map[string]any{"status":"read","conversation_id":id})
}

func (h *Handler) SetArchive(w http.ResponseWriter,r *http.Request) {
	user,ok:=auth.UserFromContext(r.Context());if !ok{respond(w,401,"Authentication required");return}
	id,ok:=parseID(w,chi.URLParam(r,"conversationID"));if !ok{return}
	var in struct{Archived bool `json:"archived"`}
	dec:=json.NewDecoder(http.MaxBytesReader(w,r.Body,2048));if err:=dec.Decode(&in);err!=nil{respond(w,400,"Invalid archive payload");return}
	status:="open";if in.Archived{status="archived"}
	ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
	tag,err:=h.db.Exec(ctx,`UPDATE conversations SET status=$1,updated_at=NOW() WHERE id=$2 AND organization_id=$3`,status,id,user.OrganizationID)
	if err!=nil{respond(w,500,"Could not update conversation");return};if tag.RowsAffected()==0{respond(w,404,"Conversation not found");return}
	jsonResponse(w,200,map[string]any{"status":status,"conversation_id":id})
}

func parseID(w http.ResponseWriter,s string)(int64,bool){id,err:=strconv.ParseInt(s,10,64);if err!=nil||id<1{respond(w,400,"Invalid conversation ID");return 0,false};return id,true}
func respond(w http.ResponseWriter,status int,message string){jsonResponse(w,status,map[string]string{"error":message})}
func jsonResponse(w http.ResponseWriter,status int,data any){w.Header().Set("Content-Type","application/json");w.WriteHeader(status);_ = json.NewEncoder(w).Encode(data)}
, ''),c.chat_id),c.group_id,c.contact_id,
	c.assigned_user_id,COALESCE(u.name,''),c.department_id,COALESCE(d.name,''),
	c.status,c.unread_count,c.last_message_id,COALESCE(m.body,''),COALESCE(m.direction,''),
	c.last_message_at,c.updated_at`

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context()); if !ok { respond(w,401,"Authentication required"); return }
	status := strings.TrimSpace(r.URL.Query().Get("status")); if status=="" { status="open" }
	if status!="open" && status!="archived" && status!="all" { respond(w,400,"Invalid status filter"); return }
	search := strings.TrimSpace(r.URL.Query().Get("search")); if len([]rune(search))>100 { respond(w,400,"Search must not exceed 100 characters"); return }
	limit,offset:=25,0
	if v:=r.URL.Query().Get("limit");v!="" { n,e:=strconv.Atoi(v);if e!=nil||n<1||n>100 {respond(w,400,"Limit must be between 1 and 100");return};limit=n }
	if v:=r.URL.Query().Get("offset");v!="" { n,e:=strconv.Atoi(v);if e!=nil||n<0 {respond(w,400,"Offset must be zero or greater");return};offset=n }
	accountID:=int64(0);if v:=r.URL.Query().Get("account_id");v!="" {n,e:=strconv.ParseInt(v,10,64);if e!=nil||n<1 {respond(w,400,"Invalid account_id");return};accountID=n}
	assignee:=strings.TrimSpace(r.URL.Query().Get("assigned_to"))
	unread:=r.URL.Query().Get("unread")=="true"
	ctx,cancel:=context.WithTimeout(r.Context(),10*time.Second);defer cancel()
	rows,err:=h.db.Query(ctx,`SELECT `+selectConversation+`
		FROM conversations c JOIN whatsapp_accounts a ON a.id=c.whatsapp_account_id
		LEFT JOIN chat_groups g ON g.id=c.group_id
		LEFT JOIN contacts ct ON ct.id=c.contact_id
		LEFT JOIN users u ON u.id=c.assigned_user_id
		LEFT JOIN departments d ON d.id=c.department_id
		LEFT JOIN messages m ON m.id=c.last_message_id
		WHERE c.organization_id=$1 AND ($2='all' OR c.status=$2)
		AND ($3=0 OR c.whatsapp_account_id=$3)
		AND ($4='' OR c.chat_id ILIKE '%'||$4||'%' OR COALESCE(g.subject,ct.display_name,'') ILIKE '%'||$4||'%')
		AND (NOT $5 OR c.unread_count>0)
		AND ($6='' OR ($6='me' AND c.assigned_user_id=$7) OR ($6='unassigned' AND c.assigned_user_id IS NULL) OR ($6 NOT IN ('me','unassigned') AND c.assigned_user_id::text=$6))
		ORDER BY c.last_message_at DESC NULLS LAST,c.id DESC LIMIT $8 OFFSET $9`,
		user.OrganizationID,status,accountID,search,unread,assignee,user.ID,limit,offset)
	if err!=nil {respond(w,500,"Could not load conversations");return};defer rows.Close()
	items:=make([]Conversation,0)
	for rows.Next(){var c Conversation;if err:=rows.Scan(&c.ID,&c.AccountID,&c.AccountName,&c.ChatID,&c.Title,&c.GroupID,&c.ContactID,&c.AssignedUserID,&c.AssignedUserName,&c.DepartmentID,&c.DepartmentName,&c.Status,&c.UnreadCount,&c.LastMessageID,&c.LastMessageBody,&c.LastMessageDirection,&c.LastMessageAt,&c.UpdatedAt);err!=nil{respond(w,500,"Could not read conversations");return};items=append(items,c)}
	if rows.Err()!=nil{respond(w,500,"Could not read conversations");return}
	var total int
	err=h.db.QueryRow(ctx,`SELECT COUNT(*) FROM conversations c WHERE c.organization_id=$1 AND ($2='all' OR c.status=$2) AND ($3=0 OR c.whatsapp_account_id=$3) AND ($4='' OR c.chat_id ILIKE '%'||$4||'%') AND (NOT $5 OR c.unread_count>0) AND ($6='' OR ($6='me' AND c.assigned_user_id=$7) OR ($6='unassigned' AND c.assigned_user_id IS NULL) OR ($6 NOT IN ('me','unassigned') AND c.assigned_user_id::text=$6))`,user.OrganizationID,status,accountID,search,unread,assignee,user.ID).Scan(&total)
	if err!=nil{respond(w,500,"Could not count conversations");return}
	jsonResponse(w,200,map[string]any{"conversations":items,"pagination":map[string]int{"limit":limit,"offset":offset,"total":total}})
}

func (h *Handler) Get(w http.ResponseWriter,r *http.Request) {
	user,ok:=auth.UserFromContext(r.Context());if !ok{respond(w,401,"Authentication required");return}
	id,ok:=parseID(w,chi.URLParam(r,"conversationID"));if !ok{return}
	ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
	var c Conversation
	err:=h.db.QueryRow(ctx,`SELECT `+selectConversation+` FROM conversations c JOIN whatsapp_accounts a ON a.id=c.whatsapp_account_id LEFT JOIN chat_groups g ON g.id=c.group_id LEFT JOIN contacts ct ON ct.id=c.contact_id LEFT JOIN users u ON u.id=c.assigned_user_id LEFT JOIN departments d ON d.id=c.department_id LEFT JOIN messages m ON m.id=c.last_message_id WHERE c.id=$1 AND c.organization_id=$2`,id,user.OrganizationID).
		Scan(&c.ID,&c.AccountID,&c.AccountName,&c.ChatID,&c.Title,&c.GroupID,&c.ContactID,&c.AssignedUserID,&c.AssignedUserName,&c.DepartmentID,&c.DepartmentName,&c.Status,&c.UnreadCount,&c.LastMessageID,&c.LastMessageBody,&c.LastMessageDirection,&c.LastMessageAt,&c.UpdatedAt)
	if errors.Is(err,pgx.ErrNoRows){respond(w,404,"Conversation not found");return};if err!=nil{respond(w,500,"Could not load conversation");return}
	jsonResponse(w,200,map[string]any{"conversation":c})
}

type assignmentInput struct { UserID *int64 `json:"assigned_user_id"`; DepartmentID *int64 `json:"department_id"` }
func (h *Handler) Assign(w http.ResponseWriter,r *http.Request) {
	user,ok:=auth.UserFromContext(r.Context());if !ok{respond(w,401,"Authentication required");return}
	id,ok:=parseID(w,chi.URLParam(r,"conversationID"));if !ok{return}
	var in assignmentInput
	dec:=json.NewDecoder(http.MaxBytesReader(w,r.Body,4096));dec.DisallowUnknownFields()
	if err:=dec.Decode(&in);err!=nil{respond(w,400,"Invalid assignment payload");return}
	ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
	tx,err:=h.db.Begin(ctx);if err!=nil{respond(w,500,"Could not start assignment");return};defer tx.Rollback(ctx)
	var exists bool
	if err=tx.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM conversations WHERE id=$1 AND organization_id=$2)`,id,user.OrganizationID).Scan(&exists);err!=nil{respond(w,500,"Could not verify conversation");return}
	if !exists{respond(w,404,"Conversation not found");return}
	if in.UserID!=nil {if *in.UserID<1{respond(w,400,"Invalid assigned_user_id");return};var valid bool;err=tx.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM users WHERE id=$1 AND organization_id=$2 AND status='active')`,*in.UserID,user.OrganizationID).Scan(&valid);if err!=nil{respond(w,500,"Could not verify assignee");return};if !valid{respond(w,400,"Assignee must be an active user in this organization");return}}
	if in.DepartmentID!=nil {if *in.DepartmentID<1{respond(w,400,"Invalid department_id");return};var valid bool;err=tx.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM departments WHERE id=$1 AND organization_id=$2 AND status='active')`,*in.DepartmentID,user.OrganizationID).Scan(&valid);if err!=nil{respond(w,500,"Could not verify department");return};if !valid{respond(w,400,"Department must be active in this organization");return}}
	_,err=tx.Exec(ctx,`UPDATE conversations SET assigned_user_id=$1,department_id=$2,updated_at=NOW() WHERE id=$3 AND organization_id=$4`,in.UserID,in.DepartmentID,id,user.OrganizationID)
	if err!=nil{respond(w,500,"Could not assign conversation");return}
	_,err=tx.Exec(ctx,`INSERT INTO audit_logs(organization_id,actor_user_id,action,entity_type,entity_id,details) VALUES($1,$2,'conversation.assigned','conversation',$3,jsonb_build_object('assigned_user_id',$4,'department_id',$5))`,user.OrganizationID,user.ID,strconv.FormatInt(id,10),in.UserID,in.DepartmentID)
	if err!=nil{respond(w,500,"Could not record assignment");return}
	if err=tx.Commit(ctx);err!=nil{respond(w,500,"Could not save assignment");return}
	jsonResponse(w,200,map[string]any{"status":"assigned","conversation_id":id})
}

func (h *Handler) MarkRead(w http.ResponseWriter,r *http.Request) {
	user,ok:=auth.UserFromContext(r.Context());if !ok{respond(w,401,"Authentication required");return}
	id,ok:=parseID(w,chi.URLParam(r,"conversationID"));if !ok{return}
	ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
	tag,err:=h.db.Exec(ctx,`UPDATE conversations SET unread_count=0,last_read_at=NOW(),updated_at=NOW() WHERE id=$1 AND organization_id=$2`,id,user.OrganizationID)
	if err!=nil{respond(w,500,"Could not mark conversation as read");return};if tag.RowsAffected()==0{respond(w,404,"Conversation not found");return}
	jsonResponse(w,200,map[string]any{"status":"read","conversation_id":id})
}

func (h *Handler) SetArchive(w http.ResponseWriter,r *http.Request) {
	user,ok:=auth.UserFromContext(r.Context());if !ok{respond(w,401,"Authentication required");return}
	id,ok:=parseID(w,chi.URLParam(r,"conversationID"));if !ok{return}
	var in struct{Archived bool `json:"archived"`}
	dec:=json.NewDecoder(http.MaxBytesReader(w,r.Body,2048));if err:=dec.Decode(&in);err!=nil{respond(w,400,"Invalid archive payload");return}
	status:="open";if in.Archived{status="archived"}
	ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
	tag,err:=h.db.Exec(ctx,`UPDATE conversations SET status=$1,updated_at=NOW() WHERE id=$2 AND organization_id=$3`,status,id,user.OrganizationID)
	if err!=nil{respond(w,500,"Could not update conversation");return};if tag.RowsAffected()==0{respond(w,404,"Conversation not found");return}
	jsonResponse(w,200,map[string]any{"status":status,"conversation_id":id})
}

func parseID(w http.ResponseWriter,s string)(int64,bool){id,err:=strconv.ParseInt(s,10,64);if err!=nil||id<1{respond(w,400,"Invalid conversation ID");return 0,false};return id,true}
func respond(w http.ResponseWriter,status int,message string){jsonResponse(w,status,map[string]string{"error":message})}
func jsonResponse(w http.ResponseWriter,status int,data any){w.Header().Set("Content-Type","application/json");w.WriteHeader(status);_ = json.NewEncoder(w).Encode(data)}
