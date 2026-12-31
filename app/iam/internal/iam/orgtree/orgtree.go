// Package orgtree 负责组织树的结构维护：路径(path)/层级(level) 与闭包表(iam_org_closure) 的同步， | Package orgtree is responsible for maintaining the structure of the organization tree: synchronization of paths/path, levels/level, and closure table (iam_org_closure).
// 以及树形组装与子树查询。闭包表始终包含自身（depth=0），保证「含自身」的子树语义。 | Also includes tree assembly and subtree queries. The closure table always includes itself (depth=0) to ensure the 'including itself' subtree semantics.
package orgtree

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"platform/app/iam/internal/iam/model"
	"platform/app/iam/internal/iam/repo"
	"platform/pkg/dbx"
)

// 组织树相关错误。 | Organization tree related error.
var (
	ErrOrgNotFound      = errors.New("iam: 组织不存在")
	ErrParentNotFound   = errors.New("iam: 上级组织不存在")
	ErrHasChildren      = errors.New("iam: 存在下级组织，不能删除")
	ErrMoveIntoSubtree  = errors.New("iam: 不能移动到自身或自身的下级组织")
	ErrRootOrgImmutable = errors.New("iam: 根组织不允许移动")
	ErrInvalidParent    = errors.New("iam: 上级组织参数非法")
)

// Descendant 是子树中的一个节点及其相对深度。 | Descendant is a node in the subtree and its relative depth.
type Descendant struct {
	Org   *model.Org
	Depth int
}

// Store 是组织树所需的仓储能力。 | Store is the storage capability required by the organizational tree.
type Store interface {
	GetOrg(ctx context.Context, q dbx.Querier, tenantID, id int64) (*model.Org, error)
	InsertOrg(ctx context.Context, q dbx.Querier, org *model.Org) error
	UpdateOrg(ctx context.Context, q dbx.Querier, org *model.Org) error
	UpdateOrgPath(ctx context.Context, q dbx.Querier, tenantID, id int64, path string, level int) error
	SoftDeleteOrg(ctx context.Context, q dbx.Querier, tenantID, id int64) error
	ListOrgs(ctx context.Context, q dbx.Querier, tenantID int64) ([]model.Org, error)
	CountChildren(ctx context.Context, q dbx.Querier, tenantID, parentID int64) (int64, error)

	InsertClosure(ctx context.Context, q dbx.Querier, ancestorID, descendantID int64, depth int) error
	DeleteClosure(ctx context.Context, q dbx.Querier, ancestorID int64, descendantIDs []int64) error
	DeleteClosureByOrg(ctx context.Context, q dbx.Querier, orgID int64) error
	ListAncestors(ctx context.Context, q dbx.Querier, orgID int64) ([]model.Closure, error)
	ListSubtreeDepths(ctx context.Context, q dbx.Querier, rootID int64) (map[int64]int, error)
}

// TxRunner 提供事务执行能力（由 repo.Repo 实现）。 | TxRunner provides transaction execution capability (implemented by repo.Repo).
type TxRunner interface {
	WithTx(ctx context.Context, fn dbx.TxFunc) error
}

// Tree 组织树服务。 | Tree organization tree service.
type Tree struct {
	store Store
	tx    TxRunner
}

// New 创建组织树服务。 | New creates the organization tree service.
func New(store Store, tx TxRunner) *Tree { return &Tree{store: store, tx: tx} }

// withRepo 在事务内执行闭包维护，无事务能力时退化为直连执行。 | withRepo executes the closure within a transaction for maintenance, and falls back to direct execution when there is no transaction capability.
func (t *Tree) withRepo(ctx context.Context, fn func(q dbx.Querier) error) error {
	if t.tx == nil {
		return fn(nil)
	}
	return t.tx.WithTx(ctx, func(_ context.Context, tx *sql.Tx) error {
		return fn(tx)
	})
}

// CreateInput 是创建组织所需字段。 | CreateInput is the required field for creating an organization.
type CreateInput struct {
	TenantID     int64
	ParentID     int64
	Code         string
	Name         string
	OrgType      string
	LeaderUserID *int64
	CostCenter   *string
	SortNo       int
	Status       int8
	CreatedBy    *int64
}

