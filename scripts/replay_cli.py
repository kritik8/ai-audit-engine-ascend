import os
import json
import argparse
import httpx
from typing import Dict, Any, List

def run_fixture(fixture_path: str, gateway_url: str, mode: str, trigger_case_replay: bool):
    print("=" * 60)
    print(f"Loading fixture: {fixture_path}")
    print(f"Gateway URL: {gateway_url}")
    print(f"Mode: {mode}")
    print("=" * 60)

    if not os.path.exists(fixture_path):
        print(f"Error: Fixture file '{fixture_path}' not found.")
        return

    with open(fixture_path, "r") as f:
        try:
            events = json.load(f)
        except json.JSONDecodeError as e:
            print(f"Error decoding JSON in fixture: {e}")
            return

    if not isinstance(events, list):
        print("Error: Fixture must contain a JSON array of events.")
        return

    client = httpx.Client(timeout=10.0)
    
    case_ids = set()
    for idx, ev in enumerate(events):
        case_id = ev.get("case_id")
        case_ids.add(case_id)
        event_id = ev.get("event_id")
        source = ev.get("source")
        
        print(f"\n[{idx+1}/{len(events)}] Ingesting Event {event_id} ({source}) for case '{case_id}'...")
        
        endpoint = "/api/events" if mode == "ingest" else "/api/events/replay"
        url = f"{gateway_url}{endpoint}"
        
        try:
            resp = client.post(url, json=ev)
            print(f"Status Code: {resp.status_code}")
            if resp.status_code in [200, 201]:
                state = resp.json()
                print(f"State Version: {state.get('version')}")
                print(f"Reconciled Facts: {json.dumps(state.get('facts'), indent=2)}")
            elif resp.status_code == 409:
                print(f"Duplicate Event Rejected: {resp.json().get('detail')}")
            else:
                print(f"Error: {resp.status_code} - {resp.text}")
        except Exception as e:
            print(f"Request failed: {e}")

    # Trigger case replay if requested
    if trigger_case_replay:
        for case_id in case_ids:
            if not case_id:
                continue
            print(f"\n[Case Replay] Triggering full replay for case '{case_id}'...")
            url = f"{gateway_url}/api/cases/{case_id}/replay"
            try:
                resp = client.post(url)
                print(f"Status Code: {resp.status_code}")
                if resp.status_code == 200:
                    print("Replay completed successfully.")
                    print(f"Final Replayed State: {json.dumps(resp.json(), indent=2)}")
                else:
                    print(f"Replay failed: {resp.text}")
            except Exception as e:
                print(f"Replay request failed: {e}")

    # Fetch and save final state and audit trail to output folder
    os.makedirs("output", exist_ok=True)
    for case_id in case_ids:
        if not case_id:
            continue
        print(f"\nFetching final state and audit logs for '{case_id}'...")
        url = f"{gateway_url}/api/cases/{case_id}"
        try:
            resp = client.get(url)
            if resp.status_code == 200:
                data = resp.json()
                out_path = f"output/case_{case_id}_result.json"
                with open(out_path, "w") as out_f:
                    json.dump(data, out_f, indent=2)
                print(f"Saved audit trail and final state to: {out_path}")
                
                # Print a clean English explanation of the audit decisions
                print("\nDecision Trace Audit Log:")
                for rec in data.get("audit_trail", []):
                    print(f"  Version {rec.get('version')} (triggered by {rec.get('triggered_by_event_id')}):")
                    for fact_key, change in rec.get("changes", {}).items():
                        print(f"    - Fact '{fact_key}' changed: '{change.get('old_value')}' -> '{change.get('new_value')}'")
                        print(f"      Rule Applied: {change.get('rule_applied')}")
                        print(f"      Explanation: {change.get('explanation')}")
            else:
                print(f"Failed to fetch details: {resp.text}")
        except Exception as e:
            print(f"Failed to fetch details: {e}")

if __name__ == "__main__":
    parser = argparse.ArgumentParser(description="CLI Tool for replaying legal summary events.")
    parser.add_argument("--fixture", type=str, required=True, help="Path to the JSON fixture file")
    parser.add_argument("--gateway-url", type=str, default="http://localhost:8000", help="FastAPI gateway base URL")
    parser.add_argument("--mode", type=str, choices=["ingest", "replay"], default="ingest", 
                        help="Ingestion mode: standard 'ingest' checks duplicates; 'replay' bypasses duplicate check")
    parser.add_argument("--case-replay", action="store_true", help="Trigger a full case replay after ingestion")
    
    args = parser.parse_args()
    run_fixture(args.fixture, args.gateway_url, args.mode, args.case_replay)
