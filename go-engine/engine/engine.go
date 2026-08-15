package engine

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

// Reconciler implements the reconciliation engine.
type Reconciler struct {
	store *Store
}

// NewReconciler creates a new reconciliation engine instance.
func NewReconciler(store *Store) *Reconciler {
	return &Reconciler{store: store}
}

// IngestEvent validates, saves, and reconciles a new incoming event.
func (r *Reconciler) IngestEvent(event Event) (CaseState, error) {
	// Validate fields
	if event.CaseID == "" {
		return CaseState{}, fmt.Errorf("missing case_id")
	}
	if event.EventID == "" {
		return CaseState{}, fmt.Errorf("missing event_id")
	}
	if event.Source != "audio" && event.Source != "transcript" && event.Source != "json" {
		return CaseState{}, fmt.Errorf("invalid source: %s", event.Source)
	}
	if event.Timestamp.IsZero() {
		return CaseState{}, fmt.Errorf("missing or invalid timestamp")
	}
	if event.Confidence < 0.0 || event.Confidence > 1.0 {
		return CaseState{}, fmt.Errorf("invalid confidence: must be between 0.0 and 1.0")
	}

	// Deduplicate
	if r.store.HasEvent(event.CaseID, event.EventID, event.Timestamp) {
		return CaseState{}, fmt.Errorf("duplicate event ID: %s for case %s and timestamp %s", event.EventID, event.CaseID, event.Timestamp.Format(time.RFC3339))
	}

	// Save the event
	if err := r.store.SaveEvent(event); err != nil {
		return CaseState{}, err
	}

	// Run full reconciliation
	if err := r.Reconcile(event.CaseID, event.EventID); err != nil {
		return CaseState{}, err
	}

	return r.store.GetState(event.CaseID)
}

// ReplayEvent processes a single event payload directly, skipping duplicate checks.
// Used for testing idempotency and direct replays.
func (r *Reconciler) ReplayEvent(event Event) (CaseState, error) {
	// Validate confidence
	if event.Confidence < 0.0 || event.Confidence > 1.0 {
		return CaseState{}, fmt.Errorf("invalid confidence: must be between 0.0 and 1.0")
	}

	// For replay, we check if we already have it. If not, save it.
	if !r.store.HasEvent(event.CaseID, event.EventID, event.Timestamp) {
		if err := r.store.SaveEvent(event); err != nil {
			return CaseState{}, err
		}
	}

	// Recalculate state for this case
	if err := r.Reconcile(event.CaseID, event.EventID); err != nil {
		return CaseState{}, err
	}

	return r.store.GetState(event.CaseID)
}

// Reconcile runs the reconciliation algorithm for a given case, re-processing all its events chronologically.
func (r *Reconciler) Reconcile(caseID string, triggeredByEventID string) error {
	// Get all events for this case
	events, err := r.store.GetEvents(caseID)
	if err != nil {
		return err
	}

	// Sort events chronologically (timestamp ascending)
	sort.Slice(events, func(i, j int) bool {
		return events[i].Timestamp.Before(events[j].Timestamp)
	})

	// Reset state history and audit trail for reconstruction
	r.store.resetCaseLock(caseID)

	// Reconstruct state version by version
	var currentState CaseState
	currentState.CaseID = caseID
	currentState.Facts = make(map[string]FactState)

	for idx, ev := range events {
		// Parse facts from event content
		var facts map[string]string
		if err := json.Unmarshal([]byte(ev.Content), &facts); err != nil {
			// Fallback: treat content as a single fact
			facts = map[string]string{
				"summary": ev.Content,
			}
		}

		changes := make(map[string]FactChange)

		for key, value := range facts {
			existingFact, exists := currentState.Facts[key]
			if !exists {
				// Initial assignment
				newFact := FactState{
					Value:          value,
					Source:         ev.Source,
					Confidence:     ev.Confidence,
					EventTimestamp: ev.Timestamp,
					EventID:        ev.EventID,
				}
				currentState.Facts[key] = newFact

				changes[key] = FactChange{
					OldValue:    "null",
					NewValue:    value,
					RuleApplied: "Initial assignment",
					Explanation: fmt.Sprintf("Initial value from %s source (confidence: %.2f)", ev.Source, ev.Confidence),
				}
			} else {
				// Reconcile conflict
				wins, rule, explanation := r.compareFacts(existingFact, ev, value)
				if wins {
					currentState.Facts[key] = FactState{
						Value:          value,
						Source:         ev.Source,
						Confidence:     ev.Confidence,
						EventTimestamp: ev.Timestamp,
						EventID:        ev.EventID,
					}
					changes[key] = FactChange{
						OldValue:    existingFact.Value,
						NewValue:    value,
						RuleApplied: rule,
						Explanation: explanation,
					}
				} else {
					// Existing wins, but if values are identical we still keep existing
					// but can note that the value didn't change.
					if existingFact.Value != value {
						changes[key] = FactChange{
							OldValue:    existingFact.Value,
							NewValue:    existingFact.Value,
							RuleApplied: rule,
							Explanation: fmt.Sprintf("Retained existing value. Reason: %s", explanation),
						}
					}
				}
			}
		}

		// Only save version and audit record if there was a change or it's the triggering event
		currentState.Version = idx + 1
		currentState.LastEventID = ev.EventID
		currentState.UpdatedAt = ev.Timestamp

		// Save the state version
		if err := r.store.SaveState(r.copyState(currentState)); err != nil {
			return err
		}

		// Create audit record
		auditRec := AuditRecord{
			CaseID:             caseID,
			Version:            currentState.Version,
			TriggeredByEventID: ev.EventID,
			Timestamp:          time.Now(),
			Changes:            changes,
			StateSnapshot:      currentState,
			Rationale:          fmt.Sprintf("Processed event %s from %s. Reconciled %d facts.", ev.EventID, ev.Source, len(changes)),
		}

		// Make a copy of state to ensure snapshot integrity
		auditRec.StateSnapshot = r.copyState(currentState)

		if err := r.store.SaveAuditRecord(auditRec); err != nil {
			return err
		}
	}

	return nil
}

