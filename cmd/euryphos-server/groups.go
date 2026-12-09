package main



import (

	"context"

	"database/sql"

	"encoding/json"

	"errors"

	"net/http"

	"sort"

	"strconv"

	"strings"

)



type groupRule struct {
	Field    string `json:"field"`
	Operator string `json:"operator"`
	Value    string `json:"value"`
}



var groupFields = map[string]bool{
	"hostname":true,"fqdn":true,"os_family":true,"os_version":true,"os_distribution":true,
	"os_distribution_version":true,"os_architecture":true,"directory_type":true,
	"directory_domain":true,"organizational_unit":true,"directory_site":true,
	"manufacturer":true,"model":true,"serial_number":true,"chassis_type":true,
	"agent_version":true,"timezone":true,"cpu_model":true,"cpu_vendor":true,
}

// validGroupRules validates the rule set for a dynamic device group.
func validGroupRules(rules []groupRule) bool {
	if len(rules)==0 || len(rules)>20 { return false }
	for _, rule := range rules {
		if !groupFields[rule.Field] || strings.TrimSpace(rule.Value)=="" || len(rule.Value)>512 { return false }
		switch rule.Operator { case "eq","ne","contains","starts_with","ends_with": default: return false }
	}
	return true
}

// compileGroupRules compiles dynamic group rules into a device selector.
func compileGroupRules(operator string, rules []groupRule) (string, []any, error) {
	if (operator != "all" && operator != "any") || !validGroupRules(rules) {
		return "", nil, errors.New("invalid dynamic group rules")
	}
	joiner := " AND "
	if operator == "any" {
		joiner = " OR "
	}
	parts := make([]string, 0, len(rules))
	args := make([]any, 0, len(rules))
	for _, rule := range rules {
		column := "devices." + rule.Field
		predicate := ""
		switch rule.Operator {
		case "eq":
			predicate = "lower(" + column + ")=lower(?)"
			args = append(args, rule.Value)
		case "ne":
			predicate = "lower(" + column + ")<>lower(?)"
			args = append(args, rule.Value)
		case "contains":
			predicate = "instr(lower(" + column + "),lower(?))>0"
			args = append(args, rule.Value)
		case "starts_with":
			predicate = "substr(lower(" + column + "),1,length(?))=lower(?)"
			args = append(args, rule.Value, rule.Value)
		case "ends_with":
			predicate = "substr(lower(" + column + "),-length(?))=lower(?)"
			args = append(args, rule.Value, rule.Value)
		default:
			return "", nil, errors.New("unsupported group rule operator")
		}
		// Empty and NULL inventory attributes never match, including "not equal".
		parts = append(parts, "(NULLIF(trim("+column+"),'') IS NOT NULL AND ("+predicate+"))")
	}
	return "(" + strings.Join(parts, joiner) + ")", args, nil
}

// refreshOneDynamicMembership reconciles one device against a dynamic group. Empty and SQL NULL attributes are non-matches and must remove stale memberships.
func (s *Server) refreshOneDynamicMembership(ctx context.Context, tx *sql.Tx, groupID int64, operator string, rules []groupRule, deviceID string) error {
	where,args,err:=compileGroupRules(operator,rules)
	if err!=nil { return err }
	insertArgs:=append([]any{groupID,deviceID},args...)
	_,err=tx.ExecContext(ctx,"INSERT OR IGNORE INTO device_group_memberships(group_id,device_id,added_by) "+
		"SELECT ?,id,'dynamic' FROM devices WHERE merged_into IS NULL AND id=? AND "+where,insertArgs...)
	if err!=nil { return err }
	deleteArgs:=append([]any{groupID,deviceID},args...)
	_,err=tx.ExecContext(ctx,"DELETE FROM device_group_memberships WHERE group_id=? AND device_id=? AND NOT EXISTS ("+
		"SELECT 1 FROM devices WHERE devices.id=device_group_memberships.device_id AND devices.merged_into IS NULL AND ("+where+"))",deleteArgs...)
	return err
}

