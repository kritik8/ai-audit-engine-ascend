import os
import httpx
import logging
from typing import Dict, Any, List
from fastapi import FastAPI, HTTPException, status
from fastapi.middleware.cors import CORSMiddleware
from pydantic import BaseModel, Field

from services.engine_client import GoEngineClient

logging.basicConfig(level=logging.INFO)
logger = logging.getLogger(__name__)

app = FastAPI(
    title="Real-Time AI Audit Orchestration Gateway",
    description="Orchestrator and API layer for AI Audit Reconciliation"
)

# CORS setup for dashboard integration
app.add_middleware(
    CORSMiddleware,
    allow_origins=["*"],  # In production, specify React URL (e.g. http://localhost:5173)
    allow_credentials=True,
    allow_methods=["*"],
    allow_headers=["*"],
)

# Langfuse initialization with Mock tracer fallback
LANGFUSE_PUBLIC_KEY = os.getenv("LANGFUSE_PUBLIC_KEY")
LANGFUSE_SECRET_KEY = os.getenv("LANGFUSE_SECRET_KEY")
LANGFUSE_HOST = os.getenv("LANGFUSE_HOST", "https://cloud.langfuse.com")

langfuse_client = None
if LANGFUSE_PUBLIC_KEY and LANGFUSE_SECRET_KEY:
    try:
        from langfuse import Langfuse
        langfuse_client = Langfuse(
            public_key=LANGFUSE_PUBLIC_KEY,
            secret_key=LANGFUSE_SECRET_KEY,
            host=LANGFUSE_HOST
        )
        logger.info("Langfuse monitoring enabled.")
    except Exception as e:
        logger.warning(f"Failed to initialize Langfuse: {e}. Using mock tracer.")
else:
    logger.info("Langfuse credentials not found. Using local mock tracer.")

class MockTrace:
    def __init__(self, name, id=None):
        self.name = name
        self.id = id
    def span(self, name, **kwargs):
        return MockSpan(name)
    def update(self, **kwargs):
        pass

class MockSpan:
    def __init__(self, name):
        self.name = name
    def __enter__(self):
        return self
    def __exit__(self, exc_type, exc_val, exc_tb):
        pass
    def event(self, name, **kwargs):
        pass
    def update(self, **kwargs):
        pass

def get_trace(name: str, id: str = None):
    if langfuse_client:
        return langfuse_client.trace(name=name, id=id)
    return MockTrace(name=name, id=id)


# Client instance for Go engine
engine_url = os.getenv("GO_ENGINE_URL", "http://localhost:8080")
engine_client = GoEngineClient(base_url=engine_url)

# Pydantic Schemas
class EventPayload(BaseModel):
    case_id: str = Field(..., description="Unique identifier for the legal case")
    source: str = Field(..., description="Source of summary: audio, transcript, or json")
    timestamp: str = Field(..., description="ISO 8601 Timestamp when event occurred")
    content: str = Field(..., description="JSON-encoded facts extracted")
    event_id: str = Field(..., description="Unique event identifier")
    confidence: float = Field(..., ge=0.0, le=1.0, description="Confidence level between 0 and 1")

class RollbackPayload(BaseModel):
    version: int


@app.post("/api/events", status_code=status.HTTP_201_CREATED)
@app.post("/events", status_code=status.HTTP_201_CREATED)
def ingest_event(payload: EventPayload):
	"""Ingests a new legal summary event and runs reconciliation."""
	trace = get_trace(name="ingest_event", id=payload.event_id)
	with trace.span(name="validate_and_reconcile") as span:
		span.update(
			input={
				"case_id": payload.case_id,
				"source": payload.source,
				"timestamp": payload.timestamp,
				"event_id": payload.event_id,
				"confidence": payload.confidence
			}
		)
		try:
			state = engine_client.ingest_event(payload.model_dump())
			span.update(output=state)
			return state
		except httpx.HTTPStatusError as e:
			if "Duplicate event ID" in str(e):
				logger.warning(f"Duplicate event detected: {payload.event_id}")
				raise HTTPException(
					status_code=status.HTTP_409_CONFLICT,
					detail=f"Event ID {payload.event_id} already exists."
				)
			logger.error(f"Go engine returned HTTP error: {e}")
			raise HTTPException(status_code=500, detail=f"Engine error: {e}")
		except Exception as e:
			logger.error(f"Failed to communicate with Go engine: {e}")
			raise HTTPException(status_code=500, detail=f"Gateway connection error: {e}")

