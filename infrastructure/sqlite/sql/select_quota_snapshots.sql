SELECT host, bucket, window_kind, remaining_percent, resets_at, disabled, captured_at, source
  FROM quota_snapshots
 ORDER BY host, bucket;
