SELECT byte_offset, fingerprint, parser_state, pending_bytes, blocked_reason
  FROM usage_source_cursors
 WHERE client = ? AND session_id = ?