@app.post("/api/events/replay", status_code=status.HTTP_200_OK)
@app.post("/events/replay", status_code=status.HTTP_200_OK)
def replay_event(payload: EventPayload):
	"""Replays an event to evaluate it again (bypasses duplicate checks)."""
	try:
		return engine_client.replay_event(payload.model_dump())
	except Exception as e:
		logger.error(f"Failed to replay event: {e}")
		raise HTTPException(status_code=500, detail=f"Gateway connection error: {e}")

@app.post("/api/cases/{case_id}/replay", status_code=status.HTTP_200_OK)
@app.post("/cases/{case_id}/replay", status_code=status.HTTP_200_OK)
def replay_case(case_id: str):
	"""Triggers complete chronological replay of all stored events for a case."""
	try:
		return engine_client.replay_case(case_id)
	except Exception as e:
		logger.error(f"Failed to replay case: {e}")
		raise HTTPException(status_code=500, detail=f"Gateway connection error: {e}")

@app.get("/api/cases", response_model=List[str])
@app.get("/cases", response_model=List[str])
def list_cases():
	"""Lists all case IDs managed in the system."""
	try:
		return engine_client.list_cases()
	except Exception as e:
		logger.error(f"Failed to retrieve cases: {e}")
		raise HTTPException(status_code=500, detail=f"Gateway connection error: {e}")

@app.get("/api/cases/{case_id}")
@app.get("/cases/{case_id}")
def get_case(case_id: str):
	"""Returns the latest reconciled state and audit trail for a case."""
	try:
		return engine_client.get_case(case_id)
	except Exception as e:
		logger.error(f"Failed to retrieve case: {e}")
		raise HTTPException(status_code=500, detail=f"Gateway connection error: {e}")

@app.get("/api/cases/{case_id}/versions")
@app.get("/cases/{case_id}/versions")
def get_case_versions(case_id: str):
	"""Returns list of all historical versions of case state."""
	try:
		return engine_client.get_case_versions(case_id)
	except Exception as e:
		logger.error(f"Failed to retrieve case versions: {e}")
		raise HTTPException(status_code=500, detail=f"Gateway connection error: {e}")

@app.get("/api/cases/{case_id}/history")
@app.get("/cases/{case_id}/history")
def get_case_history(case_id: str):
	"""Alias for versions list, returns list of all historical state versions."""
	try:
		return engine_client.get_case_versions(case_id)
	except Exception as e:
		logger.error(f"Failed to retrieve case history: {e}")
		raise HTTPException(status_code=500, detail=f"Gateway connection error: {e}")

@app.get("/api/cases/{case_id}/versions/{version}")
@app.get("/cases/{case_id}/versions/{version}")
def get_case_version(case_id: str, version: int):
	"""Returns a specific version of a case state."""
	try:
		return engine_client.get_case_version(case_id, version)
	except Exception as e:
		logger.error(f"Failed to retrieve version state: {e}")
		raise HTTPException(status_code=500, detail=f"Gateway connection error: {e}")

@app.post("/api/cases/{case_id}/rollback")
@app.post("/cases/{case_id}/rollback")
def rollback_case(case_id: str, payload: RollbackPayload):
	"""Rolls back the case history to a specified version."""
	try:
		return engine_client.rollback_case(case_id, payload.version)
	except Exception as e:
		logger.error(f"Failed to rollback case: {e}")
		raise HTTPException(status_code=500, detail=f"Gateway connection error: {e}")

@app.get("/api/cases/{case_id}/audit")
@app.get("/cases/{case_id}/audit")
def get_case_audit(case_id: str):
	"""Retrieves only the audit trail logs list for a case."""
	try:
		case_data = engine_client.get_case(case_id)
		return case_data.get("audit_trail", [])
	except Exception as e:
		logger.error(f"Failed to retrieve case audit: {e}")
		raise HTTPException(status_code=500, detail=f"Gateway connection error: {e}")

@app.get("/api/cases/{case_id}/conflicts")
@app.get("/cases/{case_id}/conflicts")
def get_case_conflicts(case_id: str):
	"""Retrieves detected fact conflicts across sources for a case."""
	try:
		return engine_client.get_case_conflicts(case_id)
	except Exception as e:
		logger.error(f"Failed to retrieve case conflicts: {e}")
		raise HTTPException(status_code=500, detail=f"Gateway connection error: {e}")

@app.get("/api/cases/{case_id}/events")
@app.get("/cases/{case_id}/events")
def get_case_events(case_id: str):
	"""Retrieves raw events list ingested for a case."""
	try:
		return engine_client.get_case_events(case_id)
	except Exception as e:
		logger.error(f"Failed to retrieve case events: {e}")
		raise HTTPException(status_code=500, detail=f"Gateway connection error: {e}")

@app.get("/api/health")
@app.get("/health")
def health_check():
	"""Returns the system health status."""
	return {"status": "healthy", "engine": "online"}
