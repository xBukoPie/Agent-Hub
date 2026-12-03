package integrations

import (
	"os/exec"
	"path/filepath"
	"strings"
)

// CLIAgentInfo reports whether a supported coding-agent executable is available
// on PATH. Discovery never starts the executable or requests its version.
type CLIAgentInfo struct {
	ID string `json:"id"`
	Name string `json:"name"`
	Executable string `json:"executable"`
	Path string `json:"path,omitempty"`
	Detected bool `json:"detected"`
	Status string `json:"status"`
}

var supportedCLIAgents = []struct {
	id string
	name string
	executable string
}{
	{id:"claude-code",name:"Claude Code",executable:"claude"},
	{id:"openai-codex",name:"OpenAI Codex CLI",executable:"codex"},
	{id:"gemini-cli",name:"Gemini CLI",executable:"gemini"},
	{id:"opencode",name:"OpenCode",executable:"opencode"},
}

// DiscoverCLIAgents is an explicit, read-only PATH lookup. It does not execute
// discovered programs, probe versions, authenticate, or start agent sessions.
func (s *Service) DiscoverCLIAgents() []CLIAgentInfo {
	items:=make([]CLIAgentInfo,0,len(supportedCLIAgents))
	for _,candidate:=range supportedCLIAgents {
		item:=CLIAgentInfo{ID:candidate.id,Name:candidate.name,Executable:candidate.executable,Status:"not_found"}
		path,err:=exec.LookPath(candidate.executable)
		if err==nil && strings.TrimSpace(path)!="" {
			if absolute,absErr:=filepath.Abs(path); absErr==nil { path=absolute }
			item.Path=filepath.Clean(path)
			item.Detected=true
			item.Status="detected_not_executed"
		}
		items=append(items,item)
	}
	return items
}
