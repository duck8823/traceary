-- usage_source_cursors remembers how far each host-owned transcript has been
-- read for usage (#2557), so a Stop only parses what was appended since the
-- previous one. parser_state holds counters, turn identities and flags only;
-- transcript bodies, prompts and paths are never stored. The table is additive
-- and starts empty, so installation is constant and does not visit existing
-- rows. Rows are local to this machine and are not part of a bundle.
--
-- updated_at uses the fixed-width canonical timestamp form so a lexical
-- comparison orders it correctly (#1185).
CREATE TABLE usage_source_cursors (
    client         TEXT    NOT NULL CHECK (client IN ('claude', 'codex')),
    session_id     TEXT    NOT NULL CHECK (length(session_id) > 0),
    byte_offset    INTEGER NOT NULL CHECK (byte_offset >= 0),
    fingerprint    TEXT    NOT NULL,
    parser_state   TEXT    NOT NULL,
    pending_bytes  INTEGER NOT NULL CHECK (pending_bytes >= 0),
    blocked_reason TEXT    NOT NULL,
    updated_at     TEXT    NOT NULL,
    PRIMARY KEY (client, session_id)
) WITHOUT ROWID;

CREATE INDEX idx_usage_source_cursors_unfinished
    ON usage_source_cursors (updated_at)
    WHERE pending_bytes > 0 OR blocked_reason <> '';
