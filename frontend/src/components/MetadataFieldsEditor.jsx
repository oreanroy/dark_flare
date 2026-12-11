import { useEffect, useMemo, useState } from "react";
import { api } from "../api.js";

function normalizeFields(items) {
  const seen = new Set();
  const out = [];
  for (const raw of items) {
    const val = raw.trim();
    if (!val || seen.has(val)) continue;
    seen.add(val);
    out.push(val);
  }
  return out;
}

export default function MetadataFieldsEditor({
  appId,
  initialSchema = null,
  sampleWindow = null,
  disabled = false,
  onSaved = null,
}) {
  const [fields, setFields] = useState([]);
  const [appType, setAppType] = useState("");
  const [hasLoadedFields, setHasLoadedFields] = useState(false);
  const [newField, setNewField] = useState("");
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  useEffect(() => {
    const saved = initialSchema?.fields || [];
    setFields(saved);
    setAppType(initialSchema?.application_type || "");
    setHasLoadedFields(saved.length > 0);
    setNewField("");
    setError("");
    setNotice("");
  }, [appId, initialSchema]);

  const cleanedFields = useMemo(() => normalizeFields(fields), [fields]);
  const isDisabled = disabled || !!busy;

  async function identifyFields() {
    if (!appId) return;
    setBusy("Identifying important fields…");
    setError("");
    setNotice("");
    try {
      const res = await api.identifyMetadataFields(appId, sampleWindow || {});
      const identified = res.data?.fields || [];
      setFields(identified);
      setAppType(res.data?.application_type || appType);
      setHasLoadedFields(true);
      setNotice(`Identified ${identified.length} metadata fields. Review or edit before saving.`);
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy("");
    }
  }

  function updateField(index, value) {
    setFields((prev) => prev.map((item, i) => (i === index ? value : item)));
    setNotice("");
  }

  function removeField(index) {
    setFields((prev) => prev.filter((_, i) => i !== index));
    setNotice("");
  }

  function addField() {
    const trimmed = newField.trim();
    if (!trimmed) return;
    setFields((prev) => [...prev, trimmed]);
    setNewField("");
    setHasLoadedFields(true);
    setNotice("");
  }

  async function saveSchema() {
    if (!appId || cleanedFields.length === 0) return;
    setBusy("Saving metadata schema…");
    setError("");
    setNotice("");
    try {
      const res = await api.saveMetadataSchema(appId, {
        fields: cleanedFields,
        application_type: appType,
      });
      const savedSchema = res.data?.metadata_schema;
      const savedList = savedSchema?.fields || cleanedFields;
      setFields(savedList);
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

      <div className="row">
        <button className="btn primary" type="button" onClick={identifyFields} disabled={isDisabled}>
          {hasLoadedFields ? "Re-identify important fields" : "Identify important fields"}
        </button>
      </div>

      {hasLoadedFields ? (
        <div className="stack">
          <p className="hint">
            {cleanedFields.length} metadata {cleanedFields.length === 1 ? "field" : "fields"} — edit names, remove extras, or add your own before saving.
          </p>
          {fields.map((field, index) => (
            <div className="field-row" key={index}>
              <input
                value={field}
                onChange={(e) => updateField(index, e.target.value)}
                placeholder="field_name"
                disabled={isDisabled}
                aria-label={`Metadata field ${index + 1}`}
              />
              <button
                className="btn"
                type="button"
                onClick={() => removeField(index)}
                disabled={isDisabled}
              >
                Remove
              </button>
            </div>
          ))}
          <div className="field-row">
            <input
              value={newField}
              onChange={(e) => setNewField(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") {
                  e.preventDefault();
                  addField();
                }
              }}
              placeholder="Add field (e.g. client_ip)"
              disabled={isDisabled}
              aria-label="New metadata field"
            />
            <button className="btn" type="button" onClick={addField} disabled={isDisabled || !newField.trim()}>
              Add field
            </button>
          </div>
          <div className="row">
            <button
              className="btn primary"
              type="button"
              onClick={saveSchema}
              disabled={isDisabled || cleanedFields.length === 0}
            >
              Save metadata schema
            </button>
          </div>
        </div>
      ) : (
        <div className="field-row">
          <input
            value={newField}
            onChange={(e) => setNewField(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                e.preventDefault();
                addField();
              }
            }}
            placeholder="Or add a field manually"
            disabled={isDisabled}
            aria-label="New metadata field"
          />
          <button className="btn" type="button" onClick={addField} disabled={isDisabled || !newField.trim()}>
            Add field
          </button>
        </div>
      )}
    </div>
  );
}
