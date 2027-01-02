package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"strata/app/ai/internal/ai/model"
	"strata/pkg/dbx"
)

const toolColumns = `id, name, title, description, method, path, input_schema, risk_level,
	required_roles, scopes, idempotent, enabled, sort_no, create_time, update_time`

// ListTools 查询全部工具（含停用），按 sort_no 升序。 | ListTools queries all tools (including disabled ones), ordered by sort_no ascending.
func (r *Repo) ListTools(ctx context.Context, q dbx.Querier) ([]model.Tool, error) {
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT "+toolColumns+" FROM ai_tool ORDER BY sort_no ASC, id ASC")
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()

	items := make([]model.Tool, 0, 24)
	for rows.Next() {
		tool, err := scanTool(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *tool)
	}
	return items, wrapErr(rows.Err())
}

// GetToolByName 按名称查询工具。 | GetToolByName queries a tool by name.
func (r *Repo) GetToolByName(ctx context.Context, q dbx.Querier, name string) (*model.Tool, error) {
	row := r.pick(q).QueryRowContext(ctx,
		"SELECT "+toolColumns+" FROM ai_tool WHERE name = ?", name)
	return scanTool(row)
}

// UpdateTool 更新工具的启停状态与角色白名单，返回更新后的工具。 | UpdateTool updates a tool's enabled flag and role allowlist, returning the updated tool.
// enabled 为 nil 表示不修改；requiredRoles 为 nil 表示不修改，空切片表示清空白名单。 | enabled nil means unchanged; requiredRoles nil means unchanged, an empty slice clears the allowlist.
func (r *Repo) UpdateTool(ctx context.Context, q dbx.Querier, name string, enabled *bool, requiredRoles *[]string) (*model.Tool, error) {
	sets := make([]string, 0, 3)
	args := make([]any, 0, 3)
	if enabled != nil {
		sets = append(sets, "enabled = ?")
		args = append(args, *enabled)
	}
	if requiredRoles != nil {
		raw, err := json.Marshal(*requiredRoles)
		if err != nil {
			return nil, fmt.Errorf("ai: 序列化 required_roles 失败: %w", err)
		}
		sets = append(sets, "required_roles = ?")
		args = append(args, raw)
	}
	if len(sets) == 0 {
		return r.GetToolByName(ctx, q, name)
	}
	sets = append(sets, "update_time = NOW(3)")
	args = append(args, name)
	result, err := r.pick(q).ExecContext(ctx,
		"UPDATE ai_tool SET "+strings.Join(sets, ", ")+" WHERE name = ?", args...)
	if err != nil {
		return nil, wrapErr(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, wrapErr(err)
	}
	if affected == 0 {
		// 行存在但取值未变化时 MySQL 返回 0 行受影响，需再查一次区分不存在。 | MySQL reports 0 affected rows when values are unchanged, so query again to distinguish "not found".
		if _, getErr := r.GetToolByName(ctx, q, name); getErr != nil {
			return nil, getErr
		}
	}
	return r.GetToolByName(ctx, q, name)
}

// scanTool 扫描一行 ai_tool。 | scanTool scans one ai_tool row.
func scanTool(row rowScanner) (*model.Tool, error) {
	tool := &model.Tool{}
	var schemaRaw, rolesRaw, scopesRaw []byte
	var enabled int8
	if err := row.Scan(&tool.ID, &tool.Name, &tool.Title, &tool.Description, &tool.Method, &tool.Path,
		&schemaRaw, &tool.RiskLevel, &rolesRaw, &scopesRaw, &tool.Idempotent, &enabled, &tool.SortNo,
		&tool.CreateTime, &tool.UpdateTime); err != nil {
		return nil, wrapErr(err)
	}
	tool.InputSchema = rawJSON(schemaRaw)
	tool.Enabled = enabled == 1
	if len(rolesRaw) > 0 {
		if err := json.Unmarshal(rolesRaw, &tool.RequiredRoles); err != nil {
			return nil, fmt.Errorf("ai: 解析 required_roles 失败: %w", err)
		}
	}
	if len(scopesRaw) > 0 {
		if err := json.Unmarshal(scopesRaw, &tool.Scopes); err != nil {
			return nil, fmt.Errorf("ai: 解析 scopes 失败: %w", err)
		}
	}
	return tool, nil
}
