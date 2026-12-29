SELECT 1 AS is_memory, fact AS text
  FROM memories
 WHERE status IN ('accepted', 'rejected')
   AND (scope_kind != 'workspace' OR scope_value = ?)
UNION ALL
SELECT 0 AS is_memory, r.summary AS text
  FROM session_refinements r
  JOIN sessions s ON s.session_id = r.session_id
 WHERE s.workspace = ?
   AND instr(r.summary, ?) > 0