// compareFacts evaluates if a new event should overwrite an existing fact state.
func (r *Reconciler) compareFacts(existing FactState, newEvent Event, newValue string) (wins bool, rule string, explanation string) {
	// Rule 1: Timestamp ordering (more recent wins)
	if newEvent.Timestamp.After(existing.EventTimestamp) {
		return true, "Timestamp ordering", fmt.Sprintf("Newer event timestamp: %s > %s", newEvent.Timestamp.Format(time.RFC3339), existing.EventTimestamp.Format(time.RFC3339))
	}
	if newEvent.Timestamp.Before(existing.EventTimestamp) {
		return false, "Timestamp ordering", fmt.Sprintf("Older event timestamp: %s < %s", newEvent.Timestamp.Format(time.RFC3339), existing.EventTimestamp.Format(time.RFC3339))
	}

	// Rule 2: Source reliability (higher confidence wins)
	if newEvent.Confidence > existing.Confidence {
		return true, "Source reliability", fmt.Sprintf("Higher confidence score: %.2f > %.2f", newEvent.Confidence, existing.Confidence)
	}
	if newEvent.Confidence < existing.Confidence {
		return false, "Source reliability", fmt.Sprintf("Lower confidence score: %.2f < %.2f", newEvent.Confidence, existing.Confidence)
	}

	// Rule 3: Source tie-breaker (json > transcript > audio)
	pNew := r.getSourcePriority(newEvent.Source)
	pExisting := r.getSourcePriority(existing.Source)
	if pNew > pExisting {
		return true, "Source tie-breaker", fmt.Sprintf("Higher source priority: %s > %s", newEvent.Source, existing.Source)
	}
	if pNew < pExisting {
		return false, "Source tie-breaker", fmt.Sprintf("Lower source priority: %s < %s", newEvent.Source, existing.Source)
	}

	// Rule 4: Lexicographical Event ID (smaller wins for determinism)
	if newEvent.EventID < existing.EventID {
		return true, "Lexicographical event ID", fmt.Sprintf("Smaller EventID: %s < %s", newEvent.EventID, existing.EventID)
	}
	return false, "Lexicographical event ID", fmt.Sprintf("Larger/equal EventID: %s >= %s", newEvent.EventID, existing.EventID)
}

// getSourcePriority assigns numeric priorities to sources (higher wins).
func (r *Reconciler) getSourcePriority(source string) int {
	switch source {
	case "json":
		return 3
	case "transcript":
		return 2
	case "audio":
		return 1
	default:
		return 0
	}
}

// copyState returns a deep copy of a CaseState.
func (r *Reconciler) copyState(s CaseState) CaseState {
	c := CaseState{
		CaseID:      s.CaseID,
		Version:     s.Version,
		LastEventID: s.LastEventID,
		UpdatedAt:   s.UpdatedAt,
		Facts:       make(map[string]FactState),
	}
	for k, v := range s.Facts {
		c.Facts[k] = v
	}
	return c
}

