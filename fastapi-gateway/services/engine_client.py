import httpx
import logging
from typing import Dict, Any, List

logger = logging.getLogger(__name__)

class GoEngineClient:
    def __init__(self, base_url: str = "http://localhost:8080"):
        self.base_url = base_url
        self.client = httpx.Client(timeout=10.0)

    def ingest_event(self, event_data: Dict[str, Any]) -> Dict[str, Any]:
        """Ingests an event to the Go reconciliation engine."""
        url = f"{self.base_url}/events"
        logger.info(f"Forwarding event to Go Engine: {event_data.get('event_id')}")
        resp = self.client.post(url, json=event_data)
        if resp.status_code == 409:
            raise httpx.HTTPStatusError(
                "Duplicate event ID",
                request=resp.request,
                response=resp
            )
        resp.raise_for_status()
        return resp.json()

    def replay_event(self, event_data: Dict[str, Any]) -> Dict[str, Any]:
        """Replays an event to the Go reconciliation engine."""
        url = f"{self.base_url}/replay"
        resp = self.client.post(url, json=event_data)
        resp.raise_for_status()
        return resp.json()

    def list_cases(self) -> List[str]:
        """Retrieves a list of all active case IDs."""
        url = f"{self.base_url}/cases"
        resp = self.client.get(url)
        resp.raise_for_status()
        return resp.json()

    def get_case(self, case_id: str) -> Dict[str, Any]:
        """Retrieves the latest state and audit trail for a case."""
        url = f"{self.base_url}/cases/{case_id}"
        resp = self.client.get(url)
        resp.raise_for_status()
        return resp.json()

    def get_case_versions(self, case_id: str) -> List[Dict[str, Any]]:
        """Retrieves all historical versions of case state."""
        url = f"{self.base_url}/cases/{case_id}/versions"
        resp = self.client.get(url)
        resp.raise_for_status()
        return resp.json()

    def get_case_version(self, case_id: str, version: int) -> Dict[str, Any]:
        """Retrieves a specific version of a case state."""
        url = f"{self.base_url}/cases/{case_id}/versions/{version}"
        resp = self.client.get(url)
        resp.raise_for_status()
        return resp.json()

    def rollback_case(self, case_id: str, version: int) -> Dict[str, Any]:
        """Rolls back case history to a specific version."""
        url = f"{self.base_url}/cases/{case_id}/rollback"
        resp = self.client.post(url, json={"version": version})
        resp.raise_for_status()
        return resp.json()

    def replay_case(self, case_id: str) -> Dict[str, Any]:
        """Triggers a complete chronological replay of all stored events for a case."""
        url = f"{self.base_url}/cases/{case_id}/replay"
        resp = self.client.post(url)
        resp.raise_for_status()
        return resp.json()

    def get_case_events(self, case_id: str) -> List[Dict[str, Any]]:
        """Retrieves raw events list for a case."""
        url = f"{self.base_url}/cases/{case_id}/events"
        resp = self.client.get(url)
        resp.raise_for_status()
        return resp.json()

    def get_case_conflicts(self, case_id: str) -> List[Dict[str, Any]]:
        """Retrieves detected conflicts list for a case."""
        url = f"{self.base_url}/cases/{case_id}/conflicts"
        resp = self.client.get(url)
        resp.raise_for_status()
        return resp.json()
