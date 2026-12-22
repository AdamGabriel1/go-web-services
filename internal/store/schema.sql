-- Histórico de todas as sondagens.
CREATE TABLE IF NOT EXISTS probe_results (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    target_name     TEXT    NOT NULL,
    probe_type      TEXT    NOT NULL CHECK (probe_type IN ('http', 'tcp', 'dns', 'tls')),
    checked_at      INTEGER NOT NULL,            -- Unix, em milissegundos (UTC)
    success         INTEGER NOT NULL CHECK (success IN (0, 1)),
    status_code     INTEGER,                     -- somente HTTP
    dns_ms          REAL,                        -- httptrace: DNS lookup
    connect_ms      REAL,                        -- httptrace: TCP connect
    tls_ms          REAL,                        -- httptrace: TLS handshake
    ttfb_ms         REAL,                        -- httptrace: time to first byte
    total_ms        REAL,                        -- tempo total da sondagem
    cert_days_left  INTEGER,                     -- somente HTTPS/TLS
    error           TEXT
);

CREATE INDEX IF NOT EXISTS idx_probe_results_target_time
    ON probe_results (target_name, checked_at);

-- Incidentes: abertos quando o alvo cai, fechados quando volta (RESOLVED).
CREATE TABLE IF NOT EXISTS incidents (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    target_name     TEXT    NOT NULL,
    kind            TEXT    NOT NULL CHECK (kind IN ('DOWN', 'DEGRADED', 'CERT_EXPIRING')),
    started_at      INTEGER NOT NULL,            -- Unix ms
    resolved_at     INTEGER,                     -- NULL enquanto aberto
    reason          TEXT
);

CREATE INDEX IF NOT EXISTS idx_incidents_open
    ON incidents (target_name, kind) WHERE resolved_at IS NULL;
