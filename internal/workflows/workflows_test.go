package workflows

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func validDefinition() Definition {
	return Definition{
		ID: "daily-review",
		Name: "Daily review",
		Description: "Summarize and review a project.",
		Steps: []Step{
			{ID: "collect", Title: "Collect updates", AgentID: "researcher", Prompt: "Collect the latest project updates."},
			{ID: "summarize", Title: "Summarize updates", AgentID: "writer", Prompt: "Summarize the collected updates."},
		},
	}
}

func TestDefinitionValidate(t *testing.T) {
	if err := validDefinition().Validate(); err != nil { t.Fatalf("valid definition rejected: %v", err) }
}

func TestDefinitionRejectsInvalidAndDuplicateSteps(t *testing.T) {
	cases := []struct{name string; mutate func(*Definition)}{
		{"missing steps", func(d *Definition) { d.Steps = nil }},
		{"invalid agent", func(d *Definition) { d.Steps[0].AgentID = "../agent" }},
		{"duplicate step", func(d *Definition) { d.Steps[1].ID = d.Steps[0].ID }},
		{"blank prompt", func(d *Definition) { d.Steps[0].Prompt = "  " }},
		{"oversized prompt", func(d *Definition) { d.Steps[0].Prompt = string(make([]byte, MaxStepPromptBytes+1)) }},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			definition := validDefinition()
			test.mutate(&definition)
			if err := definition.Validate(); !errors.Is(err, ErrInvalidWorkflow) {
				t.Fatalf("expected ErrInvalidWorkflow, got %v", err)
			}
		})
	}
}

func TestStoreSaveListGetDelete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "workflows.json")
	store, err := OpenStore(path)
	if err != nil { t.Fatal(err) }
	saved, err := store.Save(validDefinition())
	if err != nil { t.Fatal(err) }
	if saved.ID != "daily-review" { t.Fatalf("unexpected saved ID %q", saved.ID) }
	items, err := store.List()
	if err != nil || len(items) != 1 { t.Fatalf("List() = %d, %v", len(items), err) }
	got, err := store.Get(saved.ID)
	if err != nil || len(got.Steps) != 2 { t.Fatalf("Get() = %#v, %v", got, err) }
	got.Steps[0].Prompt = "mutated copy"
	again, err := store.Get(saved.ID)
	if err != nil { t.Fatal(err) }
	if again.Steps[0].Prompt == "mutated copy" { t.Fatal("Get returned a mutable store reference") }
	if err := store.Delete(saved.ID); err != nil { t.Fatal(err) }
	if _, err := store.Get(saved.ID); !errors.Is(err, ErrNotFound) { t.Fatalf("expected ErrNotFound, got %v", err) }
	if _, err := os.Stat(path); err != nil { t.Fatalf("store file missing: %v", err) }
}

func TestStoreRejectsUnknownFieldsAndUnsupportedSchema(t *testing.T) {
	for name, content := range map[string]string{
		"unknown field": `{"schemaVersion":1,"definitions":[],"unexpected":true}`,
		"unsupported schema": `{"schemaVersion":2,"definitions":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "workflows.json")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil { t.Fatal(err) }
			if _, err := OpenStore(path); err == nil { t.Fatal("expected malformed store to be rejected") }
		})
	}
}
