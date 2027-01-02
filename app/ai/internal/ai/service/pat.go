package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"strata/app/ai/internal/ai/model"
	"strata/app/ai/internal/ai/repo"
	"strata/pkg/authx"
	"strata/pkg/errcode"
)

// PAT 令牌格式：plat_pat_<8 位前缀>_<43 位 base64url 密钥>；库中只保存前缀与 SHA-256 哈希。 | PAT token format: plat_pat_<8-char prefix>_<43-char base64url secret>; only the prefix and SHA-256 hash are stored.
var patTokenPattern = regexp.MustCompile(`^plat_pat_([a-z0-9]{8})_([A-Za-z0-9_-]{43})$`)

// PATPrefix 是 PAT 明文前缀，网关据此识别 PAT 并直接透传到 /api/v1/ai/mcp。 | PATPrefix is the PAT plaintext prefix; the gateway uses it to recognize PATs and pass them straight to /api/v1/ai/mcp.
const PATPrefix = "plat_pat_"

// ErrMCPRequiresPAT 是 MCP 端点认证失败的统一错误（HTTP 401，消息 MCP_REQUIRES_PAT）。 | ErrMCPRequiresPAT is the unified MCP endpoint authentication failure (HTTP 401, message MCP_REQUIRES_PAT).
var ErrMCPRequiresPAT = errcode.New(errcode.CodeUnauthenticated, "MCP_REQUIRES_PAT")

// 助记常量：PAT 默认/最长有效期（天）。 | Named constants: default and maximum PAT validity (days).
const (
	DefaultPATExpiryDays = 30
	MaxPATExpiryDays     = 90
	MinPATExpiryDays     = 1
)

// patScopeAllowed 是 PAT 可申请的 scope 集合。 | patScopeAllowed is the set of scopes a PAT may request.
var patScopeAllowed = map[string]struct{}{
	model.ScopeMCPTools:   {},
	model.ScopeToolsRead:  {},
	model.ScopeToolsWrite: {},
}

// CreatePATInput 是创建 PAT 的入参。 | CreatePATInput is the input for creating a PAT.
type CreatePATInput struct {
	Name          string   `json:"name"`
	Scopes        []string `json:"scopes"`
	ExpiresInDays int      `json:"expires_in_days"`
}

// CreatePATResult 是创建 PAT 的返回值，Token 明文仅在此处返回一次。 | CreatePATResult is the return value of creating a PAT; the plaintext Token is only returned once here.
type CreatePATResult struct {
	model.PATView
	Token string `json:"token"`
}

// PATPrincipal 是通过 PAT 校验的调用主体：PAT 记录 + 用户当前 claims。 | PATPrincipal is the caller authenticated by a PAT: PAT record + user's current claims.
type PATPrincipal struct {
	PAT    *model.PAT
	Claims *model.ActorClaims
}

// CreatePAT 为当前登录用户创建 PAT：默认 30 天、最长 90 天，默认 scope 为 mcp:tools + tools:read。 | CreatePAT creates a PAT for the current user: default 30 days, max 90 days, default scopes mcp:tools + tools:read.
func (s *Service) CreatePAT(ctx context.Context, claims *authx.Claims, in CreatePATInput) (*CreatePATResult, error) {
	if claims == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, errcode.New(errcode.CodeInvalidArgument, "token name cannot be empty")
	}
	if len([]rune(name)) > 64 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "token name must not exceed 64 characters")
	}
	scopes, err := normalizePATScopes(in.Scopes)
	if err != nil {
		return nil, err
	}
	days := in.ExpiresInDays
	if days == 0 {
		days = DefaultPATExpiryDays
	}
	if days < MinPATExpiryDays || days > MaxPATExpiryDays {
		return nil, errcode.Newf(errcode.CodeInvalidArgument,
			"validity period must be between %d and %d days", MinPATExpiryDays, MaxPATExpiryDays)
	}

	prefix, err := randomHex(4)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to generate token prefix: %v", err)
	}
	secretRaw := make([]byte, 32)
	if _, err := rand.Read(secretRaw); err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to generate token secret: %v", err)
	}
	token := PATPrefix + prefix + "_" + base64.RawURLEncoding.EncodeToString(secretRaw)
	hash := sha256Hex(token)

	now := s.now()
	pat := &model.PAT{
		UserID:      claims.UserID,
		CompanyID:   claims.CompanyID,
		Name:        name,
		TokenPrefix: prefix,
		TokenHash:   hash,
		Scopes:      scopes,
		Status:      model.PATStatusActive,
		ExpiresAt:   now.Add(time.Duration(days) * 24 * time.Hour),
		CreateTime:  now,
	}
	if err := s.repo.CreatePAT(ctx, nil, pat); err != nil {
		if errors.Is(err, repo.ErrDuplicate) {
			return nil, errcode.New(errcode.CodeConflict, "token prefix conflict; please retry")
		}
		return nil, errcode.Newf(errcode.CodeInternal, "failed to create token: %v", err)
	}
	return &CreatePATResult{PATView: pat.View(), Token: token}, nil
}