// GetConflicts detects any discrepancy in the facts proposed by different sources.
func (r *Reconciler) GetConflicts(caseID string) ([]Conflict, error) {
	events, err := r.store.GetEvents(caseID)
	if err != nil {
		return nil, err
	}

	state, err := r.store.GetState(caseID)
	if err != nil {
		return nil, err
	}

	type rawValue struct {
		value      string
		source     string
		timestamp  time.Time
		confidence float64
		eventID    string
	}
	proposed := make(map[string][]rawValue)

	for _, ev := range events {
		var facts map[string]string
		if err := json.Unmarshal([]byte(ev.Content), &facts); err != nil {
			// fallback if not json
			facts = map[string]string{"summary": ev.Content}
		}

		for k, v := range facts {
			proposed[k] = append(proposed[k], rawValue{
				value:      v,
				source:     ev.Source,
				timestamp:  ev.Timestamp,
				confidence: ev.Confidence,
				eventID:    ev.EventID,
			})
		}
	}

	var conflicts []Conflict

	for key, values := range proposed {
		uniqueValues := make(map[string]bool)
		for _, val := range values {
			uniqueValues[val.value] = true
		}

		if len(uniqueValues) <= 1 {
			continue
		}

		resolvedFact, exists := state.Facts[key]
		if !exists {
			continue
		}

		var competing []CompetingValue
		var winnerRaw rawValue
		foundWinner := false

		for _, val := range values {
			if val.eventID == resolvedFact.EventID {
				winnerRaw = val
				foundWinner = true
			}
			competing = append(competing, CompetingValue{
				Value:      val.value,
				Source:     val.source,
				Timestamp:  val.timestamp,
				Confidence: val.confidence,
				EventID:    val.eventID,
			})
		}

		if !foundWinner {
			winnerRaw = rawValue{
				value:      resolvedFact.Value,
				source:     resolvedFact.Source,
				timestamp:  resolvedFact.EventTimestamp,
				confidence: resolvedFact.Confidence,
				eventID:    resolvedFact.EventID,
			}
		}

		var explanations []string
		for _, val := range values {
			if val.value == winnerRaw.value {
				continue
			}
			var reason string
			if winnerRaw.timestamp.After(val.timestamp) {
				reason = fmt.Sprintf("'%s' (%s) superseded '%s' (%s) because its timestamp was newer (%s vs %s).",
					winnerRaw.value, winnerRaw.source, val.value, val.source,
					winnerRaw.timestamp.UTC().Format("15:04:05"), val.timestamp.UTC().Format("15:04:05"))
			} else if winnerRaw.timestamp.Before(val.timestamp) {
				reason = fmt.Sprintf("'%s' (%s) retained over newer '%s' (%s).", winnerRaw.value, winnerRaw.source, val.value, val.source)
			} else {
				if winnerRaw.confidence > val.confidence {
					reason = fmt.Sprintf("'%s' (%s) superseded '%s' (%s) because timestamps were equal and it had higher confidence (%.2f vs %.2f).",
						winnerRaw.value, winnerRaw.source, val.value, val.source, winnerRaw.confidence, val.confidence)
				} else if winnerRaw.confidence < val.confidence {
					reason = fmt.Sprintf("'%s' (%s) retained over higher confidence '%s' (%s).", winnerRaw.value, winnerRaw.source, val.value, val.source)
				} else {
					pWinner := r.getSourcePriority(winnerRaw.source)
					pVal := r.getSourcePriority(val.source)
					if pWinner > pVal {
						reason = fmt.Sprintf("'%s' (%s) superseded '%s' (%s) because timestamp and confidence were equal and '%s' has higher source priority.",
							winnerRaw.value, winnerRaw.source, val.value, val.source, winnerRaw.source)
					} else if pWinner < pVal {
						reason = fmt.Sprintf("'%s' (%s) retained over higher source priority '%s' (%s).", winnerRaw.value, winnerRaw.source, val.value, val.source)
					} else {
						reason = fmt.Sprintf("'%s' (%s) won lexicographical tie-breaker over '%s' (%s) (EventID %s < %s).",
							winnerRaw.value, winnerRaw.source, val.value, val.source, winnerRaw.eventID, val.eventID)
					}
				}
			}
			explanations = append(explanations, reason)
		}

		explanation := ""
		if len(explanations) > 0 {
			explanation = explanations[0]
		}

		conflicts = append(conflicts, Conflict{
			Key:             key,
			ResolvedValue:   resolvedFact.Value,
			WinnerEventID:   resolvedFact.EventID,
			CompetingValues: competing,
			Explanation:     explanation,
		})
	}

	return conflicts, nil
}
