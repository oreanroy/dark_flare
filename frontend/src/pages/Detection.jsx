import { useEffect, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { api } from "../api.js";
import InvestigatePanel from "../components/InvestigatePanel.jsx";

const MIN_FREQ_MINUTES = 5;
const MAX_FREQ_MINUTES = 24 * 60;
const DEFAULT_FREQ_MINUTES = MIN_FREQ_MINUTES;

function formatStamp(iso) {
  if (!iso) return "Never";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
}

function secondsToMinutes(seconds) {
  if (!Number.isFinite(seconds) || seconds <= 0) return DEFAULT_FREQ_MINUTES;
  return Math.min(MAX_FREQ_MINUTES, Math.max(MIN_FREQ_MINUTES, Math.round(seconds / 60)));
}

function checkpointStamp(raw) {
  if (!raw) return null;
  if (typeof raw === "object" && raw.ts) return raw.ts;
  try {
    const o = JSON.parse(raw);
    return o.ts || null;
  } catch {
    return raw;
  }
}

function Sev({ value }) {
  const sev = String(value || "medium").toLowerCase();
  return <span className={`sev sev-${sev}`}>{sev}</span>;
}

function RuleTable({ title, rows, extra, onToggle, disabled }) {
  if (!rows.length) {
    return (
      <section className="panel stack">
        <h2>{title}</h2>
        <p className="dim">None yet.</p>
      </section>
    );
  }
  return (
    <section className="panel stack">
      <h2>
        {title} <span className="dim">({rows.length})</span>
      </h2>
      <div className="extract-table-wrap detect-table">
        <table className="extract-table">
          <thead>
            <tr>
              <th>Rule</th>
              <th>Severity</th>
              <th>Catalog</th>
              {extra ? <th>On</th> : null}
            </tr>
          </thead>
          <tbody>
            {rows.map((rule) => (
              <tr key={rule.id || rule.name}>
                <td title={rule.description || ""}>
                  <div>{rule.name}</div>
                  {rule.description ? <div className="dim">{rule.description}</div> : null}
                </td>
                <td>
                  <Sev value={rule.severity} />
                </td>
                <td className="dim">
                  {[rule.framework, rule.framework_id].filter(Boolean).join(" ")}
                </td>
                {extra ? (
                  <td>
                    <label className="check">
                      <input
                        type="checkbox"
                        checked={!!rule.enabled}
                        disabled={disabled}
                        onChange={() => onToggle(rule)}
                      />
                    </label>
                  </td>
                ) : null}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  );
}

export default function Detection() {
  const { id } = useParams();
  const [app, setApp] = useState(null);
  const [builtin, setBuiltin] = useState([]);
  const [extra, setExtra] = useState([]);
  const [incidents, setIncidents] = useState([]);
  const [incidentFilter, setIncidentFilter] = useState("open");
  const [selectedIncident, setSelectedIncident] = useState(null);
  const [findings, setFindings] = useState([]);
  const [analyse, setAnalyse] = useState(null);
  const [frequency, setFrequency] = useState(DEFAULT_FREQ_MINUTES);
  const [lastScan, setLastScan] = useState(null);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [view, setView] = useState("investigations");

  async function load() {
    const [appRes, rulesRes, analyseRes, incidentsRes] = await Promise.allSettled([
      api.getApplication(id),
      api.getRules(id),
      api.getAnalyse(id),
      api.listIncidents(id, incidentFilter),
    ]);
    if (appRes.status === "fulfilled") setApp(appRes.value.data);
    if (rulesRes.status === "fulfilled") {
      setBuiltin(rulesRes.value.data?.builtin || []);
      setExtra(rulesRes.value.data?.extra || []);
      setLastScan(rulesRes.value.data?.last_rule_scan_at || null);
    } else if (rulesRes.status === "rejected") {
      throw rulesRes.reason;
    }
    if (analyseRes.status === "fulfilled") {
      const job = analyseRes.value.data;
      setAnalyse(job);
      setFrequency(secondsToMinutes(job?.frequency));
    }
    if (incidentsRes.status === "fulfilled") {
      setIncidents(incidentsRes.value.data || []);
    } else {
      setIncidents([]);
    }
    if (appRes.status === "rejected" && rulesRes.status === "rejected") {
      throw appRes.reason;
    }
  }

  useEffect(() => {
    let cancel = false;
    setError("");
    setNotice("");
    load().catch((e) => {
      if (!cancel) setError(e.message);
    });
    return () => {
      cancel = true;
    };
  }, [id, incidentFilter]);

  useEffect(() => {
    let cancel = false;
    const incidentId = selectedIncident?.id;
    api
      .listFindings(id, incidentId)
      .then((res) => {
        if (!cancel) setFindings(res.data || []);
      })
      .catch(() => {
        if (!cancel) setFindings([]);
      });
    return () => {
      cancel = true;
    };
  }, [id, selectedIncident]);

  const locked = !!busy;

  async function generate() {
    setError("");
    setNotice("");
    setBusy("Generating extra rules…");
    try {
      const res = await api.generateRules(id);
      setExtra(res.data || []);
      setNotice(
        res.generated
          ? `Saved ${res.generated} extra rule${res.generated === 1 ? "" : "s"}.`
          : "No extra rules were justified from the current sample.",
      );
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy("");
    }
  }

  async function scan() {
    setError("");
    setNotice("");
    setBusy("Scanning ClickHouse events…");
    try {
      const res = await api.scanRules(id);
      const data = res.data || {};
      setNotice(
        `Scan finished. ${data.findings ?? 0} finding${data.findings === 1 ? "" : "s"} from ${data.rules ?? 0} rules, ${data.incidents ?? 0} incident${data.incidents === 1 ? "" : "s"}.`,
      );
      setSelectedIncident(null);
      await load();
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy("");
    }
  }

  async function saveFrequency() {
    setError("");
    setNotice("");
    setBusy("Saving analysis frequency…");
    try {
      const minutes = Number(frequency);
      const res = await api.saveAnalyse(id, { frequency: minutes * 60 });
      setAnalyse(res.data);
      setFrequency(secondsToMinutes(res.data?.frequency));
      setNotice("Analysis frequency saved.");
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy("");
    }
  }

  async function toggle(rule) {
    setError("");
    try {
      const res = await api.setRuleEnabled(id, rule.id, !rule.enabled);
      setExtra((prev) => prev.map((item) => (item.id === rule.id ? res.data : item)));
    } catch (e) {
      setError(e.message);
    }
  }

  return (
    <main className="page detect-page">
      <Link className="back" to={`/applications/${id}`}>
        ← {app?.name || "Application"}
      </Link>
      <div className="detect-hero">
        <div>
          <h1>{app?.name || "Detection"}</h1>
          <p className="dim">
            {(app?.type || "application") + (app?.subtype ? ` / ${app.subtype}` : "")}
          </p>
        </div>
        <div className="row detect-hero-actions">
          <button className="btn primary" type="button" onClick={scan} disabled={locked || !app}>
            Run scan
          </button>
        </div>
      </div>
      {error && <p className="banner error">{error}</p>}
      {notice && <p className="banner ok">{notice}</p>}
      {busy && <p className="banner">{busy}</p>}
      <nav className="tabs" aria-label="Detection">
        <button type="button" className={view === "investigations" ? "on" : ""} onClick={() => setView("investigations")}>
          Investigations
        </button>
        <button type="button" className={view === "live" ? "on" : ""} onClick={() => setView("live")}>
          Live scan
        </button>
        <button type="button" className={view === "rules" ? "on" : ""} onClick={() => setView("rules")}>
          Rules
        </button>
      </nav>
      {view === "investigations" && <InvestigatePanel appId={id} />}
      {view === "live" && (
        <>
      <section className="panel stack" id="analyse-job">
        <h2>Analysis job</h2>
        <p className="dim">
          How often this application is scanned. The beat checks due jobs every 2 minutes; cadence is
          5 minutes to 1 day.
        </p>
        <div className="sync-stats">
          <div>
            <b>Last run</b>
            <span className="mono">{formatStamp(analyse?.last_run_timestamp || lastScan)}</span>
          </div>
          <div>
            <b>Status</b>
            <span className={analyse?.locked ? "pill on" : "pill"}>
              {analyse?.locked ? "running" : "idle"}
            </span>
          </div>
          <div>
            <b>Checkpoint</b>
            <span className="mono">{formatStamp(checkpointStamp(analyse?.last_checkpoint))}</span>
          </div>
        </div>
        {analyse?.last_error ? <p className="banner error">{analyse.last_error}</p> : null}
        <label>
          Frequency (minutes)
          <input
            type="number"
            min={MIN_FREQ_MINUTES}
            max={MAX_FREQ_MINUTES}
            step="1"
            value={frequency}
            onChange={(e) => setFrequency(e.target.value)}
            disabled={locked}
          />
        </label>
        <p className="hint">
          Between 5 minutes and 1 day ({MAX_FREQ_MINUTES} minutes). Frequency changes do not reset the
          checkpoint.
        </p>
        <button
          className="btn primary"
          type="button"
          onClick={saveFrequency}
          disabled={
            locked ||
            Number(frequency) < MIN_FREQ_MINUTES ||
            Number(frequency) > MAX_FREQ_MINUTES
          }
        >
          Save analysis settings
        </button>
      </section>
      <section className="panel stack">
        <div className="detect-hero">
          <h2>Incidents</h2>
          <label className="check">
            Status
            <select
              value={incidentFilter}
              onChange={(e) => {
                setIncidentFilter(e.target.value);
                setSelectedIncident(null);
              }}
              disabled={locked}
            >
              <option value="open">Open</option>
              <option value="closed">Closed</option>
              <option value="all">All</option>
            </select>
          </label>
        </div>
        {incidents.length === 0 ? (
          <p className="dim">No incidents yet. Sync logs, then wait for the analysis job or run a scan.</p>
        ) : (
          <div className="extract-table-wrap detect-table findings-table">
            <table className="extract-table">
              <thead>
                <tr>
                  <th>Campaign</th>
                  <th>Actor</th>
                  <th>Severity</th>
                  <th>First seen</th>
                  <th>Last seen</th>
                  <th>Findings</th>
                </tr>
              </thead>
              <tbody>
                {incidents.map((inc) => (
                  <tr
                    key={inc.id}
                    className={selectedIncident?.id === inc.id ? "is-selected" : ""}
                    onClick={() => setSelectedIncident(inc)}
                  >
                    <td>
                      {inc.rule_name}
                      <div className="dim">{inc.status}</div>
                    </td>
                    <td className="mono">{inc.group_key || "—"}</td>
                    <td>
                      <Sev value={inc.severity} />
                    </td>
                    <td className="dim">{formatStamp(inc.first_seen)}</td>
                    <td className="dim">{formatStamp(inc.last_seen)}</td>
                    <td>{inc.finding_count}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
      <section className="panel stack">
        <h2>{selectedIncident ? `Findings for ${selectedIncident.rule_name}` : "Findings"}</h2>
        {selectedIncident ? (
          <p className="hint">
            Drill-down for {selectedIncident.group_key || "this campaign"}.{" "}
            <button className="linkish" type="button" onClick={() => setSelectedIncident(null)}>
              Show latest findings
            </button>
          </p>
        ) : (
          <p className="hint">Latest findings, newest first. Select an incident to filter.</p>
        )}
        {findings.length === 0 ? (
          <p className="dim">No findings in this view.</p>
        ) : (
          <div className="extract-table-wrap detect-table findings-table">
            <table className="extract-table">
              <thead>
                <tr>
                  <th>Time</th>
                  <th>Rule</th>
                  <th>Severity</th>
                  <th>Evidence</th>
                </tr>
              </thead>
              <tbody>
                {findings.map((f) => (
                  <tr key={f.finding_id}>
                    <td className="dim">{formatStamp(f.ts)}</td>
                    <td>
                      {f.rule_name}
                      <div className="dim">{f.source}</div>
                    </td>
                    <td>
                      <Sev value={f.severity} />
                    </td>
                    <td className="evidence" title={f.evidence || ""}>{f.evidence || "—"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
        </>
      )}
      {view === "rules" && (
        <>
          <div className="row">
            <button className="btn" type="button" onClick={generate} disabled={locked || !app}>
              Generate extra rules
            </button>
          </div>
          <div className="detect-split">
            <RuleTable title="Base rules" rows={builtin} extra={false} disabled={locked} />
            <RuleTable title="Extra rules" rows={extra} extra onToggle={toggle} disabled={locked} />
          </div>
        </>
      )}
    </main>
  );
}
