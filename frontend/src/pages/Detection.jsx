import { useEffect, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { api } from "../api.js";

function formatStamp(iso) {
  if (!iso) return "Never";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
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
        {title} <span className="dim">· {rows.length}</span>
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
  const [findings, setFindings] = useState([]);
  const [lastScan, setLastScan] = useState(null);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  async function load() {
    const [appRes, rulesRes, findingsRes] = await Promise.allSettled([
      api.getApplication(id),
      api.getRules(id),
      api.listFindings(id),
    ]);
    if (appRes.status === "fulfilled") setApp(appRes.value.data);
    if (rulesRes.status === "fulfilled") {
      setBuiltin(rulesRes.value.data?.builtin || []);
      setExtra(rulesRes.value.data?.extra || []);
      setLastScan(rulesRes.value.data?.last_rule_scan_at || null);
    } else if (rulesRes.status === "rejected") {
      throw rulesRes.reason;
    }
    if (findingsRes.status === "fulfilled") {
      setFindings(findingsRes.value.data || []);
    } else {
      setFindings([]);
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
  }, [id]);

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
        `Scan finished. ${data.findings ?? 0} finding${data.findings === 1 ? "" : "s"} from ${data.rules ?? 0} rules.`,
      );
      await load();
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
      <p className="kicker">Detection dashboard</p>
      <div className="detect-hero">
        <div>
          <h1>{app?.name || "Detection"}</h1>
          <p className="mono dim">
            {(app?.type || "application") + (app?.subtype ? ` / ${app.subtype}` : "")}
            {app?.id ? ` · ${app.id}` : ""}
          </p>
        </div>
        <div className="row detect-hero-actions">
          <button className="btn primary" type="button" onClick={scan} disabled={locked || !app}>
            Run scan
          </button>
          <button className="btn" type="button" onClick={generate} disabled={locked || !app}>
            Generate extra rules
          </button>
        </div>
      </div>
      {error && <p className="banner error">{error}</p>}
      {notice && <p className="banner ok">{notice}</p>}
      {busy && <p className="banner">{busy}</p>}
      <dl className="summary compact">
        <div>
          <dt>Base pack</dt>
          <dd>{builtin.length}</dd>
        </div>
        <div>
          <dt>Extra rules</dt>
          <dd>{extra.length}</dd>
        </div>
        <div>
          <dt>Last scan</dt>
          <dd>{formatStamp(lastScan)}</dd>
        </div>
        <div>
          <dt>Findings shown</dt>
          <dd>{findings.length}</dd>
        </div>
      </dl>
      <section className="panel stack">
        <h2>Findings</h2>
        {findings.length === 0 ? (
          <p className="dim">No findings yet. Sync logs, then run a scan.</p>
        ) : (
          <>
            <p className="hint">Latest {findings.length} findings, newest first.</p>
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
                      <td title={f.evidence || ""}>{f.evidence || "—"}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </>
        )}
      </section>
      <div className="detect-split">
        <RuleTable title="Base rules" rows={builtin} extra={false} disabled={locked} />
        <RuleTable title="Extra rules" rows={extra} extra onToggle={toggle} disabled={locked} />
      </div>
    </main>
  );
}
