// Package gateway 提供 API 网关能力：反向代理、JWT 鉴权 + 会话校验、按 IP 限流与结构化访问日志。 | The Package gateway provides API gateway capabilities: reverse proxy, JWT authentication, session verification, IP-based rate limiting, and structured access logging.
package gateway

import (
	"net/http"
	"net/http/httputil"
	"net/url"
	"sort"
	"strings"

	"strata/pkg/authx"
	"strata/pkg/i18n"
)

// EnvFunc 读取环境变量的函数，便于单测注入。 | EnvFunc is a function to read environment variables, convenient for unit test injection.
type EnvFunc func(key string) (string, bool)

// Options 是网关装配参数。 | Options are gateway assembly parameters.
type Options struct {
	// Auth 是 JWT 验签器。 | Auth is a JWT verifier.
	Auth *authx.Authenticator
	// Sessions 校验 Redis 会话是否有效；为 nil 时跳过会话校验。 | Sessions verify whether the Redis session is valid; skip session verification if it is nil.
	Sessions SessionChecker
	// QPS 是每 IP 每秒允许的请求数（令牌桶速率），<=0 时使用默认值 100。 | QPS is the number of requests allowed per IP per second (token bucket rate); if <=0, the default value of 100 is used.
	QPS int
	// Burst 是每 IP 令牌桶容量，<=0 时等于 QPS。 | Burst is the token bucket capacity per IP, equal to QPS when <= 0.
	Burst int
	// Lookup 读取下游地址环境变量；为 nil 时使用 os.LookupEnv。 | Lookup reads the downstream address from environment variables; uses os.LookupEnv if nil.
	Lookup EnvFunc
	// LogRequests 为 true 时输出访问日志，默认开启。 | When LogRequests is true, access logs are output. It is enabled by default.
	DisableAccessLog bool
	// APILog 是接口调用日志写入端；为 nil 时只输出访问日志不落库。 | APILog is the sink for API call logs; when nil only access logs are emitted and nothing is persisted.
	APILog APILogSink
}

// Server 是网关核心结构。 | Server is the core structure of the gateway.
type Server struct {
	auth     *authx.Authenticator
	sessions SessionChecker
	routes   []*route
	limiter  *ipLimiter
	logging  bool
	apiLog   APILogSink
}

// New 构建网关 HTTP 处理器。 | New build gateway HTTP handler.
func New(opts Options) (*Server, error) {
	if opts.Auth == nil {
		return nil, errMissingAuth
	}
	lookup := opts.Lookup
	if lookup == nil {
		lookup = defaultLookup
	}
	routes, err := buildRoutes(lookup)
	if err != nil {
		return nil, err
	}
	qps := opts.QPS
	if qps <= 0 {
		qps = DefaultQPS
	}
	burst := opts.Burst
	if burst <= 0 {
		burst = qps
	}
	s := &Server{
		auth:     opts.Auth,
		sessions: opts.Sessions,
		routes:   routes,
		limiter:  newIPLimiter(float64(qps), burst),
		logging:  !opts.DisableAccessLog,
		apiLog:   opts.APILog,
	}
	return s, nil
}

// Handler 返回完整中间件链：访问日志 -> 按 IP 限流 -> 鉴权 -> 反向代理。 | Handler returns the complete middleware chain: access log -> IP rate limiting -> authentication -> reverse proxy.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "service": "gateway"})
	})
	mux.HandleFunc("GET /gateway/routes", s.handleRoutes)
	mux.Handle("/", s.proxyHandler())

	var h http.Handler = mux
	h = s.authMiddleware(h)
	h = s.rateLimitMiddleware(h)
	if s.logging || s.apiLog != nil {
		h = accessLogMiddleware(h, s.apiLog, s.logging)
	}
	return i18n.Middleware(h)
}

