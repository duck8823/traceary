-- Eligible finished session summaries for wake injection (#1684, #1877, #2582).
-- Top-level sessions only; agent-authored reasoning present; latest activity
-- first, so a long session that started earlier but was active last wins.
-- Callers apply the byte budget in Go.
-- The latest event is one lookup per session on
-- idx_events_session_created_at_norm_id_desc. A session without events falls
-- back to its end or start. Those are variable-width RFC3339 (24-27 chars), so
-- raw lexical DESC misorders whole-second against sub-second timestamps ('.'
-- 0x2E sorts below 'Z' 0x5A, #1185); ts_norm fixes the width.
SELECT
  s.session_id,
  r.summary
FROM sessions s
INNER JOIN session_refinements r ON r.session_id = s.session_id
WHERE s.workspace = ?
  AND (s.parent_session_id IS NULL OR s.parent_session_id = '')
  AND s.session_id != ?
  AND r.has_agent_reasoning = 1
ORDER BY
  COALESCE(
    (SELECT e.created_at_norm
       FROM events e
      WHERE e.session_id = s.session_id
      ORDER BY e.created_at_norm DESC, e.id DESC
      LIMIT 1),
    ts_norm(COALESCE(NULLIF(s.ended_at, ''), s.started_at))
  ) DESC,
  s.session_id DESC
LIMIT ?
