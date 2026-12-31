package repo

import (
	"context"
	"errors"
	"time"

	"platform/app/basedata/internal/basedata/model"
	"platform/pkg/dbx"
)

// sys_dict 与 sys_dict_item 的查询列，集中维护避免 SELECT * 带来的列顺序漂移。 | Query columns of sys_dict and sys_dict_item are centrally maintained to avoid column order drift caused by SELECT *.
const (
	dictColumns = "id, tenant_id, dict_code, dict_name, create_time"
	itemColumns = "id, tenant_id, dict_code, item_value, item_label, sort_no, status"
)

// DictFilter 是字典分页查询条件。 | DictFilter is the pagination query condition for dictionaries.
type DictFilter struct {
	TenantID int64
	DictCode string // 模糊匹配 | Fuzzy matching
	DictName string // 模糊匹配 | Fuzzy matching
	Offset   int
	Limit    int
}

// ItemFilter 是字典项查询条件。 | ItemFilter is the query condition for dictionary items.
type ItemFilter struct {
	TenantID        int64
	DictCode        string
	IncludeDisabled bool
}

// CreateDict 新建字典。 | CreateDict Create a new dictionary.
func (r *Repo) CreateDict(ctx context.Context, q dbx.Querier, d *model.Dict) error {
	if d.ID == 0 {
		id, err := nextID()
		if err != nil {
			return err
		}
		d.ID = id
	}
	if d.CreateTime.IsZero() {
		d.CreateTime = time.Now()
	}
	_, err := r.pick(q).ExecContext(ctx,
		"INSERT INTO sys_dict (id, tenant_id, dict_code, dict_name, create_time) VALUES (?, ?, ?, ?, ?)",
		d.ID, d.TenantID, d.DictCode, d.DictName, d.CreateTime)
	return wrapErr(err)
}

// GetDictByID 按主键查询字典。 | GetDictByID queries the dictionary by primary key.
func (r *Repo) GetDictByID(ctx context.Context, q dbx.Querier, tenantID, id int64) (*model.Dict, error) {
	row := r.pick(q).QueryRowContext(ctx,
		"SELECT "+dictColumns+" FROM sys_dict WHERE tenant_id = ? AND id = ?", tenantID, id)
	return scanDict(row)
}

// GetDictByCode 按编码查询字典。 | GetDictByCode queries the dictionary by code.
func (r *Repo) GetDictByCode(ctx context.Context, q dbx.Querier, tenantID int64, code string) (*model.Dict, error) {
	row := r.pick(q).QueryRowContext(ctx,
		"SELECT "+dictColumns+" FROM sys_dict WHERE tenant_id = ? AND dict_code = ?", tenantID, code)
	return scanDict(row)
}

// ListDicts 分页查询字典，返回当前页数据与总数。 | ListDicts performs paginated queries on dictionaries, returning the data of the current page and the total count.
func (r *Repo) ListDicts(ctx context.Context, q dbx.Querier, f DictFilter) ([]model.Dict, int64, error) {
	where := " WHERE tenant_id = ?"
	args := []any{f.TenantID}
	if f.DictCode != "" {
		where += " AND dict_code LIKE ?"
		args = append(args, like(f.DictCode))
	}
	if f.DictName != "" {
		where += " AND dict_name LIKE ?"
		args = append(args, like(f.DictName))
	}

	var total int64
	if err := r.pick(q).QueryRowContext(ctx, "SELECT COUNT(*) FROM sys_dict"+where, args...).Scan(&total); err != nil {
		return nil, 0, wrapErr(err)
	}
	if total == 0 {
		return nil, 0, nil
	}

	pageArgs := append(append([]any{}, args...), f.Limit, f.Offset)
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT "+dictColumns+" FROM sys_dict"+where+" ORDER BY id DESC LIMIT ? OFFSET ?", pageArgs...)
	if err != nil {
		return nil, 0, wrapErr(err)
	}
	defer func() { _ = rows.Close() }()

	list := make([]model.Dict, 0, f.Limit)
	for rows.Next() {
		var d model.Dict
		if err := rows.Scan(&d.ID, &d.TenantID, &d.DictCode, &d.DictName, &d.CreateTime); err != nil {
			return nil, 0, wrapErr(err)
		}
		list = append(list, d)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, wrapErr(err)
	}
	return list, total, nil
}

