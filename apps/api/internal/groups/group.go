package groups

import (
 "context"
 "encoding/json"
 "errors"
 "log"
 "net/http"
 "strconv"
 "strings"
 "time"
 "unicode/utf8"

 "github.com/go-chi/chi/v5"
 "github.com/jackc/pgx/v5"
 "github.com/jackc/pgx/v5/pgxpool"
 "github.com/mjb-group/mjb-connect/internal/auth"
 "github.com/mjb-group/mjb-connect/internal/openwa"
)

type Handler struct { db *pgxpool.Pool; openwa *openwa.Client }
func NewHandler(db *pgxpool.Pool, client *openwa.Client)*Handler{return &Handler{db:db,openwa:client}}

type Group struct {
 ID int64 `json:"id"`; OrganizationID int64 `json:"organization_id"`; AccountID int64 `json:"account_id"`
 AccountName string `json:"account_name"`; ExternalID string `json:"external_id"`; Subject string `json:"subject"`
 CategoryID *int64 `json:"category_id,omitempty"`; CategoryName string `json:"category_name,omitempty"`
 Description string `json:"description,omitempty"`; IsAnnouncement bool `json:"is_announcement"`
 Status string `json:"status"`; SyncedAt *time.Time `json:"synced_at,omitempty"`; MemberCount int `json:"member_count"`
 CreatedAt time.Time `json:"created_at"`; UpdatedAt time.Time `json:"updated_at"`
}
type Member struct {
 ID int64 `json:"id"`; ContactID *int64 `json:"contact_id,omitempty"`; ExternalJID string `json:"external_jid"`
 DisplayName string `json:"display_name,omitempty"`; IsAdmin bool `json:"is_admin"`; JoinedAt *time.Time `json:"joined_at,omitempty"`; LeftAt *time.Time `json:"left_at,omitempty"`
}
type accountSession struct{AccountID int64;SessionID string;OrganizationID int64;Status string}
const groupSelect=`g.id,g.organization_id,g.whatsapp_account_id,a.name,g.external_id,g.subject,g.category_id,COALESCE(gc.name,''),COALESCE(g.description,''),g.is_announcement,g.status,g.synced_at,(SELECT COUNT(*)::int FROM group_members m WHERE m.group_id=g.id AND m.left_at IS NULL),g.created_at,g.updated_at`