// refreshAllDynamicMemberships refreshes membership for all dynamic groups.
func (s *Server) refreshAllDynamicMemberships(ctx context.Context, tx *sql.Tx, groupID int64, operator string, rules []groupRule) error {
	where,args,err:=compileGroupRules(operator,rules)
	if err!=nil { return err }
	insertArgs:=append([]any{groupID},args...)
	_,err=tx.ExecContext(ctx,"INSERT OR IGNORE INTO device_group_memberships(group_id,device_id,added_by) "+
		"SELECT ?,id,'dynamic' FROM devices WHERE merged_into IS NULL AND "+where,insertArgs...)
	return err
}

// refreshDynamicMemberships recalculates membership for one dynamic group.
func (s *Server) refreshDynamicMemberships(ctx context.Context, tx *sql.Tx, deviceID string) error {
	rows,err:=tx.QueryContext(ctx,"SELECT id,match_operator,rules_json FROM machine_groups WHERE group_type='dynamic'")
	if err!=nil { return err }
	type group struct { id int64; operator string; rules []groupRule }
	groups:=[]group{}
	for rows.Next() {
		var item group
		var raw string
		if err:=rows.Scan(&item.id,&item.operator,&raw);err!=nil { rows.Close();return err }
		if err:=json.Unmarshal([]byte(raw),&item.rules);err!=nil { rows.Close();return err }
		groups=append(groups,item)
	}
	if err:=rows.Err();err!=nil { rows.Close();return err }
	if err:=rows.Close();err!=nil { return err }
	for _,item:=range groups {
		if err:=s.refreshOneDynamicMembership(ctx,tx,item.id,item.operator,item.rules,deviceID);err!=nil { return err }
	}
	return nil
}

// listGroups returns device groups matching the supplied filters.
func (s *Server) listGroups(w http.ResponseWriter, r *http.Request) {
	rows,err:=s.db.QueryContext(r.Context(),`SELECT g.id,g.name,g.description,g.group_type,g.match_operator,g.rules_json,
		g.created_at,g.updated_at,count(d.id)
		FROM machine_groups g LEFT JOIN device_group_memberships m ON m.group_id=g.id
		LEFT JOIN devices d ON d.id=m.device_id AND d.merged_into IS NULL
		GROUP BY g.id ORDER BY g.name COLLATE NOCASE`)
	if err!=nil { write(w,http.StatusInternalServerError,response{"error":"group_read_failed"});return }
	defer rows.Close()
	items:=[]map[string]any{}
	for rows.Next() {
		var id,count int64
		var name,description,kind,operator,rules,createdAt,updatedAt string
		if err:=rows.Scan(&id,&name,&description,&kind,&operator,&rules,&createdAt,&updatedAt,&count);err!=nil {
			write(w,http.StatusInternalServerError,response{"error":"group_read_failed"});return
		}
		items=append(items,map[string]any{"id":id,"name":name,"description":description,"group_type":kind,
			"match_operator":operator,"rules":json.RawMessage(rules),"member_count":count,
			"created_at":createdAt,"updated_at":updatedAt})
	}
	if err:=rows.Err();err!=nil { write(w,http.StatusInternalServerError,response{"error":"group_read_failed"});return }
	write(w,http.StatusOK,response{"items":items,"count":len(items)})
}

