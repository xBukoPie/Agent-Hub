package appservice

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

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
	if err := second.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("ServiceStartup() error = %v", err)
	}
	if got := second.GetAppearance(); got != want {
		t.Fatalf("GetAppearance() after startup = %#v, want %#v", got, want)
	}
}

func TestAppInfoAndHealth(t *testing.T) {
	service := New(config.NewStore(filepath.Join(t.TempDir(), "settings.json")), nil)

	info := service.GetAppInfo()
	if info.Name != ApplicationName || info.Version == "" || info.Platform == "" || info.Architecture == "" {
		t.Fatalf("GetAppInfo() returned incomplete metadata: %#v", info)
	}
	if health := service.GetHealth(); health.Status != "ok" || health.Timestamp.IsZero() {
		t.Fatalf("GetHealth() returned invalid health: %#v", health)
	}
}