// Sync imports the current group list for one connected WhatsApp account.
func(h *Handler)Sync(w http.ResponseWriter,r *http.Request){
 u,ok:=auth.UserFromContext(r.Context());if !ok{respond(w,401,"Authentication required");return}
 accountID,ok:=idParam(w,chi.URLParam(r,"accountID"));if !ok{return}
 if h.openwa==nil{respond(w,503,"OpenWA integration is not configured");return}
 ctx,cancel:=context.WithTimeout(r.Context(),2*time.Minute);defer cancel()
 var a accountSession
 err:=h.db.QueryRow(ctx,`SELECT id,COALESCE(openwa_session_id,''),organization_id,status FROM whatsapp_accounts WHERE id=$1 AND organization_id=$2`,accountID,u.OrganizationID).Scan(&a.AccountID,&a.SessionID,&a.OrganizationID,&a.Status)
 if errors.Is(err,pgx.ErrNoRows){respond(w,404,"WhatsApp account not found");return};if err!=nil{respond(w,500,"Could not load WhatsApp account");return}
 if a.SessionID==""||a.Status!="connected"{respond(w,409,"Connect the WhatsApp account before syncing groups");return}
 external,err:=h.openwa.ListGroups(ctx,a.SessionID);if err!=nil{respond(w,502,"Could not retrieve groups from OpenWA");return}
 tx,err:=h.db.Begin(ctx);if err!=nil{respond(w,500,"Could not start group sync");return};defer tx.Rollback(ctx)
 ids:=make([]string,0,len(external))
 seen:=make(map[string]struct{},len(external))
 for _,g:=range external{
  jid:=strings.TrimSpace(g.ID);if jid==""||!strings.HasSuffix(strings.ToLower(jid),"@g.us"){continue}
  // OpenWA may return the same group more than once. Process each external
  // group ID only once so counts and database writes reflect unique groups.
  if _,exists:=seen[jid];exists{continue}
  seen[jid]=struct{}{}
  name:=strings.TrimSpace(g.Name);if name==""{name=jid};if utf8.RuneCountInString(name)>255{name=string([]rune(name)[:255])}
  ids=append(ids,jid)
  _,err=tx.Exec(ctx,`INSERT INTO chat_groups(organization_id,whatsapp_account_id,external_id,subject,status,synced_at,updated_at)
   VALUES($1,$2,$3,$4,'active',NOW(),NOW()) ON CONFLICT(whatsapp_account_id,external_id) DO UPDATE
   SET subject=EXCLUDED.subject,status='active',synced_at=NOW(),updated_at=NOW()`,u.OrganizationID,accountID,jid,name)
  if err!=nil{respond(w,500,"Could not save synchronized groups");return}
 }
 _,err=tx.Exec(ctx,`UPDATE chat_groups SET status='left',synced_at=NOW(),updated_at=NOW() WHERE whatsapp_account_id=$1 AND status='active' AND NOT(external_id=ANY($2::text[]))`,accountID,ids)
 if err!=nil{respond(w,500,"Could not update groups no longer in the account");return}
 var count int
 if err=tx.QueryRow(ctx,`SELECT COUNT(*) FROM chat_groups WHERE whatsapp_account_id=$1 AND status='active'`,accountID).Scan(&count);err!=nil{respond(w,500,"Could not count groups");return}
 _,err=tx.Exec(ctx,`INSERT INTO audit_logs(organization_id,actor_user_id,action,entity_type,entity_id,details) VALUES($1,$2,'whatsapp_groups.synced','whatsapp_account',$3,jsonb_build_object('groups_synced',$4::int))`,u.OrganizationID,u.ID,strconv.FormatInt(accountID,10),len(ids))
 if err!=nil{log.Printf("group sync audit insert failed (organization_id=%d, actor_user_id=%d, account_id=%d): %v",u.OrganizationID,u.ID,accountID,err);respond(w,500,"Could not record group synchronization");return}
 if err=tx.Commit(ctx);err!=nil{respond(w,500,"Could not complete group synchronization");return}
 jsonResponse(w,200,map[string]int{"groups_synced":len(ids),"active_groups":count})
}

