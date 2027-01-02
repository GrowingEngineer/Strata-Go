// Package service 是 BI 服务的用例层：指标定义与看板维护、ClickHouse 取数、 | Package service is the use-case layer of the BI service: metric definition and dashboard maintenance, ClickHouse data retrieval,
// 数据权限收敛与总览拼装。 | Data permission consolidation and overview assembly.
package service

import (
	"context"
	"strings"
	"time"

	"strata/app/bi/internal/bi/model"
	"strata/app/bi/internal/bi/repo"
	"strata/pkg/authx"
	"strata/pkg/datascope"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
)

// 默认参数。 | Default parameters.
const (
	// DefaultTokenIssuer 是令牌签发方默认值。 | DefaultTokenIssuer is the default value for the token issuer.
	DefaultTokenIssuer = "strata"
	// DefaultQueryDays 是未显式传区间时默认回看的天数。 | DefaultQueryDays is the default number of days to look back when the interval is not explicitly passed.
	DefaultQueryDays = 30
	// MaxQueryDays 是单次查询允许的最大区间天数，避免全表扫描。 | MaxQueryDays is the maximum number of days allowed for a single query to prevent full table scans.
	MaxQueryDays = 3660
)

// Options 是 BI 服务的装配参数。 | Options are assembly parameters for the BI service.
type Options struct {
	// TokenSecret 是 JWT 校验密钥，为空时不启用鉴权（仅用于本地探活）。 | TokenSecret is the JWT verification key. If it is empty, authentication is not enabled (used only for local health checks).
	TokenSecret string
	// TokenIssuer 是 JWT 签发方。 | TokenIssuer is the JWT issuer.
	TokenIssuer string
}

// Identity 是一次 BI 请求的调用者身份（含数据权限）。 | Identity identifies the caller of a BI request (including data permissions).
type Identity struct {
	TenantID int64
	UserID   int64
	OrgID    int64
	OrgPath  string
	Scope    authx.OrgFilter
	Token    string
}

// OrgIDs 返回用于 ClickHouse / MySQL 过滤的组织集合。 | OrgIDs returns a collection of organizations used for ClickHouse / MySQL filtering.
//
// 返回值语义：nil 表示不限组织（ALL / COMPANY 放行），空切片表示无权访问任何组织。 | Return value semantics: nil indicates no restriction on organization (ALL / COMPANY allowed), an empty slice indicates no access to any organization.
func (id *Identity) OrgIDs() []int64 {
	if id == nil {
		return []int64{}
	}
	if id.Scope.IsAll() {
		return nil
	}
	if len(id.Scope.OrgIDs) == 0 {
		// 无显式组织范围时退化为本人所属组织，避免越权看到全量数据。 | When there is no explicit organizational scope, it defaults to the organization to which the user belongs to prevent unauthorized access to full data.
		if id.OrgID > 0 {
			return []int64{id.OrgID}
		}
		return []int64{}
	}
	return id.Scope.OrgIDs
}

// Service 是 BI 服务的核心用例层。 | Service is the core use-case layer of the BI service.
type Service struct {
	meta    *repo.Repo
	ch      *repo.ClickHouse
	summary *repo.MySQLSummary
	scope   *datascope.Resolver
	auth    *authx.Authenticator
	opts    Options
}

// New 装配 BI 服务。 | New assembly BI service.
func New(store *repo.Repo, ch *repo.ClickHouse, summary *repo.MySQLSummary, conn dbx.Querier, opts Options) (*Service, error) {
	if store == nil {
		return nil, errcode.New(errcode.CodeInternal, "bi: missing metadata repository implementation")
	}
	if ch == nil {
		return nil, errcode.New(errcode.CodeInternal, "bi: missing ClickHouse connection")
	}
	if conn == nil {
		return nil, errcode.New(errcode.CodeInternal, "bi: missing MySQL connection")
	}
	if opts.TokenIssuer == "" {
		opts.TokenIssuer = DefaultTokenIssuer
	}
	svc := &Service{
		meta:    store,
		ch:      ch,
		summary: summary,
		scope:   datascope.NewResolver(datascope.NewSQLSource(conn)),
		opts:    opts,
	}
	if opts.TokenSecret != "" {
		auth, err := authx.NewAuthenticator(opts.TokenSecret, opts.TokenIssuer)
		if err != nil {
			return nil, errcode.Newf(errcode.CodeInternal, "bi: failed to initialize token validator: %v", err.Error())
		}
		svc.auth = auth
	}
	return svc, nil
}

// Authenticator 返回令牌校验器。 | Authenticator returns a token validator.
func (s *Service) Authenticator() *authx.Authenticator { return s.auth }

// ClickHouse 返回时序存储，供健康检查与 ETL 侧交叉验证使用。 | ClickHouse returns time-series storage for health checks and cross-validation on the ETL side.
func (s *Service) ClickHouse() *repo.ClickHouse { return s.ch }