// createGroup creates a static or dynamic device group.
func (s *Server) createGroup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		Description string `json:"description"`
		Type string `json:"group_type"`
		Operator string `json:"match_operator"`
		Rules []groupRule `json:"rules"`
	}
	if !decode(w,r,&in) { return }
	in.Name=strings.TrimSpace(in.Name)
	in.Description=strings.TrimSpace(in.Description)
	if in.Name=="" || len(in.Name)>100 || len(in.Description)>500 ||
		(in.Type!="static" && in.Type!="dynamic") {
		write(w,http.StatusBadRequest,response{"error":"invalid_group"})
		return
	}
	if in.Operator=="" { in.Operator="all" }
	if in.Operator!="all" && in.Operator!="any" {
		write(w,http.StatusBadRequest,response{"error":"invalid_match_operator"})
		return
	}
	if in.Type=="dynamic" && !validGroupRules(in.Rules) {
		write(w,http.StatusBadRequest,response{"error":"invalid_group_rules","allowed_fields":sortedGroupFields()})
		return
	}
	if in.Type=="static" && len(in.Rules)>0 {
		write(w,http.StatusBadRequest,response{"error":"static_group_cannot_have_rules"})
		return
	}
	rules,_:=json.Marshal(in.Rules)
	tx,err:=s.db.BeginTx(r.Context(),nil)
	if err!=nil { write(w,http.StatusInternalServerError,response{"error":"database_error"});return }
	defer tx.Rollback()
	result,err:=tx.ExecContext(r.Context(),`INSERT INTO machine_groups(name,description,group_type,match_operator,rules_json)
		VALUES (?,?,?,?,?)`,in.Name,in.Description,in.Type,in.Operator,string(rules))
	if err!=nil { write(w,http.StatusConflict,response{"error":"group_name_conflict_or_create_failed"});return }
	id,err:=result.LastInsertId()
	if err!=nil { write(w,http.StatusInternalServerError,response{"error":"group_create_failed"});return }
	if in.Type=="dynamic" {
		if err:=s.refreshAllDynamicMemberships(r.Context(),tx,id,in.Operator,in.Rules);err!=nil {
			write(w,http.StatusInternalServerError,response{"error":"group_member_refresh_failed"});return
		}
	}
	if err:=auditEvent(r.Context(),tx,r,"user",sessionUserID(r,s.db),"group.created","success","group",strconv.FormatInt(id,10),map[string]any{"name":in.Name,"group_type":in.Type,"rules":in.Rules});err!=nil {
		write(w,http.StatusInternalServerError,response{"error":"audit_write_failed"});return
	}
	if err:=tx.Commit();err!=nil { write(w,http.StatusInternalServerError,response{"error":"group_commit_failed"});return }
	write(w,http.StatusCreated,response{"id":id,"name":in.Name,"group_type":in.Type})
}

