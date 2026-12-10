package types

// QuotaReport is the JSON read surface for the latest host quota windows.
type QuotaReport struct {
	GeneratedAt       string          `json:"generated_at" jsonschema:"RFC3339 time the status was evaluated"`
	StaleAfterSeconds int64           `json:"stale_after_seconds" jsonschema:"captures older than this are reported stale"`
	Hosts             []QuotaHostView `json:"hosts" jsonschema:"one entry per supported host with every window it reported"`
}

// QuotaHostView is one host's quota windows. A host failure or absence is
// reported on its own entry and never hides the other hosts.
type QuotaHostView struct {
	Host         string           `json:"host"`
	Status       string           `json:"status" jsonschema:"missing when no window exists, mixed when windows disagree, otherwise the shared window status"`
	RefreshError string           `json:"refresh_error,omitempty" jsonschema:"body-free classification of an explicit refresh failure"`
	Binding      *QuotaWindowRow  `json:"binding" jsonschema:"the current window with the lowest remaining percent (ties: earliest reset); null when no window is current"`
	Windows      []QuotaWindowRow `json:"windows" jsonschema:"every stored window of the host, including stale, partial, disabled and unclassified rows"`
}

// QuotaWindowRow is one stored host window snapshot plus its read-time status.
type QuotaWindowRow struct {
	Host             string   `json:"host"`
	Bucket           string   `json:"bucket"`
	WindowKind       string   `json:"window_kind" jsonschema:"weekly, five_hour, or unclassified when the host does not document the window length"`
	Status           string   `json:"status" jsonschema:"current, stale, partial or disabled"`
	RemainingPercent *float64 `json:"remaining_percent" jsonschema:"null when the host did not report a percentage"`
	ResetsAt         *string  `json:"resets_at" jsonschema:"RFC3339; null when the host did not report a reset time"`
	CapturedAt       string   `json:"captured_at"`
	AgeSeconds       int64    `json:"age_seconds"`
	Source           string   `json:"source"`
}
