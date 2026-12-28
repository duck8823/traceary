SELECT client, session_id, pending_bytes, blocked_reason, updated_at
  FROM usage_source_cursors
 WHERE (pending_bytes > 0 OR blocked_reason <> '')
   AND updated_at >= ?
 ORDER BY updated_at DESC, client, session_id
 LIMIT ?
