CREATE DATABASE IF NOT EXISTS darkflare;

CREATE TABLE IF NOT EXISTS darkflare.logs
(
    ts DateTime64(3),
    line String,
    application_id LowCardinality(String) DEFAULT '',
    source LowCardinality(String) DEFAULT ''
)
ENGINE = MergeTree
PARTITION BY toYYYYMM(ts)
ORDER BY (application_id, ts);

CREATE TABLE IF NOT EXISTS darkflare.parsed_events
(
    event_id UInt64,
    ts DateTime64(3),
    application_id LowCardinality(String),
    application_type LowCardinality(String),
    fields String
)
ENGINE = ReplacingMergeTree
PARTITION BY toYYYYMM(ts)
ORDER BY (application_id, ts, event_id);

CREATE TABLE IF NOT EXISTS darkflare.security_findings
(
    finding_id UInt64,
    ts DateTime64(3),
    application_id LowCardinality(String),
    rule_id String,
    rule_name String,
    severity LowCardinality(String),
    source LowCardinality(String),
    kind LowCardinality(String),
    event_id UInt64,
    group_key String DEFAULT '',
    incident_id String DEFAULT '',
    evidence String
)
ENGINE = ReplacingMergeTree
PARTITION BY toYYYYMM(ts)
ORDER BY (application_id, ts, finding_id);

CREATE TABLE IF NOT EXISTS darkflare.investigation_findings
(
    finding_id UInt64,
    ts DateTime64(3),
    application_id LowCardinality(String),
    investigation_id String,
    investigation_name String,
    rule_id String,
    rule_name String,
    severity LowCardinality(String),
    source LowCardinality(String),
    kind LowCardinality(String),
    event_id UInt64,
    group_key String DEFAULT '',
    incident_id String DEFAULT '',
    evidence String
)
ENGINE = ReplacingMergeTree
PARTITION BY toYYYYMM(ts)
ORDER BY (application_id, investigation_id, finding_id);

CREATE TABLE IF NOT EXISTS darkflare.event_payloads
(
    investigation_id String,
    investigation_name String,
    event_id UInt64,
    ts DateTime64(3),
    application_id LowCardinality(String),
    request_masked String,
    response_masked String,
    request_truncated UInt8,
    response_truncated UInt8
)
ENGINE = ReplacingMergeTree
ORDER BY (application_id, investigation_id, event_id);
