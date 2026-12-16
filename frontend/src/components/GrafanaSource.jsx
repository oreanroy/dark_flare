import { useEffect, useState } from "react";
import { api } from "../api.js";

export default function GrafanaSource({ value, onChange, disabled }) {
  const [tokens, setTokens] = useState([]);
  const [mcpURL, setMcpURL] = useState(value?.mcpUrl || "");
  const [grafanaURL, setGrafanaURL] = useState(value?.grafanaUrl || "");
  const [token, setToken] = useState(value?.token || "");
  const [query, setQuery] = useState("");
  const [panelURL, setPanelURL] = useState(value?.panelUrl || "");
  const [dashboards, setDashboards] = useState([]);
  const [panels, setPanels] = useState([]);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");

  useEffect(() => {
    setMcpURL(value?.mcpUrl || "");
    setGrafanaURL(value?.grafanaUrl || "");
    setPanelURL(value?.panelUrl || "");
  }, [value?.mcpUrl, value?.grafanaUrl, value?.panelUrl]);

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

  function publish(next) {
    onChange({
      tokenId: next.tokenId ?? value?.tokenId ?? "",
      dashboardUid: next.dashboardUid ?? value?.dashboardUid ?? "",
      dashboardTitle: next.dashboardTitle ?? value?.dashboardTitle ?? "",
      panelId: next.panelId ?? value?.panelId ?? "",
      panelTitle: next.panelTitle ?? value?.panelTitle ?? "",
      panelUrl: next.panelUrl ?? panelURL,
      mcpUrl: next.mcpUrl ?? mcpURL,
      grafanaUrl: next.grafanaUrl ?? grafanaURL,
      token: next.token ?? token,
    });
  }

  function chooseToken(id) {
    const item = tokens.find((row) => row.id === id);
    const nextURL = item?.mcp_url || "";
    const nextGrafana = item?.grafana_url || "";
    setMcpURL(nextURL);
    setGrafanaURL(nextGrafana);
    setToken("");
    setDashboards([]);
    setPanels([]);
    publish({
      tokenId: id,
      dashboardUid: "",
      dashboardTitle: "",
      panelId: "",
      panelTitle: "",
      panelUrl: "",
      mcpUrl: nextURL,
      grafanaUrl: nextGrafana,
      token: "",
    });
  }

  async function loadDashboards() {
    if (!mcpURL && !value?.tokenId) {
      setError("Enter an MCP URL first.");
      return;
    }
    setBusy("Loading dashboards…");
    setError("");
    try {
      const res = await api.grafanaDashboards({
        token_id: token ? "" : value?.tokenId || "",
        mcp_url: mcpURL,
        grafana_url: grafanaURL,
        token,
        query,
      });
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

  async function loadPanels(uid) {
    const dashboardUid = uid || value?.dashboardUid;
    if (!dashboardUid) {
      setError("Choose a dashboard first.");
      return;
    }
    setBusy("Loading panels…");
    setError("");
    try {
      const res = await api.grafanaPanels({
        token_id: token ? "" : value?.tokenId || "",
        mcp_url: mcpURL,
        grafana_url: grafanaURL,
        token,
        dashboard_uid: dashboardUid,
      });
      setPanels(res.data || []);
      if ((res.data || []).length === 0) {
        setError("This dashboard has no log panels.");
      }
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy("");
    }
  }

  function chooseDashboard(uid) {
    const item = dashboards.find((row) => row.uid === uid);
    setPanels([]);
    publish({
      dashboardUid: uid,
      dashboardTitle: item?.title || uid,
      panelId: "",
      panelTitle: "",
      panelUrl: "",
    });
    if (uid) loadPanels(uid);
  }

  function choosePanel(id) {
    const item = panels.find((row) => String(row.id) === id);
    publish({
      panelId: id,
      panelTitle: item?.title || "",
      panelUrl: "",
    });
  }

  function applyPanelURL(raw) {
    setPanelURL(raw);
    const parsed = parsePanelURL(raw);
    if (!raw.trim()) {
      publish({ panelUrl: "" });
      setError("");
      return;
    }
    const ready = /\/d(?:-solo)?\/[^/?#\s]+/.test(raw) && /(?:viewPanel|editPanel|panelId)=/.test(raw);
    if (!ready) {
      publish({ panelUrl: raw.trim() });
      setError("");
      return;
    }
    if (parsed.error) {
      publish({ panelUrl: raw });
      setError(parsed.error);
      return;
    }
    if (!grafanaURL && parsed.grafanaUrl) setGrafanaURL(parsed.grafanaUrl);
    setPanels([]);
    publish({
      panelUrl: raw.trim(),
      dashboardUid: parsed.dashboardUid,
      dashboardTitle: parsed.title || parsed.dashboardUid,
      panelId: parsed.panelId,
      panelTitle: parsed.title || `Panel ${parsed.panelId}`,
      grafanaUrl: grafanaURL || parsed.grafanaUrl,
    });
    setError("");
  }

  return (
    <div className="stack">
      <p className="hint">
        The MCP URL is enough when that server already has Grafana credentials. A service account token is optional and is encrypted if you save one.
      </p>
      {tokens.length > 0 && (
        <label>
          Saved connection
          <select value={value?.tokenId || ""} onChange={(e) => chooseToken(e.target.value)} disabled={disabled || !!busy}>
            <option value="">None</option>
            {tokens.map((item) => (
              <option key={item.id} value={item.id}>
                {item.name}
                {item.mcp_url ? ` · ${item.mcp_url}` : ""}
              </option>
            ))}
          </select>
        </label>
      )}
      <label>
        MCP URL
        <input
          value={mcpURL}
          onChange={(e) => {
            const next = e.target.value;
            setMcpURL(next);
            publish({ mcpUrl: next, tokenId: "", token });
          }}
          placeholder="http://mcp-grafana:8000/mcp"
          disabled={disabled || !!busy}
        />
      </label>
      <label>
        Grafana URL
        <input
          value={grafanaURL}
          onChange={(e) => {
            const next = e.target.value;
            setGrafanaURL(next);
            publish({ grafanaUrl: next });
          }}
          placeholder="https://grafana.example"
          disabled={disabled || !!busy}
        />
      </label>
      <label>
        Service account token
        <input
          type="password"
          value={token}
          onChange={(e) => {
            const next = e.target.value;
            setToken(next);
            publish({ token: next, tokenId: next ? "" : value?.tokenId || "" });
          }}
          autoComplete="off"
          disabled={disabled || !!busy}
        />
      </label>
      <label>
        Panel URL
        <input
          value={panelURL}
          onChange={(e) => applyPanelURL(e.target.value)}
          placeholder="https://grafana.example/d/edge/nginx?viewPanel=4"
          disabled={disabled || !!busy}
        />
      </label>
      <label>
        Filter dashboards
        <input value={query} onChange={(e) => setQuery(e.target.value)} placeholder="edge" disabled={disabled || !!busy} />
      </label>
      <button className="btn" type="button" disabled={disabled || !!busy || !mcpURL} onClick={loadDashboards}>
        Load dashboards
      </button>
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
      <button className="btn" type="button" disabled={disabled || !!busy || !value?.dashboardUid} onClick={() => loadPanels(value.dashboardUid)}>
        Load panels
      </button>
      <label>
        Panel log source
        <select
          value={value?.panelId || ""}
          onChange={(e) => choosePanel(e.target.value)}
          disabled={disabled || !!busy || (panels.length === 0 && !value?.panelId)}
        >
          <option value="">All log panels</option>
          {value?.panelId && !panels.some((row) => String(row.id) === String(value.panelId)) && (
            <option value={value.panelId}>{value.panelTitle || `Panel ${value.panelId}`}</option>
          )}
          {panels.map((item) => (
            <option key={item.id} value={String(item.id)}>
              {item.title}
              {item.query ? ` · ${item.query.length > 60 ? `${item.query.slice(0, 60)}…` : item.query}` : ""}
            </option>
          ))}
        </select>
      </label>
      <p className="hint">
        Paste a Grafana panel link, or leave this on all log panels and pick one. A panel can read Loki or ClickHouse.
      </p>
      {error && <p className="banner error">{error}</p>}
      {busy && <p className="banner">{busy}</p>}
    </div>
  );
}

function parsePanelURL(raw) {
  const text = raw.trim();
  if (!text) return {};
  let url;
  try {
    url = new URL(text.includes("://") ? text : `https://${text}`);
  } catch {
    return { error: "Panel URL must be an http(s) Grafana link." };
  }
  if (url.protocol !== "http:" && url.protocol !== "https:") {
    return { error: "Panel URL must be an http(s) Grafana link." };
  }
  const parts = url.pathname.split("/").filter(Boolean);
  const marker = parts.findIndex((part) => part === "d" || part === "d-solo");
  const dashboardUid = marker >= 0 ? decodeURIComponent(parts[marker + 1] || "") : "";
  if (!dashboardUid) {
    return { error: "Panel URL needs a dashboard path like /d/<uid>." };
  }
  let panelId = url.searchParams.get("viewPanel") || url.searchParams.get("editPanel") || url.searchParams.get("panelId") || "";
  if (panelId.toLowerCase().startsWith("panel-")) panelId = panelId.slice("panel-".length);
  if (!/^[1-9]\d*$/.test(panelId)) {
    return { error: "Panel URL needs viewPanel or panelId." };
  }
  const slug = marker >= 0 ? parts[marker + 2] || "" : "";
  const title = slug ? decodeURIComponent(slug).replace(/-/g, " ").trim() : "";
  return { dashboardUid, panelId, grafanaUrl: url.origin, title };
}
