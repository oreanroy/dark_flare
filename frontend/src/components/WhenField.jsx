export const TIMEZONE = Intl.DateTimeFormat().resolvedOptions().timeZone || "local";

const PRESETS = [
  { id: "now", label: "Now" },
  { id: "today", label: "Today 00:00" },
  { id: "yesterday", label: "Yesterday" },
  { id: "7d", label: "7 days ago" },
  { id: "30d", label: "30 days ago" },
];

function pad(n) {
  return String(n).padStart(2, "0");
}

export function partsFromDate(d) {
  if (!(d instanceof Date) || Number.isNaN(d.getTime())) return { date: "", time: "" };
  return {
    date: `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`,
    time: `${pad(d.getHours())}:${pad(d.getMinutes())}`,
  };
}

export function combineLocal(date, time) {
  if (!date || !time) return null;
  const d = new Date(`${date}T${time}`);
  return Number.isNaN(d.getTime()) ? null : d;
}

function formatChosen(date, time) {
  const d = combineLocal(date, time);
  if (!d) return "";
  return d.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
}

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

export function WhenField({ label, date, time, disabled, onChange }) {
  const chosenLabel = formatChosen(date, time);
  return (
    <div className="when-picker">
      {label ? <span className="field-label">{label}</span> : null}
      <div className="when-fields">
        <label>
          Date
          <input type="date" value={date} onChange={(e) => onChange(e.target.value, time)} disabled={disabled} />
        </label>
        <label>
          Time
          <input
            type="time"
            step="60"
            value={time}
            onChange={(e) => onChange(date, e.target.value)}
            disabled={disabled}
          />
        </label>
      </div>
      <div className="when-presets" role="group" aria-label={label || "Time"}>
        {PRESETS.map((p) => (
          <button
            key={p.id}
            type="button"
            disabled={disabled}
            onClick={() => {
              const parts = partsFromDate(presetDate(p.id));
              onChange(parts.date, parts.time);
            }}
          >
            {p.label}
          </button>
        ))}
      </div>
      <p className="hint">
        {chosenLabel ? `${chosenLabel}, ${TIMEZONE}` : `Choose a date and time in ${TIMEZONE}.`}
      </p>
    </div>
  );
}

export function StartFrom({ mode, onMode, date, time, onWhen, disabled }) {
  function pickTime() {
    onMode("at");
    if (!date || !time) {
      const now = partsFromDate(new Date());
      onWhen(now.date, now.time);
    }
  }

  return (
    <div className="stack">
      <div>
        <span className="field-label">Start from</span>
        <div className="origin-picks start-picks" role="radiogroup" aria-label="Start from">
          <button
            type="button"
            role="radio"
            aria-checked={mode === "now"}
            className={mode === "now" ? "on" : ""}
            disabled={disabled}
            onClick={() => onMode("now")}
          >
            From now
          </button>
          <button
            type="button"
            role="radio"
            aria-checked={mode === "at"}
            className={mode === "at" ? "on" : ""}
            disabled={disabled}
            onClick={pickTime}
          >
            Pick a time
          </button>
        </div>
      </div>
      {mode === "now" ? (
        <p className="hint">The read starts at this moment. If that window is empty, it falls back to the start of the file.</p>
      ) : (
        <WhenField label="Start" date={date} time={time} disabled={disabled} onChange={onWhen} />
      )}
    </div>
  );
}

export function fromInstant(mode, date, time) {
  if (mode !== "at") return "now";
  const chosen = combineLocal(date, time);
  return chosen ? chosen.toISOString() : "now";
}