// ListPATs 返回当前登录用户的 PAT 列表（不含明文与哈希）。 | ListPATs returns the current user's PATs (without plaintext or hash).
func (s *Service) ListPATs(ctx context.Context, claims *authx.Claims) ([]model.PATView, error) {
	if claims == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	items, err := s.repo.ListPATsByUser(ctx, nil, claims.UserID)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query tokens: %v", err)
	}
	views := make([]model.PATView, 0, len(items))
	for i := range items {
		views = append(views, items[i].View())
	}
	return views, nil
}

// RevokePAT 吊销当前登录用户自己的 PAT；已吊销时幂等返回当前状态。 | RevokePAT revokes the current user's own PAT; already revoked returns the current state idempotently.
func (s *Service) RevokePAT(ctx context.Context, claims *authx.Claims, id int64) (*model.PATView, error) {
	if claims == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	pat, err := s.repo.GetPATByID(ctx, nil, id)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil, errcode.New(errcode.CodeNotFound, "token does not exist")
		}
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query tokens: %v", err)
	}
	if pat.UserID != claims.UserID {
		return nil, errcode.New(errcode.CodeNotFound, "token does not exist")
	}
	if pat.Status == model.PATStatusActive {
		if _, err := s.repo.RevokePAT(ctx, nil, claims.UserID, id, s.now()); err != nil {
			return nil, errcode.Newf(errcode.CodeInternal, "failed to revoke token: %v", err)
		}
		if pat, err = s.repo.GetPATByID(ctx, nil, id); err != nil {
			return nil, errcode.Newf(errcode.CodeInternal, "failed to query tokens: %v", err)
		}
	}
	view := pat.View()
	return &view, nil
}

// VerifyPAT 校验 PAT 明文并获取用户当前 claims：失败一律返回 ErrMCPRequiresPAT（fail closed）。 | VerifyPAT verifies a plaintext PAT and fetches the user's current claims; all failures return ErrMCPRequiresPAT (fail closed).
func (s *Service) VerifyPAT(ctx context.Context, rawToken, clientIP string) (*PATPrincipal, error) {
	match := patTokenPattern.FindStringSubmatch(strings.TrimSpace(rawToken))
	if match == nil {
		return nil, ErrMCPRequiresPAT
	}
	prefix := match[1]
	pat, err := s.repo.GetPATByPrefix(ctx, nil, prefix)
	if err != nil {
		if !errors.Is(err, repo.ErrNotFound) {
			s.log.Warn("ai: 查询 PAT 失败", "err", err)
		}
		return nil, ErrMCPRequiresPAT
	}
	hash := sha256Hex(strings.TrimSpace(rawToken))
	if subtle.ConstantTimeCompare([]byte(hash), []byte(pat.TokenHash)) != 1 {
		return nil, ErrMCPRequiresPAT
	}
	now := s.now()
	if pat.Status != model.PATStatusActive || !now.Before(pat.ExpiresAt) {
		return nil, ErrMCPRequiresPAT
	}
	// MCP 访问必须携带 mcp:tools scope。 | MCP access requires the mcp:tools scope.
	if !pat.HasScope(model.ScopeMCPTools) {
		return nil, ErrMCPRequiresPAT
	}
	// 最近使用时间最多每分钟更新一次，减少无效写库。 | Last-used time is updated at most once per minute to reduce writes.
	if pat.LastUsedAt == nil || now.Sub(*pat.LastUsedAt) >= time.Minute {
		if err := s.repo.TouchPATLastUsed(ctx, nil, pat.ID, now, clientIP); err != nil {
			s.log.Warn("ai: 更新 PAT 使用时间失败", "pat_id", pat.ID, "err", err)
		}
	}
	claims, err := s.FetchActorClaims(ctx, pat.UserID)
	if err != nil {
		s.log.Warn("ai: 获取用户当前 claims 失败，拒绝 PAT 请求", "user_id", pat.UserID, "err", err)
		return nil, ErrMCPRequiresPAT
	}
	if !claims.Enabled() {
		return nil, ErrMCPRequiresPAT
	}
	return &PATPrincipal{PAT: pat, Claims: claims}, nil
}

