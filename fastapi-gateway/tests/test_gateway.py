import os
import time
import subprocess
import tempfile
import shutil
import pytest
from fastapi.testclient import TestClient

# Import the FastAPI app
from main import app, engine_client

@pytest.fixture(scope="session")
def go_engine_process():
    # 1. Build the Go engine binary
    go_dir = os.path.abspath("../go-engine")
    binary_name = "test_engine.exe" if os.name == 'nt' else "test_engine"
    binary_path = os.path.join(go_dir, binary_name)
    
    print(f"\nBuilding Go engine binary at {binary_path}...")
    build_res = subprocess.run(
        ["go", "build", "-o", binary_path],
        cwd=go_dir,
        capture_output=True,
        text=True
    )
    if build_res.returncode != 0:
        raise RuntimeError(f"Go compilation failed:\n{build_res.stderr}")
    
    # 2. Create temporary data directory for the Go engine
    temp_data_dir = tempfile.mkdtemp(prefix="fastapi-gateway-test-")
    
    # 3. Start Go Engine as a background process on port 8081
    port = "8081"
    print(f"Starting Go engine on port {port} with data dir {temp_data_dir}...")
    proc = subprocess.Popen(
        [binary_path, "-port", port, "-data-dir", temp_data_dir],
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE
    )
    
    # Give the server a moment to boot
    time.sleep(1.0)
    
    # Configure the gateway client to use the test Go engine port
    original_base_url = engine_client.base_url
    engine_client.base_url = f"http://localhost:{port}"
    
    yield proc
    
    # Cleanup
    proc.terminate()
    try:
        proc.wait(timeout=2.0)
    except subprocess.TimeoutExpired:
        proc.kill()
        
    engine_client.base_url = original_base_url
    
    # Clean up temp data dir and binary
    shutil.rmtree(temp_data_dir, ignore_errors=True)
    if os.path.exists(binary_path):
        try:
            os.remove(binary_path)
        except OSError:
            pass

@pytest.fixture
def client():
    return TestClient(app)

def test_full_gateway_reconciliation_flow(go_engine_process, client):
    # Test cases lists starts empty
    resp = client.get("/api/cases")
    assert resp.status_code == 200
    assert resp.json() == []

    # 1. Ingest Event 1
    ev1 = {
        "case_id": "case_test_gw",
        "source": "audio",
        "timestamp": "2026-08-15T10:00:00Z",
        "content": '{"plaintiff": "Alice", "amount": "100"}',
        "event_id": "evt_gw_1",
        "confidence": 0.8
    }
    resp = client.post("/api/events", json=ev1)
    assert resp.status_code == 201
    state = resp.json()
    assert state["facts"]["plaintiff"]["value"] == "Alice"
    assert state["version"] == 1

    # 2. Duplicate Check
    resp = client.post("/api/events", json=ev1)
    assert resp.status_code == 409
    assert "already exists" in resp.json()["detail"]

    # 3. Ingest Event 2 (Transcript, newer timestamp)
    ev2 = {
        "case_id": "case_test_gw",
        "source": "transcript",
        "timestamp": "2026-08-15T10:05:00Z",
        "content": '{"plaintiff": "Bob", "amount": "200"}',
        "event_id": "evt_gw_2",
        "confidence": 0.85
    }
    resp = client.post("/api/events", json=ev2)
    assert resp.status_code == 201
    state = resp.json()
    assert state["facts"]["plaintiff"]["value"] == "Bob"
    assert state["facts"]["amount"]["value"] == "200"
    assert state["version"] == 2

    # 4. Get Case details
    resp = client.get("/api/cases/case_test_gw")
    assert resp.status_code == 200
    data = resp.json()
    assert data["state"]["facts"]["plaintiff"]["value"] == "Bob"
    assert len(data["audit_trail"]) == 2

    # 5. List Cases
    resp = client.get("/api/cases")
    assert resp.status_code == 200
    assert "case_test_gw" in resp.json()

    # 6. Replay Event (should succeed and bypass duplicate checks)
    resp = client.post("/api/events/replay", json=ev2)
    assert resp.status_code == 200
    assert resp.json()["version"] == 2

    # 7. Get Versions list
    resp = client.get("/api/cases/case_test_gw/versions")
    assert resp.status_code == 200
    versions = resp.json()
    assert len(versions) == 2
    assert versions[0]["facts"]["plaintiff"]["value"] == "Alice"
    assert versions[1]["facts"]["plaintiff"]["value"] == "Bob"

    # 8. Get Specific Version
    resp = client.get("/api/cases/case_test_gw/versions/1")
    assert resp.status_code == 200
    assert resp.json()["facts"]["plaintiff"]["value"] == "Alice"

    # 9. Rollback to version 1
    resp = client.post("/api/cases/case_test_gw/rollback", json={"version": 1})
    assert resp.status_code == 200
    state = resp.json()
    assert state["version"] == 1
    assert state["facts"]["plaintiff"]["value"] == "Alice"

    # Verify that event 2 is no longer in index by re-ingesting it
    resp = client.post("/api/events", json=ev2)
    assert resp.status_code == 201
    assert resp.json()["version"] == 2

    # 10. Health check
    resp = client.get("/health")
    assert resp.status_code == 200
    assert resp.json()["status"] == "healthy"

    resp = client.get("/api/health")
    assert resp.status_code == 200
    assert resp.json()["status"] == "healthy"

    # 11. History alias endpoint
    resp = client.get("/api/cases/case_test_gw/history")
    assert resp.status_code == 200
    assert len(resp.json()) == 2

    # 12. Audit trail endpoint
    resp = client.get("/api/cases/case_test_gw/audit")
    assert resp.status_code == 200
    assert isinstance(resp.json(), list)
    assert len(resp.json()) == 2

    # 13. Events list endpoint
    resp = client.get("/api/cases/case_test_gw/events")
    assert resp.status_code == 200
    assert len(resp.json()) == 2

    # 14. Conflicts endpoint
    # Let's ingest a conflicting event to verify conflict detection
    ev_conflict = {
        "case_id": "case_test_gw",
        "source": "json",
        "timestamp": "2026-08-15T10:05:00Z",
        "content": '{"plaintiff": "Charlie"}',
        "event_id": "evt_gw_3",
        "confidence": 0.95
    }
    resp = client.post("/api/events", json=ev_conflict)
    assert resp.status_code == 201

    resp = client.get("/api/cases/case_test_gw/conflicts")
    assert resp.status_code == 200
    conflicts_data = resp.json()
    assert len(conflicts_data) == 2
    # Verify plaintiff is one of the conflicts
    plaintiff_conflict = next(c for c in conflicts_data if c["key"] == "plaintiff")
    assert plaintiff_conflict["resolved_value"] == "Charlie"
    assert len(plaintiff_conflict["competing_values"]) > 1

