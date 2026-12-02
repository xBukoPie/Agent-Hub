package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/modelrouter"
)

func TestLoadReturnsDefaultsWhenFileDoesNotExist(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "settings.json"))

	got, err := store.Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got.SchemaVersion != CurrentSchemaVersion {
		t.Fatalf("SchemaVersion = %d, want %d", got.SchemaVersion, CurrentSchemaVersion)
	}
	if got.RoutingPreference != modelrouter.PreferenceBalance { t.Fatalf("routing preference default = %q", got.RoutingPreference) }
	if !got.Appearance.ShowHints {
		t.Fatal("ShowHints default should be true")
	}
	if got.ExecutionPolicy.Mode != executionpolicy.ModeAutomatic || got.ExecutionPolicy.BudgetWindow != executionpolicy.WindowMonthly {
		t.Fatalf("execution policy defaults = %#v", got.ExecutionPolicy)
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "settings.json")
	store := NewStore(path)
	want := Settings{
		SchemaVersion: CurrentSchemaVersion,
		Appearance: Appearance{
			CompactMode: true,
			ShowHints: false,
			ReduceMotion: true,
		},
		ExecutionPolicy: executionpolicy.Default(),
		RoutingPreference: modelrouter.PreferenceBalance,
	}

	if err := store.Save(want); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	got, err := store.Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Load() = %#v, want %#v", got, want)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("settings file was not created: %v", err)
	}
}

func TestLoadRejectsMalformedJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte("{invalid"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(path).Load(); err == nil {
		t.Fatal("Load() expected an error for malformed JSON")
	}
}

func TestLoadRejectsFutureSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"schemaVersion":99}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(path).Load(); err == nil {
		t.Fatal("Load() expected an error for a future schema")
	}
}


func TestLoadMigratesSettingsWithoutExecutionPolicy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte("{\"schemaVersion\":1,\"appearance\":{\"showHints\":false}}"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := NewStore(path).Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got.SchemaVersion != CurrentSchemaVersion {
		t.Fatalf("schema version = %d, want %d", got.SchemaVersion, CurrentSchemaVersion)
	}
	if got.ExecutionPolicy.Mode != executionpolicy.ModeAutomatic ||
		got.ExecutionPolicy.BudgetWindow != executionpolicy.WindowMonthly {
		t.Fatalf("migrated execution policy = %#v", got.ExecutionPolicy)
	}
	if got.Appearance.ShowHints {
		t.Fatal("existing appearance preference was not preserved")
	}
}


func TestUpdatePreservesIndependentSettingsFields(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "settings.json"))
	settings, err := store.Update(func(settings *Settings) error {
		settings.ExecutionPolicy.Mode = executionpolicy.ModeApproval
		return nil
	})
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	settings, err = store.Update(func(settings *Settings) error {
		settings.Appearance.CompactMode = true
		return nil
	})
	if err != nil {
		t.Fatalf("second Update() error = %v", err)
	}
	if settings.ExecutionPolicy.Mode != executionpolicy.ModeApproval || !settings.Appearance.CompactMode {
		t.Fatalf("independent settings were not preserved: %#v", settings)
	}
}

func TestRoutingPreferencePersistsAndMigrates(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "settings.json"))
	updated, err := store.Update(func(settings *Settings) error {
		settings.RoutingPreference = modelrouter.PreferenceIntelligence
		return nil
	})
	if err != nil { t.Fatal(err) }
	if updated.RoutingPreference != modelrouter.PreferenceIntelligence { t.Fatalf("preference = %q", updated.RoutingPreference) }
	loaded, err := store.Load()
	if err != nil { t.Fatal(err) }
	if loaded.RoutingPreference != modelrouter.PreferenceIntelligence { t.Fatalf("reloaded preference = %q", loaded.RoutingPreference) }
}
