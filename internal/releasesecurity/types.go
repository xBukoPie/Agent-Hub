package releasesecurity

import "encoding/json"

const (
	SignatureThreshold = 2
	RequiredActiveKeys = 3
	MaxManifestBytes   = 256 * 1024
	MaxSignatureBytes  = 16 * 1024
	MaxAssetBytes      = 1 << 30
)

type TrustedKey struct {
	ID        string `json:"id"`
	PublicKey string `json:"publicKey"`
}

type Keyring struct {
	Epoch         uint64       `json:"epoch"`
	Keys          []TrustedKey `json:"keys"`
	RevokedKeyIDs []string     `json:"revokedKeyIds"`
}

type Manifest struct {
	SchemaVersion int     `json:"schemaVersion"`
	Version       string  `json:"version"`
	Channel       string  `json:"channel"`
	PublishedAt   string  `json:"publishedAt"`
	Assets        []Asset `json:"assets"`
}

type Asset struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type SignatureSet struct {
	Signatures []Signature `json:"signatures"`
}

type Signature struct {
	KeyID     string `json:"keyId"`
	Signature string `json:"signature"`
}

func MarshalCanonical(value any) ([]byte, error) {
	return json.Marshal(value)
}
