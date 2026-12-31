package domain

// ManagedSource describes one imported source and its persistent operational
// state without exposing provider-specific transport objects.
type ManagedSource struct {
	ContentKind ContentKind
	Provider    string
	ID          string
	Name        string
	Tracks      int
	Attached    bool
	Paused      bool
	Pinned      bool
}

type ContentKind string

const (
	ContentUnknown   ContentKind = "unknown"
	ContentMusic     ContentKind = "music"
	ContentAudiobook ContentKind = "audiobook"
)