func(h *Handler)List(w http.ResponseWriter,r *http.Request){
 u,ok:=auth.UserFromContext(r.Context());if !ok{respond(w,401,"Authentication required");return}
 search:=strings.TrimSpace(r.URL.Query().Get("search"));if utf8.RuneCountInString(search)>100{respond(w,400,"Search must not exceed 100 characters");return}
 status:=r.URL.Query().Get("status");if status==""{status="active"};if status!="active"&&status!="left"&&status!="archived"&&status!="all"{respond(w,400,"Invalid status filter");return}
 limit,offset:=25,0
 if s:=r.URL.Query().Get("limit");s!=""{n,e:=strconv.Atoi(s);if e!=nil||n<1||n>100{respond(w,400,"Limit must be between 1 and 100");return};limit=n}
 if s:=r.URL.Query().Get("offset");s!=""{n,e:=strconv.Atoi(s);if e!=nil||n<0{respond(w,400,"Offset must be zero or greater");return};offset=n}
 var accountID int64;if s:=r.URL.Query().Get("account_id");s!=""{n,e:=strconv.ParseInt(s,10,64);if e!=nil||n<1{respond(w,400,"Invalid account ID");return};accountID=n}
 ctx,cancel:=context.WithTimeout(r.Context(),10*time.Second);defer cancel()
 rows,err:=h.db.Query(ctx,`SELECT `+groupSelect+` FROM chat_groups g JOIN whatsapp_accounts a ON a.id=g.whatsapp_account_id LEFT JOIN group_categories gc ON gc.id=g.category_id
 WHERE g.organization_id=$1 AND ($2=0 OR g.whatsapp_account_id=$2) AND ($3='all' OR g.status=$3)
 AND ($4='' OR g.subject ILIKE '%'||$4||'%' OR a.name ILIKE '%'||$4||'%')
 AND (EXISTS (SELECT 1 FROM user_roles ur JOIN roles ro ON ro.id=ur.role_id JOIN role_permissions rp ON rp.role_id=ro.id JOIN permissions p ON p.id=rp.permission_id WHERE ur.user_id=$7 AND p.code='groups.access_all' AND (ro.organization_id IS NULL OR ro.organization_id=$1)) OR EXISTS (SELECT 1 FROM user_group_access uga WHERE uga.group_id=g.id AND uga.user_id=$7))
 ORDER BY g.subject,g.id LIMIT $5 OFFSET $6`,u.OrganizationID,accountID,status,search,limit,offset,u.ID)
 if err!=nil{respond(w,500,"Could not load groups");return};defer rows.Close()
 out:=make([]Group,0);for rows.Next(){g,e:=scan(rows);if e!=nil{respond(w,500,"Could not read groups");return};out=append(out,g)}
 if rows.Err()!=nil{respond(w,500,"Could not read groups");return}
 jsonResponse(w,200,map[string]any{"groups":out,"pagination":map[string]int{"limit":limit,"offset":offset}})
}
func(h *Handler)Get(w http.ResponseWriter,r *http.Request){
 u,ok:=auth.UserFromContext(r.Context());if !ok{respond(w,401,"Authentication required");return};id,ok:=idParam(w,chi.URLParam(r,"groupID"));if !ok{return}
 ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
 g,e:=scan(h.db.QueryRow(ctx,`SELECT `+groupSelect+` FROM chat_groups g JOIN whatsapp_accounts a ON a.id=g.whatsapp_account_id LEFT JOIN group_categories gc ON gc.id=g.category_id WHERE g.id=$1 AND g.organization_id=$2 AND (EXISTS (SELECT 1 FROM user_roles ur JOIN roles ro ON ro.id=ur.role_id JOIN role_permissions rp ON rp.role_id=ro.id JOIN permissions p ON p.id=rp.permission_id WHERE ur.user_id=$3 AND p.code='groups.access_all' AND (ro.organization_id IS NULL OR ro.organization_id=$2)) OR EXISTS (SELECT 1 FROM user_group_access uga WHERE uga.group_id=g.id AND uga.user_id=$3))`,id,u.OrganizationID,u.ID))
 if errors.Is(e,pgx.ErrNoRows){respond(w,404,"Group not found");return};if e!=nil{respond(w,500,"Could not load group");return};jsonResponse(w,200,map[string]any{"group":g})
}
func(h *Handler)SyncMembers(w http.ResponseWriter,r *http.Request){
 u,ok:=auth.UserFromContext(r.Context());if !ok{respond(w,401,"Authentication required");return};id,ok:=idParam(w,chi.URLParam(r,"groupID"));if !ok{return}
 if h.openwa==nil{respond(w,503,"OpenWA integration is not configured");return}
 ctx,cancel:=context.WithTimeout(r.Context(),45*time.Second);defer cancel()
 var a accountSession;var jid string
 err:=h.db.QueryRow(ctx,`SELECT g.whatsapp_account_id,COALESCE(a.openwa_session_id,''),g.organization_id,a.status,g.external_id FROM chat_groups g JOIN whatsapp_accounts a ON a.id=g.whatsapp_account_id WHERE g.id=$1 AND g.organization_id=$2 AND (EXISTS (SELECT 1 FROM user_roles ur JOIN roles ro ON ro.id=ur.role_id JOIN role_permissions rp ON rp.role_id=ro.id JOIN permissions p ON p.id=rp.permission_id WHERE ur.user_id=$3 AND p.code='groups.access_all' AND (ro.organization_id IS NULL OR ro.organization_id=$2)) OR EXISTS (SELECT 1 FROM user_group_access uga WHERE uga.group_id=g.id AND uga.user_id=$3))`,id,u.OrganizationID,u.ID).Scan(&a.AccountID,&a.SessionID,&a.OrganizationID,&a.Status,&jid)
 if errors.Is(err,pgx.ErrNoRows){respond(w,404,"Group not found");return};if err!=nil{respond(w,500,"Could not load group");return}
 if a.SessionID==""||a.Status!="connected"{respond(w,409,"Connect the WhatsApp account before syncing members");return}
 detail,err:=h.openwa.GetGroup(ctx,a.SessionID,jid);if err!=nil{respond(w,502,"Could not retrieve group details from OpenWA");return}
 // An empty participant response can be a partial or malformed OpenWA response.
 // Do not interpret it as every member having left the group.
 if len(detail.Participants)==0{respond(w,502,"OpenWA returned no group participants; existing members were not changed");return}
 tx,err:=h.db.Begin(ctx);if err!=nil{respond(w,500,"Could not start member sync");return};defer tx.Rollback(ctx)
 _,err=tx.Exec(ctx,`UPDATE chat_groups SET subject=$1,description=$2,is_announcement=$3,synced_at=NOW(),updated_at=NOW() WHERE id=$4 AND organization_id=$5`,detail.Name,detail.Description,detail.IsAnnounce,id,u.OrganizationID)
 if err!=nil{respond(w,500,"Could not update group details");return}
 ids:=make([]string,0,len(detail.Participants))
 contactsCreated:=int64(0)
 contactsLinked:=int64(0)
 for _,p:=range detail.Participants{
  memberID:=strings.TrimSpace(p.ID);if memberID==""{continue};ids=append(ids,memberID)
  _,err=tx.Exec(ctx,`INSERT INTO group_members(group_id,external_jid,display_name,is_admin,left_at,updated_at)
   VALUES($1,$2,NULLIF($3,''),$4,NULL,NOW()) ON CONFLICT(group_id,external_jid) DO UPDATE SET
   display_name=COALESCE(NULLIF(EXCLUDED.display_name,''),group_members.display_name),is_admin=EXCLUDED.is_admin,left_at=NULL,updated_at=NOW()`,id,memberID,strings.TrimSpace(p.Name),p.IsAdmin||p.IsSuperAdmin)
  if err!=nil{respond(w,500,"Could not save group members");return}
  // WhatsApp direct-chat JIDs contain a phone number. LID JIDs do not,
  // so they are retained as group members but cannot safely create contacts.
  if phone, validPhone := contactPhoneFromJID(memberID); validPhone {
    name := strings.TrimSpace(p.Name)
    if name == "" { name = phone }
    if utf8.RuneCountInString(name) > 200 { name = string([]rune(name)[:200]) }
    var contactID int64
    err = tx.QueryRow(ctx, `INSERT INTO contacts(organization_id,display_name,phone_e164)
     VALUES($1,$2,$3)
     ON CONFLICT (organization_id,phone_e164) WHERE phone_e164 IS NOT NULL DO NOTHING
     RETURNING id`, u.OrganizationID, name, phone).Scan(&contactID)
    if errors.Is(err, pgx.ErrNoRows) {
     err = tx.QueryRow(ctx, `SELECT id FROM contacts WHERE organization_id=$1 AND phone_e164=$2`,
      u.OrganizationID, phone).Scan(&contactID)
    } else if err == nil {
     contactsCreated++
    }
    if err != nil { respond(w,500,"Could not create or find participant contact"); return }
    result, updateErr := tx.Exec(ctx, `UPDATE group_members SET contact_id=$1,updated_at=NOW()
     WHERE group_id=$2 AND external_jid=$3 AND contact_id IS DISTINCT FROM $1`, contactID, id, memberID)
    if updateErr != nil { respond(w,500,"Could not link participant contact"); return }
    if result.RowsAffected() > 0 { contactsLinked++ }
  }
 }
 if len(ids)==0 { respond(w,502,"OpenWA returned no valid participant IDs; existing members were not changed");return }
 _,err=tx.Exec(ctx,`UPDATE group_members SET left_at=NOW(),updated_at=NOW() WHERE group_id=$1 AND left_at IS NULL AND NOT(external_jid=ANY($2::text[]))`,id,ids)
 if err!=nil{respond(w,500,"Could not update departed members");return}
 if err=tx.Commit(ctx);err!=nil{respond(w,500,"Could not complete member sync");return}
 jsonResponse(w,200,map[string]int64{"group_id":id,"members_synced":int64(len(ids)),"contacts_created":contactsCreated,"contacts_linked":contactsLinked})
}

