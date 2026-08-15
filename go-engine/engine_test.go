package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/user/ai-audit-engine/go-engine/engine"
)

func setupTempStore(t *testing.T) (*engine.Store, string) {
	tempDir, err := os.MkdirTemp("", "go-engine-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}

	store, err := engine.NewStore(tempDir)
	if err != nil {
		os.RemoveAll(tempDir)
		t.Fatalf("failed to create store: %v", err)
	}

	return store, tempDir
}

func cleanupStore(dir string) {
	os.RemoveAll(dir)
}

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

func TestDuplicateHandling(t *testing.T) {
	store, dir := setupTempStore(t)
	defer cleanupStore(dir)

	reconciler := engine.NewReconciler(store)

	ev := engine.Event{
		CaseID:     "case1",
		Source:     "json",
		Timestamp:  parseTime("2026-08-15T10:00:00Z"),
		Content:    `{"plaintiff":"John Doe"}`,
		EventID:    "evt_1",
		Confidence: 0.95,
	}

	_, err := reconciler.IngestEvent(ev)
	if err != nil {
		t.Fatalf("unexpected error ingesting first event: %v", err)
	}

	// Ingesting again should fail with duplicate event ID
	_, err = reconciler.IngestEvent(ev)
	if err == nil {
		t.Fatalf("expected duplicate event error, got nil")
	}
}

func TestTemporalOrderingAndConflictResolution(t *testing.T) {
	store, dir := setupTempStore(t)
	defer cleanupStore(dir)

	reconciler := engine.NewReconciler(store)

	// We ingest out of order: t1, t3, then late event t2.
	ev1 := engine.Event{
		CaseID:     "case2",
		Source:     "audio",
		Timestamp:  parseTime("2026-08-15T10:00:00Z"),
		Content:    `{"plaintiff":"Alice", "amount":"500"}`,
		EventID:    "evt_1",
		Confidence: 0.70,
	}

	ev3 := engine.Event{
		CaseID:     "case2",
		Source:     "transcript",
		Timestamp:  parseTime("2026-08-15T10:10:00Z"),
		Content:    `{"plaintiff":"Bob", "amount":"1000"}`,
		EventID:    "evt_3",
		Confidence: 0.85,
	}

	ev2Late := engine.Event{
		CaseID:     "case2",
		Source:     "json",
		Timestamp:  parseTime("2026-08-15T10:05:00Z"),
		Content:    `{"plaintiff":"Charlie", "amount":"800"}`,
		EventID:    "evt_2",
		Confidence: 0.95,
	}

	// 1. Ingest t1 (10:00)
	state, err := reconciler.IngestEvent(ev1)
	if err != nil {
		t.Fatalf("error ingesting ev1: %v", err)
	}
	if state.Facts["plaintiff"].Value != "Alice" {
		t.Errorf("expected plaintiff Alice, got %s", state.Facts["plaintiff"].Value)
	}
	if state.Facts["amount"].Value != "500" {
		t.Errorf("expected amount 500, got %s", state.Facts["amount"].Value)
	}

	// 2. Ingest t3 (10:10)
	state, err = reconciler.IngestEvent(ev3)
	if err != nil {
		t.Fatalf("error ingesting ev3: %v", err)
	}
	// At 10:10, Bob and 1000 should win because 10:10 is newer than 10:00
	if state.Facts["plaintiff"].Value != "Bob" {
		t.Errorf("expected plaintiff Bob, got %s", state.Facts["plaintiff"].Value)
	}
	if state.Facts["amount"].Value != "1000" {
		t.Errorf("expected amount 1000, got %s", state.Facts["amount"].Value)
	}

	// 3. Ingest late event t2 (10:05)
	state, err = reconciler.IngestEvent(ev2Late)
	if err != nil {
		t.Fatalf("error ingesting late ev2: %v", err)
	}

	// Re-reconciliation chronologically:
	// t1 (10:00): Alice, 500
	// t2 (10:05): Charlie, 800 (wins over t1 because 10:05 > 10:00)
	// t3 (10:10): Bob, 1000 (wins over t2 because 10:10 > 10:05)
	// Therefore, final state at 10:10 should still be Bob and 1000!
	if state.Facts["plaintiff"].Value != "Bob" {
		t.Errorf("expected plaintiff Bob after late event, got %s", state.Facts["plaintiff"].Value)
	}
	if state.Facts["amount"].Value != "1000" {
		t.Errorf("expected amount 1000 after late event, got %s", state.Facts["amount"].Value)
	}

	// Let's verify the intermediate states (Version 2 which corresponds to event t2 at 10:05)
	versions, err := store.GetStateVersions("case2")
	if err != nil {
		t.Fatalf("error getting versions: %v", err)
	}

	if len(versions) != 3 {
		t.Fatalf("expected 3 versions, got %d", len(versions))
	}

	// Version 1 (t1: 10:00)
	if versions[0].Facts["plaintiff"].Value != "Alice" {
		t.Errorf("Version 1 mismatch: expected Alice, got %s", versions[0].Facts["plaintiff"].Value)
	}
	// Version 2 (t2: 10:05)
	if versions[1].Facts["plaintiff"].Value != "Charlie" {
		t.Errorf("Version 2 mismatch: expected Charlie, got %s", versions[1].Facts["plaintiff"].Value)
	}
	// Version 3 (t3: 10:10)
	if versions[2].Facts["plaintiff"].Value != "Bob" {
		t.Errorf("Version 3 mismatch: expected Bob, got %s", versions[2].Facts["plaintiff"].Value)
	}
}

func TestConfidenceAndSourcePriorityTieBreaker(t *testing.T) {
	store, dir := setupTempStore(t)
	defer cleanupStore(dir)

	reconciler := engine.NewReconciler(store)

	// Two events at the same timestamp.
	// Event 1: audio, confidence 0.8, plaintiff Alice
	// Event 2: transcript, confidence 0.8, plaintiff Bob
	// Since confidence is tied, source priority transcript > audio wins, so Bob wins.
	t0 := parseTime("2026-08-15T12:00:00Z")

	ev1 := engine.Event{
		CaseID:     "case3",
		Source:     "audio",
		Timestamp:  t0,
		Content:    `{"plaintiff":"Alice"}`,
		EventID:    "evt_1",
		Confidence: 0.80,
	}

	ev2 := engine.Event{
		CaseID:     "case3",
		Source:     "transcript",
		Timestamp:  t0,
		Content:    `{"plaintiff":"Bob"}`,
		EventID:    "evt_2",
		Confidence: 0.80,
	}

	_, _ = reconciler.IngestEvent(ev1)
	state, err := reconciler.IngestEvent(ev2)
	if err != nil {
		t.Fatalf("failed ingestion: %v", err)
	}

	if state.Facts["plaintiff"].Value != "Bob" {
		t.Errorf("expected tie-breaker Bob (transcript), got %s", state.Facts["plaintiff"].Value)
	}

	// Now send a JSON event at the same timestamp with LOWER confidence (e.g. 0.75)
	// Since it has lower confidence, transcript (0.80) should win over json (0.75)
	// Because Rule 2 (Confidence) takes priority over Rule 3 (Source Priority).
	ev3 := engine.Event{
		CaseID:     "case3",
		Source:     "json",
		Timestamp:  t0,
		Content:    `{"plaintiff":"Charlie"}`,
		EventID:    "evt_3",
		Confidence: 0.75,
	}

	state, err = reconciler.IngestEvent(ev3)
	if err != nil {
		t.Fatalf("failed ingestion: %v", err)
	}

	if state.Facts["plaintiff"].Value != "Bob" {
		t.Errorf("expected Bob to retain win due to higher confidence (0.80 > 0.75), got %s", state.Facts["plaintiff"].Value)
	}
}

func TestReplayAndIdempotency(t *testing.T) {
	store, dir := setupTempStore(t)
	defer cleanupStore(dir)

	reconciler := engine.NewReconciler(store)

	ev := engine.Event{
		CaseID:     "case4",
		Source:     "json",
		Timestamp:  parseTime("2026-08-15T10:00:00Z"),
		Content:    `{"defendant":"Acme Corp"}`,
		EventID:    "evt_1",
		Confidence: 0.95,
	}

	state1, err := reconciler.IngestEvent(ev)
	if err != nil {
		t.Fatalf("ingest err: %v", err)
	}

	// Replaying same event should run without error and result in the exact same state
	state2, err := reconciler.ReplayEvent(ev)
	if err != nil {
		t.Fatalf("replay err: %v", err)
	}

	if state1.Version != state2.Version {
		t.Errorf("versions mismatch: %d vs %d", state1.Version, state2.Version)
	}
	if state1.Facts["defendant"].Value != state2.Facts["defendant"].Value {
		t.Errorf("data mismatch: %s vs %s", state1.Facts["defendant"].Value, state2.Facts["defendant"].Value)
	}
}

func TestRollback(t *testing.T) {
	store, dir := setupTempStore(t)
	defer cleanupStore(dir)

	reconciler := engine.NewReconciler(store)

	ev1 := engine.Event{
		CaseID:     "case5",
		Source:     "json",
		Timestamp:  parseTime("2026-08-15T10:00:00Z"),
		Content:    `{"fact":"A"}`,
		EventID:    "evt_1",
		Confidence: 0.9,
	}
	ev2 := engine.Event{
		CaseID:     "case5",
		Source:     "json",
		Timestamp:  parseTime("2026-08-15T10:05:00Z"),
		Content:    `{"fact":"B"}`,
		EventID:    "evt_2",
		Confidence: 0.9,
	}

	_, _ = reconciler.IngestEvent(ev1)
	_, _ = reconciler.IngestEvent(ev2)

	// Rollback to version 1
	err := store.RollbackState("case5", 1, func(cID string) error {
		return reconciler.Reconcile(cID, "rollback")
	})
	if err != nil {
		t.Fatalf("rollback error: %v", err)
	}

	finalState, err := store.GetState("case5")
	if err != nil {
		t.Fatalf("get state error: %v", err)
	}

	if finalState.Version != 1 {
		t.Errorf("expected version 1 after rollback, got %d", finalState.Version)
	}
	if finalState.Facts["fact"].Value != "A" {
		t.Errorf("expected fact 'A', got %s", finalState.Facts["fact"].Value)
	}

	// Verify that event evt_2 is no longer processed
	if store.HasEvent("case5", "evt_2", parseTime("2026-08-15T10:05:00Z")) {
		t.Errorf("event evt_2 should be removed from deduplication index after rollback")
	}
}

func TestDiskLoad(t *testing.T) {
	// 1. Create a store, write some data
	tempDir, err := os.MkdirTemp("", "go-engine-disk-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	store1, err := engine.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed store1: %v", err)
	}
	reconciler1 := engine.NewReconciler(store1)

	ev := engine.Event{
		CaseID:     "case6",
		Source:     "json",
		Timestamp:  parseTime("2026-08-15T10:00:00Z"),
		Content:    `{"fact":"hello"}`,
		EventID:    "evt_1",
		Confidence: 0.9,
	}

	_, err = reconciler1.IngestEvent(ev)
	if err != nil {
		t.Fatalf("ingest err: %v", err)
	}

	// Check that file exists on disk
	evFilePath := filepath.Join(tempDir, "events", "case6.json")
	if _, err := os.Stat(evFilePath); os.IsNotExist(err) {
		t.Fatalf("event file was not created on disk: %s", evFilePath)
	}

	// 2. Initialize a second store pointing to the same folder, it should load data from disk
	store2, err := engine.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed store2: %v", err)
	}

	if !store2.HasEvent("case6", "evt_1", parseTime("2026-08-15T10:00:00Z")) {
		t.Errorf("store2 did not restore event ID deduplication mapping from disk")
	}

	state, err := store2.GetState("case6")
	if err != nil {
		t.Fatalf("store2 failed getting state: %v", err)
	}
	if state.Facts["fact"].Value != "hello" {
		t.Errorf("store2 restored state value mismatch: expected 'hello', got '%s'", state.Facts["fact"].Value)
	}
}

