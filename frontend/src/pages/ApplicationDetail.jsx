import { useEffect, useMemo, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { api } from "../api.js";
import MetadataFieldsEditor from "../components/MetadataFieldsEditor.jsx";
import ExtractorEditor from "../components/ExtractorEditor.jsx";
import LogSyncPanel from "../components/LogSyncPanel.jsx";
import GrafanaSource from "../components/GrafanaSource.jsx";
import { StartFrom, fromInstant } from "../components/WhenField.jsx";

const SECTIONS = [
  ["sync", "Sync"],
  ["source", "Source"],
  ["sample", "Sample"],
  ["parser", "Parser"],
  ["fields", "Fields"],
  ["extractor", "Extractor"],
];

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
  const [grafana, setGrafana] = useState({
    tokenId: "",
    dashboardUid: "",
    dashboardTitle: "",
    mcpUrl: "",
    grafanaUrl: "",
  });
  const [hasPassword, setHasPassword] = useState(false);
  const [hasAPIKey, setHasAPIKey] = useState(false);
  const [startMode, setStartMode] = useState("now");
  const [startDate, setStartDate] = useState("");
  const [startTime, setStartTime] = useState("");
  const [section, setSection] = useState("sync");
  const [result, setResult] = useState(null);
  const [metadataSchema, setMetadataSchema] = useState(null);
  const [extractor, setExtractor] = useState(null);
  const [confirmReset, setConfirmReset] = useState(false);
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
    ])
      .then(([appRes, catalogRes, sampleRes, metaRes, extractorRes]) => {
        if (cancel) return;
        const application = appRes.data;
        const connectors = catalogRes.connectors || [];
        setCatalog(catalogRes);
        setApp(application);
        setSection(application.active_parser_id ? "sync" : "source");
        setSample(sampleRes.data || emptySample(id));
        setMetadataSchema(metaRes.data || null);
        setExtractor(extractorRes.data || null);
        fillConnector(application.connector, connectors);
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
    setGrafana({
      tokenId: cfg.token_id || "",
      dashboardUid: cfg.dashboard_uid || current?.log_source || "",
      dashboardTitle: cfg.dashboard_title || "",
      panelId: cfg.panel_id != null && cfg.panel_id !== "" ? String(cfg.panel_id) : "",
      panelTitle: cfg.panel_title || "",
      panelUrl: cfg.panel_url || "",
      mcpUrl: cfg.mcp_url || "",
      grafanaUrl: cfg.grafana_url || "",
    });
    setHasPassword(!!current?.has_password);
    setHasAPIKey(!!current?.has_api_key);
  }

  function connectorPayload() {
    if (connectorType === "grafana_mcp") {
      const body = {
        type: "grafana_mcp",
        log_source: grafana.dashboardUid,
        token_id: grafana.tokenId,
        dashboard_uid: grafana.dashboardUid,
        dashboard_title: grafana.dashboardTitle,
        panel_id: grafana.panelId || "",
        panel_title: grafana.panelTitle || "",
        panel_url: grafana.panelUrl || "",
        mcp_url: grafana.mcpUrl,
        grafana_url: grafana.grafanaUrl,
      };
      if (grafana.token) body.token = grafana.token;
      return body;
    }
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
    return { from: fromInstant(startMode, startDate, startTime), limit: 80 };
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

  async function regenerate() {
    setBusy("Regenerating parser. This can take a minute…");
    setError("");
    setNotice("");
    setResult(null);
    try {
      const res = await api.generateParser(id, { from: windowBody().from, limit: 500 });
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
      ? `Active, ${app.parser_success.toFixed(1)}% match`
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
          <div className="page-head">
            <div>
              <h1>{app.name}</h1>
              <p className="dim">
                {(app.type || "application") + (app.subtype ? ` / ${app.subtype}` : "")}
              </p>
            </div>
            <Link className="btn primary" to={`/applications/${id}/detection`}>
              Open detection
            </Link>
          </div>
          {notice && <p className="banner ok">{notice}</p>}
          {busy && <p className="banner">{busy}</p>}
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
                  ? `${Object.keys(extractor.mapping || {}).length} fields${extractor.source ? `, ${extractor.source}` : ""}`
                  : "Not set"}
              </dd>
            </div>
          </dl>
          <nav className="tabs" aria-label="Application">
            {SECTIONS.map(([key, label]) => (
              <button key={key} type="button" className={section === key ? "on" : ""} onClick={() => setSection(key)}>
                {label}
              </button>
            ))}
          </nav>
          {section === "sync" && (
            <LogSyncPanel appId={id} disabled={!!busy} onNotice={setNotice} onError={setError} />
          )}
          {section === "source" && (
            <section className="panel">
              <h2>Source</h2>
              <form className="stack" onSubmit={saveConnector}>
                <label>
                  Type
                  <select
                    value={connectorType}
                    onChange={(e) => {
                      setConnectorType(e.target.value);
                      setFields({});
                      setGrafana({ tokenId: "", dashboardUid: "", dashboardTitle: "", mcpUrl: "", grafanaUrl: "" });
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
                {connectorType === "grafana_mcp" ? (
                  <GrafanaSource value={grafana} onChange={setGrafana} disabled={!!busy} />
                ) : (
                  <>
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
                  </>
                )}
                {connectorType !== "grafana_mcp" && connector?.fields?.map((field) => (
                  <label key={field.name}>
                    {field.label}
                    <input
                      type={field.secret ? "password" : "text"}
                      value={fields[field.name] || ""}
                      onChange={(e) => setFields({ ...fields, [field.name]: e.target.value })}
                    />
                  </label>
                ))}
                <button
                  className="btn primary"
                  type="submit"
                  disabled={!!busy || (connectorType === "grafana_mcp" && !grafana.dashboardUid)}
                >
                  Save connector
                </button>
              </form>
            </section>
          )}
          {section === "sample" && (
              <section className="panel stack">
                <h2>Sample</h2>
                <StartFrom
                  mode={startMode}
                  onMode={setStartMode}
                  date={startDate}
                  time={startTime}
                  onWhen={(date, time) => {
                    setStartDate(date);
                    setStartTime(time);
                  }}
                  disabled={!!busy}
                />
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
          )}
          {section === "parser" && (
              <section className="panel stack">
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
          )}
          {section === "fields" && (
              <section className="panel stack">
                <h2>Fields</h2>
                <p className="dim">
                  Identify important metadata fields from logs. Review the JSON, edit it if needed, and save to the metadata schema.
                </p>
                <MetadataFieldsEditor
                  appId={id}
                  initialSchema={metadataSchema}
                  sampleWindow={{ from: windowBody().from, limit: 100 }}
                  disabled={!!busy}
                  onSaved={(updatedApp, savedSchema) => {
                    if (updatedApp) setApp(updatedApp);
                    if (savedSchema) setMetadataSchema(savedSchema);
                  }}
                />
              </section>
          )}
          {section === "extractor" && (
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
          )}
        </>
      )}
    </main>
  );
}
