//go:build !windows

package credentials

import "context"

// UnsupportedStore keeps non-Windows development builds compilable while
// making it explicit that secure system credential storage is unavailable.
type UnsupportedStore struct{}

func NewSystemStore() Store {
	return UnsupportedStore{}
}

func (UnsupportedStore) Set(context.Context, string, string) error {
	return ErrUnavailable
}

func (UnsupportedStore) Get(context.Context, string) (string, error) {
	return "", ErrUnavailable
}

func (UnsupportedStore) Delete(context.Context, string) error {
	return ErrUnavailable
}
