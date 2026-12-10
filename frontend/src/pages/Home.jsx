import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { api } from "../api.js";

function parserLabel(app) {
  if (!app.active_parser_id) return "none";
  if (typeof app.parser_success === "number") return `active · ${app.parser_success.toFixed(1)}%`;
  return "active";
}

export default function Home() {
  const [apps, setApps] = useState([]);
  const [error, setError] = useState("");
  const [loaded, setLoaded] = useState(false);

  useEffect(() => {
    api
      .listApplications()
      .then((res) => setApps(res.data || []))
      .catch((e) => setError(e.message))
      .finally(() => setLoaded(true));
  }, []);

  return (
    <main className="page">
      <section className="hero">
        <p className="kicker">SOC control plane</p>
        <h1>Watch the wire. Keep only the metadata.</h1>
        <p className="lede">
          Dark Flare sits on your existing log streams, infers a grammar, and stores
          parsers — not raw traffic.
        </p>
        <Link className="btn primary" to="/applications/new">
          Add application
        </Link>
      </section>
      {error && <p className="banner error">{error}</p>}
      <section>
        <div className="section-head">
          <h2>Configured applications</h2>
          <p className="dim mono">{loaded ? `${apps.length} onboarded` : "loading"}</p>
        </div>
        {loaded && apps.length === 0 && !error && (
          <article className="card empty">
            <h2>No applications yet</h2>
            <p>Connect a log source, sample it, then generate a parser.</p>
          </article>
        )}
        {apps.length > 0 && (
          <ul className="app-list">
            {apps.map((app) => (
              <li key={app.id}>
                <Link className="app-row" to={`/applications/${app.id}`}>
                  <div>
                    <p className="mono dim">{app.id.slice(0, 8)}</p>
                    <h3>{app.name}</h3>
                    <p className="meta">
                      <span>{app.type || "untyped"}</span>
                      {app.subtype && <span> / {app.subtype}</span>}
                    </p>
                  </div>
                  <p className="stat">
                    <b>Connector</b>
                    {app.connector_type || app.connector?.type || "—"}
                    <span className="dim"> {app.log_source || app.connector?.log_source || ""}</span>
                  </p>
                  <p className="stat">
                    <b>Sample</b>
                    {app.sample_count || 0} lines
                  </p>
                  <p className={app.active_parser_id ? "pill on" : "pill"}>{parserLabel(app)}</p>
                </Link>
              </li>
            ))}
          </ul>
        )}
      </section>
    </main>
  );
}
