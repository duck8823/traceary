INSERT INTO quota_snapshots (
    host,
    bucket,
    window_kind,
    remaining_percent,
    resets_at,
    disabled,
    captured_at,
    source
) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (host, bucket) DO UPDATE SET
    window_kind       = excluded.window_kind,
    remaining_percent = excluded.remaining_percent,
    resets_at         = excluded.resets_at,
    disabled          = excluded.disabled,
    captured_at       = excluded.captured_at,
    source            = excluded.source
WHERE excluded.captured_at >= quota_snapshots.captured_at;
