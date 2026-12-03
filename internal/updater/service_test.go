package updater

import (
	"strings"
	"testing"
)

func TestCheckForUpdatesFailsClosedWhenTrustIsUnavailable(t *testing.T) {
	service := New(nil)
	status, err := service.CheckForUpdates()
	if err == nil {
		t.Fatal("expected update checks to fail while publisher trust is unavailable")
	}
	if status.State != "error" || status.CanInstall {
		t.Fatalf("update service did not fail closed: %+v", status)
	}
	if !strings.Contains(status.Message, "supported only on Windows") && !strings.Contains(status.Message, "trusted publisher keys are not configured") {
		t.Fatalf("unexpected fail-closed message: %q", status.Message)
	}
}
