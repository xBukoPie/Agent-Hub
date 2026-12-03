package updater

import "testing"

func TestUpdateAckArgumentsAcceptsOnlyLoopbackAndCompleteToken(t *testing.T) {
	validToken := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	address, token := updateAckArguments([]string{
		"Agent-Hub.exe",
		"--agenthub-update-ack=127.0.0.1:43121",
		"--agenthub-update-token=" + validToken,
	})
	if address != "127.0.0.1:43121" || token != validToken {
		t.Fatalf("unexpected parsed acknowledgement: %q %q", address, token)
	}
}

func TestUpdateAckArgumentsRejectsNonLoopbackAndMalformedValues(t *testing.T) {
	tests := [][]string{
		{"Agent-Hub.exe", "--agenthub-update-ack=192.168.1.2:43121", "--agenthub-update-token=" + string(make([]byte, 64))},
		{"Agent-Hub.exe", "--agenthub-update-ack=127.0.0.1:43121"},
		{"Agent-Hub.exe", "--agenthub-update-ack=127.0.0.1:43121", "--agenthub-update-token=short"},
		{"Agent-Hub.exe", "--agenthub-update-ack=http://127.0.0.1:43121/ack", "--agenthub-update-token=0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"},
	}
	for _, args := range tests {
		if address, token := updateAckArguments(args); address != "" || token != "" {
			t.Fatalf("expected invalid acknowledgement args to be ignored, got %q %q", address, token)
		}
	}
}
