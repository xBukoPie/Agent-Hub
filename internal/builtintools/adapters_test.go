package builtintools

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/toolregistry"
	"github.com/xBukoPie/Agent-Hub/internal/usageledger"
)

func runGrantedTool(t *testing.T, id, input string) json.RawMessage {
	t.Helper()
	registry := toolregistry.NewRegistry()
	var registerErr error
	switch id {
	case "utility.text":
		registerErr = registerText(registry)
	case "utility.json":
		registerErr = registerJSON(registry)
	default:
		t.Fatalf("unknown test tool %q", id)
	}
	if registerErr != nil { t.Fatal(registerErr) }

	dir := t.TempDir()
	permissions, err := toolregistry.OpenPermissionStore(filepath.Join(dir, "permissions.json"))
	if err != nil { t.Fatal(err) }
	audit, err := toolregistry.OpenAuditStore(filepath.Join(dir, "audit.jsonl"))
	if err != nil { t.Fatal(err) }
	defer audit.Close()

	service := toolregistry.NewService(registry, permissions, usageledger.New(), audit, executionpolicy.Default)
	t.Cleanup(func() { _ = service.ServiceShutdown() })
	if err := service.SetAgentToolPermission("test-agent", id, true); err != nil { t.Fatal(err) }
	started, err := service.StartToolCall("test-agent", id, input, "")
	if err != nil { t.Fatal(err) }
	if started.Status != "running" { t.Fatalf("tool did not start: %#v", started) }

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		result, err := service.GetToolExecution(started.ExecutionID)
		if err != nil { t.Fatal(err) }
		if result.Status != "running" {
			if result.Status != "completed" { t.Fatalf("tool failed: %#v", result) }
			return result.Output
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("tool did not complete before timeout")
	return nil
}

func TestTextUtilityAnalyzeAndNormalize(t *testing.T) {
	var analyzed textOutput
	output := runGrantedTool(t, "utility.text", `{"operation":"analyze","text":"hello 世界\nsecond line"}`)
	if err := json.Unmarshal(output, &analyzed); err != nil { t.Fatal(err) }
	if analyzed.Characters != 20 || analyzed.Words != 4 || analyzed.Lines != 2 {
		t.Fatalf("unexpected text analysis: %#v", analyzed)
	}

	var normalized textOutput
	output = runGrantedTool(t, "utility.text", `{"operation":"normalize_whitespace","text":"  one\n\t two   three "}`)
	if err := json.Unmarshal(output, &normalized); err != nil { t.Fatal(err) }
	if normalized.Result != "one two three" { t.Fatalf("normalized text = %q", normalized.Result) }
}

func TestJSONUtilityFormatsAndListsKeys(t *testing.T) {
	var pretty jsonOutput
	output := runGrantedTool(t, "utility.json", `{"operation":"pretty","json":"{\"b\":2,\"a\":1}"}`)
	if err := json.Unmarshal(output, &pretty); err != nil { t.Fatal(err) }
	if !pretty.Valid || pretty.Result == "" { t.Fatalf("unexpected pretty result: %#v", pretty) }

	var keys jsonOutput
	output = runGrantedTool(t, "utility.json", `{"operation":"keys","json":"{\"b\":2,\"a\":1}"}`)
	if err := json.Unmarshal(output, &keys); err != nil { t.Fatal(err) }
	if len(keys.Keys) != 2 || keys.Keys[0] != "a" || keys.Keys[1] != "b" {
		t.Fatalf("unexpected JSON keys: %#v", keys.Keys)
	}
}

func TestJSONUtilityRejectsTrailingValues(t *testing.T) {
	registry := toolregistry.NewRegistry()
	if err := registerJSON(registry); err != nil { t.Fatal(err) }
	dir := t.TempDir()
	permissions, err := toolregistry.OpenPermissionStore(filepath.Join(dir, "permissions.json"))
	if err != nil { t.Fatal(err) }
	audit, err := toolregistry.OpenAuditStore(filepath.Join(dir, "audit.jsonl"))
	if err != nil { t.Fatal(err) }
	defer audit.Close()
	service := toolregistry.NewService(registry, permissions, usageledger.New(), audit, executionpolicy.Default)
	t.Cleanup(func() { _ = service.ServiceShutdown() })
	if err := service.SetAgentToolPermission("test-agent", "utility.json", true); err != nil { t.Fatal(err) }
	started, err := service.StartToolCall("test-agent", "utility.json", `{"operation":"validate","json":"{} {}"}`, "")
	if err != nil { t.Fatal(err) }
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		result, getErr := service.GetToolExecution(started.ExecutionID)
		if getErr != nil { t.Fatal(getErr) }
		if result.Status != "running" {
			if result.Status != "failed" { t.Fatalf("expected malformed JSON to fail, got %#v", result) }
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("malformed JSON call did not finish")
}