// updateGroup updates a device group and its membership rules.
func (s *Server) updateGroup(w http.ResponseWriter, r *http.Request) {
	id, err := groupID(r)
	if err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_group_id"})
		return
	}
	var in struct {
		Name        string      `json:"name"`
		Description string      `json:"description"`
		Type        string      `json:"group_type"`
		Operator    string      `json:"match_operator"`
		Rules       []groupRule `json:"rules"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	if in.Name == "" || len(in.Name) > 100 || len(in.Description) > 500 ||
		(in.Type != "static" && in.Type != "dynamic") {
		write(w, http.StatusBadRequest, response{"error": "invalid_group"})
		return
	}
	if in.Operator == "" {
		in.Operator = "all"
	}
	if in.Operator != "all" && in.Operator != "any" {
		write(w, http.StatusBadRequest, response{"error": "invalid_match_operator"})
		return
	}
	if in.Type == "dynamic" && !validGroupRules(in.Rules) {
		write(w, http.StatusBadRequest, response{"error": "invalid_group_rules", "allowed_fields": sortedGroupFields()})
		return
	}
	if in.Type == "static" && len(in.Rules) > 0 {
		write(w, http.StatusBadRequest, response{"error": "static_group_cannot_have_rules"})
		return
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	defer tx.Rollback()
	var currentType string
	if err := tx.QueryRowContext(r.Context(), "SELECT group_type FROM machine_groups WHERE id=?", id).Scan(&currentType); err != nil {
		write(w, http.StatusNotFound, response{"error": "group_not_found"})
		return
	}
	if currentType != in.Type {
		write(w, http.StatusConflict, response{"error": "group_type_is_immutable"})
		return
	}
	rules, _ := json.Marshal(in.Rules)
	if _, err := tx.ExecContext(r.Context(), `UPDATE machine_groups
		SET name=?, description=?, match_operator=?, rules_json=?, updated_at=CURRENT_TIMESTAMP
		WHERE id=?`, in.Name, in.Description, in.Operator, string(rules), id); err != nil {
		write(w, http.StatusConflict, response{"error": "group_name_conflict_or_update_failed"})
		return
	}
	if in.Type == "dynamic" {
		if _, err := tx.ExecContext(r.Context(), "DELETE FROM device_group_memberships WHERE group_id=?", id); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "group_membership_reset_failed"})
			return
		}
		if err := s.refreshAllDynamicMemberships(r.Context(), tx, id, in.Operator, in.Rules); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "group_member_refresh_failed"})
			return
		}
	}
	if err := auditEvent(r.Context(), tx, r, "user", sessionUserID(r, s.db), "group.updated", "success", "group", strconv.FormatInt(id, 10),
		map[string]any{"name": in.Name, "group_type": in.Type, "rules": in.Rules}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "group_update_commit_failed"})
		return
	}
	write(w, http.StatusOK, response{"id": id, "name": in.Name, "group_type": in.Type, "status": "updated"})
}

// deleteGroup deletes a device group and its memberships.
func (s *Server) deleteGroup(w http.ResponseWriter, r *http.Request) {
	id, err := groupID(r)
	if err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_group_id"})
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	defer tx.Rollback()
	var name string
	if err := tx.QueryRowContext(r.Context(), "SELECT name FROM machine_groups WHERE id=?", id).Scan(&name); err != nil {
		write(w, http.StatusNotFound, response{"error": "group_not_found"})
		return
	}
	if _, err := tx.ExecContext(r.Context(), "DELETE FROM machine_groups WHERE id=?", id); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "group_delete_failed"})
		return
	}
	if err := auditEvent(r.Context(), tx, r, "user", sessionUserID(r, s.db), "group.deleted", "success", "group", strconv.FormatInt(id, 10),
		map[string]any{"name": name}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "group_delete_commit_failed"})
		return
	}
	write(w, http.StatusOK, response{"id": id, "status": "deleted"})
}

// sortedGroupFields returns group fields in stable display order.
func sortedGroupFields() []string {
	fields:=make([]string,0,len(groupFields))
	for field:=range groupFields { fields=append(fields,field) }
	sort.Strings(fields)
	return fields
}

// groupID validates a device group identifier.
func groupID(r *http.Request) (int64,error) {
	id,err:=strconv.ParseInt(r.PathValue("id"),10,64)
	if err!=nil || id<1 { return 0,errors.New("invalid group id") }
	return id,nil
}

// groupMembers returns the current members of a device group.
func (s *Server) groupMembers(w http.ResponseWriter, r *http.Request) {
	id,err:=groupID(r)
	if err!=nil { write(w,http.StatusBadRequest,response{"error":"invalid_group_id"});return }
	rows,err:=s.db.QueryContext(r.Context(),`SELECT d.database_id,d.id,d.hostname,d.os_family,d.os_version,d.os_distribution,
		d.directory_domain,d.organizational_unit,d.status
		FROM device_group_memberships m JOIN devices d ON d.id=m.device_id
		WHERE m.group_id=? AND d.merged_into IS NULL ORDER BY d.hostname COLLATE NOCASE`,id)
	if err!=nil { write(w,http.StatusInternalServerError,response{"error":"group_members_read_failed"});return }
	defer rows.Close()
	items:=[]map[string]any{}
	for rows.Next() {
		var databaseID sql.NullInt64
		var deviceID,hostname,osFamily,osVersion,distribution,domain,ou,status string
		if err:=rows.Scan(&databaseID,&deviceID,&hostname,&osFamily,&osVersion,&distribution,&domain,&ou,&status);err!=nil {
			write(w,http.StatusInternalServerError,response{"error":"group_members_read_failed"});return
		}
		items=append(items,map[string]any{"database_id":databaseID.Int64,"id":deviceID,"hostname":hostname,
			"os_family":osFamily,"os_version":osVersion,"os_distribution":distribution,
			"directory_domain":domain,"organizational_unit":ou,"status":status})
	}
	if err:=rows.Err();err!=nil { write(w,http.StatusInternalServerError,response{"error":"group_members_read_failed"});return }
	write(w,http.StatusOK,response{"items":items,"count":len(items)})
}

// addGroupMembers adds devices to a static group.
func (s *Server) addGroupMembers(w http.ResponseWriter, r *http.Request) {
	id,err:=groupID(r)
	if err!=nil { write(w,http.StatusBadRequest,response{"error":"invalid_group_id"});return }
	var kind string
	if err:=s.db.QueryRowContext(r.Context(),"SELECT group_type FROM machine_groups WHERE id=?",id).Scan(&kind);err!=nil {
		write(w,http.StatusNotFound,response{"error":"group_not_found"});return
	}
	if kind!="static" { write(w,http.StatusBadRequest,response{"error":"dynamic_group_members_are_rule_managed"});return }
	var in struct { DeviceIDs []string `json:"device_ids"` }
	if !decode(w,r,&in) { return }
	if len(in.DeviceIDs)==0 || len(in.DeviceIDs)>1000 {
		write(w,http.StatusBadRequest,response{"error":"invalid_device_ids","max":1000});return
	}
	tx,err:=s.db.BeginTx(r.Context(),nil)
	if err!=nil { write(w,http.StatusInternalServerError,response{"error":"database_error"});return }
	defer tx.Rollback()
	added:=0
	for _,deviceID:=range in.DeviceIDs {
		result,err:=tx.ExecContext(r.Context(),`INSERT OR IGNORE INTO device_group_memberships(group_id,device_id,added_by)
			SELECT ?,id,'configured-admin' FROM devices WHERE id=? AND merged_into IS NULL`,id,deviceID)
		if err!=nil { write(w,http.StatusInternalServerError,response{"error":"group_membership_write_failed"});return }
		count,_:=result.RowsAffected();added+=int(count)
	}
	if err:=auditEvent(r.Context(),tx,r,"user",sessionUserID(r,s.db),"group.members.added","success","group",strconv.FormatInt(id,10),map[string]any{"requested":len(in.DeviceIDs),"added":added});err!=nil {
		write(w,http.StatusInternalServerError,response{"error":"audit_write_failed"});return
	}
	if err:=tx.Commit();err!=nil { write(w,http.StatusInternalServerError,response{"error":"group_membership_commit_failed"});return }
	write(w,http.StatusOK,response{"added":added})
}

// removeGroupMember removes a device from a static group.
func (s *Server) removeGroupMember(w http.ResponseWriter, r *http.Request) {
	id,err:=groupID(r)
	if err!=nil { write(w,http.StatusBadRequest,response{"error":"invalid_group_id"});return }
	deviceID:=r.PathValue("deviceID")
	var kind string
	if err:=s.db.QueryRowContext(r.Context(),"SELECT group_type FROM machine_groups WHERE id=?",id).Scan(&kind);err!=nil {
		write(w,http.StatusNotFound,response{"error":"group_not_found"});return
	}
	if kind!="static" { write(w,http.StatusBadRequest,response{"error":"dynamic_group_members_are_rule_managed"});return }
	tx,err:=s.db.BeginTx(r.Context(),nil)
	if err!=nil { write(w,http.StatusInternalServerError,response{"error":"database_error"});return }
	defer tx.Rollback()
	result,err:=tx.ExecContext(r.Context(),"DELETE FROM device_group_memberships WHERE group_id=? AND device_id=?",id,deviceID)
	if err!=nil { write(w,http.StatusInternalServerError,response{"error":"group_membership_write_failed"});return }
	count,_:=result.RowsAffected()
	if err:=auditEvent(r.Context(),tx,r,"user",sessionUserID(r,s.db),"group.member.removed","success","device",deviceID,map[string]any{"group_id":id});err!=nil {
		write(w,http.StatusInternalServerError,response{"error":"audit_write_failed"});return
	}
	if err:=tx.Commit();err!=nil { write(w,http.StatusInternalServerError,response{"error":"group_membership_commit_failed"});return }
	write(w,http.StatusOK,response{"removed":count>0})
}
