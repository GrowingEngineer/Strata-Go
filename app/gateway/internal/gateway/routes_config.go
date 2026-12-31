package gateway

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
)

// routeConfig 是一条可由配置覆盖的路由定义。 | routeConfig is a route definition that can be overridden by configuration.
// 支持两种来源：环境变量 GATEWAY_ROUTES（JSON 数组）与 GATEWAY_ROUTES_FILE（JSON 文件路径）。 | Supports two sources: environment variable GATEWAY_ROUTES (JSON array) and GATEWAY_ROUTES_FILE (JSON file path).
// 示例： | Example:
//
//	GATEWAY_ROUTES='[{"prefix":"/api/v1/iam","service":"iam","target":"http://127.0.0.1:8081"}]'
type routeConfig struct {
	Prefix  string `json:"prefix"`
	Service string `json:"service"`
	Target  string `json:"target"`
}

// defaultRouteConfigs 是必须显式声明的内置服务路由。 | defaultRouteConfigs are built-in service routes that must be explicitly declared.
// BI 与 ETL 属于最后一批接入的服务，端口固定为 8088 / 8089： | BI and ETL belong to the last batch of services to be connected, with ports fixed at 8088 / 8089:
// 这里显式登记，避免默认端口表与路由前缀在不同环境出现口径漂移。 | Explicitly registered here to avoid discrepancies between the default port table and routing prefix across different environments.
// Target 留空表示由 serviceBaseURL 解析，仍可通过 <SVC>_BASE_URL / GATEWAY_<SVC>_URL 覆盖。 | Leaving the Target blank indicates it will be resolved by serviceBaseURL, but it can still be overridden through <SVC>_BASE_URL / GATEWAY_<SVC>_URL.
func defaultRouteConfigs() []routeConfig {
	return []routeConfig{
		{Prefix: "/api/v1/bi", Service: "bi", Target: ""},
		{Prefix: "/api/v1/etl", Service: "etl", Target: ""},
	}
}

// loadRouteConfigs 读取外部路由配置，未配置时返回 nil 表示使用内置默认表。 | loadRouteConfigs reads external routing configurations; if not configured, returns nil to indicate using the built-in default table.
func loadRouteConfigs(lookup EnvFunc) ([]routeConfig, error) {
	raw := ""
	if v, ok := lookup("GATEWAY_ROUTES"); ok {
		raw = strings.TrimSpace(v)
	}
	if raw == "" {
		if path, ok := lookup("GATEWAY_ROUTES_FILE"); ok && strings.TrimSpace(path) != "" {
			content, err := os.ReadFile(strings.TrimSpace(path))
			if err != nil {
				return nil, fmt.Errorf("gateway: 读取路由配置文件失败: %w", err)
			}
			raw = strings.TrimSpace(string(content))
		}
	}
	if raw == "" {
		return nil, nil
	}
	var configs []routeConfig
	if err := json.Unmarshal([]byte(raw), &configs); err != nil {
		return nil, fmt.Errorf("gateway: 解析路由配置失败: %w", err)
	}
	for i := range configs {
		configs[i].Prefix = strings.TrimSpace(configs[i].Prefix)
		configs[i].Service = strings.TrimSpace(configs[i].Service)
		configs[i].Target = strings.TrimSpace(configs[i].Target)
		if configs[i].Prefix == "" {
			return nil, fmt.Errorf("gateway: 第 %d 条路由缺少 prefix", i+1)
		}
		if !strings.HasPrefix(configs[i].Prefix, "/") {
			return nil, fmt.Errorf("gateway: 第 %d 条路由 prefix 必须以 / 开头: %s", i+1, configs[i].Prefix)
		}
		if configs[i].Target == "" && configs[i].Service == "" {
			return nil, fmt.Errorf("gateway: 第 %d 条路由必须提供 service 或 target", i+1)
		}
	}
	return configs, nil
}

// mergeRouteConfigs 用外部配置覆盖同前缀的内置路由，或新增前缀。 | mergeRouteConfigs uses external configuration to override built-in routes with the same prefix, or to add new prefixes.
func mergeRouteConfigs(base []*route, configs []routeConfig, lookup EnvFunc) ([]*route, error) {
	if len(configs) == 0 {
		return base, nil
	}
	index := make(map[string]int, len(base))
	for i, rt := range base {
		index[rt.prefix] = i
	}
	for _, cfg := range configs {
		raw := cfg.Target
		service := cfg.Service
		if raw == "" {
			raw = serviceBaseURL(service, lookup)
		}
		parsed, parseErr := url.Parse(raw)
		if parseErr != nil {
			return nil, &routeError{service: service, raw: raw, err: parseErr}
		}
		target := parsed
		if service == "" {
			service = strings.Trim(strings.TrimPrefix(cfg.Prefix, "/api/v1/"), "/")
		}
		rt := &route{prefix: cfg.Prefix, service: service, target: target, proxy: newReverseProxy(target)}
		if pos, ok := index[cfg.Prefix]; ok {
			base[pos] = rt
			continue
		}
		index[cfg.Prefix] = len(base)
		base = append(base, rt)
	}
	return base, nil
}
