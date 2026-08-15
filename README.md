# Real-Time AI Audit Orchestration Engine with Temporal Consistency and Reconciliation

This repository contains the hackathon MVP implementation of the **Real-Time AI Audit Orchestration Engine with Temporal Consistency and Reconciliation**. 

The system coordinates and governs AI-generated legal summaries across multiple asynchronous sources (`audio`, `transcript`, and `json` metadata) in real time, guaranteeing temporal consistency (correct chronological state history) and deterministic, explainable reconciliation.

## Monorepo Structure

```
├── go-engine/                # Go deterministic reconciliation engine
│   ├── engine/               # Core engine files (engine.go, models.go, storage.go)
│   ├── main.go               # net/http handlers running on port 8080
│   └── engine_test.go        # Unit/integration tests (TestDuplicate, TestLateEvents, etc.)
├── fastapi-gateway/          # Python API Gateway & Orchestration Layer
│   ├── main.py               # Gateway endpoints on port 8000 (CORS & Mock Langfuse Tracer)
│   ├── services/             # HTTP Client proxying Go Engine requests
│   └── tests/                # Integration tests (spins up Go engine dynamically)
├── frontend-dashboard/       # Vite + React visual dashboard (Port 3000)
│   ├── src/App.jsx           # Dashboard UI with stats, timeline, rollbacks, and simulator
│   └── src/index.css         # Glassmorphic dark-mode styling stylesheet
├── fixtures/                 # Sample test fixture JSON files
├── output/                   # Target folder where final audit decision logs are saved
└── scripts/                  # CLI tool
    └── replay_cli.py         # Script to run fixture tests and dump decision traces
```

---

## Getting Started

### Prerequisites
- **Go**: Version 1.21+
- **Python**: Version 3.10+
- **Node.js & npm**: For running the React dashboard

---

## Setup & Running

### Step 1: Start the Go Engine (Port 8080)
The Go engine is in-memory and keeps state persistent using file-based JSON logging.
```bash
cd go-engine
go run main.go -port 8080 -data-dir data
```

### Step 2: Start the FastAPI Gateway (Port 8000)
Open a new terminal window:
```bash
cd fastapi-gateway
python -m venv .venv
# Activate virtual env:
# Windows (PowerShell):
.venv\Scripts\Activate.ps1
# macOS/Linux:
source .venv/bin/activate

pip install -r requirements.txt
python -m uvicorn main:app --port 8000
```
*Note: If no Langfuse credentials are set in the environment, the gateway automatically falls back to an internal mock tracer, ensuring all endpoints work out of the box.*

### Step 3: Start the React Dashboard (Port 3000)
Open a new terminal window:
```bash
cd frontend-dashboard
npm install
npm run dev
```
Open [http://localhost:3000](http://localhost:3000) in your browser to view the visual dashboard.

---

## Testing & Verifications

The codebase comes equipped with comprehensive test suites.

### 1. Go Engine Unit Tests
Runs tests for duplicate checking, out-of-order execution, conflict resolution tie-breakers, idempotency, rollbacks, and serialization:
```bash
cd go-engine
go test -v ./...
```

### 2. FastAPI Gateway Integration Tests
Pytest automatically builds the Go engine, launches it as a subprocess on a test port, runs integration requests through the FastAPI client, and terminates it cleanly:
```bash
cd fastapi-gateway
.venv\Scripts\python -m pytest -v tests/test_gateway.py
```

### 3. Replay CLI Tool & Edge-Case Fixtures
You can run any of the 5 pre-made fixtures to simulate edge cases and check the decision audit traces:

```bash
# In fastapi-gateway terminal with activated venv:

# 1. Test duplicate event rejection
.venv\Scripts\python ..\scripts\replay_cli.py --fixture ..\fixtures\01_duplicate_events.json

# 2. Test late event sorting and chronological state reconstruction
.venv\Scripts\python ..\scripts\replay_cli.py --fixture ..\fixtures\02_late_events.json

# 3. Test confidence/source priority conflict resolution
.venv\Scripts\python ..\scripts\replay_cli.py --fixture ..\fixtures\03_conflict_resolution.json

# 4. Test out-of-order state updates
.venv\Scripts\python ..\scripts\replay_cli.py --fixture ..\fixtures\04_out_of_order.json

# 5. Test idempotency of event replays
.venv\Scripts\python ..\scripts\replay_cli.py --fixture ..\fixtures\05_replay_idempotency.json --mode replay --case-replay
```
All CLI runs output a detailed, plain English decision log and serialize full audit trails to `fastapi-gateway/output/case_<id>_result.json`.

---

## Features

1.  **Ingestion & Deduplication**: Rejects events with identical `event_id` with 409 Conflict.
2.  **Chronological State Reconstruction**: All events for a case are stored, sorted by event timestamp, and replayed in order to reconstruct the state history version-by-version.
3.  **Conflict Resolution Engine**: Combines timestamp ordering, confidence scores, and source priority (`json` > `transcript` > `audio`) with lexicographical tie-breakers to resolve conflicts deterministically.
4.  **Audit Decision Trails**: Every state change generates an audit record documenting which rules were applied and explaining why facts changed or were retained.
5.  **Rollback Capability**: Prunes subsequent event logs and chronologically re-reconciles state up to the target version timestamp.
6.  **Visual Dashboard & Simulator**: Inspect cases, browse version histories, perform rollbacks, and simulate new events in real time.
