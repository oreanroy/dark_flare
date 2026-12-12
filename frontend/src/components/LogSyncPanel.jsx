import { useEffect, useMemo, useState } from "react";
import { api } from "../api.js";

const MIN_FREQ_MINUTES = 5;
const MAX_FREQ_MINUTES = 24 * 60;
const DEFAULT_FREQ_MINUTES = MIN_FREQ_MINUTES;
const TIMEZONE = Intl.DateTimeFormat().resolvedOptions().timeZone || "local";

function pad(n) {
  return String(n).padStart(2, "0");
}

function partsFromDate(d) {
  if (!(d instanceof Date) || Number.isNaN(d.getTime())) return { date: "", time: "" };
  return {
    date: `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`,
    time: `${pad(d.getHours())}:${pad(d.getMinutes())}`,
  };
}

function partsFromISO(iso) {
  if (!iso) return { date: "", time: "" };
  return partsFromDate(new Date(iso));
}

function combineLocal(date, time) {
  if (!date || !time) return null;
  const d = new Date(`${date}T${time}`);
  return Number.isNaN(d.getTime()) ? null : d;
}

function formatStamp(iso) {
  if (!iso) return "Never";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
}

function formatChosen(date, time) {
  const d = combineLocal(date, time);
  if (!d) return "";
  return d.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
}

function secondsToMinutes(seconds) {
  if (!Number.isFinite(seconds) || seconds <= 0) return DEFAULT_FREQ_MINUTES;
  return Math.min(MAX_FREQ_MINUTES, Math.max(MIN_FREQ_MINUTES, Math.round(seconds / 60)));
}

function applyJob(job, setters) {
  const origin = job?.from;
  if (origin) {
    const parts = partsFromISO(origin);
    setters.setMode("at");
    setters.setFromDate(parts.date);
    setters.setFromTime(parts.time);
  } else {
    setters.setMode("all");
    setters.setFromDate("");
    setters.setFromTime("");
  }
  setters.setFrequency(secondsToMinutes(job?.frequency));
  setters.setLastSync(job?.last_log_sync_at || null);
  setters.setLocked(!!job?.locked);
}

const PRESETS = [
  { id: "today", label: "Today 00:00" },
  { id: "yesterday", label: "Yesterday" },
  { id: "7d", label: "7 days ago" },
  { id: "30d", label: "30 days ago" },
];

function presetDate(id) {
  const d = new Date();
  d.setSeconds(0, 0);
  if (id === "today") {
    d.setHours(0, 0, 0, 0);
  } else if (id === "yesterday") {
    d.setDate(d.getDate() - 1);
    d.setHours(0, 0, 0, 0);
  } else if (id === "7d") {
    d.setDate(d.getDate() - 7);
  } else if (id === "30d") {
    d.setDate(d.getDate() - 30);
  }
  return d;
}

