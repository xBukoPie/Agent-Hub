package swarm

import (
	"reflect"
	"testing"
)

func validDefinition() Definition {
	return Definition{
		ID: "content-team",
		Name: "Content team",
		MemberIDs: []string{"researcher", "writer", "reviewer"},
		Tasks: []Task{
			{ID: "review", Title: "Review", AgentID: "reviewer", Prompt: "Review the draft", DependsOn: []string{"draft"}},
			{ID: "draft", Title: "Draft", AgentID: "writer", Prompt: "Write a draft", DependsOn: []string{"research"}},
			{ID: "research", Title: "Research", AgentID: "researcher", Prompt: "Gather source material"},
		},
	}
}

func TestDefinitionValidatesAndOrdersDependenciesDeterministically(t *testing.T) {
	definition := validDefinition()
	if err := definition.Validate(); err != nil { t.Fatalf("Validate() error = %v", err) }
	order, err := TopologicalOrder(definition)
	if err != nil { t.Fatalf("TopologicalOrder() error = %v", err) }
	got := make([]string, len(order))
	for i, task := range order { got[i] = task.ID }
	want := []string{"research", "draft", "review"}
	if !reflect.DeepEqual(got, want) { t.Fatalf("order = %v, want %v", got, want) }
}

func TestDefinitionRejectsInvalidAssignmentsAndDependencies(t *testing.T) {
	tests := []struct{name string; mutate func(*Definition)}{
		{"agent outside team", func(d *Definition) { d.Tasks[0].AgentID = "not-a-member" }},
		{"unknown dependency", func(d *Definition) { d.Tasks[0].DependsOn = []string{"missing"} }},
		{"self dependency", func(d *Definition) { d.Tasks[0].DependsOn = []string{"review"} }},
		{"duplicate dependency", func(d *Definition) { d.Tasks[0].DependsOn = []string{"draft", "draft"} }},
		{"dependency cycle", func(d *Definition) { d.Tasks[2].DependsOn = []string{"review"} }},
		{"duplicate member", func(d *Definition) { d.MemberIDs = append(d.MemberIDs, "writer") }},
		{"duplicate task", func(d *Definition) { d.Tasks = append(d.Tasks, d.Tasks[0]) }},
		{"invalid identifier", func(d *Definition) { d.ID = "../bad" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			definition := validDefinition()
			test.mutate(&definition)
			if err := definition.Validate(); err == nil { t.Fatal("Validate() expected an error") }
		})
	}
}

func TestDefinitionEnforcesBounds(t *testing.T) {
	definition := validDefinition()
	definition.MemberIDs = []string{"a", "b", "c", "d", "e", "f", "g"}
	if err := definition.Validate(); err == nil { t.Fatal("expected oversized team to be rejected") }
	definition = validDefinition()
	definition.Tasks[0].Prompt = string(make([]byte, MaxTaskPromptBytes+1))
	if err := definition.Validate(); err == nil { t.Fatal("expected oversized prompt to be rejected") }
}
