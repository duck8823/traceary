INSERT INTO usage_source_cursors (
    client, session_id, byte_offset, fingerprint, parser_state, pending_bytes, blocked_reason, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (client, session_id) DO UPDATE SET
    byte_offset = excluded.byte_offset,
    fingerprint = excluded.fingerprint,
    parser_state = excluded.parser_state,
    pending_bytes = excluded.pending_bytes,
    blocked_reason = excluded.blocked_reason,
    updated_at = excluded.updated_at
