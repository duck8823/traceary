package types

// QuotaReport is the JSON read surface for the latest quota snapshot.
type QuotaReport struct {
	GeneratedAt       string           `json:"generated_at" jsonschema:"RFC3339 time the status was evaluated"`
	StaleAfterSeconds int64            `json:"stale_after_seconds" jsonschema:"captures older than this are reported stale"`
	Hosts             []QuotaHostView  `json:"hosts" jsonschema:"one entry per supported host, weekly buckets only"`
	Unclassified      []QuotaBucketRow `json:"unclassified" jsonschema:"buckets whose window the host does not document; never shown as weekly"`
}

// QuotaHostView is one host's weekly buckets. A host failure or absence is
// reported on its own entry and never hides the other hosts.
type QuotaHostView struct {
	Host         string           `json:"host"`
	Status       string           `json:"status" jsonschema:"missing when no weekly bucket exists, mixed when buckets disagree, otherwise the shared bucket status"`
	RefreshError string           `json:"refresh_error,omitempty" jsonschema:"body-free classification of an explicit refresh failure"`
	Buckets      []QuotaBucketRow `json:"buckets"`
}

// QuotaBucketRow is one stored bucket snapshot plus its read-time status.
type QuotaBucketRow struct {
	Host             string   `json:"host"`
	Bucket           string   `json:"bucket"`
	Window           string   `json:"window"`
	Status           string   `json:"status" jsonschema:"current, stale, partial or disabled"`
	RemainingPercent *float64 `json:"remaining_percent" jsonschema:"null when the host did not report a percentage"`
	ResetsAt         *string  `json:"resets_at" jsonschema:"RFC3339; null when the host did not report a reset time"`
	CapturedAt       string   `json:"captured_at"`
	AgeSeconds       int64    `json:"age_seconds"`
	Source           string   `json:"source"`
}
