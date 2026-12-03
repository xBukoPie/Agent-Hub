package updater

// HandoffRequest is a one-time, local update-helper request. The helper independently
// verifies the signed manifest and installer digest using its own embedded trust root.
type HandoffRequest struct {
	Version string `json:"version"`
	InstallDir string `json:"installDir"`
	InstallerPath string `json:"installerPath"`
	AssetName string `json:"assetName"`
	Manifest []byte `json:"manifest"`
	Signatures []byte `json:"signatures"`
	ParentPID int `json:"parentPid"`
}
