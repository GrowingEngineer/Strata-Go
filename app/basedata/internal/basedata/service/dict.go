package service

import (
	"context"
	"strings"
	"unicode/utf8"

	"strata/app/basedata/internal/basedata/model"
	"strata/app/basedata/internal/basedata/repo"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
)

// 字典相关长度与批量上限。 | Dictionary-related length and batch limits.
const (
	maxDictCodeLen  = 64
	maxDictNameLen  = 64
	maxItemValueLen = 64
	maxItemLabelLen = 128
	maxBatchCodes   = 50
)

// CreateDictInput 是新建字典入参。 | CreateDictInput is the input parameter for creating a new dictionary.
type CreateDictInput struct {
	DictCode string `json:"dict_code"`
	DictName string `json:"dict_name"`
}

// UpdateDictInput 是修改字典入参。 | UpdateDictInput is the input parameter for modifying the dictionary.
type UpdateDictInput struct {
	DictName string `json:"dict_name"`
}

// DictListFilter 是字典列表过滤条件。 | DictListFilter is a dictionary list filter condition.
type DictListFilter struct {
	DictCode string
	DictName string
}

// CreateItemInput 是新建字典项入参。 | CreateItemInput is the input parameter for creating a new dictionary entry.
type CreateItemInput struct {
	ItemValue string `json:"item_value"`
	ItemLabel string `json:"item_label"`
	SortNo    int    `json:"sort_no"`
	Status    *int8  `json:"status"`
}

// UpdateItemInput 是更新字典项入参，字段为 nil 表示不修改。 | UpdateItemInput is the input parameter for updating a dictionary item; a field being nil means it will not be modified.
type UpdateItemInput struct {
	ItemLabel *string `json:"item_label"`
	SortNo    *int    `json:"sort_no"`
	Status    *int8   `json:"status"`
}

// CreateDict 新建数据字典，编码在同一租户内唯一。 | CreateDict Create a new data dictionary, with a code unique within the same tenant.
func (s *Service) CreateDict(ctx context.Context, c *authx.Claims, in CreateDictInput) (*model.Dict, error) {
	tenantID, err := tenantOf(c)
	if err != nil {
		return nil, err
	}
	code := strings.TrimSpace(in.DictCode)
	name := strings.TrimSpace(in.DictName)
	if code == "" || utf8.RuneCountInString(code) > maxDictCodeLen {
		return nil, invalid("dictionary code is required and must not exceed 64 characters")
	}
	if name == "" || utf8.RuneCountInString(name) > maxDictNameLen {
		return nil, invalid("dictionary name is required and must not exceed 64 characters")
	}

	d := &model.Dict{
		TenantID:   tenantID,
		DictCode:   code,
		DictName:   name,
		CreateTime: s.now(),
	}
	if err := s.repo.CreateDict(ctx, nil, d); err != nil {
		return nil, mapRepoErr(err, "", "Dictionary code "+code+" already exists")
	}
	return d, nil
}

// ListDicts 分页查询字典，支持编码与名称模糊过滤。 | ListDicts paginates dictionary queries and supports fuzzy filtering by code and name.
func (s *Service) ListDicts(ctx context.Context, c *authx.Claims, f DictListFilter, page dbx.PageReq) (*dbx.PageResp[model.Dict], error) {
	tenantID, err := tenantOf(c)
	if err != nil {
		return nil, err
	}
	page = page.Normalize()
	list, total, err := s.repo.ListDicts(ctx, nil, repo.DictFilter{
		TenantID: tenantID,
		DictCode: strings.TrimSpace(f.DictCode),
		DictName: strings.TrimSpace(f.DictName),
		Offset:   page.Offset(),
		Limit:    page.Limit(),
	})
	if err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	resp := dbx.NewPageResp(list, total, page)
	return &resp, nil
}

