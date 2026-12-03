package releaseclient

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/xBukoPie/Agent-Hub/internal/releasesecurity"
)

var ErrTrustNotProvisioned = errors.New("production release trust keys have not been provisioned")

//go:embed trusted-keys.json
var embeddedTrust []byte

// LoadEmbeddedKeyring returns the public trust root compiled into this application.
// The checked-in bootstrap file intentionally contains no keys until independent
// production key custodians provision and review all three public keys.
func LoadEmbeddedKeyring() (releasesecurity.Keyring, error) {
	var keyring releasesecurity.Keyring
	decoder := json.NewDecoder(bytes.NewReader(embeddedTrust))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&keyring); err != nil {
		return keyring, fmt.Errorf("decode embedded release trust: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return keyring, errors.New("embedded release trust contains trailing JSON")
	}
	if keyring.Epoch == 0 || len(keyring.Keys) != releasesecurity.RequiredActiveKeys {
		return keyring, ErrTrustNotProvisioned
	}
	return keyring, nil
}
