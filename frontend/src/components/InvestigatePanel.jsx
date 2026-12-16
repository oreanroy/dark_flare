import { Fragment, useEffect, useState } from "react";
import { api } from "../api.js";
import { TIMEZONE, WhenField, combineLocal } from "./WhenField.jsx";

function formatStamp(iso) {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
}

function Sev({ value }) {
  const sev = String(value || "medium").toLowerCase();
  return <span className={`sev sev-${sev}`}>{sev}</span>;
}

export default function InvestigatePanel({ appId }) {
  const [name, setName] = useState("");
  const [fromDate, setFromDate] = useState("");
  const [fromTime, setFromTime] = useState("");
  const [toDate, setToDate] = useState("");
  const [toTime, setToTime] = useState("");
  const [cases, setCases] = useState([]);
  const [selected, setSelected] = useState(null);
  const [view, setView] = useState(null);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [askDelete, setAskDelete] = useState(false);
  const [composing, setComposing] = useState(false);
  const [loaded, setLoaded] = useState(false);

  async function refreshList(keepId) {
    const res = await api.listInvestigations(appId);
    const rows = res.data || [];
    setCases(rows);
    return rows.find((row) => row.id === keepId) || null;
  }

  useEffect(() => {
    let cancel = false;
    setSelected(null);
    setView(null);
    setComposing(false);
    setLoaded(false);
    api
      .listInvestigations(appId)
      .then(async (res) => {
        if (cancel) return;
        const rows = res.data || [];
        setCases(rows);
        if (!rows[0]) {
          setComposing(true);
          return;
        }
        setSelected(rows[0].id);
        setBusy("Loading investigation…");
        try {
          const detail = await api.getInvestigation(appId, rows[0].id);
          if (!cancel) setView(detail.data);
        } catch (e) {
          if (!cancel) setError(e.message);
        } finally {
          if (!cancel) setBusy("");
        }
      })
      .catch((e) => {
        if (!cancel) setError(e.message);
      })
      .finally(() => {
        if (!cancel) setLoaded(true);
      });
    return () => {
      cancel = true;
    };
  }, [appId]);

  async function openCase(id) {
    setError("");
    setAskDelete(false);
    setSelected(id);
    setBusy("Loading investigation…");
    try {
      const res = await api.getInvestigation(appId, id);
      setView(res.data);
    } catch (e) {
      setView(null);
      setError(e.message);
    } finally {
      setBusy("");
    }
  }

  async function run(deep) {
    setError("");
    setNotice("");
    setBusy(deep ? "Running deeper scan…" : "Investigating window…");
    try {
      const start = combineLocal(fromDate, fromTime);
      const end = combineLocal(toDate, toTime);
      if (!start || !end) throw new Error("Pick a start and end");
      const res = await api.createInvestigation(appId, {
        name,
        from: start.toISOString(),
        to: end.toISOString(),
        deep,
      });
      const data = res.data;
      setView(data);
      setSelected(data?.investigation?.id || null);
      setComposing(false);
      setNotice(data?.investigation?.coverage_note || "Investigation complete.");
      await refreshList(data?.investigation?.id);
    } catch (e) {
      setError(e.message);
      try {
        await refreshList(selected);
      } catch {
        /* the error banner already explains the failure */
      }
    } finally {
      setBusy("");
    }
  }

  async function remove(inv) {
    if (!inv || (inv.status !== "complete" && inv.status !== "failed")) return;
    setAskDelete(false);
    setError("");
    setNotice("");
    setBusy("Deleting investigation…");
    try {
      await api.deleteInvestigation(appId, inv.id);
      const res = await api.listInvestigations(appId);
      const rows = res.data || [];
      setCases(rows);
      if (selected === inv.id) {
        if (rows[0]) {
          await openCase(rows[0].id);
        } else {
          setSelected(null);
          setView(null);
          setComposing(true);
        }
      }
      setNotice(`Deleted ${inv.name}.`);
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy("");
    }
  }

  const locked = !!busy;
  const start = combineLocal(fromDate, fromTime);
  const end = combineLocal(toDate, toTime);
  const inv = view?.investigation;
  const findings = view?.findings || [];
  const incidents = view?.incidents || [];
  const payloads = view?.payloads || [];
  const payloadByEvent = new Map(payloads.map((p) => [p.event_id, p]));
  const canDelete = inv && (inv.status === "complete" || inv.status === "failed");

  return (
    <section className="panel stack investigate-panel" id="investigate">
      <div className="workbench-head">
        <h2>Investigations</h2>
        <button className="btn" type="button" disabled={locked} onClick={() => setComposing((open) => !open)}>
          {composing ? "Hide form" : "New investigation"}
        </button>
      </div>
      <p className="dim">A named case for a time window. It stays separate from the live scan.</p>
      {error && <p className="banner error">{error}</p>}
      {notice && <p className="banner ok">{notice}</p>}
      {busy && <p className="banner">{busy}</p>}

      <div className="workbench">
        <div className="case-index">
          {!loaded ? <p className="dim">Loading investigations…</p> : null}
          {loaded && cases.length === 0 ? <p className="dim">No investigations yet.</p> : null}
          {cases.map((row) => (
            <button
              key={row.id}
              type="button"
              className={selected === row.id ? "case-chip on" : "case-chip"}
              onClick={() => openCase(row.id)}
              disabled={locked}
            >
              <b>{row.name}</b>
              <span className="dim">{row.status}</span>
              <span className="dim">
                {row.finding_count} findings, {row.incident_count} incidents
              </span>
            </button>
          ))}
        </div>
        <div className="case-stage">
          {composing ? (
            <div className="stack composer">
              <label>
                Name
                <input value={name} onChange={(e) => setName(e.target.value)} disabled={locked} placeholder="login-probe" />
              </label>
              <div className="investigate-times">
                <WhenField
                  label="Start"
                  date={fromDate}
                  time={fromTime}
                  disabled={locked}
                  onChange={(date, time) => {
                    setFromDate(date);
                    setFromTime(time);
                  }}
                />
                <WhenField
                  label="End"
                  date={toDate}
                  time={toTime}
                  disabled={locked}
                  onChange={(date, time) => {
                    setToDate(date);
                    setToTime(time);
                  }}
                />
              </div>
              <p className="hint">
                Times use {TIMEZONE}. The window can be up to 7 days. Missing logs are synced without moving the live checkpoint.
              </p>
              <div className="row">
                <button className="btn primary" type="button" disabled={locked || !name || !start || !end} onClick={() => run(false)}>
                  Investigate
                </button>
                <button className="btn" type="button" disabled={locked || !name || !start || !end} onClick={() => run(true)}>
                  Deeper scan
                </button>
              </div>
            </div>
          ) : null}
          {loaded && !composing && !inv ? <p className="dim">Select an investigation.</p> : null}
      {inv && (
        <div className="stack">
          <div className="detect-hero">
            <div>
              <h3>{inv.name}</h3>
              <p className="dim">
                {formatStamp(inv.from)} to {formatStamp(inv.to)}, {TIMEZONE}
              </p>
              {inv.coverage_note ? <p className="dim">{inv.coverage_note}</p> : null}
              {inv.note ? <p className="dim">{inv.note}</p> : null}
            </div>
            {askDelete ? (
              <div className="row">
                <span className="dim">Delete {inv.name} and its findings?</span>
                <button className="btn" type="button" disabled={locked} onClick={() => remove(inv)}>
                  Delete
                </button>
                <button className="btn" type="button" disabled={locked} onClick={() => setAskDelete(false)}>
                  Keep
                </button>
              </div>
            ) : (
              <button className="btn" type="button" disabled={locked || !canDelete} onClick={() => setAskDelete(true)}>
                Delete
              </button>
            )}
          </div>
          {incidents.length === 0 ? (
            <p className="dim">No incidents on this investigation.</p>
          ) : (
            <div className="extract-table-wrap detect-table">
              <table className="extract-table">
                <thead>
                  <tr>
                    <th>Investigation</th>
                    <th>Rule</th>
                    <th>Severity</th>
                    <th>Actor</th>
                    <th>Findings</th>
                  </tr>
                </thead>
                <tbody>
                  {incidents.map((inc) => (
                    <tr key={inc.id}>
                      <td>{inc.name}</td>
                      <td>{inc.rule_name}</td>
                      <td>
                        <Sev value={inc.severity} />
                      </td>
                      <td className="mono">{inc.group_key || "—"}</td>
                      <td>{inc.finding_count}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          {findings.length === 0 ? (
            <p className="dim">No findings on this investigation.</p>
          ) : (
            <div className="extract-table-wrap detect-table findings-table">
              <table className="extract-table">
                <thead>
                  <tr>
                    <th>Investigation</th>
                    <th>Time</th>
                    <th>Rule</th>
                    <th>Severity</th>
                    <th>Evidence</th>
                  </tr>
                </thead>
                <tbody>
                  {findings.map((f) => {
                    const payload = payloadByEvent.get(f.event_id);
                    return (
                      <Fragment key={f.finding_id}>
                        <tr>
                          <td>{f.investigation_name}</td>
                          <td className="dim">{formatStamp(f.ts)}</td>
                          <td>{f.rule_name}</td>
                          <td>
                            <Sev value={f.severity} />
                          </td>
                          <td className="evidence" title={f.evidence || ""}>{f.evidence || "—"}</td>
                        </tr>
                        {payload ? (
                          <tr>
                            <td colSpan={5}>
                              <div className="payload-block">
                                <div className="dim">
                                  masked request{payload.request_truncated ? " · truncated" : ""}
                                </div>
                                <pre className="payload">{payload.request_masked || "—"}</pre>
                                <div className="dim">
                                  masked response{payload.response_truncated ? " · truncated" : ""}
                                </div>
                                <pre className="payload">{payload.response_masked || "—"}</pre>
                              </div>
                            </td>
                          </tr>
                        ) : null}
                      </Fragment>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </div>
      )}
        </div>
      </div>
    </section>
  );
}
