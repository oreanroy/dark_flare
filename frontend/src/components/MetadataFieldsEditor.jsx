import { useEffect, useMemo, useState } from "react";
import { api } from "../api.js";

function normalizeFields(items) {
  const seen = new Set();
  const out = [];
  for (const raw of items) {
    const val = String(raw ?? "").trim();
    if (!val || seen.has(val)) continue;
    seen.add(val);
    out.push(val);
  }
  return out;
}

function fieldsToJson(fields) {
  const obj = {};
  for (const name of normalizeFields(fields)) {
    obj[name] = "";
  }
  return JSON.stringify(obj, null, 2);
}

function jsonToFields(text) {
  const parsed = JSON.parse(text);
  if (Array.isArray(parsed)) {
    return normalizeFields(parsed);
  }
  if (parsed && typeof parsed === "object") {
    return normalizeFields(Object.keys(parsed));
  }
  throw new SyntaxError("JSON must be an object of field names or an array of strings");
}

export default function MetadataFieldsEditor({
  appId,
  initialSchema = null,
  sampleWindow = null,
  disabled = false,
  onSaved = null,
}) {
  const [jsonText, setJsonText] = useState("{}");
  const [appType, setAppType] = useState("");
  const [hasLoadedFields, setHasLoadedFields] = useState(false);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  useEffect(() => {
    const saved = initialSchema?.fields || [];
    setJsonText(saved.length ? fieldsToJson(saved) : "{}");
    setAppType(initialSchema?.application_type || "");
    setHasLoadedFields(saved.length > 0);
    setError("");
  }, [appId, initialSchema]);

  useEffect(() => {
    setNotice("");
    setError("");
  }, [appId]);

  const parseState = useMemo(() => {
    try {
      const fields = jsonToFields(jsonText);
      return { fields, parseError: "" };
    } catch (e) {
      return { fields: [], parseError: e.message || "Invalid JSON" };
    }
  }, [jsonText]);

  const isDisabled = disabled || !!busy;

  async function identifyFields() {
    if (!appId) return;
    setBusy("Identifying important fields…");
    setError("");
    setNotice("");
    try {
      const res = await api.identifyMetadataFields(appId, sampleWindow || {});
      const identified = res.data?.fields || [];
      setJsonText(fieldsToJson(identified));
      setAppType(res.data?.application_type || appType);
      setHasLoadedFields(true);
      setNotice(`Identified ${identified.length} metadata fields. Review the JSON before saving.`);
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy("");
    }
  }

  function onJsonChange(value) {
    setJsonText(value);
    setHasLoadedFields(true);
    setNotice("");
  }

  async function saveSchema() {
    if (!appId || parseState.parseError || parseState.fields.length === 0) return;
    setBusy("Saving metadata schema…");
    setError("");
    setNotice("");
    try {
      const res = await api.saveMetadataSchema(appId, {
        fields: parseState.fields,
        application_type: appType,
      });
      const savedSchema = res.data?.metadata_schema;
      const savedList = savedSchema?.fields || parseState.fields;
      setJsonText(fieldsToJson(savedList));
      setHasLoadedFields(true);
      setNotice(`Saved ${savedList.length} metadata fields.`);
      if (onSaved) {
        onSaved(res.data?.application, savedSchema);
      }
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
      {parseState.parseError && hasLoadedFields && (
        <p className="banner error">{parseState.parseError}</p>
      )}

      <div className="row">
        <button className="btn primary" type="button" onClick={identifyFields} disabled={isDisabled}>
          {hasLoadedFields ? "Re-identify important fields" : "Identify important fields"}
        </button>
      </div>

      <label className="json-label">
        Metadata schema JSON
        <textarea
          className="jsonpane"
          value={jsonText}
          onChange={(e) => onJsonChange(e.target.value)}
          spellCheck={false}
          disabled={isDisabled}
          aria-label="Metadata fields JSON"
          rows={12}
        />
      </label>
      <p className="hint">
        {parseState.parseError
          ? "Fix the JSON to save — use an object of field names or an array of strings."
          : `${parseState.fields.length} metadata ${parseState.fields.length === 1 ? "field" : "fields"} — edit keys in the JSON, then save.`}
      </p>

      <div className="row">
        <button
          className="btn primary"
          type="button"
          onClick={saveSchema}
          disabled={isDisabled || !!parseState.parseError || parseState.fields.length === 0}
        >
          Save metadata schema
        </button>
      </div>
    </div>
  );
}
