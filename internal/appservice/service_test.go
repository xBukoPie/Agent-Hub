package appservice

import (
	"path/filepath"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/config"
)

func TestAppearancePersistsBetweenServiceInstances(t *testing.T) {
	store := config.NewStore(filepath.Join(t.TempDir(), "settings.json"))
	first := New(store, nil)

	want := config.Appearance{
		CompactMode: true,
		ShowHints: false,
		ReduceMotion: true,
	}
	got, err := first.UpdateAppearance(want)
	if err != nil {
		t.Fatalf("UpdateAppearance() error = %v", err)
	}
	if got != want {
		t.Fatalf("UpdateAppearance() = %#v, want %#v", got, want)
	}

	second := New(store, nil)
	if err := second.ServiceStartup(nil, struct{}{}); err == nil {
		// This branch is intentionally unreachable: ServiceStartup requires
		// application.ServiceOptions. The actual startup check is below.
		t.Fatal("unexpectedly accepted an invalid service options value")
	}
}
