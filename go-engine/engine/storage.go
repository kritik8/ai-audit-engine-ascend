package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Store manages all in-memory events, states, and audit trails, synchronized to disk.
type Store struct {
	mu            sync.RWMutex
	dataDir       string
	events        map[string][]Event       // caseID -> list of events
	states        map[string][]CaseState   // caseID -> version history of states
	audits        map[string][]AuditRecord // caseID -> list of audit records
	processedKeys map[string]bool          // set of processed case_id:event_id:timestamp combinations
}

// NewStore initializes an in-memory store linked to a data directory.
func NewStore(dataDir string) (*Store, error) {
	s := &Store{
		dataDir:       dataDir,
		events:        make(map[string][]Event),
		states:        make(map[string][]CaseState),
		audits:        make(map[string][]AuditRecord),
		processedKeys: make(map[string]bool),
	}

	// Create directories if they don't exist
	dirs := []string{
		filepath.Join(dataDir, "events"),
		filepath.Join(dataDir, "states"),
		filepath.Join(dataDir, "audits"),
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return nil, fmt.Errorf("failed to create directory %s: %w", dir, err)
		}
	}

	if err := s.loadFromDisk(); err != nil {
		return nil, fmt.Errorf("failed to load data from disk: %w", err)
	}

	return s, nil
}

// HasEvent checks if an event (by case_id, event_id, and timestamp) has already been ingested.
func (s *Store) HasEvent(caseID, eventID string, timestamp time.Time) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	key := fmt.Sprintf("%s:%s:%s", caseID, eventID, timestamp.UTC().Format(time.RFC3339))
	return s.processedKeys[key]
}

// SaveEvent appends an event to a case's log and updates the global deduplication set.
func (s *Store) SaveEvent(event Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.events[event.CaseID] = append(s.events[event.CaseID], event)
	key := fmt.Sprintf("%s:%s:%s", event.CaseID, event.EventID, event.Timestamp.UTC().Format(time.RFC3339))
	s.processedKeys[key] = true

	return s.saveToDiskLock(event.CaseID, true, false, false)
}

// GetEvents retrieves all events for a case.
func (s *Store) GetEvents(caseID string) ([]Event, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	evs, exists := s.events[caseID]
	if !exists {
		return []Event{}, nil
	}

	// Return a copy to prevent race conditions on external modification
	copied := make([]Event, len(evs))
	copy(copied, evs)
	return copied, nil
}

// SaveState appends a new state version.
func (s *Store) SaveState(state CaseState) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	history := s.states[state.CaseID]
	state.Version = len(history) + 1
	s.states[state.CaseID] = append(history, state)

	return s.saveToDiskLock(state.CaseID, false, true, false)
}

// GetState retrieves the latest state version of a case.
func (s *Store) GetState(caseID string) (CaseState, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	history, exists := s.states[caseID]
	if !exists || len(history) == 0 {
		return CaseState{CaseID: caseID, Version: 0, Facts: make(map[string]FactState)}, nil
	}

	return history[len(history)-1], nil
}

// GetStateVersions returns all historical versions of a case's state.
func (s *Store) GetStateVersions(caseID string) ([]CaseState, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	history, exists := s.states[caseID]
	if !exists {
		return []CaseState{}, nil
	}

	copied := make([]CaseState, len(history))
	copy(copied, history)
	return copied, nil
}

// GetStateVersion retrieves a specific version of a case state (1-indexed).
func (s *Store) GetStateVersion(caseID string, version int) (CaseState, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	history, exists := s.states[caseID]
	if !exists || version < 1 || version > len(history) {
		return CaseState{}, fmt.Errorf("state version %d not found for case %s", version, caseID)
	}

	return history[version-1], nil
}

// SaveAuditRecord stores a new audit record for a case.
func (s *Store) SaveAuditRecord(record AuditRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.audits[record.CaseID] = append(s.audits[record.CaseID], record)

	return s.saveToDiskLock(record.CaseID, false, false, true)
}

// GetAuditTrail retrieves the audit log for a case.
func (s *Store) GetAuditTrail(caseID string) ([]AuditRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	records, exists := s.audits[caseID]
	if !exists {
		return []AuditRecord{}, nil
	}

	copied := make([]AuditRecord, len(records))
	copy(copied, records)
	return copied, nil
}

