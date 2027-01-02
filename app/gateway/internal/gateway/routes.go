package gateway

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

// DefaultQPS 是每 IP 默认限流速率。 | DefaultQPS is the default rate limit per IP.
const DefaultQPS = 100

// ErrMissingAuth 表示未注入验签器。 | ErrMissingAuth indicates that the signature verifier has not been injected.
var errMissingAuth = errors.New("gateway: 必须注入 authx.Authenticator")

// defaultServicePorts 是各服务默认监听端口，与 P0 端口表一致。 | defaultServicePorts are the default listening ports of each service, consistent with the P0 port table.
var defaultServicePorts = map[string]int{
	"iam":       8081,
	"workflow":  8082,
	"oa":        8083,
	"finance":   8084,
	"operation": 8087,
	"bi":        8088,
	"etl":       8089,
	"notify":    8086,
	"file":      8085,
	"basedata":  8090,
	"ai":        8091,
}

// ServicePorts 返回默认端口表副本。 | ServicePorts returns a copy of the default port table.
func ServicePorts() map[string]int {
	out := make(map[string]int, len(defaultServicePorts))
	for k, v := range defaultServicePorts {
		out[k] = v
	}
	return out
}

// serviceNames 返回稳定的服务名顺序。 | serviceNames returns a stable order of service names.
func serviceNames() []string {
	return []string{"iam", "workflow", "oa", "finance", "operation", "bi", "etl", "notify", "file", "basedata", "ai"}
}

// RouteInfo 描述一条生效路由。 | RouteInfo describes an active route.
type RouteInfo struct {
	Prefix  string `json:"prefix"`
	Service string `json:"service"`
	Target  string `json:"target"`
}

// routeError 表示下游地址非法。 | routeError indicates that the downstream address is illegal.
type routeError struct {
	service string
	raw     string
	err     error
}

func (e *routeError) Error() string {
	return fmt.Sprintf("gateway: 服务 %s 的下游地址非法(%s): %v", e.service, e.raw, e.err)
}

func (e *routeError) Unwrap() error { return e.err }

// defaultLookup 读取进程环境变量。 | defaultLookup reads the process environment variables.
func defaultLookup(key string) (string, bool) { return os.LookupEnv(key) }

// serviceBaseURL 计算某服务的下游基地址： | serviceBaseURL calculates the downstream base URL of a service:
// 优先 <SVC>_BASE_URL（如 IAM_BASE_URL），其次 GATEWAY_<SVC>_URL，最后回落到默认端口。 | Prioritize <SVC>_BASE_URL (e.g., IAM_BASE_URL), next GATEWAY_<SVC>_URL, and finally fall back to the default port.
func serviceBaseURL(svc string, lookup EnvFunc) string {
	upper := strings.ToUpper(svc)
	for _, key := range []string{upper + "_BASE_URL", "GATEWAY_" + upper + "_URL"} {
		if v, ok := lookup(key); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	port := defaultServicePorts[svc]
	if port == 0 {
		port = 8080
	}
	return fmt.Sprintf("http://127.0.0.1:%d", port)
}

// SessionChecker 校验登录会话是否仍然有效。 | SessionChecker validates whether the login session is still valid.
type SessionChecker interface {
	Exists(ctx context.Context, userID int64, tokenVersion int) (bool, error)
}
