-- One session with useful content: a stored summary, or a prompt together with
-- a recorded result. Returns no row otherwise. The unary + keeps SQLite on the
-- session index instead of the kind index.
SELECT s.workspace, s.agent, s.label, COALESCE(r.summary, '')
  FROM sessions s
  LEFT JOIN session_refinements r ON r.session_id = s.session_id
 WHERE s.session_id = ?
   AND (
     r.session_id IS NOT NULL
     OR (
       EXISTS (SELECT 1 FROM event_metadata_projection e
                WHERE e.session_id = s.session_id AND +e.kind = 'prompt')
       AND EXISTS (SELECT 1 FROM event_metadata_projection e
                    WHERE e.session_id = s.session_id
                      AND +e.kind IN ('transcript', 'command_executed', 'compact_summary'))
     )
   )
