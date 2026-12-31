package repo

import (
	"context"
	"strings"

	"platform/app/iam/internal/iam/model"
	"platform/pkg/dbx"
)

// ListAncestors 查询指定组织的全部祖先（含自身，depth=0），depth 升序。 | ListAncestors queries all ancestors of the specified organization (including itself, depth=0), with depth in ascending order.
func (r *Repo) ListAncestors(ctx context.Context, q dbx.Querier, orgID int64) ([]model.Closure, error) {
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT ancestor_id, descendant_id, depth FROM iam_org_closure WHERE descendant_id = ? ORDER BY depth",
		orgID)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()

	items := make([]model.Closure, 0, 8)
	for rows.Next() {
		var c model.Closure
		if err := rows.Scan(&c.AncestorID, &c.DescendantID, &c.Depth); err != nil {
			return nil, wrapErr(err)
		}
		items = append(items, c)
	}
	return items, wrapErr(rows.Err())
}

// ListSubtreeDepths 查询以 rootID 为根的子树（含根）相对深度，key 为组织 ID。 | ListSubtreeDepths queries the relative depth of the subtree rooted at rootID (including the root), with key as organization ID.
func (r *Repo) ListSubtreeDepths(ctx context.Context, q dbx.Querier, rootID int64) (map[int64]int, error) {
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT descendant_id, depth FROM iam_org_closure WHERE ancestor_id = ? ORDER BY depth, descendant_id",
		rootID)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()

	depths := make(map[int64]int, 16)
	for rows.Next() {
		var id int64
		var depth int
		if err := rows.Scan(&id, &depth); err != nil {
			return nil, wrapErr(err)
		}
		depths[id] = depth
	}
	return depths, wrapErr(rows.Err())
}

// ListSubtreeIDs 查询以 rootID 为根的子树组织 ID（含根）。 | ListSubtreeIDs queries the IDs of the subtree organizations with rootID as the root (including the root).
func (r *Repo) ListSubtreeIDs(ctx context.Context, q dbx.Querier, rootID int64) ([]int64, error) {
	depths, err := r.ListSubtreeDepths(ctx, q, rootID)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(depths))
	for id := range depths {
		ids = append(ids, id)
	}
	return ids, nil
}

// InsertClosure 写入一条闭包关系，冲突时更新深度。 | InsertClosure writes a closure relationship; updates depth on conflict.
func (r *Repo) InsertClosure(ctx context.Context, q dbx.Querier, ancestorID, descendantID int64, depth int) error {
	if _, err := r.pick(q).ExecContext(ctx,
		`INSERT INTO iam_org_closure (ancestor_id, descendant_id, depth) VALUES (?,?,?)
		 ON DUPLICATE KEY UPDATE depth = VALUES(depth)`,
		ancestorID, descendantID, depth); err != nil {
		return wrapErr(err)
	}
	return nil
}

// DeleteClosure 删除「指定祖先 → 指定后代集合」的闭包关系。 | DeleteClosure deletes the closure relationship of 'specified ancestor → specified descendant set'.
func (r *Repo) DeleteClosure(ctx context.Context, q dbx.Querier, ancestorID int64, descendantIDs []int64) error {
	if len(descendantIDs) == 0 {
		return nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(descendantIDs)), ",")
	args := make([]any, 0, len(descendantIDs)+1)
	args = append(args, ancestorID)
	for _, id := range descendantIDs {
		args = append(args, id)
	}
	if _, err := r.pick(q).ExecContext(ctx,
		"DELETE FROM iam_org_closure WHERE ancestor_id = ? AND descendant_id IN ("+placeholders+")",
		args...); err != nil {
		return wrapErr(err)
	}
	return nil
}

// DeleteClosureByOrg 删除与某组织相关的全部闭包关系（作为祖先或后代）。 | DeleteClosureByOrg deletes all closure relationships related to a certain organization (as ancestor or descendant).
func (r *Repo) DeleteClosureByOrg(ctx context.Context, q dbx.Querier, orgID int64) error {
	if _, err := r.pick(q).ExecContext(ctx,
		"DELETE FROM iam_org_closure WHERE ancestor_id = ? OR descendant_id = ?", orgID, orgID); err != nil {
		return wrapErr(err)
	}
	return nil
}
