package service

import (
	"context"
	"sort"
	"strings"

	"strata/app/finance/internal/finance/model"
	"strata/pkg/errcode"
	"strata/pkg/idgen"
)

// AccountNode 是科目树的节点。 | AccountNode is a node in the account tree.
type AccountNode struct {
	ID        int64          `json:"id"`
	Code      string         `json:"code"`
	Name      string         `json:"name"`
	ParentID  int64          `json:"parent_id"`
	Level     int            `json:"level"`
	Direction string         `json:"direction"`
	IsLeaf    bool           `json:"is_leaf"`
	Status    int            `json:"status"`
	Children  []*AccountNode `json:"children"`
}

// CreateAccountInput 是新建科目入参。 | CreateAccountInput is the input parameter for creating a new account.
type CreateAccountInput struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	ParentID  int64  `json:"parent_id"`
	Direction string `json:"direction"`
	IsLeaf    *bool  `json:"is_leaf"`
	Status    *int   `json:"status"`
}

// UpdateAccountInput 是修改科目入参，字段为零值时表示不修改。 | UpdateAccountInput modifies the account parameters; if the field is zero, it means no modification is made.
type UpdateAccountInput struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	ParentID  *int64 `json:"parent_id"`
	Direction string `json:"direction"`
	IsLeaf    *bool  `json:"is_leaf"`
	Status    *int   `json:"status"`
}

// AccountTree 返回科目树。is_leaf 以数据库值为准，供凭证校验使用。 | AccountTree returns the account tree. is_leaf is based on the database value, used for voucher validation.
func (s *Service) AccountTree(ctx context.Context, id *Identity) ([]*AccountNode, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	accounts, err := s.repo.ListAccounts(ctx, id.TenantID)
	if err != nil {
		return nil, err
	}
	nodes := make(map[int64]*AccountNode, len(accounts))
	for _, a := range accounts {
		nodes[a.ID] = &AccountNode{
			ID:        a.ID,
			Code:      a.Code,
			Name:      a.Name,
			ParentID:  a.ParentID,
			Level:     a.Level,
			Direction: a.Direction,
			IsLeaf:    a.IsLeaf,
			Status:    a.Status,
			Children:  make([]*AccountNode, 0),
		}
	}
	roots := make([]*AccountNode, 0)
	for _, a := range accounts {
		n := nodes[a.ID]
		if a.ParentID != 0 {
			if p, ok := nodes[a.ParentID]; ok {
				p.Children = append(p.Children, n)
				continue
			}
		}
		roots = append(roots, n)
	}
	sortAccounts(roots)
	return roots, nil
}

// sortAccounts 递归按编码排序，保证输出稳定。 | sortAccounts recursively sorts by code to ensure stable output.
func sortAccounts(list []*AccountNode) {
	sort.Slice(list, func(i, j int) bool { return list[i].Code < list[j].Code })
	for _, n := range list {
		sortAccounts(n.Children)
	}
}

// CreateAccount 新建科目。code 同租户唯一，冲突返回 40901。 | CreateAccount to create a new subject. The code is unique within the same tenant; a conflict returns 40901.
func (s *Service) CreateAccount(ctx context.Context, id *Identity, in CreateAccountInput) (*model.Account, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	code := strings.TrimSpace(in.Code)
	name := strings.TrimSpace(in.Name)
	if code == "" {
		return nil, errcode.New(errcode.CodeInvalidArgument, "subject code cannot be empty")
	}
	if name == "" {
		return nil, errcode.New(errcode.CodeInvalidArgument, "subject name cannot be empty")
	}
	direction := strings.ToUpper(strings.TrimSpace(in.Direction))
	if direction == "" {
		direction = model.DirectionDebit
	}
	if direction != model.DirectionDebit && direction != model.DirectionCredit {
		return nil, errcode.New(errcode.CodeInvalidArgument, "subject direction can only be DEBIT or CREDIT")
	}
	level := 1
	if in.ParentID > 0 {
		parent, err := s.repo.GetAccount(ctx, id.TenantID, in.ParentID)
		if err != nil {
			return nil, errcode.New(errcode.CodeInvalidArgument, "parent subject does not exist").WithCause(err)
		}
		level = parent.Level + 1
	}
	isLeaf := true
	if in.IsLeaf != nil {
		isLeaf = *in.IsLeaf
	}
	status := model.AccountEnabled
	if in.Status != nil {
		status = *in.Status
	}
	newID, err := idgen.NextID()
	if err != nil {
		return nil, errcode.New(errcode.CodeInternal, "failed to generate subject primary key").WithCause(err)
	}
	acc := &model.Account{
		ID:        newID,
		TenantID:  id.TenantID,
		Code:      code,
		Name:      name,
		ParentID:  in.ParentID,
		Level:     level,
		Direction: direction,
		IsLeaf:    isLeaf,
		Status:    status,
	}
	if err := s.repo.CreateAccount(ctx, acc); err != nil {
		return nil, err
	}
	// 新增子科目后，上级科目不再是叶子节点。 | After adding a sub-account, the parent account is no longer a leaf node.
	if acc.ParentID > 0 {
		if err := s.repo.SetAccountLeaf(ctx, id.TenantID, acc.ParentID, false); err != nil {
			return nil, err
		}
	}
	return acc, nil
}

