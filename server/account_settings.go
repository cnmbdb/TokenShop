package main

import "time"

// Keep account scheduling separate from the server-owned group and channel.
type accountSettings struct {
	Concurrency       int
	LoadFactor        *int
	Priority          int
	ExpiresAt         string
	AutoPauseOnExpiry bool
	Remark            string
	// Optional member editor fields; creation ignores these.
	Name            *string
	ModelMapping    map[string]string
	ClearExpiry     bool
	ClearLoadFactor bool
	InterceptWarmup *bool
}

func (s accountSettings) fields() (map[string]any, bool) {
	if s.Concurrency < 1 || s.Priority < 0 || s.LoadFactor != nil && *s.LoadFactor < 1 {
		return nil, false
	}
	fields := map[string]any{"concurrency": s.Concurrency, "priority": s.Priority, "auto_pause_on_expired": s.AutoPauseOnExpiry, "notes": s.Remark}
	if s.LoadFactor != nil {
		fields["load_factor"] = *s.LoadFactor
	}
	if s.ExpiresAt != "" {
		t, err := time.Parse(time.RFC3339, s.ExpiresAt)
		if err != nil || !t.After(time.Now()) {
			return nil, false
		}
		fields["expires_at"] = t.Unix()
	}
	return fields, true
}
