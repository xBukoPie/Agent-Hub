//go:build !windows

package credentials

import (
	"context"
	"errors"
	"testing"
)

func TestUnsupportedStoreReturnsUnavailable(t *testing.T) {
	if err := (UnsupportedStore{}).Set(context.Background(), "provider", "secret"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Set() error = %v", err)
	}
}
