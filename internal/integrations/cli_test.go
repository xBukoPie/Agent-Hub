package integrations

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestDiscoverCLIAgentsOnlyChecksPATH(t *testing.T) {
	dir:=t.TempDir()
	name:="claude"
	if runtime.GOOS=="windows" { name+=".exe"; t.Setenv("PATHEXT",".COM;.EXE;.BAT;.CMD") }
	if err:=os.WriteFile(filepath.Join(dir,name),[]byte("not executed"),0o700); err!=nil { t.Fatal(err) }
	t.Setenv("PATH",dir)
	service:=NewService(nil)
	items:=service.DiscoverCLIAgents()
	if len(items)!=len(supportedCLIAgents) { t.Fatalf("expected %d known CLIs, got %d",len(supportedCLIAgents),len(items)) }
	found:=false
	for _,item:=range items {
		if item.ID=="claude-code" {
			found=true
			if !item.Detected || item.Path=="" || item.Status!="detected_not_executed" { t.Fatalf("expected Claude Code to be detected without execution: %#v",item) }
		} else if item.Detected { t.Fatalf("unexpected executable detected in isolated PATH: %#v",item) }
	}
	if !found { t.Fatal("Claude Code descriptor was missing") }
}
