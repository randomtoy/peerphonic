package ports

import (
	"context"
	"errors"
)

// RuTrackerAdmin is bound to the private sidecar at startup. No caller
// can select an address, indexer or arbitrary Jackett configuration fields.
type RuTrackerAdmin interface {
	Configured(ctx context.Context) (bool, error)
	Prepare(ctx context.Context) (captchaImage string, err error)
	Configure(ctx context.Context, username, password, captchaText string) error
}

var (
	ErrTrackerChallengeRequired = errors.New("tracker requires a challenge handler")
	ErrTrackerChallengeFailed   = errors.New("tracker challenge failed")
	ErrTrackerRejected          = errors.New("tracker configuration rejected")
	ErrSidecarDenied            = errors.New("sidecar administration denied")
	ErrSidecarUnavailable       = errors.New("sidecar unavailable")
	ErrSidecarLimited           = errors.New("sidecar rate limit reached")
	ErrSidecarResponse          = errors.New("invalid sidecar response")
)
