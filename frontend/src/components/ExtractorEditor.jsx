import { useEffect, useMemo, useState } from "react";
import { api } from "../api.js";

function mappingToJson(mapping) {
  return JSON.stringify(mapping && Object.keys(mapping).length ? mapping : {}, null, 2);
}

function parseMapping(text) {
  const parsed = JSON.parse(text);
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
    throw new SyntaxError("JSON must be an object of metadata_field: parser_capture");
  }
  const out = {};
  for (const [key, value] of Object.entries(parsed)) {
    const field = String(key).trim();
    const cap = String(value ?? "").trim();
    if (!field || !cap) continue;
    out[field] = cap;
  }
  return out;
}

function metadataRows(records) {
  return (records || []).map((row) => row?.metadata || row || {});
}

export default function ExtractorEditor({
  appId,
  initialExtractor = null,
  canGenerate = false,
  disabled = false,
  onSaved = null,
}) {
  const [jsonText, setJsonText] = useState("{}");
  const [code, setCode] = useState("");
  const [source, setSource] = useState("");
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [run, setRun] = useState(null);
  const [records, setRecords] = useState([]);
  const [preview, setPreview] = useState(null);

  useEffect(() => {
    setJsonText(mappingToJson(initialExtractor?.mapping));
    setCode(initialExtractor?.extractor_code || "");
    setSource(initialExtractor?.source || "");
    setError("");
    const mapping = initialExtractor?.mapping || {};
    if (appId && Object.keys(mapping).length > 0) {
      loadPreview(null);
    } else {
      setRecords([]);
      setPreview(null);
    }
  }, [appId, initialExtractor]);

  const parseState = useMemo(() => {
    try {
      return { mapping: parseMapping(jsonText), parseError: "" };
    } catch (e) {
      return { mapping: {}, parseError: e.message || "Invalid JSON" };
    }
  }, [jsonText]);

  const isDisabled = disabled || !!busy;
  const mappedCount = Object.keys(parseState.mapping).length;
  const rows = useMemo(() => metadataRows(records), [records]);
  const columns = useMemo(() => {
    const keys = Object.keys(parseState.mapping);
    if (keys.length) return keys;
    const seen = new Set();
    const out = [];
    for (const row of rows) {
      for (const key of Object.keys(row)) {
        if (seen.has(key)) continue;
        seen.add(key);
        out.push(key);
      }
    }
    return out;
  }, [parseState.mapping, rows]);

  function applyPreview(data) {
    setRecords(data?.records || []);
    setPreview(data?.preview || null);
  }

  async function loadPreview(mapping) {
    if (!appId) return;
    try {
      const res = mapping
        ? await api.previewExtractor(appId, { mapping, limit: 25 })
        : await api.previewExtractor(appId);
      applyPreview(res.data);
    } catch (e) {
      setRecords([]);
      setPreview(null);
      setError((prev) => prev || e.message);
    }
  }

  async function generate() {
    if (!appId) return;
    setBusy("Generating extractor…");
    setError("");
    setNotice("");
    try {
      const res = await api.generateExtractor(appId);
      const generated = res.data?.extractor_run || {};
      const mapping = generated.mapping || res.data?.extractor?.mapping || {};
      setJsonText(mappingToJson(mapping));
      setCode(generated.code || res.data?.extractor?.extractor_code || "");
      setSource(generated.source || res.data?.extractor?.source || "");
      setRun(generated);
      applyPreview(res.data);
      if (res.data?.saved) {
        setNotice(
          `Saved extractor (${generated.source || "generator"}). Extracted ${generated.extracted ?? 0} of ${generated.parsed ?? 0} parsed lines.`
        );
        if (onSaved) onSaved(res.data?.application, res.data?.extractor);
      } else {
        setNotice(
          `Extractor not saved. Extract ${Number(generated.success_percent ?? 0).toFixed(2)}% — below the 90% bar. Edit the mapping and save.`
        );
      }
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy("");
    }
  }

  async function save() {
    if (!appId || parseState.parseError || mappedCount === 0) return;
    setBusy("Saving extractor…");
    setError("");
    setNotice("");
    try {
      const res = await api.saveExtractor(appId, {
        mapping: parseState.mapping,
        extractor_code: code,
        source: source || "manual",
      });
      const saved = res.data?.extractor;
      setJsonText(mappingToJson(saved?.mapping || parseState.mapping));
      setCode(saved?.extractor_code || code);
      applyPreview(res.data);
      setNotice(`Saved ${Object.keys(saved?.mapping || parseState.mapping).length} extractor mappings.`);
      if (onSaved) onSaved(res.data?.application, saved);
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy("");
    }
  }

  return (
    <div className="stack">
      {error && <p className="banner error">{error}</p>}
      {busy && <p className="banner">{busy}</p>}
      {notice && <p className="banner ok">{notice}</p>}
      {parseState.parseError && <p className="banner error">{parseState.parseError}</p>}

      <div className="row">
        <button className="btn primary" type="button" onClick={generate} disabled={isDisabled || !canGenerate}>
          {source ? "Regenerate extractor" : "Generate extractor"}
        </button>
      </div>
      {!canGenerate && (
        <p className="hint">Save a parser and a metadata schema before generating an extractor.</p>
      )}

      <label className="json-label">
        Extractor mapping JSON
        <textarea
          className="jsonpane"
          value={jsonText}
          onChange={(e) => setJsonText(e.target.value)}
          spellCheck={false}
          disabled={isDisabled}
          aria-label="Extractor mapping JSON"
          rows={10}
        />
      </label>
      <p className="hint">
        {parseState.parseError
          ? "Fix the JSON to save — keys are metadata fields, values are parser capture names."
          : `${mappedCount} mapped ${mappedCount === 1 ? "field" : "fields"}${source ? ` · ${source}` : ""}${
              run ? ` · ${Number(run.success_percent ?? 0).toFixed(2)}% extracted` : ""
            }.`}
      </p>

      <div className="row">
        <button
          className="btn primary"
          type="button"
          onClick={save}
          disabled={isDisabled || !!parseState.parseError || mappedCount === 0}
        >
          Save extractor
        </button>
        <button
          className="btn"
          type="button"
          onClick={() => loadPreview(parseState.mapping)}
          disabled={isDisabled || !!parseState.parseError || mappedCount === 0}
        >
          Preview extracted metadata
        </button>
      </div>

      {rows.length > 0 && (
        <div className="stack">
          <p className="json-label">Extracted metadata</p>
          <p className="hint">
            Showing {rows.length} of {preview?.extracted ?? rows.length} extracted records
            {preview?.total ? ` from ${preview.total} sampled lines` : ""}.
          </p>
          <div className="extract-table-wrap">
            <table className="extract-table">
              <thead>
                <tr>
                  {columns.map((col) => (
                    <th key={col}>{col}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {rows.map((row, index) => (
                  <tr key={index}>
                    {columns.map((col) => (
                      <td key={col} title={row[col] || ""}>
                        {row[col] || "—"}
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <pre className="jsonpane extract-json" aria-label="Extracted metadata JSON">
            {JSON.stringify(rows, null, 2)}
          </pre>
        </div>
      )}
    </div>
  );
}
