package engine

import "time"

// Event represents an incoming legal summary event.
type Event struct {
	CaseID     string    `json:"case_id"`
	Source     string    `json:"source"`
	Timestamp  time.Time `json:"timestamp"`
	Content    string    `json:"content"` // JSON-encoded key-value facts
	EventID    string    `json:"event_id"`
	Confidence float64   `json:"confidence"`
}

// FactState represents the current reconciled state of a single legal fact.
type FactState struct {
	Value          string    `json:"value"`
	Source         string    `json:"source"`
	Confidence     float64   `json:"confidence"`
	EventTimestamp time.Time `json:"event_timestamp"`
	EventID        string    `json:"event_id"`
}

// CaseState represents the aggregated, reconciled state of a legal case.
type CaseState struct {
	CaseID      string               `json:"case_id"`
	Version     int                  `json:"version"`
	Facts       map[string]FactState `json:"facts"`
	LastEventID string               `json:"last_event_id"`
	UpdatedAt   time.Time            `json:"updated_at"`
}

// FactChange details the modification made to a specific fact during reconciliation.
type FactChange struct {
	OldValue    string `json:"old_value"`
	NewValue    string `json:"new_value"`
	RuleApplied string `json:"rule_applied"`
	Explanation string `json:"explanation"`
}

// AuditRecord logs the details of a single state transition or decision.
type AuditRecord struct {
	CaseID             string                `json:"case_id"`
	Version            int                   `json:"version"`
	TriggeredByEventID string                `json:"triggered_by_event_id"`
	Timestamp          time.Time             `json:"timestamp"`
	Changes            map[string]FactChange `json:"changes"`
	StateSnapshot      CaseState             `json:"state_snapshot"`
	Rationale          string                `json:"rationale"`
}

// CompetingValue represents a value proposed by a source for a fact.
type CompetingValue struct {
	Value      string    `json:"value"`
	Source     string    `json:"source"`
	Timestamp  time.Time `json:"timestamp"`
	Confidence float64   `json:"confidence"`
	EventID    string    `json:"event_id"`
}

// Conflict represents a detected discrepancy across sources for a key fact.
type Conflict struct {
	Key             string           `json:"key"`
	ResolvedValue   string           `json:"resolved_value"`
	WinnerEventID   string           `json:"winner_event_id"`
	CompetingValues []CompetingValue `json:"competing_values"`
	Explanation     string           `json:"explanation"`
}
