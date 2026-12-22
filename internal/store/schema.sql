CREATE TABLE IF NOT EXISTS jobs (
    id              TEXT    PRIMARY KEY,
    type            TEXT    NOT NULL,
    payload         TEXT    NOT NULL DEFAULT '{}',
    status          TEXT    NOT NULL
                    CHECK (status IN ('pending','running','failed','succeeded','dead','cancelled')),
    max_retries     INTEGER NOT NULL CHECK (max_retries >= 0),
    attempts        INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    run_at          INTEGER NOT NULL,            -- unix millis
    locked_until    INTEGER NOT NULL DEFAULT 0,  -- unix millis (lease)
    idempotency_key TEXT    UNIQUE,              -- NULL permitido várias vezes
    last_error      TEXT    NOT NULL DEFAULT '',
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_jobs_dispatch    ON jobs (status, run_at);
CREATE INDEX IF NOT EXISTS idx_jobs_type_status ON jobs (type, status);

CREATE TABLE IF NOT EXISTS job_attempts (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    job_id      TEXT    NOT NULL REFERENCES jobs (id) ON DELETE CASCADE,
    attempt     INTEGER NOT NULL,
    started_at  INTEGER NOT NULL,
    finished_at INTEGER,
    outcome     TEXT    NOT NULL DEFAULT 'running', -- running|succeeded|failed|interrupted
    error       TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_attempts_job ON job_attempts (job_id, attempt);