// Build 组织树，返回根节点集合。 | Build the organization tree and return the collection of root nodes.
func (t *Tree) Build(ctx context.Context, tenantID int64) ([]*model.Node, error) {
	orgs, err := t.store.ListOrgs(ctx, nil, tenantID)
	if err != nil {
		return nil, err
	}
	nodes := make(map[int64]*model.Node, len(orgs))
	for i := range orgs {
		org := orgs[i]
		nodes[org.ID] = &model.Node{Org: &org}
	}
	roots := make([]*model.Node, 0, 4)
	for i := range orgs {
		node := nodes[orgs[i].ID]
		parent, ok := nodes[orgs[i].ParentID]
		if orgs[i].ParentID == 0 || !ok {
			roots = append(roots, node)
			continue
		}
		parent.Children = append(parent.Children, node)
	}
	sortNodes(roots)
	return roots, nil
}

// Create 创建组织节点，同步写入路径、层级与闭包关系。 | Create creates an organization node and synchronously writes path, hierarchy, and closure relationships.
func (t *Tree) Create(ctx context.Context, in CreateInput) (*model.Org, error) {
	if strings.TrimSpace(in.Code) == "" {
		return nil, fmt.Errorf("iam: 组织编码不能为空")
	}
	if strings.TrimSpace(in.Name) == "" {
		return nil, fmt.Errorf("iam: 组织名称不能为空")
	}
	org := &model.Org{
		TenantID:     in.TenantID,
		ParentID:     in.ParentID,
		Code:         strings.TrimSpace(in.Code),
		Name:         strings.TrimSpace(in.Name),
		OrgType:      in.OrgType,
		LeaderUserID: in.LeaderUserID,
		CostCenter:   in.CostCenter,
		SortNo:       in.SortNo,
		Status:       in.Status,
		CreatedBy:    in.CreatedBy,
	}
	if in.Status == 0 {
		org.Status = 1
	}
	if in.OrgType == "" {
		org.OrgType = "dept"
	}

	var ancestors []model.Closure
	if in.ParentID == 0 {
		org.Path = "/"
		org.Level = 1
	} else {
		parent, err := t.store.GetOrg(ctx, nil, in.TenantID, in.ParentID)
		if err != nil {
			if errors.Is(err, repo.ErrNotFound) {
				return nil, ErrParentNotFound
			}
			return nil, err
		}
		if parent == nil {
			return nil, ErrParentNotFound
		}
		org.Path = parent.Path + strconv.FormatInt(parent.ID, 10) + "/"
		org.Level = parent.Level + 1
		ancestors, err = t.store.ListAncestors(ctx, nil, parent.ID)
		if err != nil {
			return nil, err
		}
	}

	var created *model.Org
	err := t.withRepo(ctx, func(q dbx.Querier) error {
		if err := t.store.InsertOrg(ctx, q, org); err != nil {
			return err
		}
		// 闭包表：自身 depth=0 | Closure table: self depth=0
		if err := t.store.InsertClosure(ctx, q, org.ID, org.ID, 0); err != nil {
			return err
		}
		for _, ancestor := range ancestors {
			if err := t.store.InsertClosure(ctx, q, ancestor.AncestorID, org.ID, ancestor.Depth+1); err != nil {
				return err
			}
		}
		created = org
		return nil
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

// Update 更新组织基础信息（名称、类型、负责人、排序、状态）。 | Update updates an organization's basic information (name, type, leader, order, status).
func (t *Tree) Update(ctx context.Context, org *model.Org) error {
	return t.store.UpdateOrg(ctx, nil, org)
}

// Move 把组织（连同子树）挂到新上级下，重建闭包关系并重写子树路径。 | Move the organization (along with its subtree) under a new superior, rebuild the closure relationships, and rewrite the subtree paths.
func (t *Tree) Move(ctx context.Context, tenantID, orgID, newParentID int64) error {
	org, err := t.store.GetOrg(ctx, nil, tenantID, orgID)
	if err != nil {
		return err
	}
	if org.ParentID == 0 {
		return ErrRootOrgImmutable
	}
	if newParentID == 0 {
		return ErrInvalidParent
	}
	depths, err := t.store.ListSubtreeDepths(ctx, nil, orgID)
	if err != nil {
		return err
	}
	if _, ok := depths[newParentID]; ok {
		return ErrMoveIntoSubtree
	}
	newParent, err := t.store.GetOrg(ctx, nil, tenantID, newParentID)
	if err != nil {
		return err
	}

	oldAncestors, err := t.store.ListAncestors(ctx, nil, orgID)
	if err != nil {
		return err
	}
	newAncestors, err := t.store.ListAncestors(ctx, nil, newParent.ID)
	if err != nil {
		return err
	}

	subtreeIDs := make([]int64, 0, len(depths))
	for id := range depths {
		subtreeIDs = append(subtreeIDs, id)
	}

	oldPrefix := org.Path + strconv.FormatInt(org.ID, 10) + "/"
	newPath := newParent.Path + strconv.FormatInt(newParent.ID, 10) + "/"
	newLevel := newParent.Level + 1

	return t.withRepo(ctx, func(q dbx.Querier) error {
		// 断开旧祖先（子树之外）与子树的闭包关系 | Disconnects the closure relationships between old ancestors (outside the subtree) and the subtree.
		for _, ancestor := range oldAncestors {
			if _, inSubtree := depths[ancestor.AncestorID]; inSubtree {
				continue
			}
			if err := t.store.DeleteClosure(ctx, q, ancestor.AncestorID, subtreeIDs); err != nil {
				return err
			}
		}
		// 建立新祖先与子树的闭包关系 | Establish a closure relationship between new ancestors and subtrees
		for _, ancestor := range newAncestors {
			for descendantID, relative := range depths {
				if err := t.store.InsertClosure(ctx, q, ancestor.AncestorID, descendantID, ancestor.Depth+relative); err != nil {
					return err
				}
			}
		}
		// 重写路径与层级 | Rewrite path and hierarchy
		for descendantID, relative := range depths {
			target, err := t.store.GetOrg(ctx, q, tenantID, descendantID)
			if err != nil {
				return err
			}
			path := newPath + strconv.FormatInt(org.ID, 10) + "/"
			if relative > 0 {
				path = strings.Replace(target.Path, oldPrefix, path, 1)
			}
			if err := t.store.UpdateOrgPath(ctx, q, tenantID, descendantID, path, newLevel+relative); err != nil {
				return err
			}
		}
		// 更新自身父节点 | Update own parent node
		org.ParentID = newParentID
		org.Path = newPath
		org.Level = newLevel
		return t.store.UpdateOrg(ctx, q, org)
	})
}

// Delete 删除叶子组织：同步清理闭包关系。 | Delete deletes a leaf organization and synchronously cleans up closure relationships.
func (t *Tree) Delete(ctx context.Context, tenantID, orgID int64) error {
	org, err := t.store.GetOrg(ctx, nil, tenantID, orgID)
	if err != nil {
		return err
	}
	if org.ParentID == 0 {
		return ErrRootOrgImmutable
	}
	if org.Level == 1 {
		return ErrRootOrgImmutable
	}
	children, err := t.store.CountChildren(ctx, nil, tenantID, orgID)
	if err != nil {
		return err
	}
	if children > 0 {
		return ErrHasChildren
	}
	return t.withRepo(ctx, func(q dbx.Querier) error {
		if err := t.store.SoftDeleteOrg(ctx, q, tenantID, orgID); err != nil {
			return err
		}
		return t.store.DeleteClosureByOrg(ctx, q, orgID)
	})
}

// Descendants 返回子树节点（含自身），按深度与组织 ID 排序。 | Descendants return subtree nodes (including itself), sorted by depth and organization ID.
func (t *Tree) Descendants(ctx context.Context, tenantID, orgID int64) ([]Descendant, error) {
	depths, err := t.store.ListSubtreeDepths(ctx, nil, orgID)
	if err != nil {
		return nil, err
	}
	items := make([]Descendant, 0, len(depths))
	for id, depth := range depths {
		org, err := t.store.GetOrg(ctx, nil, tenantID, id)
		if err != nil {
			continue
		}
		items = append(items, Descendant{Org: org, Depth: depth})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Depth != items[j].Depth {
			return items[i].Depth < items[j].Depth
		}
		return items[i].Org.ID < items[j].Org.ID
	})
	return items, nil
}

// SubtreeIDs 返回子树组织 ID（含自身）。 | SubtreeIDs returns the IDs of the subtree organizations (including itself).
func (t *Tree) SubtreeIDs(ctx context.Context, orgID int64) ([]int64, error) {
	depths, err := t.store.ListSubtreeDepths(ctx, nil, orgID)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(depths))
	for id := range depths {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids, nil
}

func sortNodes(nodes []*model.Node) {
	sort.SliceStable(nodes, func(i, j int) bool {
		if nodes[i].SortNo != nodes[j].SortNo {
			return nodes[i].SortNo < nodes[j].SortNo
		}
		return nodes[i].ID < nodes[j].ID
	})
	for _, node := range nodes {
		if len(node.Children) > 0 {
			sortNodes(node.Children)
		}
	}
}