func contactPhoneFromJID(jid string) (string, bool) {
 if !strings.HasSuffix(jid, "@c.us") { return "", false }
 digits := strings.TrimSuffix(jid, "@c.us")
 if len(digits) < 8 || len(digits) > 15 { return "", false }
 for _, ch := range digits {
  if ch < '0' || ch > '9' { return "", false }
 }
 return "+" + digits, true
}

func(h *Handler)Members(w http.ResponseWriter,r *http.Request){
 u,ok:=auth.UserFromContext(r.Context());if !ok{respond(w,401,"Authentication required");return};id,ok:=idParam(w,chi.URLParam(r,"groupID"));if !ok{return}
 ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
 var exists bool;err:=h.db.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM chat_groups g WHERE g.id=$1 AND g.organization_id=$2 AND (EXISTS (SELECT 1 FROM user_roles ur JOIN roles ro ON ro.id=ur.role_id JOIN role_permissions rp ON rp.role_id=ro.id JOIN permissions p ON p.id=rp.permission_id WHERE ur.user_id=$3 AND p.code='groups.access_all' AND (ro.organization_id IS NULL OR ro.organization_id=$2)) OR EXISTS (SELECT 1 FROM user_group_access uga WHERE uga.group_id=g.id AND uga.user_id=$3)))`,id,u.OrganizationID,u.ID).Scan(&exists)
 if err!=nil{respond(w,500,"Could not verify group");return};if !exists{respond(w,404,"Group not found");return}
 rows,err:=h.db.Query(ctx,`SELECT id,contact_id,external_jid,COALESCE(display_name,''),is_admin,joined_at,left_at FROM group_members WHERE group_id=$1 AND left_at IS NULL ORDER BY is_admin DESC,display_name,external_jid`,id)
 if err!=nil{respond(w,500,"Could not load group members");return};defer rows.Close()
 members:=make([]Member,0);for rows.Next(){var m Member;if e:=rows.Scan(&m.ID,&m.ContactID,&m.ExternalJID,&m.DisplayName,&m.IsAdmin,&m.JoinedAt,&m.LeftAt);e!=nil{respond(w,500,"Could not read group members");return};members=append(members,m)}
 if rows.Err()!=nil{respond(w,500,"Could not read group members");return};jsonResponse(w,200,map[string]any{"members":members})
}
type scanner interface{Scan(...any)error}
func scan(row scanner)(Group,error){var g Group;e:=row.Scan(&g.ID,&g.OrganizationID,&g.AccountID,&g.AccountName,&g.ExternalID,&g.Subject,&g.CategoryID,&g.CategoryName,&g.Description,&g.IsAnnouncement,&g.Status,&g.SyncedAt,&g.MemberCount,&g.CreatedAt,&g.UpdatedAt);return g,e}
func idParam(w http.ResponseWriter,s string)(int64,bool){n,e:=strconv.ParseInt(s,10,64);if e!=nil||n<1{respond(w,400,"Invalid ID");return 0,false};return n,true}
func respond(w http.ResponseWriter,status int,message string){jsonResponse(w,status,map[string]string{"error":message})}
func jsonResponse(w http.ResponseWriter,status int,v any){w.Header().Set("Content-Type","application/json");w.WriteHeader(status);_ = json.NewEncoder(w).Encode(v)}
