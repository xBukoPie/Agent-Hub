package releaseclient

import (
	"errors"
	"testing"
)

func TestEmbeddedTrustFailsClosedUntilProductionKeysAreProvisioned(t *testing.T) {
	_, err := LoadEmbeddedKeyring()
	if !errors.Is(err, ErrTrustNotProvisioned) {
		t.Fatalf("expected explicit unprovisioned trust error, got %v", err)
	}
}
