package analyze

// Severity levels. Error findings represent an audible defect (duplicated or
// truncated audio); Warning findings represent a risky condition that is only
// safe when the player implements specific discard logic.
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
	SeverityInfo    = "info"
)

// Finding describes one problematic branch switch or one reused-segment note.
type Finding struct {
	Severity string `json:"severity"`
	// Kind is a stable machine-readable code, e.g. "preroll_underflow".
	Kind string `json:"kind"`
	// Message is a human-readable explanation including timing numbers.
	Message string `json:"message"`
	// Location pins the finding to playlists/items/clip/stream.
	PlaylistID string `json:"playlistId,omitempty"`
	ItemIndex  int    `json:"itemIndex,omitempty"`
	ClipID     string `json:"clipId,omitempty"`
	AudioPID   uint16 `json:"audioPid,omitempty"`
	// ToPlaylistID is set for findings that compare two branches.
	ToPlaylistID string `json:"toPlaylistId,omitempty"`
	// Duration90k is the amount of duplicated/truncated media time, when known.
	Duration90k int64 `json:"duration90k,omitempty"`
}
