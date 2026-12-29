-- Top-level sessions by latest activity (#2577). The latest event is one lookup
-- per session on idx_event_metadata_session_created_at_norm_id_desc; a session
-- without events falls back to its start.
SELECT ranked.session_id, ranked.last_activity
  FROM (
    SELECT s.session_id,
           COALESCE(
             (SELECT e.created_at_norm
                FROM event_metadata_projection e
               WHERE e.session_id = s.session_id
               ORDER BY e.created_at_norm DESC, e.id DESC
               LIMIT 1),
             ts_norm(s.started_at)
           ) AS last_activity
      FROM sessions s
     WHERE (?1 = '' OR s.workspace = ?1)
       AND (s.parent_session_id IS NULL OR s.parent_session_id = '')
       AND (?2 = '' OR EXISTS (
             SELECT 1
               FROM event_metadata_projection e
              WHERE e.workspace = ?2
                AND e.session_id = s.session_id))
  ) ranked
 ORDER BY ranked.last_activity DESC, ranked.session_id DESC