// ResetCase clears the current state history and audits to allow clean re-reconciliation or rollbacks.
// Events are preserved, but state and audits are wiped. Lock must be held.
func (s *Store) resetCaseLock(caseID string) {
	s.states[caseID] = []CaseState{}
	s.audits[caseID] = []AuditRecord{}
}

// RollbackState rolls back the state of a case to a specific version.
// This prunes any events received after that version's event timestamp, clears subsequent states/audits,
// and regenerates.
func (s *Store) RollbackState(caseID string, version int, reconstructFunc func(caseID string) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	history, exists := s.states[caseID]
	if !exists || version < 1 || version > len(history) {
		return fmt.Errorf("invalid version %d for case %s", version, caseID)
	}

	targetState := history[version-1]
	targetTime := targetState.UpdatedAt

	// Prune events that occurred after the target time
	allEvents := s.events[caseID]
	var keptEvents []Event
	for _, ev := range allEvents {
		if !ev.Timestamp.After(targetTime) {
			keptEvents = append(keptEvents, ev)
		} else {
			// Remove from global deduplication list
			key := fmt.Sprintf("%s:%s:%s", ev.CaseID, ev.EventID, ev.Timestamp.UTC().Format(time.RFC3339))
			delete(s.processedKeys, key)
		}
	}

	s.events[caseID] = keptEvents
	s.resetCaseLock(caseID)

	// Persist the pruned events immediately
	if err := s.saveToDiskLock(caseID, true, true, true); err != nil {
		return err
	}

	// Release lock temporarily to run the engine reconstruction
	s.mu.Unlock()
	err := reconstructFunc(caseID)
	s.mu.Lock()

	return err
}

// ListCases returns a list of all active case IDs.
func (s *Store) ListCases() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	cases := make([]string, 0, len(s.events))
	for caseID := range s.events {
		cases = append(cases, caseID)
	}
	return cases
}

// saveToDiskLock serializes and writes in-memory case data to files. Lock MUST be held.
func (s *Store) saveToDiskLock(caseID string, ev, st, au bool) error {
	if ev {
		path := filepath.Join(s.dataDir, "events", caseID+".json")
		data, err := json.MarshalIndent(s.events[caseID], "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(path, data, 0644); err != nil {
			return err
		}
	}
	if st {
		path := filepath.Join(s.dataDir, "states", caseID+".json")
		data, err := json.MarshalIndent(s.states[caseID], "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(path, data, 0644); err != nil {
			return err
		}
	}
	if au {
		path := filepath.Join(s.dataDir, "audits", caseID+".json")
		data, err := json.MarshalIndent(s.audits[caseID], "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(path, data, 0644); err != nil {
			return err
		}
	}
	return nil
}

// loadFromDisk populates the store from existing JSON files on startup.
func (s *Store) loadFromDisk() error {
	// Read events
	eventsDir := filepath.Join(s.dataDir, "events")
	files, err := os.ReadDir(eventsDir)
	if err != nil && !os.IsNotExist(err) {
		return err
	}

	for _, file := range files {
		if filepath.Ext(file.Name()) != ".json" {
			continue
		}
		caseID := file.Name()[:len(file.Name())-len(".json")]

		// Read and load events
		evPath := filepath.Join(eventsDir, file.Name())
		data, err := os.ReadFile(evPath)
		if err != nil {
			return err
		}
		var evs []Event
		if err := json.Unmarshal(data, &evs); err != nil {
			return err
		}
		s.events[caseID] = evs
		for _, ev := range evs {
			key := fmt.Sprintf("%s:%s:%s", ev.CaseID, ev.EventID, ev.Timestamp.UTC().Format(time.RFC3339))
			s.processedKeys[key] = true
		}

		// Read and load states (if any)
		stPath := filepath.Join(s.dataDir, "states", file.Name())
		if stateData, err := os.ReadFile(stPath); err == nil {
			var sts []CaseState
			if err := json.Unmarshal(stateData, &sts); err == nil {
				s.states[caseID] = sts
			}
		}

		// Read and load audits (if any)
		auPath := filepath.Join(s.dataDir, "audits", file.Name())
		if auditData, err := os.ReadFile(auPath); err == nil {
			var aus []AuditRecord
			if err := json.Unmarshal(auditData, &aus); err == nil {
				s.audits[caseID] = aus
			}
		}
	}

	return nil
}
