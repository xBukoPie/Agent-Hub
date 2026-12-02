package skillservice

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/skills"
)

func reviewTestSkill(t *testing.T, service *Service, agentID string, scope skills.Scope, name string) {
	t.Helper()
	preview, err := service.PreviewSkillInstructions(agentID, scope, name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.MarkSkillReviewed(agentID, scope, name, preview.Checksum); err != nil {
		t.Fatal(err)
	}
}

func TestPrepareAgentSkillContextLoadsOnlyExplicitReviewedSkills(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "global", "", "research", "Research information.")
	writeSkill(t, root, "global", "", "writing", "Write clearly.")
	writeSkill(t, root, "agents", "agent-a", "game-dev", "Build game features.")
	service := startTestService(t, root)
	reviewTestSkill(t, service, "agent-a", skills.ScopeGlobal, "research")
	reviewTestSkill(t, service, "agent-a", skills.ScopeGlobal, "writing")
	reviewTestSkill(t, service, "agent-a", skills.ScopeAgent, "game-dev")

	context, err := service.PrepareAgentSkillContext("agent-a", []string{"game-dev", "research"})
	if err != nil {
		t.Fatal(err)
	}
	if len(context.Skills) != 2 || context.Skills[0].Name != "game-dev" || context.Skills[1].Name != "research" {
		t.Fatalf("expected deterministic selected-only context, got %#v", context.Skills)
	}
	if !strings.Contains(context.SecurityNote, "untrusted") || context.Skills[0].Trust != string(skills.TrustReviewed) {
		t.Fatalf("missing trust boundary metadata: %#v", context)
	}
	for _, item := range context.Skills {
		if item.Name == "writing" {
			t.Fatal("unselected skill was loaded")
		}
	}
}

func TestPrepareAgentSkillContextRejectsUnavailableOrUnreviewedSkill(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "global", "", "research", "Research information.")
	writeSkill(t, root, "global", "", "writing", "Write clearly.")
	service := startTestService(t, root)
	reviewTestSkill(t, service, "agent-a", skills.ScopeGlobal, "research")

	if _, err := service.PrepareAgentSkillContext("agent-a", []string{"missing"}); err == nil {
		t.Fatal("expected unknown skill to be rejected")
	}
	if _, err := service.PrepareAgentSkillContext("agent-a", []string{"writing"}); err == nil {
		t.Fatal("expected unreviewed skill to be rejected")
	}
	if _, err := service.PrepareAgentSkillContext("agent-a", []string{"research", "writing"}); err == nil {
		t.Fatal("expected mixed valid/invalid selection to fail atomically")
	}
}

func TestPrepareAgentSkillContextHonorsDisabledAssignments(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "global", "", "research", "Research information.")
	service := startTestService(t, root)
	reviewTestSkill(t, service, "agent-a", skills.ScopeGlobal, "research")
	if _, err := service.SetGlobalSkillEnabled("agent-a", "research", false); err != nil {
		t.Fatal(err)
	}
	if _, err := service.PrepareAgentSkillContext("agent-a", []string{"research"}); err == nil {
		t.Fatal("disabled skill must not be activated")
	}
}

func TestPrepareAgentSkillContextRejectsDuplicatesAndBounds(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "global", "", "research", "Research information.")
	service := startTestService(t, root)
	reviewTestSkill(t, service, "agent-a", skills.ScopeGlobal, "research")
	if _, err := service.PrepareAgentSkillContext("agent-a", []string{"research", "research"}); err == nil {
		t.Fatal("duplicate selection must be rejected")
	}
	tooMany := make([]string, maxAgentContextSkills+1)
	for i := range tooMany {
		tooMany[i] = "research"
	}
	if _, err := service.PrepareAgentSkillContext("agent-a", tooMany); err == nil {
		t.Fatal("oversized selection must be rejected")
	}
}

func TestPrepareAgentSkillContextRejectsChangedPackage(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "global", "", "research", "Research information.")
	service := startTestService(t, root)
	reviewTestSkill(t, service, "agent-a", skills.ScopeGlobal, "research")
	path := filepath.Join(root, "global", "research", "SKILL.md")
	if err := os.WriteFile(path, []byte("---\nname: research\ndescription: Research information.\n---\nChanged after review.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := service.PrepareAgentSkillContext("agent-a", []string{"research"}); err == nil {
		t.Fatal("changed package must not enter agent context")
	}
	installed, err := service.ListInstalledSkills()
	if err != nil {
		t.Fatal(err)
	}
	if installed[0].Trust != skills.TrustUnreviewed {
		t.Fatalf("changed package trust was not reset: %#v", installed[0])
	}
}
