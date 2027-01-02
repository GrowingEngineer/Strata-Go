package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"strata/app/ai/internal/ai/model"
	"strata/pkg/dbx"
)

const patColumns = `id, user_id, company_id, name, token_prefix, token_hash, scopes, status,
	expires_at, last_used_at, last_used_ip, revoked_at, create_time`

// CreatePAT 写入一条个人访问令牌；调用方只传入哈希与前缀，明文不入库。 | CreatePAT inserts a personal access token; callers pass only the hash and prefix, plaintext is never stored.
func (r *Repo) CreatePAT(ctx context.Context, q dbx.Querier, pat *model.PAT) error {
	id, err := nextID()
	if err != nil {
		return err
	}
	pat.ID = id
	if pat.CreateTime.IsZero() {
		pat.CreateTime = time.Now()
	}
	scopes, err := json.Marshal(pat.Scopes)
	if err != nil {
		return fmt.Errorf("ai: 序列化 scopes 失败: %w", err)
	}
	if _, err := r.pick(q).ExecContext(ctx,
		`INSERT INTO ai_pat (id, user_id, company_id, name, token_prefix, token_hash, scopes, status,
			expires_at, last_used_at, last_used_ip, revoked_at, create_time)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		pat.ID, pat.UserID, pat.CompanyID, pat.Name, pat.TokenPrefix, pat.TokenHash, scopes, pat.Status,
		pat.ExpiresAt, argTime(pat.LastUsedAt), argOrNilStr(nullableStr(pat.LastUsedIP)),
		argTime(pat.RevokedAt), pat.CreateTime); err != nil {
		return wrapErr(err)
	}
	return nil
}

// ListPATsByUser 查询用户创建的全部 PAT（含已吊销与已过期），按创建时间倒序。 | ListPATsByUser queries all PATs created by a user (including revoked and expired), newest first.
func (r *Repo) ListPATsByUser(ctx context.Context, q dbx.Querier, userID int64) ([]model.PAT, error) {
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT "+patColumns+" FROM ai_pat WHERE user_id = ? ORDER BY create_time DESC, id DESC", userID)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()

	items := make([]model.PAT, 0, 8)
	for rows.Next() {
		pat, err := scanPAT(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *pat)
	}
	return items, wrapErr(rows.Err())
}

// GetPATByID 按主键查询 PAT。 | GetPATByID queries a PAT by primary key.
func (r *Repo) GetPATByID(ctx context.Context, q dbx.Querier, id int64) (*model.PAT, error) {
	row := r.pick(q).QueryRowContext(ctx, "SELECT "+patColumns+" FROM ai_pat WHERE id = ?", id)
	return scanPAT(row)
}

// GetPATByPrefix 按前缀查询 PAT，用于校验时定位记录。 | GetPATByPrefix queries a PAT by prefix, used to locate the record during verification.
func (r *Repo) GetPATByPrefix(ctx context.Context, q dbx.Querier, prefix string) (*model.PAT, error) {
	row := r.pick(q).QueryRowContext(ctx, "SELECT "+patColumns+" FROM ai_pat WHERE token_prefix = ?", prefix)
	return scanPAT(row)
}

// RevokePAT 吊销属于指定用户的 ACTIVE PAT，返回受影响行数（0 表示不存在、不属于该用户或已吊销）。 | RevokePAT revokes an ACTIVE PAT owned by the user, returning affected rows (0 means missing, not owned, or already revoked).
func (r *Repo) RevokePAT(ctx context.Context, q dbx.Querier, userID, id int64, now time.Time) (int64, error) {
	result, err := r.pick(q).ExecContext(ctx,
		`UPDATE ai_pat SET status = ?, revoked_at = ?
		 WHERE id = ? AND user_id = ? AND status = ?`,
		model.PATStatusRevoked, now, id, userID, model.PATStatusActive)
	if err != nil {
		return 0, wrapErr(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, wrapErr(err)
	}
	return affected, nil
}

// TouchPATLastUsed 更新 PAT 最近使用时间与来源 IP（调用方限频，最多每分钟一次）。 | TouchPATLastUsed updates the last-used time and source IP of a PAT (callers throttle to at most once per minute).
func (r *Repo) TouchPATLastUsed(ctx context.Context, q dbx.Querier, id int64, at time.Time, ip string) error {
	_, err := r.pick(q).ExecContext(ctx,
		"UPDATE ai_pat SET last_used_at = ?, last_used_ip = ? WHERE id = ?", at, ip, id)
	return wrapErr(err)
}

// scanPAT 扫描一行 ai_pat。 | scanPAT scans one ai_pat row.
func scanPAT(row rowScanner) (*model.PAT, error) {
	pat := &model.PAT{}
	var scopesRaw []byte
	var lastUsed sql.NullTime
	var lastIP sql.NullString
	var revoked sql.NullTime
	if err := row.Scan(&pat.ID, &pat.UserID, &pat.CompanyID, &pat.Name, &pat.TokenPrefix, &pat.TokenHash,
		&scopesRaw, &pat.Status, &pat.ExpiresAt, &lastUsed, &lastIP, &revoked, &pat.CreateTime); err != nil {
		return nil, wrapErr(err)
	}
	if len(scopesRaw) > 0 {
		if err := json.Unmarshal(scopesRaw, &pat.Scopes); err != nil {
			return nil, fmt.Errorf("ai: 解析 PAT scopes 失败: %w", err)
		}
	}
	pat.LastUsedAt = nullTime(lastUsed)
	if lastIP.Valid {
		pat.LastUsedIP = lastIP.String
	}
	pat.RevokedAt = nullTime(revoked)
	return pat, nil
}

// argTime 把可选时间转为 SQL 参数。 | argTime converts an optional time into an SQL parameter.
func argTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return *t
}

// nullableStr 把空字符串转为 nil 指针，避免写入无意义的空串。 | nullableStr converts an empty string to a nil pointer to avoid writing meaningless empty strings.
func nullableStr(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}
