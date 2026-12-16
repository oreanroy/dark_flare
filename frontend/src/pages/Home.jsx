import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { api } from "../api.js";

function parserLabel(app) {
  if (!app.active_parser_id) return "No parser";
  if (typeof app.parser_success === "number") return `${app.parser_success.toFixed(0)}% match`;
  return "Parser ready";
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
        <h1>Applications</h1>
        <p className="lede">
          Each application is a log source with a parser. Open one to investigate a time window.
        </p>
        <Link className="btn primary" to="/applications/new">
          Add application
        </Link>
      </section>
      {error && <p className="banner error">{error}</p>}
      <section>
        {loaded && apps.length === 0 && !error && (
          <article className="card">
            <h2>No applications yet</h2>
            <p>Add one, connect a log source, and generate a parser before you investigate.</p>
          </article>
        )}
        {apps.length > 0 && (
          <ul className="app-list">
            {apps.map((app) => (
              <li key={app.id} className="app-row">
                <div>
                  <h3>
                    <Link className="app-name" to={`/applications/${app.id}`}>
                      {app.name}
                    </Link>
                  </h3>
                  <p className="dim">
                    {app.type || "untyped"}
                    {app.subtype ? ` / ${app.subtype}` : ""}
                  </p>
                </div>
                <p className="stat">
                  <b>Source</b>
                  {app.connector_type || app.connector?.type || "—"}
                </p>
                <p className="stat">
                  <b>Sample</b>
                  {app.sample_count || 0} lines
                </p>
                <p className={app.active_parser_id ? "pill on" : "pill"}>{parserLabel(app)}</p>
                <div className="app-actions">
                  <Link className="btn" to={`/applications/${app.id}`}>
                    Setup
                  </Link>
                  <Link className="btn primary" to={`/applications/${app.id}/detection`}>
                    Detection
                  </Link>
                </div>
              </li>
            ))}
          </ul>
        )}
      </section>
    </main>
  );
}
