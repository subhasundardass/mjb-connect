package groups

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
	"github.com/mjb-group/mjb-connect/internal/auth"
)

type Category struct {
	ID int64 `json:"id"`
	Name string `json:"name"`
	GroupCount int `json:"group_count"`
}

type categoryInput struct { Name string `json:"name"` }
type setCategoryInput struct { CategoryID *int64 `json:"category_id"` }

func readJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil { respond(w, http.StatusBadRequest, "Invalid request body"); return false }
	var extra any
	if err := d.Decode(&extra); !errors.Is(err, io.EOF) { respond(w, http.StatusBadRequest, "Request must contain one JSON object"); return false }
	return true
}
func validCategoryName(name string) string {
	name = strings.Join(strings.Fields(strings.TrimSpace(name)), " ")
	if utf8.RuneCountInString(name) == 0 || utf8.RuneCountInString(name) > 60 { return "" }
	return name
}

func (h *Handler) ListCategories(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context()); if !ok { respond(w,401,"Authentication required"); return }
	ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second); defer cancel()
	rows,err:=h.db.Query(ctx,`SELECT c.id,c.name,COUNT(g.id)::int
		FROM group_categories c LEFT JOIN chat_groups g ON g.category_id=c.id
		WHERE c.organization_id=$1 GROUP BY c.id,c.name ORDER BY c.name,c.id`,u.OrganizationID)
	if err!=nil { respond(w,500,"Could not load categories"); return }; defer rows.Close()
	items:=make([]Category,0)
	for rows.Next(){var c Category;if err:=rows.Scan(&c.ID,&c.Name,&c.GroupCount);err!=nil{respond(w,500,"Could not read categories");return};items=append(items,c)}
	if rows.Err()!=nil{respond(w,500,"Could not read categories");return}
	jsonResponse(w,200,map[string]any{"categories":items})
}

func (h *Handler) CreateCategory(w http.ResponseWriter,r *http.Request) {
	u,ok:=auth.UserFromContext(r.Context());if !ok{respond(w,401,"Authentication required");return}
	var in categoryInput;if !readJSON(w,r,&in){return};name:=validCategoryName(in.Name);if name==""{respond(w,400,"Category name must be between 1 and 60 characters");return}
	ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
	var c Category
	err:=h.db.QueryRow(ctx,`INSERT INTO group_categories(organization_id,name,created_by) VALUES($1,$2,$3) RETURNING id,name`,u.OrganizationID,name,u.ID).Scan(&c.ID,&c.Name)
	if err!=nil{if strings.Contains(strings.ToLower(err.Error()),"unique"){respond(w,409,"A category with this name already exists");return};respond(w,500,"Could not create category");return}
	jsonResponse(w,201,map[string]any{"category":c})
}

func (h *Handler) UpdateCategory(w http.ResponseWriter,r *http.Request) {
	u,ok:=auth.UserFromContext(r.Context());if !ok{respond(w,401,"Authentication required");return}
	id,ok:=idParam(w,chi.URLParam(r,"categoryID"));if !ok{return}
	var in categoryInput;if !readJSON(w,r,&in){return};name:=validCategoryName(in.Name);if name==""{respond(w,400,"Category name must be between 1 and 60 characters");return}
	ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
	var c Category
	err:=h.db.QueryRow(ctx,`UPDATE group_categories SET name=$1,updated_at=NOW() WHERE id=$2 AND organization_id=$3 RETURNING id,name`,name,id,u.OrganizationID).Scan(&c.ID,&c.Name)
	if errors.Is(err,pgx.ErrNoRows){respond(w,404,"Category not found");return}
	if err!=nil{if strings.Contains(strings.ToLower(err.Error()),"unique"){respond(w,409,"A category with this name already exists");return};respond(w,500,"Could not update category");return}
	jsonResponse(w,200,map[string]any{"category":c})
}

func (h *Handler) DeleteCategory(w http.ResponseWriter,r *http.Request) {
	u,ok:=auth.UserFromContext(r.Context());if !ok{respond(w,401,"Authentication required");return}
	id,ok:=idParam(w,chi.URLParam(r,"categoryID"));if !ok{return}
	ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
	tag,err:=h.db.Exec(ctx,`DELETE FROM group_categories WHERE id=$1 AND organization_id=$2`,id,u.OrganizationID)
	if err!=nil{respond(w,500,"Could not delete category");return};if tag.RowsAffected()==0{respond(w,404,"Category not found");return}
	jsonResponse(w,200,map[string]any{"deleted":true})
}

func (h *Handler) SetCategory(w http.ResponseWriter,r *http.Request) {
	u,ok:=auth.UserFromContext(r.Context());if !ok{respond(w,401,"Authentication required");return}
	groupID,ok:=idParam(w,chi.URLParam(r,"groupID"));if !ok{return}
	var in setCategoryInput;if !readJSON(w,r,&in){return}
	if in.CategoryID!=nil&&*in.CategoryID<1{respond(w,400,"Invalid category ID");return}
	ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
	tx,err:=h.db.Begin(ctx);if err!=nil{respond(w,500,"Could not update group category");return};defer tx.Rollback(ctx)
	var exists bool
	err=tx.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM chat_groups WHERE id=$1 AND organization_id=$2)`,groupID,u.OrganizationID).Scan(&exists)
	if err!=nil{respond(w,500,"Could not verify group");return};if !exists{respond(w,404,"Group not found");return}
	if in.CategoryID!=nil{
		err=tx.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM group_categories WHERE id=$1 AND organization_id=$2)`,*in.CategoryID,u.OrganizationID).Scan(&exists)
		if err!=nil{respond(w,500,"Could not verify category");return};if !exists{respond(w,400,"Category not found in this organization");return}
	}
	_,err=tx.Exec(ctx,`UPDATE chat_groups SET category_id=$1,updated_at=NOW() WHERE id=$2 AND organization_id=$3`,in.CategoryID,groupID,u.OrganizationID)
	if err!=nil{respond(w,500,"Could not assign category");return}
	categoryID:="uncategorised";if in.CategoryID!=nil{categoryID=strconv.FormatInt(*in.CategoryID,10)}
	_,err=tx.Exec(ctx,`INSERT INTO audit_logs(organization_id,actor_user_id,action,entity_type,entity_id,details)
		VALUES($1,$2,'group.category.updated','chat_group',$3,jsonb_build_object('category_id',$4::text))`,u.OrganizationID,u.ID,strconv.FormatInt(groupID,10),categoryID)
	if err!=nil{respond(w,500,"Could not record category change");return}
	if err=tx.Commit(ctx);err!=nil{respond(w,500,"Could not save group category");return}
	jsonResponse(w,200,map[string]any{"group_id":groupID,"category_id":in.CategoryID})
}