// UpdateDict 修改字典名称。 | UpdateDict modifies the dictionary name.
func (s *Service) UpdateDict(ctx context.Context, c *authx.Claims, id int64, in UpdateDictInput) (*model.Dict, error) {
	tenantID, err := tenantOf(c)
	if err != nil {
		return nil, err
	}
	if id <= 0 {
		return nil, invalid("invalid dictionary ID")
	}
	name := strings.TrimSpace(in.DictName)
	if name == "" || utf8.RuneCountInString(name) > maxDictNameLen {
		return nil, invalid("dictionary name is required and must not exceed 64 characters")
	}
	if err := s.repo.UpdateDictName(ctx, nil, tenantID, id, name); err != nil {
		return nil, mapRepoErr(err, "dictionary does not exist", "")
	}
	dict, err := s.repo.GetDictByID(ctx, nil, tenantID, id)
	if err != nil {
		return nil, mapRepoErr(err, "dictionary does not exist", "")
	}
	return dict, nil
}

// DeleteDict 删除字典，并在同一事务内级联删除其全部条目。 | DeleteDict deletes a dictionary and cascades to delete all its entries within the same transaction.
func (s *Service) DeleteDict(ctx context.Context, c *authx.Claims, id int64) error {
	tenantID, err := tenantOf(c)
	if err != nil {
		return err
	}
	if id <= 0 {
		return invalid("invalid dictionary ID")
	}
	txErr := s.repo.WithTx(ctx, func(ctx context.Context, q dbx.Querier) error {
		dict, err := s.repo.GetDictByID(ctx, q, tenantID, id)
		if err != nil {
			return err
		}
		if err := s.repo.DeleteItemsByCode(ctx, q, tenantID, dict.DictCode); err != nil {
			return err
		}
		return s.repo.DeleteDict(ctx, q, tenantID, id)
	})
	if txErr != nil {
		return mapRepoErr(txErr, "dictionary does not exist", "")
	}
	return nil
}

// ListDictItems 查询字典条目；默认只返回启用项，命中停用项时可用 includeDisabled 全量返回。 | ListDictItems Query dictionary items; by default, only enabled items are returned. When disabled items are hit, includeDisabled can be used to return all items.
func (s *Service) ListDictItems(ctx context.Context, c *authx.Claims, code string, includeDisabled bool) ([]model.DictItem, error) {
	tenantID, err := tenantOf(c)
	if err != nil {
		return nil, err
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, invalid("dictionary code cannot be empty")
	}
	if _, err := s.repo.GetDictByCode(ctx, nil, tenantID, code); err != nil {
		return nil, mapRepoErr(err, "Dictionary "+code+" does not exist", "")
	}
	list, err := s.repo.ListItems(ctx, nil, repo.ItemFilter{
		TenantID:        tenantID,
		DictCode:        code,
		IncludeDisabled: includeDisabled,
	})
	if err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	return list, nil
}

// BatchDictItems 批量查询多个字典的条目，返回 dict_code 到条目列表的映射。 | BatchDictItems batch queries entries of multiple dictionaries and returns a mapping from dict_code to the list of entries.
// 未命中的编码返回空数组，便于前端统一渲染。 | Missed codes return an empty array, making it easier for the front end to render uniformly.
func (s *Service) BatchDictItems(ctx context.Context, c *authx.Claims, codes []string, includeDisabled bool) (map[string][]model.DictItem, error) {
	tenantID, err := tenantOf(c)
	if err != nil {
		return nil, err
	}
	normalized := make([]string, 0, len(codes))
	seen := make(map[string]struct{}, len(codes))
	for _, raw := range codes {
		code := strings.TrimSpace(raw)
		if code == "" {
			continue
		}
		if _, ok := seen[code]; ok {
			continue
		}
		seen[code] = struct{}{}
		normalized = append(normalized, code)
	}
	if len(normalized) == 0 {
		return nil, invalid("codes cannot be empty")
	}
	if len(normalized) > maxBatchCodes {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "codes supports at most %d dictionary codes", maxBatchCodes)
	}

	grouped, err := s.repo.ListItemsByCodes(ctx, nil, tenantID, normalized, includeDisabled)
	if err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	result := make(map[string][]model.DictItem, len(normalized))
	for _, code := range normalized {
		if items, ok := grouped[code]; ok {
			result[code] = items
			continue
		}
		result[code] = []model.DictItem{}
	}
	return result, nil
}