// Routes 描述当前生效的下游路由，供排查使用。 | Routes describe the currently active downstream routes for troubleshooting purposes.
func (s *Server) Routes() []RouteInfo {
	out := make([]RouteInfo, 0, len(s.routes))
	for _, r := range s.routes {
		out = append(out, RouteInfo{Prefix: r.prefix, Service: r.service, Target: r.target.String()})
	}
	return out
}

func (s *Server) handleRoutes(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"code": 0, "message": "ok", "data": s.Routes()})
}

// proxyHandler 按路径前缀把请求转发到对应下游服务。 | proxyHandler forwards requests to the corresponding downstream service according to the path prefix.
func (s *Server) proxyHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rt := s.match(r.URL.Path)
		if rt == nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"code": 40401, "message": i18n.T(i18n.FromRequest(r), "no downstream service found for this path")})
			return
		}
		rt.proxy.ServeHTTP(w, r)
	})
}

func (s *Server) match(path string) *route {
	for _, rt := range s.routes {
		if strings.HasPrefix(path, rt.prefix) {
			return rt
		}
	}
	return nil
}

// route 是一条下游路由。 | The route is a downstream route.
type route struct {
	prefix  string
	service string
	target  *url.URL
	proxy   *httputil.ReverseProxy
}

// buildRoutes 依据内置端口表 + 环境变量覆盖构建路由表。 | buildRoutes constructs the routing table based on the built-in port table and environment variable overrides.
func buildRoutes(lookup EnvFunc) ([]*route, error) {
	services := serviceNames()
	routes := make([]*route, 0, len(services))
	for _, svc := range services {
		raw := serviceBaseURL(svc, lookup)
		target, err := url.Parse(raw)
		if err != nil {
			return nil, &routeError{service: svc, raw: raw, err: err}
		}
		routes = append(routes, &route{
			prefix:  "/api/v1/" + svc,
			service: svc,
			target:  target,
			proxy:   newReverseProxy(target),
		})
	}
	// 先合并显式登记的内置路由（bi → 8088、etl → 8089）。 | First, merge the explicitly registered built-in routes (bi → 8088, etl → 8089).
	routes, err := mergeRouteConfigs(routes, defaultRouteConfigs(), lookup)
	if err != nil {
		return nil, err
	}
	// 外部路由配置（GATEWAY_ROUTES / GATEWAY_ROUTES_FILE）可覆盖同前缀路由或新增前缀。 | External routing configuration (GATEWAY_ROUTES / GATEWAY_ROUTES_FILE) can override routes with the same prefix or add new prefixes.
	configs, loadErr := loadRouteConfigs(lookup)
	if loadErr != nil {
		return nil, loadErr
	}
	routes, err = mergeRouteConfigs(routes, configs, lookup)
	if err != nil {
		return nil, err
	}
	// 前缀越长越优先，避免同前缀服务互相抢先。 | The longer the prefix, the higher the priority, to prevent services with the same prefix from preempting each other.
	sort.SliceStable(routes, func(i, j int) bool { return len(routes[i].prefix) > len(routes[j].prefix) })
	return routes, nil
}

// newReverseProxy 构造保留原始路径的反向代理。 | newReverseProxy constructs a reverse proxy that preserves the original path.
func newReverseProxy(target *url.URL) *httputil.ReverseProxy {
	proxy := httputil.NewSingleHostReverseProxy(target)
	inner := proxy.Director
	proxy.Director = func(r *http.Request) {
		inner(r)
		r.Host = target.Host
		r.Header.Set("X-Forwarded-Host", r.Header.Get("Host"))
		if traceID := traceIDFrom(r); traceID != "" {
			r.Header.Set("X-Trace-Id", traceID)
		}
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		l := logger()
		l.Error("下游服务请求失败", "service", target.String(), "path", r.URL.Path, "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]any{"code": 50201, "message": i18n.T(i18n.FromRequest(r), "downstream service is unavailable")})
	}
	return proxy
}
