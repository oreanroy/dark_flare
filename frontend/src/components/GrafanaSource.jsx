import { useEffect, useState } from "react";
import { api } from "../api.js";

export default function GrafanaSource({ value, onChange, disabled }) {
  const [mode, setMode] = useState(value?.tokenId ? "existing" : "new");
  const [tokens, setTokens] = useState([]);
  const [name, setName] = useState("");
  const [mcpURL, setMcpURL] = useState(value?.mcpUrl || "");
  const [grafanaURL, setGrafanaURL] = useState(value?.grafanaUrl || "");
  const [token, setToken] = useState("");
  const [query, setQuery] = useState("");
  const [dashboards, setDashboards] = useState([]);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");

  useEffect(() => {
    let cancel = false;
    api
      .listGrafanaTokens()
      .then((res) => {
        if (!cancel) setTokens(res.data || []);
      })
      .catch((e) => {
        if (!cancel) setError(e.message);
      });
    return () => {
      cancel = true;
    };
  }, []);

  const selected = tokens.find((item) => item.id === value?.tokenId);

  function chooseToken(id) {
    const item = tokens.find((row) => row.id === id);
    onChange({
      tokenId: id,
      dashboardUid: "",
      dashboardTitle: "",
      mcpUrl: item?.mcp_url || "",
      grafanaUrl: item?.grafana_url || "",
    });
    setDashboards([]);
  }

  async function saveToken() {
    setBusy("Saving token…");
    setError("");
    try {
      const res = await api.createGrafanaToken({
        name,
        mcp_url: mcpURL,
        grafana_url: grafanaURL,
        token,
      });
      const saved = res.data;
      setTokens((rows) => [saved, ...rows.filter((row) => row.id !== saved.id)]);
      setToken("");
      setMode("existing");
      onChange({
        tokenId: saved.id,
        dashboardUid: "",
        dashboardTitle: "",
        mcpUrl: saved.mcp_url || mcpURL,
        grafanaUrl: saved.grafana_url || grafanaURL,
      });
      await loadDashboards(saved.id, query);
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy("");
    }
  }

  async function loadDashboards(tokenId = value?.tokenId, q = query) {
    if (!tokenId) {
      setError("Save a token or pick an existing one first.");
      return;
    }
    setBusy("Loading dashboards…");
    setError("");
    try {
      const res = await api.grafanaDashboards({ token_id: tokenId, query: q });
      setDashboards(res.data || []);
      if ((res.data || []).length === 0) {
        setError("No dashboards matched.");
      }
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy("");
    }
  }

  function chooseDashboard(uid) {
    const item = dashboards.find((row) => row.uid === uid);
    onChange({
      ...value,
      dashboardUid: uid,
      dashboardTitle: item?.title || uid,
    });
  }

  return (
    <div className="stack">
      <p className="hint">
        Tokens are encrypted at rest. Pick an existing token to onboard another dashboard without pasting it again.
      </p>
      <div className="seg" role="group" aria-label="Grafana token">
        <button
          className={mode === "new" ? "btn primary" : "btn"}
          type="button"
          disabled={disabled || !!busy}
          onClick={() => setMode("new")}
        >
          New token
        </button>
        <button
          className={mode === "existing" ? "btn primary" : "btn"}
          type="button"
          disabled={disabled || !!busy}
          onClick={() => setMode("existing")}
        >
          Existing token
        </button>
      </div>
      {mode === "new" ? (
        <>
          <label>
            Token name
            <input value={name} onChange={(e) => setName(e.target.value)} placeholder="prod grafana" disabled={disabled || !!busy} />
          </label>
          <label>
            MCP URL
            <input
              value={mcpURL}
              onChange={(e) => setMcpURL(e.target.value)}
              placeholder="http://mcp-grafana:8000/mcp"
              disabled={disabled || !!busy}
            />
          </label>
          <label>
            Grafana URL
            <input
              value={grafanaURL}
              onChange={(e) => setGrafanaURL(e.target.value)}
              placeholder="https://grafana.example"
              disabled={disabled || !!busy}
            />
          </label>
          <label>
            Service account token
            <input
              type="password"
              value={token}
              onChange={(e) => setToken(e.target.value)}
              autoComplete="off"
              disabled={disabled || !!busy}
            />
          </label>
          <button className="btn" type="button" disabled={disabled || !!busy || !name || !mcpURL || !token} onClick={saveToken}>
            Save token and load dashboards
          </button>
        </>
      ) : (
        <>
          <label>
            Saved token
            <select value={value?.tokenId || ""} onChange={(e) => chooseToken(e.target.value)} disabled={disabled || !!busy}>
              <option value="">Select a token</option>
              {tokens.map((item) => (
                <option key={item.id} value={item.id}>
                  {item.name}
                  {item.grafana_url ? ` · ${item.grafana_url}` : ""}
                </option>
              ))}
            </select>
          </label>
          {value?.tokenId && !selected && <p className="hint">This connector points at a token that is no longer saved.</p>}
        </>
      )}
      {mode === "existing" && (
        <>
          <label>
            Filter dashboards
            <input value={query} onChange={(e) => setQuery(e.target.value)} placeholder="edge" disabled={disabled || !!busy} />
          </label>
          <button className="btn" type="button" disabled={disabled || !!busy || !value?.tokenId} onClick={() => loadDashboards()}>
            Load dashboards
          </button>
        </>
      )}
      <label>
        Dashboard log source
        <select
          value={value?.dashboardUid || ""}
          onChange={(e) => chooseDashboard(e.target.value)}
          disabled={disabled || !!busy || dashboards.length === 0}
        >
          <option value="">Load dashboards, then choose one</option>
          {value?.dashboardUid && !dashboards.some((row) => row.uid === value.dashboardUid) && (
            <option value={value.dashboardUid}>{value.dashboardTitle || value.dashboardUid}</option>
          )}
          {dashboards.map((item) => (
            <option key={item.uid} value={item.uid}>
              {item.folder ? `${item.folder} / ` : ""}
              {item.title}
            </option>
          ))}
        </select>
      </label>
      <p className="hint">Loki panels on the dashboard are pulled as log lines.</p>
      {error && <p className="banner error">{error}</p>}
      {busy && <p className="banner">{busy}</p>}
    </div>
  );
}
