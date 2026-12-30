package services

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

var (
	ErrSetupBusy    = errors.New("another tracker operation is in progress")
	ErrSetupExpired = errors.New("tracker setup expired or replaced")
	ErrSetupInput   = errors.New("check tracker credentials and captcha")
	ErrSetupSaved   = errors.New("tracker saved but discovery settings could not be refreshed")
)

// Jackett keeps a single pending RuTracker challenge per indexer. Keep only
// the binding needed for submission, never the challenge or the credentials.
type trackerSetup struct {
	mu      sync.Mutex
	pending pendingSetup
}

type pendingSetup struct {
	id, owner string
	expires   time.Time
	captcha   bool
}

type RuTrackerForm struct {
	SetupID      string    `json:"setupId"`
	ExpiresAt    time.Time `json:"expiresAt"`
	CaptchaImage string    `json:"captchaImage,omitempty"`
}

func (s *DiscoverySettingsService) trackerAccess(actor domain.User) error {
	if !actor.HasPermission(domain.PermissionSourcesManage) {
		return ports.ErrForbidden
	}
	if s.managed == nil || s.managed.Admin == nil {
		return ports.ErrNotFound
	}
	return nil
}

func (s *DiscoverySettingsService) RuTrackerConfigured(ctx context.Context, actor domain.User) (bool, error) {
	if err := s.trackerAccess(actor); err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(s.managed.TimeoutSeconds)*time.Second)
	defer cancel()
	return s.managed.Admin.Configured(ctx)
}

func (s *DiscoverySettingsService) PrepareRuTracker(ctx context.Context, actor domain.User) (RuTrackerForm, error) {
	if err := s.trackerAccess(actor); err != nil {
		return RuTrackerForm{}, err
	}
	if !s.setup.mu.TryLock() {
		return RuTrackerForm{}, ErrSetupBusy
	}
	defer s.setup.mu.Unlock()
	s.setup.pending = pendingSetup{}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(s.managed.TimeoutSeconds)*time.Second)
	defer cancel()
	image, err := s.managed.Admin.Prepare(ctx)
	if err != nil {
		return RuTrackerForm{}, err
	}
	form := RuTrackerForm{SetupID: rand.Text(), ExpiresAt: time.Now().UTC().Add(5 * time.Minute), CaptchaImage: image}
	s.setup.pending = pendingSetup{id: form.SetupID, owner: actor.Username, expires: form.ExpiresAt, captcha: image != ""}
	return form, nil
}

func (s *DiscoverySettingsService) ConfigureRuTracker(ctx context.Context, actor domain.User, setupID, username, password, captcha string) error {
	if err := s.trackerAccess(actor); err != nil {
		return err
	}
	if !s.setup.mu.TryLock() {
		return ErrSetupBusy
	}
	defer s.setup.mu.Unlock()
	pending := s.setup.pending
	if setupID == "" || setupID != pending.id || pending.owner != actor.Username || !time.Now().Before(pending.expires) {
		return ErrSetupExpired
	}
	username, captcha = strings.TrimSpace(username), strings.TrimSpace(captcha)
	if username == "" || password == "" || pending.captcha != (captcha != "") || len(username) > 512 || len(password) > 4096 || len(captcha) > 256 {
		return ErrSetupInput
	}
	// Even a timeout can leave Jackett with a consumed challenge.
	s.setup.pending = pendingSetup{}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(s.managed.TimeoutSeconds)*time.Second)
	defer cancel()
	err := s.managed.Admin.Configure(ctx, username, password, captcha)
	// An unsuccessful login can also reset the indexer in Jackett. Drop
	// pending probes instead of letting them publish pre-change results.
	if m := s.checks; m != nil {
		m.mu.Lock()
		defer m.mu.Unlock()
		if entry := m.entries[ManagedJackettID]; entry != nil {
			entry.cancel()
			delete(m.entries, ManagedJackettID)
		}
	}
	if err != nil {
		return err
	}
	// Invalidate pre-change previews using the same version gate as a
	// connection edit. Preserve the latest selections and external keys.
	saveCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	record, err := s.store.DiscoverySettings(saveCtx)
	if err != nil || s.store.SaveDiscoverySettings(saveCtx, record) != nil {
		return ErrSetupSaved
	}
	return nil
}
