//go:build windows

package credentials

import (
	"context"
	"errors"
	"fmt"
	"syscall"

	"github.com/danieljoos/wincred"
)

const errorNotFound syscall.Errno = 1168

type WindowsStore struct{}

func NewSystemStore() Store {
	return WindowsStore{}
}

func (WindowsStore) Set(ctx context.Context, providerID, secret string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	target, err := TargetName(providerID)
	if err != nil {
		return err
	}
	if err := validateSecret(secret); err != nil {
		return err
	}

	credential := wincred.NewGenericCredential(target)
	credential.CredentialBlob = []byte(secret)
	if err := credential.Write(); err != nil {
		return fmt.Errorf("write provider credential to Windows Credential Manager: %w", err)
	}
	return nil
}

func (WindowsStore) Get(ctx context.Context, providerID string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	target, err := TargetName(providerID)
	if err != nil {
		return "", err
	}
	credential, err := wincred.GetGenericCredential(target)
	if err != nil {
		if errors.Is(err, errorNotFound) {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("read provider credential from Windows Credential Manager: %w", err)
	}
	return string(credential.CredentialBlob), nil
}

func (WindowsStore) Delete(ctx context.Context, providerID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	target, err := TargetName(providerID)
	if err != nil {
		return err
	}
	credential, err := wincred.GetGenericCredential(target)
	if err != nil {
		if errors.Is(err, errorNotFound) {
			return nil
		}
		return fmt.Errorf("locate provider credential in Windows Credential Manager: %w", err)
	}
	if err := credential.Delete(); err != nil {
		return fmt.Errorf("delete provider credential from Windows Credential Manager: %w", err)
	}
	return nil
}
