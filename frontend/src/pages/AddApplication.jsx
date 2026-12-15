import { useEffect, useMemo, useState } from "react";
import { useNavigate } from "react-router-dom";
import { api } from "../api.js";
import MetadataFieldsEditor from "../components/MetadataFieldsEditor.jsx";
import ExtractorEditor from "../components/ExtractorEditor.jsx";
import GrafanaSource from "../components/GrafanaSource.jsx";

const STEPS = ["Identity", "Connector", "Sample", "Parser"];

export default function AddApplication() {
  const navigate = useNavigate();
  const [catalog, setCatalog] = useState({ application_types: [], connectors: [] });
  const [step, setStep] = useState(0);
  const [name, setName] = useState("");
  const [type, setType] = useState("web_server");
  const [subtype, setSubtype] = useState("nginx");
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
  const [from, setFrom] = useState("");
  const [useNow, setUseNow] = useState(true);
  const [app, setApp] = useState(null);
  const [sample, setSample] = useState([]);
  const [result, setResult] = useState(null);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [metadataSaved, setMetadataSaved] = useState(false);

  useEffect(() => {
    api.catalog().then(setCatalog).catch((e) => setError(e.message));
  }, []);

  const subtypes = useMemo(() => {
    const t = catalog.application_types.find((x) => x.id === type);
    return t?.subtypes || [];
  }, [catalog, type]);

  const connector = useMemo(
    () => catalog.connectors.find((x) => x.id === connectorType),
    [catalog, connectorType]
  );

  function connectorPayload() {
    if (connectorType === "grafana_mcp") {
      return {
        type: "grafana_mcp",
        log_source: grafana.dashboardUid,
        token_id: grafana.tokenId,
        dashboard_uid: grafana.dashboardUid,
        dashboard_title: grafana.dashboardTitle,
        mcp_url: grafana.mcpUrl,
        grafana_url: grafana.grafanaUrl,
      };
    }
    const extra = { ...fields };
    if (connectorType === "file" && logSource && !extra.path) extra.path = logSource;
    return {
      type: connectorType,
      username,
      password,
      api_key: apiKey,
      log_source: logSource,
      ...extra,
    };
  }

  async function saveApplication() {
    setBusy("Saving application…");
    setError("");
    try {
      const res = await api.createApplication({
        name,
        type,
        subtype,
        connector: connectorPayload(),
      });
      setApp(res.data);
      setStep(2);
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy("");
    }
  }

  async function testConnection() {
    if (!app) return;
    setBusy("Pulling sample logs…");
    setError("");
    try {
      const res = await api.sampleLogs(app.id, {
        from: useNow ? "now" : from,
        limit: 40,
      });
      setSample(res.data.lines || []);
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy("");
    }
  }

  async function runParser() {
    if (!app) return;
    setBusy("Generating parser. This can take a minute…");
    setError("");
    try {
      const res = await api.generateParser(app.id, {
        from: useNow ? "now" : from,
        limit: 200,
      });
      setResult(res.data);
      if (res.data?.application) {
        setApp(res.data.application);
      }
      setStep(3);
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy("");
    }
  }

  return (
    <main className="page narrow">
      <p className="kicker">Onboard</p>
      <h1>Add application</h1>
      <ol className="steps">
        {STEPS.map((label, i) => (
          <li key={label} className={i === step ? "on" : i < step ? "done" : ""}>
            {label}
          </li>
        ))}
      </ol>
      {error && <p className="banner error">{error}</p>}
      {busy && <p className="banner">{busy}</p>}

      {step === 0 && (
        <form
          className="stack"
          onSubmit={(e) => {
            e.preventDefault();
            setStep(1);
          }}
        >
          <label>
            Name
            <input value={name} onChange={(e) => setName(e.target.value)} required placeholder="edge-nginx" />
          </label>
          <label>
            Application type
            <select
              value={type}
              onChange={(e) => {
                setType(e.target.value);
                const next = catalog.application_types.find((x) => x.id === e.target.value);
                setSubtype(next?.subtypes?.[0] || "");
              }}
            >
              {catalog.application_types.map((t) => (
                <option key={t.id} value={t.id}>
                  {t.label}
                </option>
              ))}
            </select>
          </label>
          <label>
            Subtype
            <select value={subtype} onChange={(e) => setSubtype(e.target.value)}>
              {subtypes.map((s) => (
                <option key={s} value={s}>
                  {s}
                </option>
              ))}
            </select>
          </label>
          <button className="btn primary" type="submit" disabled={!name}>
            Continue
          </button>
        </form>
      )}

      {step === 1 && (
        <form
          className="stack"
          onSubmit={(e) => {
            e.preventDefault();
            saveApplication();
          }}
        >
          <label>
            Connector
            <select
              value={connectorType}
              onChange={(e) => {
                setConnectorType(e.target.value);
                setFields({});
                setGrafana({ tokenId: "", dashboardUid: "", dashboardTitle: "", mcpUrl: "", grafanaUrl: "" });
              }}
            >
              {catalog.connectors.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.label}
                </option>
              ))}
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
            <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} />
          </label>
          <label>
            API key
            <input value={apiKey} onChange={(e) => setApiKey(e.target.value)} />
          </label>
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
          {connectorType !== "grafana_mcp" && connector?.fields?.map((f) => (
            <label key={f.name}>
              {f.label}
              <input
                type={f.secret ? "password" : "text"}
                value={fields[f.name] || ""}
                onChange={(e) => setFields({ ...fields, [f.name]: e.target.value })}
              />
            </label>
          ))}
          <div className="row">
            <button className="btn" type="button" onClick={() => setStep(0)}>
              Back
            </button>
            <button
              className="btn primary"
              type="submit"
              disabled={!!busy || (connectorType === "grafana_mcp" && !grafana.dashboardUid)}
            >
              Save and sample
            </button>
          </div>
        </form>
      )}

      {step === 2 && (
        <div className="stack">
          <label className="check">
            <input type="checkbox" checked={useNow} onChange={(e) => setUseNow(e.target.checked)} />
            Start from now (falls back to file head if the window is empty)
          </label>
          {!useNow && (
            <label>
              Start time
              <input type="datetime-local" value={from} onChange={(e) => setFrom(e.target.value)} />
            </label>
          )}
          <div className="row">
            <button className="btn" type="button" onClick={() => setStep(1)}>
              Back
            </button>
            <button className="btn" type="button" onClick={testConnection} disabled={!!busy}>
              Test connection
            </button>
            <button className="btn primary" type="button" onClick={runParser} disabled={!!busy}>
              Generate parser
            </button>
          </div>
          {sample.length > 0 && (
            <pre className="logpane">{sample.slice(0, 20).join("\n")}</pre>
          )}
        </div>
      )}

      {step === 3 && result && (
        <div className="stack">
          <p className={result.saved ? "banner ok" : "banner error"}>
            {result.saved
              ? `Parser saved. Match ${result.parser_run?.success_percent?.toFixed?.(2) ?? result.parser_run?.success_percent}% over ${result.parser_run?.total} lines.`
              : `Not saved. Match ${result.parser_run?.success_percent}% — below the 90% bar.`}
          </p>
          <pre className="logpane">{result.parser_run?.grammar}</pre>
          <section className="panel stack">
            <h2>Important metadata fields</h2>
            <p className="dim">
              Identify security-relevant metadata fields from the sampled logs. Review the JSON, edit it if needed, and save to the metadata schema.
            </p>
            <MetadataFieldsEditor
              appId={app?.id}
              sampleWindow={{ from: useNow ? "now" : from, limit: 100 }}
              disabled={!!busy}
              onSaved={(updatedApp) => {
                if (updatedApp) setApp(updatedApp);
                setMetadataSaved(true);
              }}
            />
          </section>
          {metadataSaved && (
            <section className="panel stack">
              <h2>Extractor</h2>
              <p className="dim">
                Generate an extractor from the parser and metadata fields, test it on the sample, then save it.
              </p>
              <ExtractorEditor
                appId={app?.id}
                canGenerate={!!result?.saved && metadataSaved}
                disabled={!!busy}
                onSaved={(updatedApp) => {
                  if (updatedApp) setApp(updatedApp);
                }}
              />
            </section>
          )}
          <div className="row">
            {app?.id && (
              <button className="btn" type="button" onClick={() => navigate(`/applications/${app.id}`)}>
                Open application
              </button>
            )}
            <button className="btn primary" type="button" onClick={() => navigate("/")}>
              Back to bench
            </button>
          </div>
        </div>
      )}
    </main>
  );
}
