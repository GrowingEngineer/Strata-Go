// Package ai 是 AI 服务的能力域实现占位。 | Package ai is the placeholder for the AI service capability domain implementation.
// 服务标识与 app/ai 目录、网关路由前缀 /api/v1/ai 保持一致。 | The service identifier is consistent with the app/ai directory and gateway route prefix /api/v1/ai.
package ai

// Name 是服务标识，与 app/ai 目录、部署单元保持一致。 | Name is the service identifier, consistent with app/ai directory and deployment unit.
const Name = "ai"

// Service 是服务实例。 | Service is the service instance.
type Service struct {
	name string
}

// New 创建服务实例。 | New creates a service instance.
func New() *Service { return &Service{name: Name} }

// Name 返回服务标识。 | Name returns the service identifier.
func (s *Service) Name() string { return s.name }