func TestCompoundDeduplication(t *testing.T) {
	store, dir := setupTempStore(t)
	defer cleanupStore(dir)

	reconciler := engine.NewReconciler(store)

	t0 := parseTime("2026-08-15T12:00:00Z")
	t1 := parseTime("2026-08-15T12:05:00Z")

	// Event 1: case1, evt_x, t0
	ev1 := engine.Event{
		CaseID:     "case1",
		Source:     "json",
		Timestamp:  t0,
		Content:    `{"plaintiff":"Alice"}`,
		EventID:    "evt_x",
		Confidence: 0.9,
	}

	// Event 2: case2, evt_x, t0 (same event ID, but different case! Should not be rejected)
	ev2 := engine.Event{
		CaseID:     "case2",
		Source:     "json",
		Timestamp:  t0,
		Content:    `{"plaintiff":"Bob"}`,
		EventID:    "evt_x",
		Confidence: 0.9,
	}

	// Event 3: case1, evt_x, t1 (same event ID and case, but different timestamp! Should not be rejected)
	ev3 := engine.Event{
		CaseID:     "case1",
		Source:     "json",
		Timestamp:  t1,
		Content:    `{"plaintiff":"Charlie"}`,
		EventID:    "evt_x",
		Confidence: 0.9,
	}

	_, err := reconciler.IngestEvent(ev1)
	if err != nil {
		t.Fatalf("unexpected error ingesting ev1: %v", err)
	}

	_, err = reconciler.IngestEvent(ev2)
	if err != nil {
		t.Fatalf("unexpected error ingesting ev2 (different case, same ID): %v", err)
	}

	_, err = reconciler.IngestEvent(ev3)
	if err != nil {
		t.Fatalf("unexpected error ingesting ev3 (same case/ID, different timestamp): %v", err)
	}
}
