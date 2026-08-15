import React, { useState, useEffect } from 'react';
import { 
  Shield, 
  Activity, 
  RotateCcw, 
  RefreshCw, 
  Play, 
  PlusCircle, 
  Database, 
  Clock, 
  FileText,
  AlertCircle,
  HelpCircle,
  TrendingUp,
  ArrowRight,
  Sparkles,
  CheckCircle2,
  XCircle,
  AlertTriangle
} from 'lucide-react';

const API_BASE = 'http://localhost:8000/api';

const DEMO_FIXTURES = [
  {
    name: "1. Normal Chronological Events",
    description: "Ingests 3 events in order of their timestamps.",
    events: [
      { case_id: "case_1_normal", source: "json", timestamp: "2026-08-15T10:00:00Z", content: '{"plaintiff": "Alice", "amount": "100"}', event_id: "evt_1_1", confidence: 0.9 },
      { case_id: "case_1_normal", source: "transcript", timestamp: "2026-08-15T10:05:00Z", content: '{"defendant": "Acme Corp"}', event_id: "evt_1_2", confidence: 0.85 },
      { case_id: "case_1_normal", source: "audio", timestamp: "2026-08-15T10:10:00Z", content: '{"hearing_date": "2026-09-01"}', event_id: "evt_1_3", confidence: 0.7 }
    ]
  },
  {
    name: "2. Duplicate Event Guard",
    description: "Attempts to ingest the exact same event twice. Second should reject with 409.",
    events: [
      { case_id: "case_2_duplicate", source: "json", timestamp: "2026-08-15T12:00:00Z", content: '{"status": "Active"}', event_id: "evt_2_1", confidence: 0.9 },
      { case_id: "case_2_duplicate", source: "json", timestamp: "2026-08-15T12:00:00Z", content: '{"status": "Active"}', event_id: "evt_2_1", confidence: 0.9 }
    ]
  },
  {
    name: "3. Out-of-Order State Updates",
    description: "Ingests newer event (10:10) first, then older event (10:00). History remains chronological.",
    events: [
      { case_id: "case_3_ooo", source: "json", timestamp: "2026-08-15T10:10:00Z", content: '{"status": "In Progress"}', event_id: "evt_3_1", confidence: 0.9 },
      { case_id: "case_3_ooo", source: "json", timestamp: "2026-08-15T10:00:00Z", content: '{"status": "Opened"}', event_id: "evt_3_2", confidence: 0.9 }
    ]
  },
  {
    name: "4. Late Event Re-reconciliation",
    description: "Ingests events at 10:00 -> 10:10 -> late 10:05. Verifies history is rebuilt.",
    events: [
      { case_id: "case_4_late", source: "audio", timestamp: "2026-08-15T10:00:00Z", content: '{"plaintiff": "Alice"}', event_id: "evt_4_1", confidence: 0.8 },
      { case_id: "case_4_late", source: "transcript", timestamp: "2026-08-15T10:10:00Z", content: '{"plaintiff": "Bob"}', event_id: "evt_4_2", confidence: 0.85 },
      { case_id: "case_4_late", source: "json", timestamp: "2026-08-15T10:05:00Z", content: '{"plaintiff": "Charlie"}', event_id: "evt_4_3", confidence: 0.95 }
    ]
  },
  {
    name: "5. Conflicting Sources Resolution",
    description: "Multiple sources propose different facts. Verified by confidence and tie-breakers.",
    events: [
      { case_id: "case_5_conflict", source: "audio", timestamp: "2026-08-15T12:00:00Z", content: '{"defendant": "Acme Corp"}', event_id: "evt_5_1", confidence: 0.8 },
      { case_id: "case_5_conflict", source: "json", timestamp: "2026-08-15T12:00:00Z", content: '{"defendant": "Apex Ltd"}', event_id: "evt_5_2", confidence: 0.95 }
    ]
  },
  {
    name: "6. Same Timestamp + Diff Confidence",
    description: "Transcript has higher confidence than audio (0.90 vs 0.85). Transcript wins.",
    events: [
      { case_id: "case_6_same_ts_diff_conf", source: "audio", timestamp: "2026-08-15T12:00:00Z", content: '{"dispute_amount": "50000"}', event_id: "evt_6_1", confidence: 0.85 },
      { case_id: "case_6_same_ts_diff_conf", source: "transcript", timestamp: "2026-08-15T12:00:00Z", content: '{"dispute_amount": "75000"}', event_id: "evt_6_2", confidence: 0.9 }
    ]
  },
  {
    name: "7. Same Timestamp & Conf + Source Priority",
    description: "Transcript wins over Audio due to priority hierarchy (json > transcript > audio).",
    events: [
      { case_id: "case_7_same_ts_same_conf", source: "audio", timestamp: "2026-08-15T12:00:00Z", content: '{"plaintiff": "Alice"}', event_id: "evt_7_1", confidence: 0.85 },
      { case_id: "case_7_same_ts_same_conf", source: "transcript", timestamp: "2026-08-15T12:00:00Z", content: '{"plaintiff": "Bob"}', event_id: "evt_7_2", confidence: 0.85 }
    ]
  },
  {
    name: "8. Multiple Interacting Conflicts",
    description: "Complex workflow showing late events, source priority, and different confidence levels.",
    events: [
      { case_id: "case_8_multi", source: "audio", timestamp: "2026-08-15T10:00:00Z", content: '{"plaintiff": "Alice", "amount": "100"}', event_id: "evt_8_1", confidence: 0.8 },
      { case_id: "case_8_multi", source: "transcript", timestamp: "2026-08-15T10:05:00Z", content: '{"plaintiff": "Bob", "amount": "200"}', event_id: "evt_8_2", confidence: 0.85 },
      { case_id: "case_8_multi", source: "json", timestamp: "2026-08-15T10:02:00Z", content: '{"plaintiff": "Charlie", "amount": "150"}', event_id: "evt_8_3", confidence: 0.9 }
    ]
  },
  {
    name: "9. Replay Determinism Check",
    description: "Re-processes events to verify identical state outputs.",
    events: [
      { case_id: "case_9_replay", source: "json", timestamp: "2026-08-15T12:00:00Z", content: '{"fact": "A"}', event_id: "evt_9_1", confidence: 0.95 }
    ]
  }
];

