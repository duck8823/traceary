-- Handoff recent-command summaries read command_audits.command_text.
-- New command_executed events have an empty events.body after #1675; historical
-- rows may still have their body.
--
-- The command line itself is not selected here: ListRecentCommandPreviews
-- hydrates through the payload codec and rebuilds the preview in Go. A SQL
-- prefix of the physical column would read and truncate compressed bytes.
--
-- The unary + keeps SQLite off the kind index. Through that index a session
-- with few commands makes it read every command in the store (#2577).
WITH selected AS (
    SELECT m.id,
           m.body_stored_bytes,
           m.body_original_bytes,
           m.body_ingest_truncated,
           m.body_storage_truncated,
           m.created_at,
           m.created_at_norm
      FROM event_metadata_projection m
     WHERE m.session_id = ?
       AND +m.kind = 'command_executed'
     ORDER BY m.created_at_norm DESC, m.id DESC
     LIMIT ?
)
SELECT selected.id,
       COALESCE(length(CAST(a.command_text AS BLOB)), selected.body_stored_bytes),
       selected.body_original_bytes,
       selected.body_ingest_truncated,
       selected.body_storage_truncated,
       selected.created_at
  FROM selected
  JOIN events e ON e.id = selected.id
  LEFT JOIN command_audits a ON a.event_id = selected.id
 ORDER BY selected.created_at_norm DESC, selected.id DESC
