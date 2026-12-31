// Package config 统一从环境变量加载配置并做结构体校验。 | Package config loads configuration uniformly from environment variables and validates the structure.
// 敏感信息（数据库口令、JWT 密钥）只允许来自环境变量或密钥管理，禁止入库。 | Sensitive information (database passwords, JWT keys) is only allowed from environment variables or key management; inbound information is prohibited.
package config

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

// 运行环境取值。 | Runtime environment values.
const (
	EnvDev  = "dev"
	EnvTest = "test"
	EnvProd = "prod"
)

// HTTPConfig 是 HTTP 服务参数。 | HTTPConfig is HTTP service parameters.
type HTTPConfig struct {
	Port            int
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
	IdleTimeout     time.Duration
	ShutdownTimeout time.Duration
}

// DBConfig 是 MySQL 连接参数。 | DBConfig is MySQL connection parameters.
type DBConfig struct {
	Driver          string
	DSN             string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
}

// RedisConfig 是缓存连接参数。 | RedisConfig is a cache connection parameter.
type RedisConfig struct {
	Addr     string
	Password string
	DB       int
}

// JWTConfig 是令牌签发与验签参数。 | JWTConfig is the token issuance and verification parameter.
type JWTConfig struct {
	Issuer    string
	Secret    string
	AccessTTL time.Duration
}

// KafkaConfig 是消息队列参数。 | KafkaConfig is message queue parameters.
type KafkaConfig struct {
	Brokers  []string
	GroupID  string
	ClientID string
}

// OTelConfig 是链路与指标上报参数。 | OTelConfig is parameters for tracing and metrics reporting.
type OTelConfig struct {
	Enabled     bool
	Endpoint    string
	SampleRatio float64
}

// Config 是进程级配置聚合。 | Config is a process-level configuration aggregation.
type Config struct {
	Env         string
	ServiceName string
	HTTP        HTTPConfig
	DB          DBConfig
	Redis       RedisConfig
	JWT         JWTConfig
	Kafka       KafkaConfig
	OTel        OTelConfig
}

