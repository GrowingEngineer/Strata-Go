// Package service 是基础数据服务的应用层，负责参数校验、租户隔离、事务编排与错误码映射。 | Package service is the application layer of the basic data service, responsible for parameter validation, tenant isolation, transaction orchestration, and error code mapping.
package service

import (
	"context"
	"errors"
	"time"

	"strata/app/basedata/internal/basedata/repo"
	"strata/pkg/authx"
	"strata/pkg/errcode"
)

// DefaultTokenTTL 是验签时允许的令牌有效期默认值，与 iam 签发的 access token 对齐。 | DefaultTokenTTL is the default allowed token validity period during signature verification, aligned with the access token issued by iam.
const DefaultTokenTTL = 2 * time.Hour

// BusinessTimeZone 是单号日切使用的业务时区。 | BusinessTimeZone is the business time zone used for single-number day cutoff.
const BusinessTimeZone = "Asia/Shanghai"

// Options 是服务构造参数。 | Options are service construction parameters.
type Options struct {
	TokenIssuer string
	TokenSecret string
	TokenTTL    time.Duration
	// Now 注入时钟，便于测试；为空时使用 time.Now。 | Now injects the clock for testing purposes; if empty, time.Now is used.
	Now func() time.Time
	// Location 注入业务时区，为空时使用 Asia/Shanghai。 | Location for injecting the business time zone; if empty, Asia/Shanghai is used.
	Location *time.Location
}

// Service 是基础数据应用服务。 | Service is a basic data application service.
type Service struct {
	repo *repo.Repo
	auth *authx.Authenticator
	now  func() time.Time
	loc  *time.Location
}

// New 创建服务实例。 | New creates a service instance.
func New(opts Options, store *repo.Repo) (*Service, error) {
	if store == nil {
		return nil, errors.New("basedata: 仓储不能为空")
	}
	ttl := opts.TokenTTL
	if ttl <= 0 {
		ttl = DefaultTokenTTL
	}
	authenticator, err := authx.NewAuthenticator(opts.TokenSecret, opts.TokenIssuer, authx.WithTokenTTL(ttl))
	if err != nil {
		return nil, err
	}
	loc := opts.Location
	if loc == nil {
		loc, err = time.LoadLocation(BusinessTimeZone)
		if err != nil {
			// 时区库缺失时退化为固定东八区，保证单号日切口径稳定。 | When the timezone library is missing, it degrades to a fixed UTC+8, ensuring the stability of the daily cutoff standard for order numbers.
			loc = time.FixedZone("CST", 8*60*60)
		}
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &Service{repo: store, auth: authenticator, now: now, loc: loc}, nil
}

// Authenticator 返回 JWT 验签器，供 HTTP 层挂载中间件。 | Authenticator returns a JWT verifier for mounting middleware at the HTTP layer.
func (s *Service) Authenticator() *authx.Authenticator { return s.auth }

// Repo 返回仓储，供健康检查等只读场景使用。 | Repo returns the repository, for read-only scenarios such as health checks.
func (s *Service) Repo() *repo.Repo { return s.repo }

// Location 返回业务时区，供 HTTP 层解析时间参数。 | Location returns the business time zone for the HTTP layer to parse time parameters.
func (s *Service) Location() *time.Location { return s.loc }

// Now 返回当前时间。 | Now returns the current time.
func (s *Service) Now() time.Time { return s.now() }

// tenantOf 从 Claims 中取租户，缺失时按未认证处理。 | tenantOf retrieves the tenant from Claims and treats it as unauthenticated if missing.
func tenantOf(c *authx.Claims) (int64, error) {
	if c == nil || c.CompanyID <= 0 {
		return 0, errcode.New(errcode.CodeUnauthenticated, "missing tenant information; please use an access token bound to a tenant")
	}
	return c.CompanyID, nil
}

// mapRepoErr 把仓储错误映射为对外错误码。 | mapRepoErr maps repository errors to external error codes.
func mapRepoErr(err error, notFoundMsg, duplicateMsg string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, repo.ErrNotFound):
		if notFoundMsg == "" {
			notFoundMsg = "record does not exist"
		}
		return errcode.New(errcode.CodeNotFound, notFoundMsg)
	case errors.Is(err, repo.ErrDuplicate):
		if duplicateMsg == "" {
			duplicateMsg = "record already exists"
		}
		return errcode.New(errcode.CodeConflict, duplicateMsg)
	default:
		return errcode.New(errcode.CodeInternal, "Internal service error").WithCause(err)
	}
}

// invalid 构造参数错误。 | invalid construction parameter error.
func invalid(msg string) error { return errcode.New(errcode.CodeInvalidArgument, msg) }

// mustTenant 是 tenantOf + 错误包装的组合，便于在方法开头一行完成校验。 | mustTenant is a combination of tenantOf and error wrapping, convenient for performing validation in a single line at the beginning of a method.
func (s *Service) mustTenant(ctx context.Context, c *authx.Claims) (int64, error) {
	if _, err := tenantOf(c); err != nil {
		return 0, err
	}
	_ = ctx
	return c.CompanyID, nil
}
