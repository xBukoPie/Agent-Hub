package skillservice

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/skills"
)

func TestUninstallGlobalSkillPreservesAgentLocalCopiesAndCleansGlobalOverrides(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "global", "", "research", "Global research.")
	writeSkill(t, root, "agents", "agent-a", "research", "Agent A research.")
	writeSkill(t, root, "agents", "agent-b", "research", "Agent B research.")
	service := startTestService(t, root)

	if _, err := service.SetGlobalSkillEnabled("agent-a", "research", false); err != nil { t.Fatal(err) }
	if _, err := service.SetGlobalSkillEnabled("agent-b", "research", true); err != nil { t.Fatal(err) }
	if _, err := service.SetAgentSkillEnabled("agent-a", "research", false); err != nil { t.Fatal(err) }

	if err := service.UninstallSkill("agent-a", skills.ScopeGlobal, "research"); err != nil { t.Fatal(err) }
	if _, err := os.Stat(filepath.Join(root, "global", "research")); !os.IsNotExist(err) {
		t.Fatalf("global package should be removed, stat error: %v", err)
	}
	for _, agentID := range []string{"agent-a", "agent-b"} {
		if _, err := os.Stat(filepath.Join(root, "agents", agentID, "research", "SKILL.md")); err != nil {
			t.Fatalf("agent-local copy for %s should remain: %v", agentID, err)
		}
		assignments, err := service.GetAgentSkillAssignments(agentID)
		if err != nil { t.Fatal(err) }
		if _, exists := assignments.GlobalEnabled["research"]; exists {
			t.Fatalf("global override should be removed for %s: %#v", agentID, assignments)
		}
		if agentID == "agent-a" {
			if enabled, exists := assignments.LocalEnabled["research"]; !exists || enabled {
				t.Fatalf("agent-local override must remain unchanged: %#v", assignments)
			}
		}
	}
	installed, err := service.ListInstalledSkills()
	if err != nil { t.Fatal(err) }
	if len(installed) != 2 { t.Fatalf("expected two local copies to remain, got %#v", installed) }
}

func TestUninstallAgentLocalSkillAffectsOnlySelectedAgent(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "global", "", "game-dev", "Global game development.")
	writeSkill(t, root, "agents", "agent-a", "game-dev", "Agent A game development.")
	writeSkill(t, root, "agents", "agent-b", "game-dev", "Agent B game development.")
	service := startTestService(t, root)
	if _, err := service.SetGlobalSkillEnabled("agent-a", "game-dev", false); err != nil { t.Fatal(err) }
	if _, err := service.SetAgentSkillEnabled("agent-a", "game-dev", false); err != nil { t.Fatal(err) }
	if _, err := service.SetAgentSkillEnabled("agent-b", "game-dev", true); err != nil { t.Fatal(err) }

	if err := service.UninstallSkill("agent-a", skills.ScopeAgent, "game-dev"); err != nil { t.Fatal(err) }
	if _, err := os.Stat(filepath.Join(root, "agents", "agent-a", "game-dev")); !os.IsNotExist(err) {
		t.Fatalf("selected agent package should be removed, stat error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "agents", "agent-b", "game-dev", "SKILL.md")); err != nil {
		t.Fatalf("other agent package must remain: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "global", "game-dev", "SKILL.md")); err != nil {
		t.Fatalf("global copy must remain: %v", err)
	}
	aAssignments, err := service.GetAgentSkillAssignments("agent-a")
	if err != nil { t.Fatal(err) }
	if _, exists := aAssignments.LocalEnabled["game-dev"]; exists {
		t.Fatalf("selected agent's local override should be removed: %#v", aAssignments)
	}
	if enabled, exists := aAssignments.GlobalEnabled["game-dev"]; !exists || enabled {
		t.Fatalf("global override must remain after local uninstall: %#v", aAssignments)
	}
	bAssignments, err := service.GetAgentSkillAssignments("agent-b")
	if err != nil { t.Fatal(err) }
	if !bAssignments.LocalEnabled["game-dev"] {
		t.Fatalf("other agent's assignment must remain: %#v", bAssignments)
	}
}

func TestUninstallRemovesStagedUpdateAndRegistryEntry(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "global", "", "research", "Research information.")
	service := startTestService(t, root)
	item, _ := prepareStagedUpdate(t, service, root, "research")
	stageRoot := service.skillUpdateStageRoot(item)
	if _, err := os.Stat(stageRoot); err != nil { t.Fatal(err) }

	if err := service.UninstallSkill("agent-a", skills.ScopeGlobal, "research"); err != nil { t.Fatal(err) }
	if _, err := os.Stat(stageRoot); !os.IsNotExist(err) {
		t.Fatalf("staged update should be removed, stat error: %v", err)
	}
	installed, err := service.ListInstalledSkills()
	if err != nil { t.Fatal(err) }
	if len(installed) != 0 { t.Fatalf("uninstalled skill remains registered: %#v", installed) }
}

func TestUninstallFailsClosedWhenAssignmentsCannotBeRead(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "global", "", "research", "Research information.")
	service := startTestService(t, root)
	if err := os.WriteFile(service.store.AssignmentsPath(), []byte("{invalid"), 0o600); err != nil { t.Fatal(err) }

	if err := service.UninstallSkill("agent-a", skills.ScopeGlobal, "research"); err == nil {
		t.Fatal("uninstall must fail if assignment state cannot be read safely")
	}
	if _, err := os.Stat(filepath.Join(root, "global", "research", "SKILL.md")); err != nil {
		t.Fatalf("failed uninstall must leave installed package untouched: %v", err)
	}
}

func TestUninstallRejectsRegistryPathOutsideManagedScope(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "global", "", "research", "Research information.")
	service := startTestService(t, root)
	registry, err := service.store.LoadRegistry()
	if err != nil { t.Fatal(err) }
	outside := t.TempDir()
	registry.Skills[0].Root = outside
	if err := service.store.SaveRegistry(registry); err != nil { t.Fatal(err) }
	service.setRegistry(registry)

	if err := service.UninstallSkill("agent-a", skills.ScopeGlobal, "research"); err == nil {
		t.Fatal("uninstall must reject a registry path outside its expected managed scope")
	}
	if _, err := os.Stat(filepath.Join(root, "global", "research", "SKILL.md")); err != nil {
		t.Fatalf("rejected uninstall must not remove the real package: %v", err)
	}
}