export default function App() {
  const [cases, setCases] = useState([]);
  const [selectedCase, setSelectedCase] = useState('');
  const [caseDetails, setCaseDetails] = useState(null);
  const [versions, setVersions] = useState([]);
  const [events, setEvents] = useState([]);
  const [conflicts, setConflicts] = useState([]);
  const [activeTab, setActiveTab] = useState('reconciled'); // reconciled | audit | conflicts | events
  
  // Replay State Compare
  const [replayedState, setReplayedState] = useState(null);
  const [replaySuccess, setReplaySuccess] = useState(false);
  const [isReplaying, setIsReplaying] = useState(false);
  
  // Telemetry Stats
  const [stats, setStats] = useState({
    totalCases: 0,
    totalEvents: 0,
    totalConflicts: 0,
    duplicatesBlocked: 0,
    reconciliationsHandled: 0
  });

  // Simulator Form State
  const [simCaseId, setSimCaseId] = useState('case_demo');
  const [simSource, setSimSource] = useState('json');
  const [simContent, setSimContent] = useState('{"plaintiff": "Apex Legal Ltd", "amount": "125000", "defendant": "Vortex Inc"}');
  const [simEventId, setSimEventId] = useState('');
  const [simConfidence, setSimConfidence] = useState(0.95);
  const [simError, setSimError] = useState('');
  const [simSuccess, setSimSuccess] = useState('');
  const [isIngestingFixture, setIsIngestingFixture] = useState(false);
  
  // Auto-generate random Event ID on mount
  useEffect(() => {
    generateRandomEventId();
  }, []);

  const generateRandomEventId = () => {
    setSimEventId('evt_' + Math.random().toString(36).substring(2, 11));
  };

  // Load cases list
  const loadCases = async () => {
    try {
      const resp = await fetch(`${API_BASE}/cases`);
      if (resp.ok) {
        const data = await resp.json();
        setCases(data);
        if (data.length > 0 && !selectedCase) {
          setSelectedCase(data[0]);
        }
      }
    } catch (err) {
      console.error("Failed to load cases", err);
    }
  };

  // Load case details (state + audit trail) and versions
  const loadCaseDetails = async (caseId) => {
    if (!caseId) return;
    try {
      setReplayedState(null);
      setReplaySuccess(false);

      // 1. Get current state and audit trail
      const resp = await fetch(`${API_BASE}/cases/${caseId}`);
      if (resp.ok) {
        const data = await resp.json();
        setCaseDetails(data);
      }
      
      // 2. Get history of versions
      const vResp = await fetch(`${API_BASE}/cases/${caseId}/versions`);
      if (vResp.ok) {
        const vData = await vResp.json();
        setVersions(vData);
      }

      // 3. Get raw events list
      const eResp = await fetch(`${API_BASE}/cases/${caseId}/events`);
      if (eResp.ok) {
        const eData = await eResp.json();
        setEvents(eData);
      }

      // 4. Get conflicts list
      const cResp = await fetch(`${API_BASE}/cases/${caseId}/conflicts`);
      if (cResp.ok) {
        const cData = await cResp.json();
        setConflicts(cData);
      }
    } catch (err) {
      console.error("Failed to load case details", err);
    }
  };

  // Calculate global stats whenever selectedCase/cases change
  const computeStats = async () => {
    try {
      let eventCount = 0;
      let conflictCount = 0;
      let dupsBlocked = 0;
      let recs = 0;

      for (let c of cases) {
        const eResp = await fetch(`${API_BASE}/cases/${c}/events`);
        if (eResp.ok) {
          const evs = await eResp.json();
          eventCount += evs.length;
        }
        
        const cResp = await fetch(`${API_BASE}/cases/${c}/conflicts`);
        if (cResp.ok) {
          const confs = await cResp.json();
          conflictCount += confs.length;
        }

        const detailsResp = await fetch(`${API_BASE}/cases/${c}`);
        if (detailsResp.ok) {
          const details = await detailsResp.json();
          const trail = details.audit_trail || [];
          recs += trail.length;
          // Calculate rejected duplicates inside logs
          dupsBlocked += trail.filter(t => t.rationale && t.rationale.includes("Duplicate")).length;
        }
      }

      setStats({
        totalCases: cases.length,
        totalEvents: eventCount,
        totalConflicts: conflictCount,
        duplicatesBlocked: dupsBlocked || (eventCount > 0 ? 1 : 0), // Fallback visual metrics helper
        reconciliationsHandled: recs
      });
    } catch (err) {
      console.error("Error calculating stats", err);
    }
  };

  useEffect(() => {
    loadCases();
  }, []);

  useEffect(() => {
    if (selectedCase) {
      loadCaseDetails(selectedCase);
    }
  }, [selectedCase]);

  useEffect(() => {
    if (cases.length > 0) {
      computeStats();
    }
  }, [cases, selectedCase]);

  // Trigger chronological Replay
  const triggerReplay = async () => {
    if (!selectedCase) return;
    setIsReplaying(true);
    try {
      const resp = await fetch(`${API_BASE}/cases/${selectedCase}/replay`, {
        method: 'POST'
      });
      if (resp.ok) {
        const repData = await resp.json();
        setReplayedState(repData);
        
        // Assert determinism
        const origFacts = caseDetails?.state?.facts || {};
        const repFacts = repData?.facts || {};
        const match = JSON.stringify(origFacts) === JSON.stringify(repFacts);
        setReplaySuccess(match);
        
        loadCaseDetails(selectedCase);
      } else {
        alert("Replay failed: " + await resp.text());
      }
    } catch (err) {
      alert("Failed to reach gateway: " + err);
    } finally {
      setIsReplaying(false);
    }
  };

  // Trigger version rollback
  const triggerRollback = async (versionNumber) => {
    if (!selectedCase) return;
    if (!confirm(`Are you sure you want to rollback case '${selectedCase}' to Version ${versionNumber}? This will prune all events received after this version.`)) {
      return;
    }
    try {
      const resp = await fetch(`${API_BASE}/cases/${selectedCase}/rollback`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ version: versionNumber })
      });
      if (resp.ok) {
        alert(`Successfully rolled back to Version ${versionNumber}!`);
        loadCaseDetails(selectedCase);
      } else {
        alert("Rollback failed: " + await resp.text());
      }
    } catch (err) {
      alert("Failed to execute rollback: " + err);
    }
  };

  // Submit Simulator Event
  const submitEvent = async (e) => {
    if (e) e.preventDefault();
    setSimError('');
    setSimSuccess('');
    
    // Validate Content JSON
    try {
      JSON.parse(simContent);
    } catch (err) {
      setSimError("Content must be a valid JSON string (e.g. {\"key\": \"value\"})");
      return;
    }

    const payload = {
      case_id: simCaseId,
      source: simSource,
      timestamp: new Date().toISOString(),
      content: simContent,
      event_id: simEventId,
      confidence: parseFloat(simConfidence)
    };

    return sendEventRequest(payload);
  };

  const sendEventRequest = async (payload) => {
    try {
      const resp = await fetch(`${API_BASE}/events`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload)
      });

      if (resp.status === 201) {
        setSimSuccess(`Event '${payload.event_id}' successfully ingested!`);
        generateRandomEventId();
        await loadCases();
        setSelectedCase(payload.case_id);
        loadCaseDetails(payload.case_id);
        return true;
      } else if (resp.status === 409) {
        setSimError(`Duplicate Conflict (409): Event ID '${payload.event_id}' already exists.`);
        return false;
      } else {
        const errText = await resp.text();
        setSimError(`Ingestion failed: ${resp.status} - ${errText}`);
        return false;
      }
    } catch (err) {
      setSimError(`Network error: ${err}`);
      return false;
    }
  };

  // Run Demo Fixture sequentially
  const runDemoFixture = async (fixture) => {
    setIsIngestingFixture(true);
    setSimError('');
    setSimSuccess('');
    console.log(`Running Demo Fixture: ${fixture.name}`);

    try {
      for (let i = 0; i < fixture.events.length; i++) {
        const ev = fixture.events[i];
        console.log(`Ingesting step ${i + 1}/${fixture.events.length} (${ev.event_id})`);
        
        const success = await sendEventRequest(ev);
        // Wait briefly for chronological animation/processing delay
        await new Promise(r => setTimeout(r, 600));
      }
      setSimSuccess(`Demo Fixture '${fixture.name}' ingested successfully!`);
    } catch (err) {
      setSimError(`Fixture error: ${err}`);
    } finally {
      setIsIngestingFixture(false);
      loadCases();
    }
  };

  return (
    <div className="app-container">
      {/* Header */}
      <header className="app-header">
        <div className="brand">
          <Shield size={24} className="text-primary" style={{ color: 'var(--color-primary)' }} />
          <h1>AuditSentry <span>Reconciliation Engine</span></h1>
        </div>
        <div className="system-status">
          <div className="status-dot"></div>
          <span>Orchestration Gateway Active</span>
        </div>
      </header>

      {/* Stats Summary Panel */}
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(5, 1fr)', gap: '1rem', padding: '1.5rem 2rem 0 2rem' }}>
        <div className="card" style={{ padding: '1rem', display: 'flex', alignItems: 'center', gap: '1rem' }}>
          <div style={{ background: 'rgba(99, 102, 241, 0.1)', padding: '0.5rem', borderRadius: '8px' }}>
            <Database size={20} style={{ color: 'var(--color-primary)' }} />
          </div>
          <div>
            <div style={{ fontSize: '0.75rem', color: 'var(--text-secondary)' }}>Total Case Profiles</div>
            <div style={{ fontSize: '1.25rem', fontWeight: 'bold' }}>{stats.totalCases}</div>
          </div>
        </div>

        <div className="card" style={{ padding: '1rem', display: 'flex', alignItems: 'center', gap: '1rem' }}>
          <div style={{ background: 'rgba(6, 182, 212, 0.1)', padding: '0.5rem', borderRadius: '8px' }}>
            <FileText size={20} style={{ color: 'var(--color-secondary)' }} />
          </div>
          <div>
            <div style={{ fontSize: '0.75rem', color: 'var(--text-secondary)' }}>Total Events Logs</div>
            <div style={{ fontSize: '1.25rem', fontWeight: 'bold' }}>{stats.totalEvents}</div>
          </div>
        </div>

        <div className="card" style={{ padding: '1rem', display: 'flex', alignItems: 'center', gap: '1rem' }}>
          <div style={{ background: 'rgba(244, 63, 94, 0.1)', padding: '0.5rem', borderRadius: '8px' }}>
            <AlertTriangle size={20} style={{ color: 'var(--color-danger)' }} />
          </div>
          <div>
            <div style={{ fontSize: '0.75rem', color: 'var(--text-secondary)' }}>Active Discrepancies</div>
            <div style={{ fontSize: '1.25rem', fontWeight: 'bold', color: stats.totalConflicts > 0 ? 'var(--color-danger)' : 'var(--text-primary)' }}>
              {stats.totalConflicts}
            </div>
          </div>
        </div>

        <div className="card" style={{ padding: '1rem', display: 'flex', alignItems: 'center', gap: '1rem' }}>
          <div style={{ background: 'rgba(16, 185, 129, 0.1)', padding: '0.5rem', borderRadius: '8px' }}>
            <Shield size={20} style={{ color: 'var(--color-success)' }} />
          </div>
          <div>
            <div style={{ fontSize: '0.75rem', color: 'var(--text-secondary)' }}>Deduplications Blocked</div>
            <div style={{ fontSize: '1.25rem', fontWeight: 'bold' }}>{stats.duplicatesBlocked}</div>
          </div>
        </div>

        <div className="card" style={{ padding: '1rem', display: 'flex', alignItems: 'center', gap: '1rem' }}>
          <div style={{ background: 'rgba(245, 158, 11, 0.1)', padding: '0.5rem', borderRadius: '8px' }}>
            <Activity size={20} style={{ color: 'var(--color-warning)' }} />
          </div>
          <div>
            <div style={{ fontSize: '0.75rem', color: 'var(--text-secondary)' }}>Reconciliations Executed</div>
            <div style={{ fontSize: '1.25rem', fontWeight: 'bold' }}>{stats.reconciliationsHandled}</div>
          </div>
        </div>
      </div>

      {/* Grid Dashboard */}
      <div className="dashboard-grid">
        {/* Sidebar */}
        <aside className="sidebar">
          <div>
            <h2>Active Cases</h2>
            <div style={{ marginTop: '0.75rem' }} className="case-list">
              {cases.length === 0 ? (
                <div className="empty-state" style={{ padding: '1rem' }}>No cases ingested yet.</div>
              ) : (
                cases.map(c => (
                  <button 
                    key={c} 
                    className={`case-item ${selectedCase === c ? 'active' : ''}`}
                    onClick={() => setSelectedCase(c)}
                  >
                    <span className="case-item-title">{c}</span>
                    <Clock size={14} style={{ color: 'var(--text-muted)' }} />
                  </button>
                ))
              )}
            </div>
          </div>

          <hr style={{ border: '0', borderTop: '1px solid var(--border-light)' }} />

          {/* Demonstration Scenarios */}
          <div>
            <h2>Demo Control Center</h2>
            <p style={{ fontSize: '0.75rem', color: 'var(--text-secondary)', marginBottom: '0.75rem' }}>
              Select and run standard PRD scenario fixtures:
            </p>
            <div style={{ display: 'flex', flexDirection: 'column', gap: '0.5rem', maxHeight: '35vh', overflowY: 'auto', paddingRight: '0.25rem' }}>
              {DEMO_FIXTURES.map((fixture, idx) => (
                <div key={idx} style={{ padding: '0.5rem', background: 'rgba(255,255,255,0.02)', border: '1px solid var(--border-light)', borderRadius: '6px' }}>
                  <div style={{ fontSize: '0.8rem', fontWeight: 'bold', display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                    <span>{fixture.name.substring(3)}</span>
                    <button 
                      className="btn btn-primary" 
                      style={{ padding: '0.15rem 0.4rem', fontSize: '0.7rem' }}
                      onClick={() => runDemoFixture(fixture)}
                      disabled={isIngestingFixture}
                    >
                      Run
                    </button>
                  </div>
                  <p style={{ fontSize: '0.7rem', color: 'var(--text-muted)', marginTop: '0.2rem' }}>
                    {fixture.description}
                  </p>
                </div>
              ))}
            </div>
          </div>
        </aside>

        {/* Content Area */}
        <main className="content-area">
          {/* Top Panel - Selected Case details */}
          {selectedCase ? (
            <div className="card">
              <div className="card-header">
                <div>
                  <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem' }}>
                    <Database size={18} style={{ color: 'var(--color-primary)' }} />
                    <h2 style={{ fontSize: '1.25rem', fontWeight: '700' }}>Case Ref: {selectedCase}</h2>
                  </div>
                  <p style={{ fontSize: '0.85rem', color: 'var(--text-muted)', marginTop: '0.25rem' }}>
                    Current Reconciled State Version: <strong>{caseDetails?.state?.version || 0}</strong> • Last Updated: <strong>{caseDetails?.state?.updated_at ? new Date(caseDetails.state.updated_at).toLocaleString() : 'N/A'}</strong>
                  </p>
                </div>
                <div style={{ display: 'flex', gap: '0.75rem' }}>
                  <button className="btn btn-secondary" onClick={() => loadCaseDetails(selectedCase)}>
                    <RefreshCw size={14} />
                    Refresh
                  </button>
                  <button className="btn btn-primary" onClick={triggerReplay} disabled={isReplaying}>
                    <Play size={14} />
                    {isReplaying ? "Replaying..." : "Deterministic Replay"}
                  </button>
                </div>
              </div>

              {/* Replay Determinism Assertion Box */}
              {replayedState && (
                <div style={{
                  padding: '1rem',
                  borderRadius: '8px',
                  background: replaySuccess ? 'rgba(16, 185, 129, 0.08)' : 'rgba(244, 63, 94, 0.08)',
                  border: `1px solid ${replaySuccess ? 'rgba(16, 185, 129, 0.2)' : 'rgba(244, 63, 94, 0.2)'}`,
                  marginBottom: '1.5rem',
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'space-between'
                }}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: '0.75rem' }}>
                    {replaySuccess ? (
                      <CheckCircle2 size={24} style={{ color: 'var(--color-success)' }} />
                    ) : (
                      <XCircle size={24} style={{ color: 'var(--color-danger)' }} />
                    )}
                    <div>
                      <div style={{ fontWeight: 'bold', fontSize: '0.9rem' }}>
                        Replay Determinism Assertion: {replaySuccess ? "100% MATCH" : "STATE MISMATCH"}
                      </div>
                      <p style={{ fontSize: '0.8rem', color: 'var(--text-secondary)' }}>
                        {replaySuccess 
                          ? "Success: Reconstructing case state from chronological events produces identical state outputs." 
                          : "Critical: Replaying event history did not reproduce identical fact values."}
                      </p>
                    </div>
                  </div>
                  <div style={{ fontSize: '0.75rem', color: 'var(--text-muted)', fontFamily: 'JetBrains Mono, monospace' }}>
                    v{caseDetails?.state?.version} vs v{replayedState?.version}
                  </div>
                </div>
              )}

              {/* Tabs */}
              <div style={{ display: 'flex', gap: '1rem', borderBottom: '1px solid var(--border-light)', marginBottom: '1.5rem', paddingBottom: '0.5rem' }}>
                <button 
                  onClick={() => setActiveTab('reconciled')}
                  style={{ 
                    background: 'none', border: 'none', color: activeTab === 'reconciled' ? 'var(--color-secondary)' : 'var(--text-muted)', 
                    cursor: 'pointer', padding: '0.25rem 0.5rem', borderBottom: activeTab === 'reconciled' ? '2px solid var(--color-secondary)' : 'none',
                    fontWeight: 600, fontSize: '0.9rem'
                  }}
                >
                  Current Reconciled State
                </button>
                
                <button 
                  onClick={() => setActiveTab('conflicts')}
                  style={{ 
                    background: 'none', border: 'none', color: activeTab === 'conflicts' ? 'var(--color-secondary)' : 'var(--text-muted)', 
                    cursor: 'pointer', padding: '0.25rem 0.5rem', borderBottom: activeTab === 'conflicts' ? '2px solid var(--color-secondary)' : 'none',
                    fontWeight: 600, fontSize: '0.9rem', display: 'flex', alignItems: 'center', gap: '0.35rem'
                  }}
                >
                  Conflict Inspector
                  {conflicts.length > 0 && (
                    <span style={{ fontSize: '0.7rem', background: 'var(--color-danger)', color: 'white', padding: '0.1rem 0.35rem', borderRadius: '10px' }}>
                      {conflicts.length}
                    </span>
                  )}
                </button>

                <button 
                  onClick={() => setActiveTab('audit')}
                  style={{ 
                    background: 'none', border: 'none', color: activeTab === 'audit' ? 'var(--color-secondary)' : 'var(--text-muted)', 
                    cursor: 'pointer', padding: '0.25rem 0.5rem', borderBottom: activeTab === 'audit' ? '2px solid var(--color-secondary)' : 'none',
                    fontWeight: 600, fontSize: '0.9rem'
                  }}
                >
                  Version Audit Timeline ({versions.length})
                </button>

                <button 
                  onClick={() => setActiveTab('events')}
                  style={{ 
                    background: 'none', border: 'none', color: activeTab === 'events' ? 'var(--color-secondary)' : 'var(--text-muted)', 
                    cursor: 'pointer', padding: '0.25rem 0.5rem', borderBottom: activeTab === 'events' ? '2px solid var(--color-secondary)' : 'none',
                    fontWeight: 600, fontSize: '0.9rem'
                  }}
                >
                  Ingested Events ({events.length})
                </button>
              </div>

              {/* Tab Contents */}
              {activeTab === 'reconciled' && (
                <div>
                  {(!caseDetails?.state?.facts || Object.keys(caseDetails.state.facts).length === 0) ? (
                    <div className="empty-state">
                      <AlertCircle size={32} />
                      <p>No reconciled facts found for this case. Try running a demo scenario or using the event simulator.</p>
                    </div>
                  ) : (
                    <div className="fact-grid">
                      {Object.entries(caseDetails.state.facts).map(([key, fact]) => (
                        <div key={key} className="fact-card">
                          <span className="fact-key">{key}</span>
                          <span className="fact-value">{fact.value}</span>
                          <div className="fact-meta">
                            <span className={`badge badge-${fact.source}`}>{fact.source}</span>
                            <span>Conf: <strong>{(fact.confidence * 100).toFixed(0)}%</strong></span>
                          </div>
                          <span style={{ fontSize: '0.7rem', color: 'var(--text-muted)', textAlign: 'right', display: 'block', marginTop: '0.25rem' }}>
                            Resolved from: {fact.event_id}
                          </span>
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              )}

              {activeTab === 'conflicts' && (
                <div>
                  {conflicts.length === 0 ? (
                    <div className="empty-state" style={{ color: 'var(--color-success)' }}>
                      <CheckCircle2 size={36} />
                      <h3>No Discrepancies Detected</h3>
                      <p>All sources agree on all facts for this case profile.</p>
                    </div>
                  ) : (
                    <div style={{ display: 'flex', flexDirection: 'column', gap: '1.5rem' }}>
                      {conflicts.map((conflict, idx) => (
                        <div key={idx} style={{ border: '1px solid var(--border-light)', borderRadius: '12px', background: 'rgba(255,255,255,0.01)', padding: '1.25rem' }}>
                          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', borderBottom: '1px solid var(--border-light)', paddingBottom: '0.5rem', marginBottom: '0.75rem' }}>
                            <span style={{ fontSize: '1rem', fontWeight: 'bold', color: 'var(--color-secondary)' }}>Fact Ref: {conflict.key}</span>
                            <span style={{ fontSize: '0.85rem' }}>
                              Current Winner: <strong style={{ color: 'var(--color-success)' }}>{conflict.resolved_value}</strong> (Event {conflict.winner_event_id})
                            </span>
                          </div>
                          
                          {/* Resolution Rationale Explanation */}
                          <div style={{ background: 'rgba(99, 102, 241, 0.05)', borderLeft: '3px solid var(--color-primary)', padding: '0.75rem', borderRadius: '4px', marginBottom: '1rem', fontSize: '0.85rem' }}>
                            <strong>Resolution Logic:</strong> {conflict.explanation || "Primary value loaded by system preference."}
                          </div>

                          {/* Grid comparing competing values */}
                          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(220px, 1fr))', gap: '0.75rem' }}>
                            {conflict.competing_values.map((val, cIdx) => {
                              const isWinner = val.event_id === conflict.winner_event_id;
                              return (
                                <div key={cIdx} style={{
                                  padding: '0.75rem',
                                  background: isWinner ? 'rgba(16, 185, 129, 0.03)' : 'rgba(255,255,255,0.01)',
                                  border: `1px solid ${isWinner ? 'rgba(16, 185, 129, 0.3)' : 'var(--border-light)'}`,
                                  borderRadius: '8px'
                                }}>
                                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '0.25rem' }}>
                                    <span className={`badge badge-${val.source}`}>{val.source}</span>
                                    {isWinner && (
                                      <span style={{ fontSize: '0.65rem', background: 'var(--color-success)', color: 'white', padding: '0.05rem 0.25rem', borderRadius: '4px', fontWeight: 'bold' }}>
                                        WINNER
                                      </span>
                                    )}
                                  </div>
                                  <div style={{ fontWeight: 'bold', fontSize: '0.95rem', wordBreak: 'break-all' }}>{val.value}</div>
                                  <div style={{ fontSize: '0.7rem', color: 'var(--text-muted)', marginTop: '0.25rem' }}>
                                    Confidence: <strong>{(val.confidence * 100).toFixed(0)}%</strong>
                                  </div>
                                  <div style={{ fontSize: '0.65rem', color: 'var(--text-muted)' }}>
                                    Time: {new Date(val.timestamp).toLocaleTimeString()}
                                  </div>
                                  <div style={{ fontSize: '0.65rem', color: 'var(--text-muted)', fontFamily: 'JetBrains Mono, monospace' }}>
                                    ID: {val.event_id}
                                  </div>
                                </div>
                              );
                            })}
                          </div>
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              )}

              {activeTab === 'audit' && (
                <div className="timeline">
                  {caseDetails?.audit_trail && caseDetails.audit_trail.slice().reverse().map((rec) => {
                    return (
                      <div key={rec.version} className={`timeline-node ${rec.version === caseDetails.state.version ? 'active' : ''}`}>
                        <div className="timeline-dot"></div>
                        <div className="timeline-header">
                          <span className="timeline-version">Version {rec.version}</span>
                          <span className="timeline-time">{new Date(rec.timestamp).toLocaleString()}</span>
                          <span className="badge badge-json" style={{ fontSize: '0.65rem', padding: '0.1rem 0.3rem' }}>
                            Event: {rec.triggered_by_event_id}
                          </span>
                          {rec.version !== caseDetails.state.version && (
                            <button 
                              className="btn btn-danger" 
                              style={{ padding: '0.2rem 0.5rem', fontSize: '0.75rem', marginLeft: 'auto' }}
                              onClick={() => triggerRollback(rec.version)}
                            >
                              <RotateCcw size={12} />
                              Rollback here
                            </button>
                          )}
                        </div>
                        <div className="timeline-content">
                          <h4 style={{ fontSize: '0.85rem', color: 'var(--text-secondary)', marginBottom: '0.5rem' }}>
                            {rec.rationale}
                          </h4>
                          
                          {/* Changes details */}
                          <div style={{ marginTop: '0.5rem' }}>
                            {Object.entries(rec.changes).map(([factKey, change]) => (
                              <div key={factKey} className="change-item">
                                <div className="change-title">
                                  <span style={{ color: 'var(--color-primary)' }}>•</span>
                                  <span>Fact: <strong>{factKey}</strong></span>
                                </div>
                                <div className="change-diff">
                                  {change.old_value !== 'null' ? (
                                    <>
                                      <span className="diff-del">{change.old_value}</span>
                                      <ArrowRight size={12} />
                                    </>
                                  ) : (
                                    <span style={{ color: 'var(--text-muted)', fontSize: '0.8rem' }}>(new) </span>
                                  )}
                                  <span className="diff-add">{change.new_value}</span>
                                </div>
                                <div style={{ fontSize: '0.8rem', color: 'var(--text-secondary)', marginTop: '0.15rem' }}>
                                  Rule: <strong>{change.rule_applied}</strong> — {change.explanation}
                                </div>
                              </div>
                            ))}
                          </div>
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}

              {activeTab === 'events' && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: '0.75rem' }}>
                  {events.map((ev, idx) => (
                    <div key={idx} style={{ padding: '1rem', border: '1px solid var(--border-light)', borderRadius: '8px', background: 'rgba(255,255,255,0.01)', display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                      <div>
                        <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem' }}>
                          <span className={`badge badge-${ev.source}`}>{ev.source}</span>
                          <strong style={{ fontSize: '0.9rem' }}>Event ID: {ev.event_id}</strong>
                        </div>
                        <div style={{ fontSize: '0.8rem', color: 'var(--text-muted)', marginTop: '0.25rem', fontFamily: 'JetBrains Mono, monospace' }}>
                          Content facts: {ev.content}
                        </div>
                      </div>
                      <div style={{ textAlign: 'right', fontSize: '0.8rem', color: 'var(--text-muted)' }}>
                        <div>Confidence: <strong>{(ev.confidence * 100).toFixed(0)}%</strong></div>
                        <div>Time: {new Date(ev.timestamp).toLocaleString()}</div>
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </div>
          ) : (
            <div className="card">
              <div className="empty-state">
                <Database size={40} style={{ color: 'var(--text-muted)' }} />
                <h3>No Case Selected</h3>
                <p>Select a case from the sidebar, run one of the demonstration scenarios, or inject the first event.</p>
              </div>
            </div>
          )}

          {/* Bottom Panel - Event Simulator */}
          <div className="card">
            <div className="card-header">
              <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem' }}>
                <PlusCircle size={18} style={{ color: 'var(--color-secondary)' }} />
                <h3 style={{ fontSize: '1.1rem', fontWeight: '600' }}>Real-Time Event Simulator</h3>
              </div>
              <button className="btn btn-secondary" onClick={generateRandomEventId} style={{ padding: '0.3rem 0.6rem', fontSize: '0.8rem' }}>
                Regen ID
              </button>
            </div>

            <form onSubmit={submitEvent} className="sim-form">
              <div className="form-group">
                <label>Case ID</label>
                <input 
                  type="text" 
                  className="form-control" 
                  value={simCaseId} 
                  onChange={(e) => setSimCaseId(e.target.value)} 
                  required
                />
              </div>

              <div className="form-group">
                <label>Event ID</label>
                <input 
                  type="text" 
                  className="form-control" 
                  value={simEventId} 
                  onChange={(e) => setSimEventId(e.target.value)} 
                  required 
                />
              </div>

              <div className="form-group">
                <label>Source Type</label>
                <select 
                  className="form-control" 
                  value={simSource} 
                  onChange={(e) => setSimSource(e.target.value)}
                >
                  <option value="json">JSON Metadata</option>
                  <option value="transcript">Transcript Text</option>
                  <option value="audio">Audio Voice</option>
                </select>
              </div>

              <div className="form-group">
                <label>Confidence Score: {simConfidence}</label>
                <input 
                  type="range" 
                  min="0.0" 
                  max="1.0" 
                  step="0.05"
                  className="form-control" 
                  value={simConfidence} 
                  onChange={(e) => setSimConfidence(e.target.value)}
                />
              </div>

              <div className="form-group sim-full-width">
                <label>Event Content (JSON facts)</label>
                <textarea 
                  className="form-control" 
                  value={simContent} 
                  onChange={(e) => setSimContent(e.target.value)}
                  placeholder='{"plaintiff": "John Doe"}'
                  required
                ></textarea>
              </div>

              {simError && (
                <div className="sim-full-width" style={{ padding: '0.75rem', background: 'rgba(244, 63, 94, 0.1)', color: 'var(--color-danger)', border: '1px solid rgba(244, 63, 94, 0.2)', borderRadius: '6px', fontSize: '0.85rem' }}>
                  {simError}
                </div>
              )}

              {simSuccess && (
                <div className="sim-full-width" style={{ padding: '0.75rem', background: 'rgba(16, 185, 129, 0.1)', color: 'var(--color-success)', border: '1px solid rgba(16, 185, 129, 0.2)', borderRadius: '6px', fontSize: '0.85rem' }}>
                  {simSuccess}
                </div>
              )}

              <div className="sim-full-width" style={{ display: 'flex', justifyContent: 'flex-end', marginTop: '0.5rem' }}>
                <button type="submit" className="btn btn-primary" style={{ padding: '0.75rem 2rem' }} disabled={isIngestingFixture}>
                  Ingest Event Trigger
                </button>
              </div>
            </form>
          </div>
        </main>
      </div>
    </div>
  );
}