// FetchActorClaims 调用 IAM 内部接口获取用户当前 claims（角色、数据范围、令牌版本、状态）。 | FetchActorClaims calls the IAM internal endpoint to fetch the user's current claims (roles, data scope, token version, status).
func (s *Service) FetchActorClaims(ctx context.Context, userID int64) (*model.ActorClaims, error) {
	if userID <= 0 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "invalid user_id")
	}
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var claims model.ActorClaims
	if err := s.postInternal(callCtx, s.opts.IAMBaseURL, "/internal/iam/claims", map[string]any{"user_id": userID}, &claims); err != nil {
		return nil, err
	}
	if claims.UserID != userID {
		return nil, errcode.New(errcode.CodeInternal, "user_id returned by IAM does not match")
	}
	return &claims, nil
}

// normalizePATScopes 归一化并校验 PAT scope：默认 mcp:tools + tools:read，且始终包含 mcp:tools。 | normalizePATScopes normalizes and validates PAT scopes: defaults to mcp:tools + tools:read and always includes mcp:tools.
func normalizePATScopes(scopes []string) ([]string, error) {
	if len(scopes) == 0 {
		return []string{model.ScopeMCPTools, model.ScopeToolsRead}, nil
	}
	seen := make(map[string]struct{}, len(scopes)+1)
	out := make([]string, 0, len(scopes)+1)
	add := func(scope string) error {
		if _, ok := patScopeAllowed[scope]; !ok {
			return errcode.Newf(errcode.CodeInvalidArgument, "unsupported scope: %s", scope)
		}
		if _, ok := seen[scope]; ok {
			return nil
		}
		seen[scope] = struct{}{}
		out = append(out, scope)
		return nil
	}
	if err := add(model.ScopeMCPTools); err != nil {
		return nil, err
	}
	for _, scope := range scopes {
		if err := add(strings.TrimSpace(scope)); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// sha256Hex 计算字符串的 SHA-256 十六进制摘要。 | sha256Hex computes the SHA-256 hex digest of a string.
func sha256Hex(v string) string {
	sum := sha256.Sum256([]byte(v))
	return hex.EncodeToString(sum[:])
}

// randomHex 生成 n 字节随机数的十六进制字符串（长度 2n）。 | randomHex generates the hex string of n random bytes (length 2n).
func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("ai: 读取随机数失败: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// clientIPOf 解析客户端 IP：优先 X-Forwarded-For 首段，其次 RemoteAddr。 | clientIPOf resolves the client IP: prefers the first X-Forwarded-For entry, then RemoteAddr.
func clientIPOf(remoteAddr, forwardedFor string) string {
	if forwarded := strings.TrimSpace(strings.Split(forwardedFor, ",")[0]); forwarded != "" {
		return forwarded
	}
	return strings.TrimSpace(remoteAddr)
}
