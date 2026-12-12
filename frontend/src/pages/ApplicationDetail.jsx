import { useEffect, useMemo, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { api } from "../api.js";
import MetadataFieldsEditor from "../components/MetadataFieldsEditor.jsx";
import ExtractorEditor from "../components/ExtractorEditor.jsx";

function configObject(config) {
  if (!config) return {};
  if (typeof config === "string") {
    try {
      return JSON.parse(config);
    } catch {
      return {};
    }
  }
  return config;
}

function asField(value) {
  if (Array.isArray(value)) return value.join(",");
  if (value == null) return "";
  if (typeof value === "object") return JSON.stringify(value);
  return String(value);
}

function emptySample(applicationId) {
  return { application_id: applicationId, lines: [], line_count: 0 };
}

function toDateTimeLocal(iso) {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const pad = (n) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export default function ApplicationDetail() {
  const { id } = useParams();
  const [catalog, setCatalog] = useState({ connectors: [] });
  const [app, setApp] = useState(null);
  const [sample, setSample] = useState(emptySample(id));
  const [connectorType, setConnectorType] = useState("file");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [apiKey, setApiKey] = useState("");
  const [logSource, setLogSource] = useState("");
  const [fields, setFields] = useState({});
  const [hasPassword, setHasPassword] = useState(false);
  const [hasAPIKey, setHasAPIKey] = useState(false);
  const [from, setFrom] = useState("");
  const [useNow, setUseNow] = useState(true);
  const [result, setResult] = useState(null);
  const [metadataSchema, setMetadataSchema] = useState(null);
  const [extractor, setExtractor] = useState(null);
  const [confirmReset, setConfirmReset] = useState(false);
  const [syncMode, setSyncMode] = useState("all");
  const [syncFrom, setSyncFrom] = useState("");
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  useEffect(() => {
    let cancel = false;
    setApp(null);
    setError("");
    setNotice("");
    setResult(null);
    setMetadataSchema(null);
    setExtractor(null);
    setConfirmReset(false);
    Promise.all([
      api.getApplication(id),
      api.catalog(),
      api.getSamples(id),
      api.getMetadataSchema(id),
      api.getExtractor(id),
      api.getSync(id).catch(() => ({ data: { from: null } })),
    ])
      .then(([appRes, catalogRes, sampleRes, metaRes, extractorRes, syncRes]) => {
        if (cancel) return;
        const application = appRes.data;
        const connectors = catalogRes.connectors || [];
        setCatalog(catalogRes);
        setApp(application);
        setSample(sampleRes.data || emptySample(id));
        setMetadataSchema(metaRes.data || null);
        setExtractor(extractorRes.data || null);
        fillConnector(application.connector, connectors);
        const origin = syncRes?.data?.from;
        if (origin) {
          setSyncMode("at");
          setSyncFrom(toDateTimeLocal(origin));
        } else {
          setSyncMode("all");
          setSyncFrom("");
        }
      })
      .catch((e) => {
        if (!cancel) setError(e.message);
      });
    return () => {
      cancel = true;
    };
  }, [id]);

  const connector = useMemo(
    () => (catalog.connectors || []).find((item) => item.id === connectorType),
    [catalog, connectorType]
  );

  function fillConnector(current, connectors) {
    const cfg = configObject(current?.config);
    const type = current?.type || "file";
    const spec = (connectors || []).find((item) => item.id === type);
    const nextFields = {};
    for (const field of spec?.fields || []) {
      if (cfg[field.name] != null && cfg[field.name] !== "") nextFields[field.name] = asField(cfg[field.name]);
    }
    setConnectorType(type);
    setUsername(current?.username || "");
    setPassword("");
    setApiKey("");
    setLogSource(current?.log_source || "");
    setFields(nextFields);
    setHasPassword(!!current?.has_password);
    setHasAPIKey(!!current?.has_api_key);
  }

  function connectorPayload() {
    const extra = {};
    for (const [key, value] of Object.entries(fields)) {
      if (value) extra[key] = value;
    }
    if (connectorType === "file" && logSource && !extra.path) extra.path = logSource;
    const body = {
      type: connectorType,
      username,
      log_source: logSource,
      ...extra,
    };
    if (password) body.password = password;
    if (apiKey) body.api_key = apiKey;
    return body;
  }

  function windowBody() {
    return { from: useNow ? "now" : from, limit: 80 };
  }

  async function saveConnector(event) {
    event.preventDefault();
    setBusy("Saving connector…");
    setError("");
    setNotice("");
    try {
      const res = await api.updateConnector(id, connectorPayload());
      setApp(res.data);
      fillConnector(res.data.connector, catalog.connectors || []);
      setNotice("Connector saved.");
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy("");
    }
  }

  async function resample() {
    setBusy("Re-sampling logs…");
    setError("");
    setNotice("");
    setConfirmReset(false);
    try {
      const res = await api.sampleLogs(id, windowBody());
      const stored = res.data.sample || {
        lines: res.data.lines || [],
        line_count: res.data.line_count ?? (res.data.lines || []).length,
      };
      setSample(stored);
      setApp((prev) => (prev ? { ...prev, sample_count: stored.line_count || 0 } : prev));
      setNotice(`Stored ${stored.line_count || 0} log lines.`);
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy("");
    }
  }

  async function resetSample() {
    setBusy("Clearing sample logs…");
    setError("");
    setNotice("");
    try {
      const res = await api.resetSamples(id);
      setSample(res.data || emptySample(id));
      setApp((prev) => (prev ? { ...prev, sample_count: 0 } : prev));
      setConfirmReset(false);
      setNotice("Sample logs cleared.");
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy("");
    }
  }

  async function saveSyncOrigin() {
    setBusy("Saving sync start…");
    setError("");
    setNotice("");
    try {
      let from = "all";
      if (syncMode === "now") from = "now";
      if (syncMode === "at") from = syncFrom;
      const res = await api.saveSync(id, { from });
      const origin = res?.data?.from;
      if (origin) {
        setSyncMode("at");
        setSyncFrom(toDateTimeLocal(origin));
      } else if (syncMode !== "now") {
        setSyncMode("all");
        setSyncFrom("");
      }
      setNotice("Sync will start from the chosen time. The cursor was reset.");
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy("");
    }
  }

  async function regenerate() {
    setBusy("Regenerating parser. This can take a minute…");
    setError("");
    setNotice("");
    setResult(null);
    try {
      const res = await api.generateParser(id, { from: useNow ? "now" : from, limit: 500 });
      setResult(res.data);
      if (res.data.sample) {
        setSample(res.data.sample);
        setApp((prev) => {
          const next = res.data.application || prev;
          if (!next) return prev;
          return { ...next, sample_count: res.data.sample.line_count || 0 };
        });
      } else if (res.data.application) {
        setApp(res.data.application);
      }
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy("");
    }
  }

  const lines = sample.lines || [];
  const parserText = app?.active_parser_id
    ? typeof app.parser_success === "number"
      ? `Active parser · ${app.parser_success.toFixed(1)}% match`
      : "Active parser"
    : "No parser yet";

  return (
    <main className="page">
      <Link className="back" to="/">
        ← Applications
      </Link>
      {!app && !error && <p className="banner">Loading application…</p>}
      {error && <p className="banner error">{error}</p>}
      {app && (
        <>
          <p className="kicker">
            {app.type || "application"}
            {app.subtype ? ` / ${app.subtype}` : ""}
          </p>
          <h1>{app.name}</h1>
          <p className="mono dim">{app.id}</p>
          <dl className="summary">
            <div>
              <dt>Connector</dt>
              <dd>{app.connector_type || app.connector?.type || "—"}</dd>
            </div>
            <div>
              <dt>Sample</dt>
              <dd>{sample.line_count || 0} lines</dd>
            </div>
            <div>
              <dt>Parser</dt>
              <dd>{parserText}</dd>
            </div>
            <div>
              <dt>Metadata</dt>
              <dd>{metadataSchema?.fields?.length ? `${metadataSchema.fields.length} fields` : "Not set"}</dd>
            </div>
            <div>
              <dt>Extractor</dt>
              <dd>
                {extractor?.id
                  ? `${Object.keys(extractor.mapping || {}).length} fields${extractor.source ? ` · ${extractor.source}` : ""}`
                  : "Not set"}
              </dd>
            </div>
          </dl>
          {notice && <p className="banner ok">{notice}</p>}
          {busy && <p className="banner">{busy}</p>}
          <div className="split">
            <section className="panel">
              <h2>Connector</h2>
              <form className="stack" onSubmit={saveConnector}>
                <label>
                  Type
                  <select
                    value={connectorType}
                    onChange={(e) => {
                      setConnectorType(e.target.value);
                      setFields({});
                    }}
                  >
                    {(catalog.connectors || []).map((item) => (
                      <option key={item.id} value={item.id}>
                        {item.label}
                      </option>
                    ))}
                    {connectorType && !(catalog.connectors || []).some((item) => item.id === connectorType) && (
                      <option value={connectorType}>{connectorType}</option>
                    )}
                  </select>
                </label>
                <label>
                  Username
                  <input value={username} onChange={(e) => setUsername(e.target.value)} autoComplete="off" />
                </label>
                <label>
                  Password
                  <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="new-password" />
                </label>
                {hasPassword && <p className="hint">A password is saved. Leave this blank to keep it.</p>}
                <label>
                  API key
                  <input value={apiKey} onChange={(e) => setApiKey(e.target.value)} autoComplete="off" />
                </label>
                {hasAPIKey && <p className="hint">An API key is saved. Leave this blank to keep it.</p>}
                <label>
                  Log source
                  <input
                    value={logSource}
                    onChange={(e) => setLogSource(e.target.value)}
                    placeholder="path, topic, DSN, or URL"
                  />
                </label>
                {connector?.fields?.map((field) => (
                  <label key={field.name}>
                    {field.label}
                    <input
                      type={field.secret ? "password" : "text"}
                      value={fields[field.name] || ""}
                      onChange={(e) => setFields({ ...fields, [field.name]: e.target.value })}
                    />
                  </label>
                ))}
                <button className="btn primary" type="submit" disabled={!!busy}>
                  Save connector
                </button>
              </form>
            </section>
            <div className="stack">
              <section className="panel">
                <h2>Log sync</h2>
                <p className="dim">
                  Pipeline pulls from this origin on the first run (or after you save). It is not limited to now.
                </p>
                <label>
                  Start from
                  <select value={syncMode} onChange={(e) => setSyncMode(e.target.value)}>
                    <option value="all">All history</option>
                    <option value="at">Specific time</option>
                    <option value="now">Now</option>
                  </select>
                </label>
                {syncMode === "at" && (
                  <label>
                    Start time
                    <input type="datetime-local" value={syncFrom} onChange={(e) => setSyncFrom(e.target.value)} />
                  </label>
                )}
                <button className="btn primary" type="button" onClick={saveSyncOrigin} disabled={!!busy || (syncMode === "at" && !syncFrom)}>
                  Save sync start
                </button>
              </section>
              <section className="panel">
                <h2>Sample logs</h2>
                <label className="check">
                  <input type="checkbox" checked={useNow} onChange={(e) => setUseNow(e.target.checked)} />
                  Start from now (falls back to the file head if the window is empty)
                </label>
                {!useNow && (
                  <label>
                    Start time
                    <input type="datetime-local" value={from} onChange={(e) => setFrom(e.target.value)} />
                  </label>
                )}
                <div className="row">
                  <button className="btn primary" type="button" onClick={resample} disabled={!!busy}>
                    Re-sample logs
                  </button>
                  {confirmReset ? (
                    <>
                      <button className="btn danger" type="button" onClick={resetSample} disabled={!!busy}>
                        Confirm reset
                      </button>
                      <button className="btn" type="button" onClick={() => setConfirmReset(false)} disabled={!!busy}>
                        Cancel
                      </button>
                    </>
                  ) : (
                    <button
                      className="btn"
                      type="button"
                      onClick={() => setConfirmReset(true)}
                      disabled={!!busy || !(sample.line_count || lines.length)}
                    >
                      Reset sample
                    </button>
                  )}
                </div>
                {lines.length > 0 ? (
                  <pre className="logpane">{lines.slice(0, 40).join("\n")}</pre>
                ) : (
                  <p className="dim">No sample stored. Re-sample to pull lines from the connector.</p>
                )}
                {lines.length > 40 && <p className="hint">Showing 40 of {lines.length} lines.</p>}
              </section>
              <section className="panel">
                <h2>Parser</h2>
                <p className="dim">
                  Regeneration pulls a fresh sample from the connector, builds a new grammar, and replaces the active parser when the match rate clears 90%.
                </p>
                <button className="btn primary" type="button" onClick={regenerate} disabled={!!busy}>
                  Regenerate parser
                </button>
                {result && (
                  <p className={result.saved ? "banner ok" : "banner error"}>
                    {result.saved
                      ? `Parser saved. Match ${Number(result.parser_run?.success_percent ?? 0).toFixed(2)}% over ${result.parser_run?.total} lines.`
                      : `Not saved. Match ${Number(result.parser_run?.success_percent ?? 0).toFixed(2)}% — below the 90% bar.`}
                  </p>
                )}
                {result?.parser_run?.grammar && <pre className="logpane">{result.parser_run.grammar}</pre>}
              </section>
              <section className="panel stack">
                <h2>Metadata schema</h2>
                <p className="dim">
                  Identify important metadata fields from logs. Review the JSON, edit it if needed, and save to the metadata schema.
                </p>
                <MetadataFieldsEditor
                  appId={id}
                  initialSchema={metadataSchema}
                  sampleWindow={{ from: useNow ? "now" : from, limit: 100 }}
                  disabled={!!busy}
                  onSaved={(updatedApp, savedSchema) => {
                    if (updatedApp) setApp(updatedApp);
                    if (savedSchema) setMetadataSchema(savedSchema);
                  }}
                />
              </section>
              <section className="panel stack">
                <h2>Extractor</h2>
                <p className="dim">
                  Map parser captures onto the metadata schema. The generator tries first; if that fails, an LLM retries up to 5 times on sampled logs.
                </p>
                <ExtractorEditor
                  appId={id}
                  initialExtractor={extractor}
                  canGenerate={!!app?.active_parser_id && (metadataSchema?.fields || []).length > 0}
                  disabled={!!busy}
                  onSaved={(updatedApp, saved) => {
                    if (updatedApp) setApp(updatedApp);
                    if (saved) setExtractor(saved);
                  }}
                />
              </section>
            </div>
          </div>
        </>
      )}
    </main>
  );
}
