package skills

import (
	"errors"
	"reflect"
	"testing"
)

func testSkill(name string, scope Scope, agentID string) InstalledSkill {
	return InstalledSkill{
		Metadata: Metadata{Name: name, Description: "A test skill"},
		Scope: scope,
		AgentID: agentID,
		Trust: TrustUnreviewed,
	}
}

func TestMetadataValidate(t *testing.T) {
	valid := Metadata{Name: "code-review", Description: "Review code changes."}
	if err := valid.Validate("code-review"); err != nil {
		t.Fatalf("valid metadata rejected: %v", err)
	}
	invalid := []Metadata{
		{Name: "Code-Review", Description: "Review code."},
		{Name: "bad--name", Description: "Review code."},
		{Name: "valid-name", Description: ""},
		{Name: "valid-name", Description: string(make([]byte, 1025))},
	}
	for _, item := range invalid {
		if err := item.Validate(""); !errors.Is(err, ErrInvalidMetadata) {
			t.Errorf("expected ErrInvalidMetadata for %#v, got %v", item, err)
		}
	}
	if err := valid.Validate("different-directory"); !errors.Is(err, ErrInvalidMetadata) {
		t.Fatalf("expected directory mismatch error, got %v", err)
	}
}

func TestInstalledSkillScopeValidation(t *testing.T) {
	if err := testSkill("global-skill", ScopeGlobal, "agent-a").Validate(); !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("expected invalid global scope, got %v", err)
	}
	if err := testSkill("agent-skill", ScopeAgent, "").Validate(); !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("expected missing agent ID error, got %v", err)
	}
	if err := testSkill("agent-skill", ScopeAgent, "../outside").Validate(); !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("expected unsafe agent ID error, got %v", err)
	}
}

func TestResolveEffectiveSkillsGlobalDefaultsAndAgentOverrides(t *testing.T) {
	global := []InstalledSkill{
		testSkill("research", ScopeGlobal, ""),
		testSkill("writing", ScopeGlobal, ""),
	}
	local := []InstalledSkill{
		testSkill("game-dev", ScopeAgent, "agent-a"),
		testSkill("private-only", ScopeAgent, "agent-b"),
	}
	assignments := AgentAssignments{
		AgentID: "agent-a",
		GlobalEnabled: map[string]bool{"writing": false},
	}
	got, err := ResolveEffectiveSkills("agent-a", global, local, assignments)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(got))
	for _, skill := range got {
		names = append(names, skill.Metadata.Name)
	}
	want := []string{"game-dev", "research"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("effective skills = %v, want %v", names, want)
	}
}

func TestResolveEffectiveSkillsAgentLocalCanBeDisabled(t *testing.T) {
	local := []InstalledSkill{testSkill("game-dev", ScopeAgent, "agent-a")}
	got, err := ResolveEffectiveSkills("agent-a", nil, local, AgentAssignments{
		AgentID: "agent-a",
		LocalEnabled: map[string]bool{"game-dev": false},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("expected disabled local skill to be excluded, got %d", len(got))
	}
}

func TestResolveEffectiveSkillsReportsNameConflict(t *testing.T) {
	global := []InstalledSkill{testSkill("research", ScopeGlobal, "")}
	local := []InstalledSkill{testSkill("research", ScopeAgent, "agent-a")}
	_, err := ResolveEffectiveSkills("agent-a", global, local, AgentAssignments{AgentID: "agent-a"})
	if !errors.Is(err, ErrSkillConflict) {
		t.Fatalf("expected ErrSkillConflict, got %v", err)
	}
}

func TestResolveEffectiveSkillsCanUseLocalWhenGlobalDisabled(t *testing.T) {
	global := []InstalledSkill{testSkill("research", ScopeGlobal, "")}
	local := []InstalledSkill{testSkill("research", ScopeAgent, "agent-a")}
	got, err := ResolveEffectiveSkills("agent-a", global, local, AgentAssignments{
		AgentID: "agent-a",
		GlobalEnabled: map[string]bool{"research": false},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Scope != ScopeAgent {
		t.Fatalf("expected local replacement after global disable, got %#v", got)
	}
}

func TestResolveEffectiveSkillsExcludesBlockedPackages(t *testing.T) {
	blocked := testSkill("unsafe-import", ScopeGlobal, "")
	blocked.Trust = TrustBlocked
	got, err := ResolveEffectiveSkills("agent-a", []InstalledSkill{blocked}, nil, AgentAssignments{AgentID: "agent-a"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("blocked skill must not be effective, got %#v", got)
	}
}

func TestValidateAgentID(t *testing.T) {
	for _, value := range []string{"agent-a", "Agent_02", "agent.3", "a"} {
		if err := ValidateAgentID(value); err != nil {
			t.Errorf("valid agent ID %q rejected: %v", value, err)
		}
	}
	for _, value := range []string{"", ".", "..", "../agent", "agent/a", " agent", "agent ", "agent\\name", "agent\nname"} {
		if err := ValidateAgentID(value); err == nil {
			t.Errorf("invalid agent ID %q accepted", value)
		}
	}
}
