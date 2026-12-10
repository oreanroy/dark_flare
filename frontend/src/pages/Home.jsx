import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { api } from "../api.js";

export default function Home() {
  const [apps, setApps] = useState([]);
  const [error, setError] = useState("");

  useEffect(() => {
    api
      .listApplications()
      .then((res) => setApps(res.data || []))
      .catch((e) => setError(e.message));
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
      <section className="grid">
        {apps.length === 0 && !error && (
          <article className="card empty">
            <h2>No applications yet</h2>
            <p>Connect a log source, sample it, then generate a parser.</p>
          </article>
        )}
        {apps.map((app) => (
          <article className="card" key={app.id}>
            <p className="mono dim">{app.id.slice(0, 8)}</p>
            <h2>{app.name}</h2>
            <p className="meta">
              <span>{app.type}</span>
              {app.subtype && <span> / {app.subtype}</span>}
            </p>
            <dl>
              <div>
                <dt>Connector</dt>
                <dd>{app.connector_type || app.connector?.type || "—"}</dd>
              </div>
              <div>
                <dt>Parser</dt>
                <dd>{app.active_parser_id ? "active" : "none"}</dd>
              </div>
            </dl>
          </article>
        ))}
      </section>
    </main>
  );
}
