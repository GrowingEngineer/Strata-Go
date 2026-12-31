// Package session 提供基于 Redis 的登录会话存储。 | Package session provides login session storage based on Redis.
// 会话键由「用户 ID + 令牌版本号」构成：登出或踢下线时版本号递增， | The session key is composed of 'User ID Token Version Number': the version number increments upon logout or being forcibly logged out,
// 旧键自然失效，从而实现按用户使访问令牌立即作废。 | Old keys naturally expire, thereby enabling immediate invalidation of access tokens per user.
package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// 默认键前缀与会话有效期。 | Default key prefix and session validity period.
const (
	DefaultKeyPrefix = "platform:iam:session"
	DefaultTTL       = 2 * time.Hour
)

// Record 是写入 Redis 的会话内容，便于排查与后续扩展单点登录。 | Record is the session content written to Redis, facilitating troubleshooting and future single sign-on extension.
type Record struct {
	UserID       int64     `json:"user_id"`
	Username     string    `json:"username"`
	TenantID     int64     `json:"tenant_id"`
	TokenVersion int       `json:"token_version"`
	LoginAt      time.Time `json:"login_at"`
}

// Store 是基于 Redis 的会话存储。 | Store is a Redis-based session storage.
type Store struct {
	client *redis.Client
	prefix string
	ttl    time.Duration
}

// Option 是 Store 的可选配置。 | Option is optional configuration for Store.
type Option func(*Store)

// WithKeyPrefix 覆盖键前缀。 | WithKeyPrefix overrides the key prefix.
func WithKeyPrefix(prefix string) Option {
	return func(s *Store) {
		if prefix != "" {
			s.prefix = prefix
		}
	}
}

// WithTTL 覆盖会话有效期。 | WithTTL overrides the session validity period.
func WithTTL(ttl time.Duration) Option {
	return func(s *Store) {
		if ttl > 0 {
			s.ttl = ttl
		}
	}
}

// New 创建会话存储。addr 形如 127.0.0.1:6379，password 为空表示无密码。 | Create a new session store. The addr is in the form 127.0.0.1:6379, and an empty password means no password.
func New(addr, password string, db int, opts ...Option) (*Store, error) {
	if addr == "" {
		return nil, errors.New("session: Redis 地址不能为空")
	}
	store := &Store{
		client: redis.NewClient(&redis.Options{
			Addr:     addr,
			Password: password,
			DB:       db,
		}),
		prefix: DefaultKeyPrefix,
		ttl:    DefaultTTL,
	}
	for _, opt := range opts {
		opt(store)
	}
	return store, nil
}

// Key 返回会话键，格式为 <prefix>:<user_id>:<token_version>。 | Key returns the session key in the format <prefix>:<user_id>:<token_version>.
func (s *Store) Key(userID int64, tokenVersion int) string {
	return fmt.Sprintf("%s:%d:%d", s.prefix, userID, tokenVersion)
}

// Save 写入会话并设置过期时间。 | Save writes the session and sets the expiration time.
func (s *Store) Save(ctx context.Context, record Record) error {
	payload, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("session: 序列化会话失败: %w", err)
	}
	if err := s.client.Set(ctx, s.Key(record.UserID, record.TokenVersion), payload, s.ttl).Err(); err != nil {
		return fmt.Errorf("session: 写入会话失败: %w", err)
	}
	return nil
}

// Exists 判断会话是否有效（键存在且未过期）。 | Exists determines whether a session is valid (key exists and not expired).
func (s *Store) Exists(ctx context.Context, userID int64, tokenVersion int) (bool, error) {
	n, err := s.client.Exists(ctx, s.Key(userID, tokenVersion)).Result()
	if err != nil {
		return false, fmt.Errorf("session: 查询会话失败: %w", err)
	}
	return n > 0, nil
}

// Load 读取会话内容。 | Load reads the session content.
func (s *Store) Load(ctx context.Context, userID int64, tokenVersion int) (*Record, error) {
	raw, err := s.client.Get(ctx, s.Key(userID, tokenVersion)).Bytes()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return nil, nil
		}
		return nil, fmt.Errorf("session: 读取会话失败: %w", err)
	}
	record := &Record{}
	if err := json.Unmarshal(raw, record); err != nil {
		return nil, fmt.Errorf("session: 解析会话失败: %w", err)
	}
	return record, nil
}

// Delete 删除指定版本的会话，用于登出。 | Delete removes the session of a specified version, used for logout.
func (s *Store) Delete(ctx context.Context, userID int64, tokenVersion int) error {
	if err := s.client.Del(ctx, s.Key(userID, tokenVersion)).Err(); err != nil {
		return fmt.Errorf("session: 删除会话失败: %w", err)
	}
	return nil
}

// Ping 探测 Redis 连通性。 | Ping tests Redis connectivity.
func (s *Store) Ping(ctx context.Context) error {
	if err := s.client.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("session: Redis 不可用: %w", err)
	}
	return nil
}

// Close 关闭连接。 | Close the connection.
func (s *Store) Close() error { return s.client.Close() }
