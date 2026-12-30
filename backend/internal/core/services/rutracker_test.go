package services

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

type trackerAdminStub struct {
	calls            int
	image            string
	err              error
	started, release chan struct{}
}

func (a *trackerAdminStub) Configured(context.Context) (bool, error) { a.calls++; return false, nil }
func (a *trackerAdminStub) Prepare(context.Context) (string, error)  { a.calls++; return a.image, nil }
func (a *trackerAdminStub) Configure(ctx context.Context, _, _, _ string) error {
	a.calls++
	if a.started != nil {
		close(a.started)
		select {
		case <-a.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return a.err
}

func TestRuTrackerSetupBindsOneAttemptToOwner(t *testing.T) {
	ctx := t.Context()
	admin := &trackerAdminStub{image: "challenge", err: ports.ErrTrackerRejected}
	s := NewDiscoverySettingsService(nil, nil, &ManagedJackett{Admin: admin, TimeoutSeconds: 3}, nil)
	actor := domain.User{Username: "manager", Permissions: []domain.Permission{domain.PermissionSourcesManage}}
	other := domain.User{Username: "admin", Role: domain.UserRoleAdmin}
	viewer := domain.User{Username: actor.Username}
	if _, err := s.RuTrackerConfigured(ctx, viewer); !errors.Is(err, ports.ErrForbidden) {
		t.Fatalf("status: %v", err)
	}
	if _, err := s.PrepareRuTracker(ctx, viewer); !errors.Is(err, ports.ErrForbidden) || admin.calls != 0 {
		t.Fatalf("prepare: %v", err)
	}
	old, err := s.PrepareRuTracker(ctx, actor)
	if err != nil {
		t.Fatal(err)
	}
	current, err := s.PrepareRuTracker(ctx, actor)
	if err != nil || current.CaptchaImage != "challenge" || current.SetupID == old.SetupID {
		t.Fatal("form was not refreshed")
	}
	for _, test := range []struct {
		actor      domain.User
		id, answer string
		want       error
	}{
		{actor, old.SetupID, "42", ErrSetupExpired},
		{other, current.SetupID, "42", ErrSetupExpired},
		{viewer, current.SetupID, "42", ports.ErrForbidden},
		{actor, current.SetupID, "", ErrSetupInput},
		{actor, current.SetupID, "42", ports.ErrTrackerRejected},
		{actor, current.SetupID, "42", ErrSetupExpired},
	} {
		if err := s.ConfigureRuTracker(ctx, test.actor, test.id, "name", "secret", test.answer); !errors.Is(err, test.want) {
			t.Fatalf("configure: %v, want %v", err, test.want)
		}
	}
	if admin.calls != 3 {
		t.Fatalf("unexpected sidecar calls: %d", admin.calls)
	}
}

func TestRuTrackerExpiryAndConcurrentSubmissions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		actor := domain.User{Username: "admin", Role: domain.UserRoleAdmin}
		admin := &trackerAdminStub{started: make(chan struct{}), release: make(chan struct{}), err: ports.ErrTrackerRejected}
		s := NewDiscoverySettingsService(nil, nil, &ManagedJackett{Admin: admin, TimeoutSeconds: 3}, nil)
		form, err := s.PrepareRuTracker(ctx, actor)
		if err != nil {
			t.Fatal(err)
		}
		save := func() error { return s.ConfigureRuTracker(ctx, actor, form.SetupID, "name", "secret", "") }
		time.Sleep(5 * time.Minute)
		if err := save(); !errors.Is(err, ErrSetupExpired) {
			t.Fatalf("expiry: %v", err)
		}
		form, err = s.PrepareRuTracker(ctx, actor)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- save() }()
		<-admin.started
		if err := save(); !errors.Is(err, ErrSetupBusy) {
			t.Fatalf("double submission: %v", err)
		}
		if _, err := s.PrepareRuTracker(ctx, actor); !errors.Is(err, ErrSetupBusy) {
			t.Fatalf("concurrent prepare: %v", err)
		}
		time.Sleep(4 * time.Second)
		if err := <-done; !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("timeout: %v", err)
		}
		if err := save(); !errors.Is(err, ErrSetupExpired) {
			t.Fatalf("replayed after timeout: %v", err)
		}
	})
}

func TestRuTrackerChangeInvalidatesProbesAndSelections(t *testing.T) {
	ctx := t.Context()
	s := newProbeService(t, func(context.Context, ports.DiscoveryConnection, string, bool) ports.DiscoveryStatus {
		return ports.DiscoveryStatus{ConnectionID: ManagedJackettID, Server: ports.DiscoveryAvailable}
	})
	actor := domain.User{Username: "admin", Role: domain.UserRoleAdmin}
	s.managed = &ManagedJackett{Admin: &trackerAdminStub{}, TimeoutSeconds: 3, Key: func() (string, error) { return "managed", nil }}
	saved, err := s.Update(ctx, actor, DiscoverySettingsUpdate{Connections: []DiscoveryConnectionUpdate{}, JackettIndexers: []ports.IndexerSelection{{ID: "books"}}})
	if err != nil {
		t.Fatal(err)
	}
	previous, err := s.CheckConnection(ctx, actor, ManagedJackettID, true)
	if err != nil || !s.checks.current(previous) {
		t.Fatal("missing initial check")
	}
	form, err := s.PrepareRuTracker(ctx, actor)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ConfigureRuTracker(ctx, actor, form.SetupID, "user", "password", ""); err != nil {
		t.Fatal(err)
	}
	current, err := s.Settings(ctx, actor)
	if err != nil || current.Version != saved.Version+1 || len(current.JackettIndexers) != 1 || current.JackettIndexers[0].ID != "books" || s.checks.current(previous) {
		t.Fatalf("unexpected post-setup state: %+v %v", current, err)
	}
}
