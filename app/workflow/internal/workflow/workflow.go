// Package workflow 是 流程中心 服务的领域实现占位。 | Package workflow is a process center service for realizing the implementation.
// P0 只保留服务标识与实例骨架，P1 起按 domain / application / infrastructure 分层填充。 | P0 only keeps the service identifier and instance skeleton, P1 is filled according to domain / application / infrastructure layering.
package workflow

// Name 是服务标识，与 app/workflow 目录、api 契约包、部署单元保持一致。 | Name is the service identifier, consistent with the app/workflow directory, API contract package, and deployment unit.
const Name = "workflow"

// Service 是服务实例，后续在此注入仓储、领域服务与外部依赖。 | Service is the service instance, into which repositories, domain services, and external dependencies will be injected later.
type Service struct {
	name string
}

// New 创建服务实例。 | New creates a service instance.
func New() *Service {
	return &Service{name: Name}
}

// Name 返回服务标识。 | Name returns the service identifier.
func (s *Service) Name() string {
	return s.name
}