export default function LogSyncPanel({ appId, disabled, onNotice, onError }) {
  const [mode, setMode] = useState("all");
  const [fromDate, setFromDate] = useState("");
  const [fromTime, setFromTime] = useState("");
  const [frequency, setFrequency] = useState(DEFAULT_FREQ_MINUTES);
  const [lastSync, setLastSync] = useState(null);
  const [locked, setLocked] = useState(false);
  const [busy, setBusy] = useState(false);

  const chosen = useMemo(() => combineLocal(fromDate, fromTime), [fromDate, fromTime]);
  const chosenLabel = formatChosen(fromDate, fromTime);
  const lockedUI = disabled || busy;

  useEffect(() => {
    let cancel = false;
    api
      .getSync(appId)
      .then((res) => {
        if (!cancel) applyJob(res.data, { setMode, setFromDate, setFromTime, setFrequency, setLastSync, setLocked });
      })
      .catch(() => {
        if (!cancel) {
          applyJob(
            { from: null, frequency: DEFAULT_FREQ_MINUTES * 60 },
            { setMode, setFromDate, setFromTime, setFrequency, setLastSync, setLocked },
          );
        }
      });
    return () => {
      cancel = true;
    };
  }, [appId]);

  function selectMode(next) {
    setMode(next);
    if (next === "at" && (!fromDate || !fromTime)) {
      const now = partsFromDate(new Date());
      setFromDate(now.date);
      setFromTime(now.time);
    }
  }

  function applyPreset(id) {
    const parts = partsFromDate(presetDate(id));
    setMode("at");
    setFromDate(parts.date);
    setFromTime(parts.time);
  }

  async function save() {
    onError?.("");
    onNotice?.("");
    setBusy(true);
    try {
      let origin = "all";
      if (mode === "now") origin = "now";
      if (mode === "at") {
        if (!chosen) throw new Error("Pick a date and time");
        origin = chosen.toISOString();
      }
      const minutes = Number(frequency);
      const res = await api.saveSync(appId, { from: origin, frequency: minutes * 60 });
      applyJob(res.data, { setMode, setFromDate, setFromTime, setFrequency, setLastSync, setLocked });
      onNotice?.("Log sync settings saved.");
    } catch (e) {
      onError?.(e.message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="panel" id="log-sync">
      <h2>Log sync</h2>
      <p className="dim">How often the pipeline pulls this application, and where the next backfill starts.</p>
      <div className="sync-stats">
        <div>
          <b>Last sync</b>
          <span className="mono">{formatStamp(lastSync)}</span>
        </div>
        <div>
          <b>Status</b>
          <span className={locked ? "pill on" : "pill"}>{locked ? "running" : "idle"}</span>
        </div>
      </div>
      <div className="stack">
        <div>
          <span className="field-label">Start from</span>
          <div className="origin-picks" role="radiogroup" aria-label="Start from">
            <button
              type="button"
              role="radio"
              aria-checked={mode === "all"}
              className={mode === "all" ? "on" : ""}
              disabled={lockedUI}
              onClick={() => selectMode("all")}
            >
              All history
            </button>
            <button
              type="button"
              role="radio"
              aria-checked={mode === "at"}
              className={mode === "at" ? "on" : ""}
              disabled={lockedUI}
              onClick={() => selectMode("at")}
            >
              Pick a time
            </button>
            <button
              type="button"
              role="radio"
              aria-checked={mode === "now"}
              className={mode === "now" ? "on" : ""}
              disabled={lockedUI}
              onClick={() => selectMode("now")}
            >
              From now
            </button>
          </div>
        </div>
        {mode === "at" && (
          <div className="when-picker">
            <div className="when-fields">
              <label>
                Date
                <input
                  type="date"
                  value={fromDate}
                  onChange={(e) => setFromDate(e.target.value)}
                  disabled={lockedUI}
                />
              </label>
              <label>
                Time
                <input
                  type="time"
                  step="60"
                  value={fromTime}
                  onChange={(e) => setFromTime(e.target.value)}
                  disabled={lockedUI}
                />
              </label>
            </div>
            <div className="when-presets" role="group" aria-label="Quick start times">
              {PRESETS.map((p) => (
                <button key={p.id} type="button" disabled={lockedUI} onClick={() => applyPreset(p.id)}>
                  {p.label}
                </button>
              ))}
            </div>
            <p className="hint">
              {chosenLabel
                ? `${chosenLabel} · ${TIMEZONE}`
                : `Choose a date and time in ${TIMEZONE}.`}
            </p>
          </div>
        )}
        {mode === "now" && (
          <p className="hint">The next pull starts at the moment you save. Earlier logs are skipped.</p>
        )}
        {mode === "all" && (
          <p className="hint">The next pull starts at the oldest log the connector can read.</p>
        )}
        <label>
          Frequency (minutes)
          <input
            type="number"
            min={MIN_FREQ_MINUTES}
            max={MAX_FREQ_MINUTES}
            step="1"
            value={frequency}
            onChange={(e) => setFrequency(e.target.value)}
            disabled={lockedUI}
          />
        </label>
        <p className="hint">
          Between 5 minutes and 1 day ({MAX_FREQ_MINUTES} minutes). Changing start time resets the
          cursor. Frequency changes do not.
        </p>
        <button
          className="btn primary"
          type="button"
          onClick={save}
          disabled={
            lockedUI ||
            (mode === "at" && !chosen) ||
            Number(frequency) < MIN_FREQ_MINUTES ||
            Number(frequency) > MAX_FREQ_MINUTES
          }
        >
          Save sync settings
        </button>
      </div>
    </section>
  );
}