// UpdateAccount 修改科目。 | UpdateAccount modifies accounts.
//
// 校验规则： | Validation Rules:
//  1. code 同租户唯一，冲突返回 40901； | 1. code must be unique within the same tenant; if there is a conflict, return 40901;
//  2. 有子科目的科目禁止改为叶子（is_leaf=1）； | 2. Subjects with sub-subjects must not be changed to leaves (is_leaf=1);
//  3. 已被凭证分录引用的科目禁止改为叶子（否则新凭证将无法记账）； | 3. Accounts that have been referenced by voucher entries are prohibited from being changed to leaf nodes (otherwise new vouchers cannot be posted);
//  4. 调整上级科目时禁止形成环（不能指向自己或自己的后代）。 | 4. Adjusting a parent account is prohibited from forming a loop (cannot point to itself or its own descendants).
func (s *Service) UpdateAccount(ctx context.Context, id *Identity, accountID int64, in UpdateAccountInput) (*model.Account, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	acc, err := s.repo.GetAccount(ctx, id.TenantID, accountID)
	if err != nil {
		return nil, err
	}
	if code := strings.TrimSpace(in.Code); code != "" && code != acc.Code {
		if _, err := s.repo.GetAccountByCode(ctx, id.TenantID, code); err == nil {
			return nil, errcode.Newf(errcode.CodeConflict, "subject code already exists: %v", code)
		}
		acc.Code = code
	}
	if name := strings.TrimSpace(in.Name); name != "" {
		acc.Name = name
	}
	if d := strings.ToUpper(strings.TrimSpace(in.Direction)); d != "" {
		if d != model.DirectionDebit && d != model.DirectionCredit {
			return nil, errcode.New(errcode.CodeInvalidArgument, "subject direction can only be DEBIT or CREDIT")
		}
		acc.Direction = d
	}
	if in.Status != nil {
		if *in.Status != model.AccountEnabled && *in.Status != model.AccountDisabled {
			return nil, errcode.New(errcode.CodeInvalidArgument, "subject status can only be 0 (disabled) or 1 (enabled)")
		}
		acc.Status = *in.Status
	}
	if in.ParentID != nil {
		if err := s.checkAccountCycle(ctx, id.TenantID, acc.ID, *in.ParentID); err != nil {
			return nil, err
		}
		if *in.ParentID > 0 {
			parent, err := s.repo.GetAccount(ctx, id.TenantID, *in.ParentID)
			if err != nil {
				return nil, errcode.New(errcode.CodeInvalidArgument, "parent subject does not exist").WithCause(err)
			}
			acc.ParentID = parent.ID
			acc.Level = parent.Level + 1
		} else {
			acc.ParentID = 0
			acc.Level = 1
		}
	}
	if in.IsLeaf != nil {
		if *in.IsLeaf {
			if err := s.ensureLeafAllowed(ctx, id.TenantID, acc); err != nil {
				return nil, err
			}
		}
		acc.IsLeaf = *in.IsLeaf
	}
	if err := s.repo.UpdateAccount(ctx, acc); err != nil {
		return nil, err
	}
	return acc, nil
}

// ensureLeafAllowed 校验科目是否允许标记为叶子。 | ensureLeafAllowed Checks whether the subject is allowed to be marked as a leaf.
func (s *Service) ensureLeafAllowed(ctx context.Context, tenantID int64, acc *model.Account) error {
	children, err := s.repo.CountChildren(ctx, tenantID, acc.ID)
	if err != nil {
		return err
	}
	if children > 0 {
		return errcode.New(errcode.CodeConflict, "subject has child subjects and cannot be changed to a leaf subject")
	}
	referenced, err := s.repo.AccountReferenced(ctx, tenantID, acc.Code)
	if err != nil {
		return err
	}
	if referenced {
		return errcode.New(errcode.CodeConflict, "subject is referenced by vouchers and cannot be changed to a leaf subject")
	}
	return nil
}

// checkAccountCycle 校验把 id 挂到 parentID 下是否形成环。 | checkAccountCycle checks whether attaching the id under parentID forms a loop.
func (s *Service) checkAccountCycle(ctx context.Context, tenantID, id, parentID int64) error {
	if parentID == 0 {
		return nil
	}
	if parentID == id {
		return errcode.New(errcode.CodeInvalidArgument, "parent subject cannot be itself")
	}
	seen := map[int64]struct{}{id: {}}
	cursor := parentID
	for cursor > 0 {
		if _, ok := seen[cursor]; ok {
			return errcode.New(errcode.CodeInvalidArgument, "subject hierarchy cannot contain cycles")
		}
		seen[cursor] = struct{}{}
		parent, err := s.repo.GetAccount(ctx, tenantID, cursor)
		if err != nil {
			return errcode.New(errcode.CodeInvalidArgument, "parent subject does not exist").WithCause(err)
		}
		cursor = parent.ParentID
	}
	return nil
}
