import { Fragment, useEffect, useState } from "react";
import { api } from "../api.js";

const TIMEZONE = Intl.DateTimeFormat().resolvedOptions().timeZone || "local";

const PRESETS = [
  { id: "now", label: "Now" },
  { id: "today", label: "Today 00:00" },
  { id: "yesterday", label: "Yesterday" },
  { id: "7d", label: "7 days ago" },
  { id: "30d", label: "30 days ago" },
];

function pad(n) {
  return String(n).padStart(2, "0");
}

function partsFromDate(d) {
  if (!(d instanceof Date) || Number.isNaN(d.getTime())) return { date: "", time: "" };
  return {
    date: `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`,
    time: `${pad(d.getHours())}:${pad(d.getMinutes())}`,
  };
}

function combineLocal(date, time) {
  if (!date || !time) return null;
  const d = new Date(`${date}T${time}`);
  return Number.isNaN(d.getTime()) ? null : d;
}

function formatStamp(iso) {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
}

function formatChosen(date, time) {
  const d = combineLocal(date, time);
  if (!d) return "";
  return d.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
}

function presetDate(id) {
  const d = new Date();
  d.setSeconds(0, 0);
  if (id === "today") {
    d.setHours(0, 0, 0, 0);
  } else if (id === "yesterday") {
    d.setDate(d.getDate() - 1);
    d.setHours(0, 0, 0, 0);
  } else if (id === "7d") {
    d.setDate(d.getDate() - 7);
  } else if (id === "30d") {
    d.setDate(d.getDate() - 30);
  }
  return d;
}

function WhenPicker({ label, date, time, disabled, onChange }) {
  const chosenLabel = formatChosen(date, time);
  return (
    <div className="when-picker">
      <span className="field-label">{label}</span>
      <div className="when-fields">
        <label>
          Date
          <input type="date" value={date} onChange={(e) => onChange(e.target.value, time)} disabled={disabled} />
        </label>
        <label>
          Time
          <input
            type="time"
            step="60"
            value={time}
            onChange={(e) => onChange(date, e.target.value)}
            disabled={disabled}
          />
        </label>
      </div>
      <div className="when-presets" role="group" aria-label={label}>
        {PRESETS.map((p) => (
          <button
            key={p.id}
            type="button"
            disabled={disabled}
            onClick={() => {
              const parts = partsFromDate(presetDate(p.id));
              onChange(parts.date, parts.time);
            }}
          >
            {p.label}
          </button>
        ))}
      </div>
      <p className="hint">
        {chosenLabel ? `${chosenLabel} · ${TIMEZONE}` : `Choose a date and time in ${TIMEZONE}.`}
      </p>
    </div>
  );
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

  async function refreshList(keepId) {
    const res = await api.listInvestigations(appId);
    const rows = res.data || [];
    setCases(rows);
    return rows.find((row) => row.id === keepId) || null;
  }

  useEffect(() => {
    let cancel = false;
    api
      .listInvestigations(appId)
      .then((res) => {
        if (!cancel) setCases(res.data || []);
      })
      .catch((e) => {
        if (!cancel) setError(e.message);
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
      if (selected === inv.id) {
        setSelected(null);
        setView(null);
      }
      await refreshList("");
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
      <div className="detect-hero">
        <div>
          <h2>Investigate</h2>
          <p className="dim">
            A named case over a time window. Findings stay on this case and can be deleted when it is done.
          </p>
        </div>
      </div>
      <label>
        Name
        <input value={name} onChange={(e) => setName(e.target.value)} disabled={locked} placeholder="login-probe" />
      </label>
      <div className="investigate-times">
        <WhenPicker
          label="Start"
          date={fromDate}
          time={fromTime}
          disabled={locked}
          onChange={(date, time) => {
            setFromDate(date);
            setFromTime(time);
          }}
        />
        <WhenPicker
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
      {error && <p className="banner error">{error}</p>}
      {notice && <p className="banner ok">{notice}</p>}
      {busy && <p className="banner">{busy}</p>}

      <div className="investigate-cases">
        {cases.length === 0 ? (
          <p className="dim">No investigations yet.</p>
        ) : (
          cases.map((row) => (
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
                {row.finding_count} findings · {row.incident_count} incidents
              </span>
            </button>
          ))
        )}
      </div>

      {inv && (
        <div className="stack">
          <div className="detect-hero">
            <div>
              <h3>{inv.name}</h3>
              <p className="dim">
                {formatStamp(inv.from)} – {formatStamp(inv.to)} · {TIMEZONE}
                {inv.coverage_note ? ` · ${inv.coverage_note}` : ""}
                {inv.note ? ` · ${inv.note}` : ""}
              </p>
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
                          <td title={f.evidence || ""}>{f.evidence || "—"}</td>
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
    </section>
  );
}
