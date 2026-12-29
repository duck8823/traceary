SELECT e.id
  FROM event_metadata_projection e
 WHERE e.session_id = ?
   AND +e.kind = 'prompt'
 ORDER BY e.created_at_norm, e.id
 LIMIT ?