// CreateDictItem 在指定字典下新增条目。 | CreateDictItem adds a new entry under the specified dictionary.
func (s *Service) CreateDictItem(ctx context.Context, c *authx.Claims, code string, in CreateItemInput) (*model.DictItem, error) {
	tenantID, err := tenantOf(c)
	if err != nil {
		return nil, err
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, invalid("dictionary code cannot be empty")
	}
	value := strings.TrimSpace(in.ItemValue)
	label := strings.TrimSpace(in.ItemLabel)
	if value == "" || utf8.RuneCountInString(value) > maxItemValueLen {
		return nil, invalid("item value is required and must not exceed 64 characters")
	}
	if label == "" || utf8.RuneCountInString(label) > maxItemLabelLen {
		return nil, invalid("item name is required and must not exceed 128 characters")
	}
	if in.SortNo < 0 {
		return nil, invalid("sort order cannot be negative")
	}
	status := model.ItemStatusEnabled
	if in.Status != nil {
		if *in.Status != model.ItemStatusEnabled && *in.Status != model.ItemStatusDisabled {
			return nil, invalid("status can only be 0 (disabled) or 1 (enabled)")
		}
		status = *in.Status
	}
	if _, err := s.repo.GetDictByCode(ctx, nil, tenantID, code); err != nil {
		return nil, mapRepoErr(err, "Dictionary "+code+" does not exist", "")
	}

	item := &model.DictItem{
		TenantID:  tenantID,
		DictCode:  code,
		ItemValue: value,
		ItemLabel: label,
		SortNo:    in.SortNo,
		Status:    status,
	}
	if err := s.repo.CreateItem(ctx, nil, item); err != nil {
		return nil, mapRepoErr(err, "", "Item value "+value+" already exists in the same dictionary")
	}
	return item, nil
}

// UpdateDictItem 更新条目名称、排序与状态。 | UpdateDictItem Update item name, order, and status.
func (s *Service) UpdateDictItem(ctx context.Context, c *authx.Claims, id int64, in UpdateItemInput) (*model.DictItem, error) {
	tenantID, err := tenantOf(c)
	if err != nil {
		return nil, err
	}
	if id <= 0 {
		return nil, invalid("invalid dictionary item ID")
	}
	item, err := s.repo.GetItemByID(ctx, nil, tenantID, id)
	if err != nil {
		return nil, mapRepoErr(err, "dictionary item does not exist", "")
	}
	if in.ItemLabel != nil {
		label := strings.TrimSpace(*in.ItemLabel)
		if label == "" || utf8.RuneCountInString(label) > maxItemLabelLen {
			return nil, invalid("item name is required and must not exceed 128 characters")
		}
		item.ItemLabel = label
	}
	if in.SortNo != nil {
		if *in.SortNo < 0 {
			return nil, invalid("sort order cannot be negative")
		}
		item.SortNo = *in.SortNo
	}
	if in.Status != nil {
		if *in.Status != model.ItemStatusEnabled && *in.Status != model.ItemStatusDisabled {
			return nil, invalid("status can only be 0 (disabled) or 1 (enabled)")
		}
		item.Status = *in.Status
	}
	if err := s.repo.UpdateItem(ctx, nil, item); err != nil {
		return nil, mapRepoErr(err, "dictionary item does not exist", "")
	}
	return item, nil
}

// DeleteDictItem 删除条目。 | DeleteDictItem Delete entry.
func (s *Service) DeleteDictItem(ctx context.Context, c *authx.Claims, id int64) error {
	tenantID, err := tenantOf(c)
	if err != nil {
		return err
	}
	if id <= 0 {
		return invalid("invalid dictionary item ID")
	}
	return mapRepoErr(s.repo.DeleteItem(ctx, nil, tenantID, id), "dictionary item does not exist", "")
}
