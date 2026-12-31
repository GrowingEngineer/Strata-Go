// Package service 承载文件服务的业务规则：上传去重、类型校验、预签名与逻辑删除。 | Package service carries the business rules of the file service: upload deduplication, type validation, pre-signed URLs, and logical deletion.
package service

import (
	"errors"
	"time"

	"platform/app/file/internal/file/repo"
	"platform/pkg/authx"
)

// 服务默认参数。 | Service default parameters.
const (
	// DefaultBucketFile 是业务附件默认 bucket。 | DefaultBucketFile is the default bucket for business attachments.
	DefaultBucketFile = "platform-file"
	// DefaultPresignTTL 是预签名地址默认有效期：15 分钟。 | DefaultPresignTTL is the default validity of pre-signed addresses: 15 minutes.
	DefaultPresignTTL = 15 * time.Minute
	// DefaultTokenTTL 是鉴权器默认令牌有效期。 | DefaultTokenTTL is the default token validity period for the authenticator.
	DefaultTokenTTL = 2 * time.Hour
	// PendingUploadTTL 是直传记录未完成的回收阈值：24 小时。 | PendingUploadTTL is the threshold for incomplete retrieval of direct transmission records: 24 hours.
	PendingUploadTTL = 24 * time.Hour
)

// Options 是服务的构造参数，全部来自环境变量。 | Options are the construction parameters of the service, all coming from environment variables.
type Options struct {
	TokenIssuer string
	TokenSecret string
	TokenTTL    time.Duration
	Storage     Storage
	BucketFile  string
	PresignTTL  time.Duration
	Now         func() time.Time
}

// Service 是文件服务门面。 | Service is the file service facade.
type Service struct {
	repo       *repo.Repo
	auth       *authx.Authenticator
	store      Storage
	bucket     string
	presignTTL time.Duration
	now        func() time.Time
}

// New 构造文件服务。 | New constructs the file service.
func New(opts Options, store *repo.Repo) (*Service, error) {
	if store == nil {
		return nil, errors.New("file: 仓储不能为空")
	}
	if opts.Storage == nil {
		return nil, errors.New("file: 对象存储不能为空")
	}
	if opts.TokenSecret == "" {
		return nil, errors.New("file: JWT_SECRET 不能为空")
	}
	issuer := opts.TokenIssuer
	if issuer == "" {
		issuer = "platform"
	}
	ttl := opts.TokenTTL
	if ttl <= 0 {
		ttl = DefaultTokenTTL
	}
	bucket := opts.BucketFile
	if bucket == "" {
		bucket = DefaultBucketFile
	}
	presignTTL := opts.PresignTTL
	if presignTTL <= 0 {
		presignTTL = DefaultPresignTTL
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	auth, err := authx.NewAuthenticator(opts.TokenSecret, issuer, authx.WithTokenTTL(ttl))
	if err != nil {
		return nil, err
	}
	return &Service{
		repo:       store,
		auth:       auth,
		store:      opts.Storage,
		bucket:     bucket,
		presignTTL: presignTTL,
		now:        now,
	}, nil
}

// Authenticator 返回访问令牌鉴权器，供 HTTP 层挂中间件。 | Authenticator returns an access token authenticator for the HTTP layer to mount middleware.
func (s *Service) Authenticator() *authx.Authenticator { return s.auth }
