package swarm

import "testing"

func TestParseGeneratedPlanAcceptsValidGraph(t *testing.T) {
	raw := `{"name":"Research team","description":"Prepare a short report","tasks":[{"id":"research","title":"Research sources","agentId":"researcher","prompt":"Find and summarize relevant sources.","dependsOn":[]},{"id":"write","title":"Write report","agentId":"writer","prompt":"Write a report using the research output.","dependsOn":["research"]}]}`
	plan, err := parseGeneratedPlan(raw, []string{"researcher", "writer"})
	if err != nil {
		t.Fatalf("parseGeneratedPlan returned error: %v", err)
	}
	if len(plan.Tasks) != 2 || plan.Tasks[1].DependsOn[0] != "research" {
		t.Fatalf("unexpected plan: %#v", plan)
	}
}

func TestParseGeneratedPlanRejectsUnknownAgent(t *testing.T) {
	raw := `{"name":"Team","tasks":[{"id":"task-a","title":"Do work","agentId":"outside","prompt":"Do the work.","dependsOn":[]}]}`
	if _, err := parseGeneratedPlan(raw, []string{"member"}); err == nil {
		t.Fatal("expected an unknown agent assignment to be rejected")
	}
}

func TestParseGeneratedPlanRejectsDependencyCycle(t *testing.T) {
	raw := `{"name":"Team","tasks":[{"id":"task-a","title":"A","agentId":"member","prompt":"Do A.","dependsOn":["task-b"]},{"id":"task-b","title":"B","agentId":"member","prompt":"Do B.","dependsOn":["task-a"]}]}`
	if _, err := parseGeneratedPlan(raw, []string{"member"}); err == nil {
		t.Fatal("expected a cyclic graph to be rejected")
	}
}

func TestParseGeneratedPlanRejectsUnknownFieldsAndTrailingContent(t *testing.T) {
	unknown := `{"name":"Team","tasks":[{"id":"task-a","title":"A","agentId":"member","prompt":"Do A.","dependsOn":[]}],"executeNow":true}`
	if _, err := parseGeneratedPlan(unknown, []string{"member"}); err == nil {
		t.Fatal("expected unknown fields to be rejected")
	}
	trailing := `{"name":"Team","tasks":[{"id":"task-a","title":"A","agentId":"member","prompt":"Do A.","dependsOn":[]}]} extra`
	if _, err := parseGeneratedPlan(trailing, []string{"member"}); err == nil {
		t.Fatal("expected trailing content to be rejected")
	}
}

func TestParseGeneratedPlanAcceptsJSONCodeFence(t *testing.T) {
	raw := " ```json\n" + `{"name":"Team","tasks":[{"id":"task-a","title":"A","agentId":"member","prompt":"Do A.","dependsOn":[]}]}` + "\n``` "
	if _, err := parseGeneratedPlan(raw, []string{"member"}); err != nil {
		t.Fatalf("expected a complete JSON code fence to be accepted: %v", err)
	}
}