// UpdateDictName 修改字典名称，未命中行返回 ErrNotFound。 | UpdateDictName modifies the dictionary name, returns ErrNotFound if the entry is not found.
func (r *Repo) UpdateDictName(ctx context.Context, q dbx.Querier, tenantID, id int64, name string) error {
	res, err := r.pick(q).ExecContext(ctx,
		"UPDATE sys_dict SET dict_name = ? WHERE tenant_id = ? AND id = ?", name, tenantID, id)
	if err != nil {
		return wrapErr(err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return wrapErr(err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteDict 删除字典。 | DeleteDict Delete dictionary.
func (r *Repo) DeleteDict(ctx context.Context, q dbx.Querier, tenantID, id int64) error {
	res, err := r.pick(q).ExecContext(ctx,
		"DELETE FROM sys_dict WHERE tenant_id = ? AND id = ?", tenantID, id)
	if err != nil {
		return wrapErr(err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return wrapErr(err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteItemsByCode 删除某字典下的全部条目，供字典级联删除使用。 | DeleteItemsByCode deletes all entries under a certain dictionary, used for dictionary cascading deletion.
func (r *Repo) DeleteItemsByCode(ctx context.Context, q dbx.Querier, tenantID int64, code string) error {
	_, err := r.pick(q).ExecContext(ctx,
		"DELETE FROM sys_dict_item WHERE tenant_id = ? AND dict_code = ?", tenantID, code)
	return wrapErr(err)
}

// CreateItem 新建字典项。 | CreateItem Create a new dictionary entry.
func (r *Repo) CreateItem(ctx context.Context, q dbx.Querier, item *model.DictItem) error {
	if item.ID == 0 {
		id, err := nextID()
		if err != nil {
			return err
		}
		item.ID = id
	}
	_, err := r.pick(q).ExecContext(ctx,
		"INSERT INTO sys_dict_item (id, tenant_id, dict_code, item_value, item_label, sort_no, status) VALUES (?, ?, ?, ?, ?, ?, ?)",
		item.ID, item.TenantID, item.DictCode, item.ItemValue, item.ItemLabel, item.SortNo, item.Status)
	return wrapErr(err)
}

// GetItemByID 按主键查询字典项。 | GetItemByID queries dictionary items by primary key.
func (r *Repo) GetItemByID(ctx context.Context, q dbx.Querier, tenantID, id int64) (*model.DictItem, error) {
	row := r.pick(q).QueryRowContext(ctx,
		"SELECT "+itemColumns+" FROM sys_dict_item WHERE tenant_id = ? AND id = ?", tenantID, id)
	var item model.DictItem
	if err := row.Scan(&item.ID, &item.TenantID, &item.DictCode, &item.ItemValue,
		&item.ItemLabel, &item.SortNo, &item.Status); err != nil {
		return nil, wrapErr(err)
	}
	return &item, nil
}

// ListItems 按字典编码查询条目，按 sort_no、id 升序。 | ListItems query entries by dictionary code, in ascending order of sort_no and id.
func (r *Repo) ListItems(ctx context.Context, q dbx.Querier, f ItemFilter) ([]model.DictItem, error) {
	query := "SELECT " + itemColumns + " FROM sys_dict_item WHERE tenant_id = ? AND dict_code = ?"
	if !f.IncludeDisabled {
		query += " AND status = 1"
	}
	query += " ORDER BY sort_no ASC, id ASC"
	rows, err := r.pick(q).QueryContext(ctx, query, f.TenantID, f.DictCode)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer func() { _ = rows.Close() }()

	list := make([]model.DictItem, 0, 16)
	for rows.Next() {
		var item model.DictItem
		if err := rows.Scan(&item.ID, &item.TenantID, &item.DictCode, &item.ItemValue,
			&item.ItemLabel, &item.SortNo, &item.Status); err != nil {
			return nil, wrapErr(err)
		}
		list = append(list, item)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapErr(err)
	}
	return list, nil
}

// ListItemsByCodes 批量查询多个字典的条目，返回按 dict_code 聚合的结果。 | ListItemsByCodes batches query entries from multiple dictionaries and returns results aggregated by dict_code.
// 单条 SQL 使用 IN 查询，避免批量接口产生 N 次往返。 | Use a single SQL statement with an IN query to avoid N round trips caused by batch interfaces.
func (r *Repo) ListItemsByCodes(ctx context.Context, q dbx.Querier, tenantID int64, codes []string, includeDisabled bool) (map[string][]model.DictItem, error) {
	result := make(map[string][]model.DictItem, len(codes))
	if len(codes) == 0 {
		return result, nil
	}
	query := "SELECT " + itemColumns + " FROM sys_dict_item WHERE tenant_id = ? AND dict_code IN (" +
		placeholders(len(codes)) + ")"
	if !includeDisabled {
		query += " AND status = 1"
	}
	query += " ORDER BY dict_code ASC, sort_no ASC, id ASC"

	args := appendStrings([]any{tenantID}, codes)
	rows, err := r.pick(q).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var item model.DictItem
		if err := rows.Scan(&item.ID, &item.TenantID, &item.DictCode, &item.ItemValue,
			&item.ItemLabel, &item.SortNo, &item.Status); err != nil {
			return nil, wrapErr(err)
		}
		result[item.DictCode] = append(result[item.DictCode], item)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapErr(err)
	}
	return result, nil
}

// UpdateItem 更新字典项的标签、排序与状态，未命中行返回 ErrNotFound。 | UpdateItem updates the label, order, and status of a dictionary entry, and returns ErrNotFound if the entry is not found.
func (r *Repo) UpdateItem(ctx context.Context, q dbx.Querier, item *model.DictItem) error {
	res, err := r.pick(q).ExecContext(ctx,
		"UPDATE sys_dict_item SET item_label = ?, sort_no = ?, status = ? WHERE tenant_id = ? AND id = ?",
		item.ItemLabel, item.SortNo, item.Status, item.TenantID, item.ID)
	if err != nil {
		return wrapErr(err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return wrapErr(err)
	}
	if affected == 0 {
		// 值未变化时 RowsAffected 也可能为 0，用一次存在性查询区分“未变化”与“不存在”。 | When the value has not changed, RowsAffected may also be 0, so use an existence check once to distinguish between 'no change' and 'does not exist'.
		if _, err := r.GetItemByID(ctx, q, item.TenantID, item.ID); err != nil {
			if errors.Is(err, ErrNotFound) {
				return ErrNotFound
			}
			return err
		}
	}
	return nil
}

// DeleteItem 删除字典项，未命中行返回 ErrNotFound。 | DeleteItem deletes a dictionary entry, and returns ErrNotFound if the entry is not found.
func (r *Repo) DeleteItem(ctx context.Context, q dbx.Querier, tenantID, id int64) error {
	res, err := r.pick(q).ExecContext(ctx,
		"DELETE FROM sys_dict_item WHERE tenant_id = ? AND id = ?", tenantID, id)
	if err != nil {
		return wrapErr(err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return wrapErr(err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// scanDict 扫描单行字典记录。 | scanDict scans single-line dictionary records.
func scanDict(row rowScanner) (*model.Dict, error) {
	var d model.Dict
	if err := row.Scan(&d.ID, &d.TenantID, &d.DictCode, &d.DictName, &d.CreateTime); err != nil {
		return nil, wrapErr(err)
	}
	return &d, nil
}

// rowScanner 抽取 *sql.Row 的扫描方法。 | rowScanner extracts the scanning method of *sql.Row.
type rowScanner interface {
	Scan(dest ...any) error
}