// Load 从环境变量加载配置并校验。 | Load loads and validates the configuration from the environment variable.
func Load() (*Config, error) {
	c := &Config{
		Env:         StringEnv("PLATFORM_ENV", EnvDev),
		ServiceName: StringEnv("SERVICE_NAME", "platform"),
		HTTP: HTTPConfig{
			Port:            IntEnv("HTTP_PORT", 8080),
			ReadTimeout:     DurationEnv("HTTP_READ_TIMEOUT", 15*time.Second),
			WriteTimeout:    DurationEnv("HTTP_WRITE_TIMEOUT", 30*time.Second),
			IdleTimeout:     DurationEnv("HTTP_IDLE_TIMEOUT", 60*time.Second),
			ShutdownTimeout: DurationEnv("HTTP_SHUTDOWN_TIMEOUT", 10*time.Second),
		},
		DB: DBConfig{
			Driver:          StringEnv("DB_DRIVER", "mysql"),
			DSN:             StringEnv("DB_DSN", ""),
			MaxOpenConns:    IntEnv("DB_MAX_OPEN_CONNS", 20),
			MaxIdleConns:    IntEnv("DB_MAX_IDLE_CONNS", 10),
			ConnMaxLifetime: DurationEnv("DB_CONN_MAX_LIFETIME", 30*time.Minute),
		},
		Redis: RedisConfig{
			Addr:     StringEnv("REDIS_ADDR", ""),
			Password: StringEnv("REDIS_PASSWORD", ""),
			DB:       IntEnv("REDIS_DB", 0),
		},
		JWT: JWTConfig{
			Issuer:    StringEnv("JWT_ISSUER", "platform"),
			Secret:    StringEnv("JWT_SECRET", ""),
			AccessTTL: DurationEnv("JWT_ACCESS_TTL", 2*time.Hour),
		},
		Kafka: KafkaConfig{
			Brokers:  CSVEnv("KAFKA_BROKERS", nil),
			GroupID:  StringEnv("KAFKA_GROUP_ID", ""),
			ClientID: StringEnv("KAFKA_CLIENT_ID", "platform"),
		},
		OTel: OTelConfig{
			Enabled:     BoolEnv("OTEL_ENABLED", false),
			Endpoint:    StringEnv("OTEL_ENDPOINT", ""),
			SampleRatio: FloatEnv("OTEL_SAMPLE_RATIO", 0.1),
		},
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return c, nil
}

// Validate 校验配置的合法性与跨字段约束。 | Validate checks configuration legality and cross-field constraints.
func (c *Config) Validate() error {
	switch c.Env {
	case EnvDev, EnvTest, EnvProd:
	default:
		return fmt.Errorf("config: PLATFORM_ENV=%q 非法，可选 dev/test/prod", c.Env)
	}
	if c.HTTP.Port <= 0 || c.HTTP.Port > 65535 {
		return fmt.Errorf("config: HTTP_PORT=%d 非法", c.HTTP.Port)
	}
	if c.HTTP.ShutdownTimeout <= 0 {
		return fmt.Errorf("config: HTTP_SHUTDOWN_TIMEOUT 必须大于 0")
	}
	if c.DB.MaxOpenConns <= 0 {
		return fmt.Errorf("config: DB_MAX_OPEN_CONNS 必须大于 0")
	}
	if c.DB.MaxIdleConns > c.DB.MaxOpenConns {
		return fmt.Errorf("config: DB_MAX_IDLE_CONNS(%d) 不能大于 DB_MAX_OPEN_CONNS(%d)",
			c.DB.MaxIdleConns, c.DB.MaxOpenConns)
	}
	if c.OTel.SampleRatio < 0 || c.OTel.SampleRatio > 1 {
		return fmt.Errorf("config: OTEL_SAMPLE_RATIO=%v 必须在 0 到 1 之间", c.OTel.SampleRatio)
	}
	// 统一鉴权密钥口径：JWT_SECRET 只能来自环境变量，代码内不提供任何默认值。 | Unified authentication key specification: JWT_SECRET must come from environment variables, no default value provided in code.
	// 缺失时各服务在启动阶段直接失败，避免出现「某服务用 A 密钥签发、另一服务用 B 密钥校验」的隐性故障。 | If lost, all services will directly fail during startup, avoiding the hidden failure of "one service issuing keys A and another using B key verification."
	if strings.TrimSpace(c.JWT.Secret) == "" {
		return fmt.Errorf("config: 缺少环境变量 JWT_SECRET（签发与校验共用同一密钥，必须显式注入，代码内无默认值）")
	}
	if c.IsProd() {
		if c.DB.DSN == "" {
			return fmt.Errorf("config: 生产环境必须配置 DB_DSN")
		}
	}
	return nil
}

// IsProd 判断是否生产环境。 | IsProd determines whether it is a production environment.
func (c *Config) IsProd() bool { return c.Env == EnvProd }

// HTTPAddr 返回 HTTP 监听地址。 | HTTPAddr returns the HTTP listening address.
func (c *Config) HTTPAddr() string {
	return net.JoinHostPort("", strconv.Itoa(c.HTTP.Port))
}

// StringEnv 读取字符串环境变量，缺省返回 def。 | StringEnv reads string environment variables, returning 'def' by default.
func StringEnv(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		return v
	}
	return def
}

// RequiredEnv 读取必填字符串环境变量。 | RequiredEnv reads a required string environment variable.
func RequiredEnv(key string) (string, error) {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return "", fmt.Errorf("config: 必填环境变量 %s 未设置", key)
	}
	return v, nil
}

// IntEnv 读取整型环境变量，解析失败时返回 def。 | IntEnv reads an integer environment variable and returns def if parsing fails.
func IntEnv(key string, def int) int {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		if parsed, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return parsed
		}
	}
	return def
}

// BoolEnv 读取布尔环境变量，支持 1/0/true/false/yes/no。 | BoolEnv reads boolean environment variables, supporting 1/0/true/false/yes/no.
func BoolEnv(key string, def bool) bool {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return def
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return def
	}
}

// FloatEnv 读取浮点环境变量，仅用于比例类配置，禁止用于金额。 | FloatEnv reads float environment variables, used only for proportion-type configurations, and is prohibited for amounts.
func FloatEnv(key string, def float64) float64 {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			return parsed
		}
	}
	return def
}

// DurationEnv 读取时长环境变量，如 15s、30m。 | DurationEnv reads the duration environment variable, such as 15s, 30m.
func DurationEnv(key string, def time.Duration) time.Duration {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		if parsed, err := time.ParseDuration(strings.TrimSpace(v)); err == nil {
			return parsed
		}
	}
	return def
}

// CSVEnv 读取逗号分隔的列表环境变量。 | CSVEnv reads environment variables that are comma-separated lists.
func CSVEnv(key string, def []string) []string {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return def
	}
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		return def
	}
	return out
}