// CurrentIdentity 依据令牌声明构造当前请求身份并解析数据权限。 | CurrentIdentity constructs the current request identity based on token claims and parses data permissions.
func (s *Service) CurrentIdentity(ctx context.Context, token string, claims *authx.Claims) (*Identity, error) {
	if claims == nil || claims.UserID <= 0 || claims.CompanyID <= 0 {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	scope, err := s.scope.Resolve(ctx, claims)
	if err != nil {
		return nil, err
	}
	return &Identity{
		TenantID: claims.CompanyID,
		UserID:   claims.UserID,
		OrgID:    claims.OrgID,
		OrgPath:  claims.OrgPath,
		Scope:    scope,
		Token:    token,
	}, nil
}

// metricWhitelist 读取当前租户启用的指标编码白名单，并校验目标指标是否在册。 | metricWhitelist reads the indicator code whitelist enabled by the current tenant and verifies whether the target metric is registered.
//
// 指标编码必须来自 MySQL bi_metric_def，绝不接受前端任意字符串，从根上杜绝 SQL 注入。 | The metric code must come from MySQL bi_metric_def and arbitrary strings from the front end are absolutely not accepted, completely preventing SQL injection at the root.
func (s *Service) metricWhitelist(ctx context.Context, tenantID int64, code string) (*model.MetricDef, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, errcode.New(errcode.CodeInvalidArgument, "metric_code cannot be empty")
	}
	if !model.IsSafeCode(code) {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "metric_code contains invalid characters: %v", code)
	}
	def, err := s.meta.GetMetricByCode(ctx, tenantID, code)
	if err != nil {
		if err == repo.ErrNotFound {
			return nil, errcode.Newf(errcode.CodeInvalidArgument, "metric_code does not exist or is undefined: %v", code)
		}
		return nil, errcode.From(err)
	}
	if def.Status != model.StatusEnabled {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "metric_code is disabled: %v", code)
	}
	return def, nil
}

// parseDate 解析业务日期入参。 | parseDate parses business date input parameters.
func parseDate(raw string, field string) (time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, errcode.Newf(errcode.CodeInvalidArgument, "%v cannot be empty; format YYYY-MM-DD", field)
	}
	parsed, err := time.ParseInLocation(model.DateLayout, trimmed, time.Local)
	if err != nil {
		return time.Time{}, errcode.Newf(errcode.CodeInvalidArgument, "%v must be in YYYY-MM-DD format", field)
	}
	return parsed, nil
}

// resolveRange 解析并校验查询区间：默认回看 30 天，end 不得早于 start，区间长度受限。 | resolveRange parses and validates the query range: defaults to looking back 30 days, end cannot be earlier than start, range length is limited.
func resolveRange(startRaw, endRaw string) (time.Time, time.Time, error) {
	now := time.Now()
	end := now
	var err error
	if strings.TrimSpace(endRaw) != "" {
		end, err = parseDate(endRaw, "end")
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
	}
	if strings.TrimSpace(startRaw) != "" {
		start, perr := parseDate(startRaw, "start")
		if perr != nil {
			return time.Time{}, time.Time{}, perr
		}
		if end.Before(start) {
			return time.Time{}, time.Time{}, errcode.New(errcode.CodeInvalidArgument, "end cannot be earlier than start")
		}
		if end.Sub(start) > MaxQueryDays*24*time.Hour {
			return time.Time{}, time.Time{}, errcode.New(errcode.CodeInvalidArgument,
				"query range is too large; at most 3660 days are supported")
		}
		return start, end, nil
	}
	return end.AddDate(0, 0, -DefaultQueryDays), end, nil
}

// normalizeGranularity 校验并归一化时间粒度。 | normalize Granularity: verifies and normalizes time granularity.
func normalizeGranularity(raw string) (string, error) {
	key := strings.ToLower(strings.TrimSpace(raw))
	if key == "" {
		return model.GranularityDay, nil
	}
	value, ok := model.AllowedGranularities()[key]
	if !ok {
		return "", errcode.New(errcode.CodeInvalidArgument, "granularity must be day or month")
	}
	return value, nil
}

// normalizeAgg 校验并归一化聚合方式。 | normalizeAgg checks and normalizes the aggregation method.
func normalizeAgg(raw string) (string, error) {
	key := strings.ToLower(strings.TrimSpace(raw))
	if key == "" {
		return model.AggSum, nil
	}
	value, ok := model.AllowedAggTypes()[key]
	if !ok {
		return "", errcode.New(errcode.CodeInvalidArgument, "agg must be sum / avg / count / max")
	}
	return value, nil
}

// filterByOrg 把请求指定的 org_id 与数据权限求交，防止越过权限读取其他组织。 | filterByOrg intersects the requested org_id with data permissions to prevent reading data from other organizations beyond authorization.
func filterByOrg(want int64, allowed []int64) ([]int64, error) {
	if want <= 0 {
		return allowed, nil
	}
	if allowed == nil {
		return []int64{want}, nil
	}
	for _, id := range allowed {
		if id == want {
			return []int64{want}, nil
		}
	}
	return nil, errcode.New(errcode.CodePermissionDenied, "not authorized to access this organization's data")
}

// pagePtr 把分页结果转成指针，供上层区分"无结果"与"空列表"。 | pagePtr converts paged results to a pointer to differentiate "no result" from "empty list" on the upper layer.
func pagePtr[T any](resp dbx.PageResp[T]) *dbx.PageResp[T] {
	return &resp
}
