package service

import "time"

// Status describes the running instance.
type Status struct {
	Service       string    `json:"service"`
	Environment   string    `json:"environment"`
	StartedAt     time.Time `json:"started_at"`
	UptimeSeconds int64     `json:"uptime_seconds"`
}

// StatusService reports details about the running instance.
type StatusService struct {
	name      string
	env       string
	startedAt time.Time
}

// NewStatusService returns a StatusService for an instance started at startedAt.
func NewStatusService(name, env string, startedAt time.Time) *StatusService {
	return &StatusService{name: name, env: env, startedAt: startedAt}
}

// Status returns the current details of the instance.
func (s *StatusService) Status() Status {
	return Status{
		Service:       s.name,
		Environment:   s.env,
		StartedAt:     s.startedAt.UTC(),
		UptimeSeconds: int64(time.Since(s.startedAt).Seconds()),
	}
}
