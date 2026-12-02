package skillservice

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/xBukoPie/Agent-Hub/internal/skills"
)

// UninstallSkill removes one managed installation. Global uninstalls remove
// only that global package and its per-agent global overrides; agent-local
// uninstalls affect only the selected agent. Package data is first renamed
// into quarantine so registry/assignment failures can restore it.
func (s *Service) UninstallSkill(agentID string, scope skills.Scope, skillName string) error {
	if scope != skills.ScopeGlobal && scope != skills.ScopeAgent {
		return skills.ErrInvalidScope
	}
	if scope == skills.ScopeAgent {
		if err := skills.ValidateAgentID(agentID); err != nil { return err }
	} else {
		agentID = ""
	}
	if !validSkillName(skillName) {
		return errors.New("valid skill name is required")
	}

	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()

	item, index, registry, err := s.findSkillLocked(scope, agentID, skillName)
	if err != nil {
		return err
	}
	root, err := filepath.Abs(s.root)
	if err != nil {
		return err
	}
	expectedParent := filepath.Join(root, "global")
	if scope == skills.ScopeAgent {
		expectedParent = filepath.Join(root, "agents", item.AgentID)
	}
	expectedRoot := filepath.Join(expectedParent, item.Metadata.Name)
	actualRoot, err := filepath.Abs(item.Root)
	if err != nil || filepath.Clean(actualRoot) != filepath.Clean(expectedRoot) {
		return fmt.Errorf("%w: registered skill path does not match its managed installation scope", skills.ErrUnsafeSkillPath)
	}
	if err := verifyRealDirectoryPath(root, expectedParent); err != nil {
		return err
	}
	info, err := os.Lstat(actualRoot)
	if err != nil {
		return fmt.Errorf("inspect installed skill before uninstall: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("%w: installed skill must be a real directory", skills.ErrUnsafeSkillPath)
	}

	assignments, err := s.store.LoadAssignments()
	if err != nil {
		return fmt.Errorf("load skill assignments before uninstall: %w", err)
	}
	cleanedAssignments := cloneSkillAssignments(assignments)
	for i := range cleanedAssignments {
		if scope == skills.ScopeGlobal {
			delete(cleanedAssignments[i].GlobalEnabled, skillName)
		}
		if scope == skills.ScopeAgent && cleanedAssignments[i].AgentID == item.AgentID {
			delete(cleanedAssignments[i].LocalEnabled, skillName)
		}
	}

	stageRoot := s.skillUpdateStageRoot(item)
	var stageQuarantine string
	{
		stageInfo, statErr := os.Lstat(stageRoot)
		if statErr == nil {
			if err := verifyRealDirectoryPath(root, filepath.Dir(stageRoot)); err != nil {
				return err
			}
			if stageInfo.Mode()&os.ModeSymlink != 0 || !stageInfo.IsDir() {
				return fmt.Errorf("%w: staged skill update must be a real directory", skills.ErrUnsafeSkillPath)
			}
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return fmt.Errorf("inspect staged update before uninstall: %w", statErr)
		}
	}

	if err := verifyRealDirectoryPath(root, expectedParent); err != nil {
		return err
	}
	packageQuarantine, err := quarantineManagedDirectory(expectedParent, actualRoot)
	if err != nil {
		return fmt.Errorf("preserve installed skill before uninstall: %w", err)
	}
	rollback := func(cause error) error {
		var rollbackErrors []string
		if stageQuarantine != "" {
			if restoreErr := os.Rename(stageQuarantine, stageRoot); restoreErr != nil {
				rollbackErrors = append(rollbackErrors, "restore staged update: "+restoreErr.Error())
			}
		}
		if restoreErr := os.Rename(packageQuarantine, actualRoot); restoreErr != nil {
			rollbackErrors = append(rollbackErrors, "restore installed package: "+restoreErr.Error())
		}
		if len(rollbackErrors) > 0 {
			return fmt.Errorf("%w; uninstall rollback incomplete: %s", cause, strings.Join(rollbackErrors, "; "))
		}
		return cause
	}

	{
		if _, statErr := os.Lstat(stageRoot); statErr == nil {
			if err := verifyRealDirectoryPath(root, filepath.Dir(stageRoot)); err != nil {
				return rollback(err)
			}
			stageQuarantine, err = quarantineManagedDirectory(filepath.Dir(stageRoot), stageRoot)
			if err != nil {
				return rollback(fmt.Errorf("preserve staged update before uninstall: %w", err))
			}
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return rollback(fmt.Errorf("inspect staged update before uninstall: %w", statErr))
		}
	}

	nextRegistry := registry
	nextRegistry.Skills = append([]skills.InstalledSkill(nil), registry.Skills[:index]...)
	nextRegistry.Skills = append(nextRegistry.Skills, registry.Skills[index+1:]...)
	if err := s.store.SaveRegistry(nextRegistry); err != nil {
		return rollback(fmt.Errorf("remove skill from registry: %w", err))
	}
	if !reflect.DeepEqual(assignments, cleanedAssignments) {
		if err := s.store.SaveAssignments(cleanedAssignments); err != nil {
			if restoreErr := s.store.SaveRegistry(registry); restoreErr != nil {
				return rollback(fmt.Errorf("remove skill assignments: %v; restore registry: %w", err, restoreErr))
			}
			return rollback(fmt.Errorf("remove skill assignments: %w", err))
		}
	}

	s.setRegistry(nextRegistry)
	var cleanupErrors []string
	if err := os.RemoveAll(packageQuarantine); err != nil {
		cleanupErrors = append(cleanupErrors, "installed package quarantine: "+err.Error())
	}
	if stageQuarantine != "" {
		if err := os.RemoveAll(stageQuarantine); err != nil {
			cleanupErrors = append(cleanupErrors, "staged update quarantine: "+err.Error())
		}
	}
	if len(cleanupErrors) > 0 {
		return fmt.Errorf("skill was uninstalled, but quarantine cleanup needs attention: %s", strings.Join(cleanupErrors, "; "))
	}
	return nil
}

// quarantineManagedDirectory moves a real managed directory to a unique
// sibling path. The rename stays on the same volume and can be rolled back.
func quarantineManagedDirectory(parent, target string) (string, error) {
	info, err := os.Lstat(target)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return "", fmt.Errorf("%w: quarantine target must be a real directory", skills.ErrUnsafeSkillPath)
	}
	temp, err := os.MkdirTemp(parent, ".skill-uninstall-*")
	if err != nil {
		return "", err
	}
	if err := os.Remove(temp); err != nil {
		return "", err
	}
	if err := os.Rename(target, temp); err != nil {
		return "", err
	}
	return temp, nil
}

func cloneSkillAssignments(source []skills.AgentAssignments) []skills.AgentAssignments {
	cloned := make([]skills.AgentAssignments, len(source))
	for i, assignment := range source {
		cloned[i].AgentID = assignment.AgentID
		if assignment.GlobalEnabled != nil {
			cloned[i].GlobalEnabled = make(map[string]bool, len(assignment.GlobalEnabled))
			for name, enabled := range assignment.GlobalEnabled {
				cloned[i].GlobalEnabled[name] = enabled
			}
		}
		if assignment.LocalEnabled != nil {
			cloned[i].LocalEnabled = make(map[string]bool, len(assignment.LocalEnabled))
			for name, enabled := range assignment.LocalEnabled {
				cloned[i].LocalEnabled[name] = enabled
			}
		}
	}
	return cloned
}
