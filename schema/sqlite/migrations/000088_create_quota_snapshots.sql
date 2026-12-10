-- quota_snapshots keeps the latest host-reported quota per host bucket and
-- window (#2512). A host with several windows (for example a five-hour and a
-- weekly window) stores one row per window under distinct bucket names. Each row holds only the remaining percentage, reset time, capture
-- time and host-owned source. Raw payloads, account identifiers, email and
-- credentials are never stored. The table is additive and starts empty, so
-- installation is constant and does not visit existing rows.
--
-- resets_at and captured_at use the fixed-width canonical timestamp form so a
-- lexical comparison orders them correctly (#1185).
CREATE TABLE quota_snapshots (
    host              TEXT    NOT NULL CHECK (host IN ('claude', 'codex', 'antigravity')),
    bucket            TEXT    NOT NULL CHECK (length(bucket) BETWEEN 1 AND 64),
    window_kind       TEXT    NOT NULL CHECK (window_kind IN ('weekly', 'five_hour', 'unclassified')),
    remaining_percent REAL    CHECK (remaining_percent IS NULL OR (remaining_percent >= 0 AND remaining_percent <= 100)),
    resets_at         TEXT,
    disabled          INTEGER NOT NULL DEFAULT 0 CHECK (disabled IN (0, 1)),
    captured_at       TEXT    NOT NULL,
    source            TEXT    NOT NULL CHECK (source IN ('claude_statusline', 'codex_app_server', 'antigravity_statusline')),
    PRIMARY KEY (host, bucket)
) WITHOUT ROWID;
