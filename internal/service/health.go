// Package service holds business logic. It knows nothing about HTTP.
package service

// Health describes the state of the application.
type Health struct {
	Status      string `json:"status"`
	Service     string `json:"service"`
	Environment string `json:"environment"`
}

// HealthService reports application health.
type HealthService struct {
	name string
	env  string
}

// NewHealthService returns a HealthService for the named application.
func NewHealthService(name, env string) *HealthService {
	return &HealthService{name: name, env: env}
}

// Check returns the current health. It only confirms the process is running;
// it does not check external dependencies.
func (s *HealthService) Check() Health {
	return Health{Status: "ok", Service: s.name, Environment: s.env}
}
