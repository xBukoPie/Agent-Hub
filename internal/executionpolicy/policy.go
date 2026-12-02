package executionpolicy

import "errors"

type Mode string

const (
	ModeAutomatic  Mode = "automatic"
	ModeApproval   Mode = "approval"
	ModeManual     Mode = "manual"
)

var ErrInvalidPolicy = errors.New("invalid execution policy")

type Policy struct {
	Mode                         Mode    `json:"mode"`
	AllowExternalProviders       bool    `json:"allowExternalProviders"`
	RequireApprovalForExternalData bool  `json:"requireApprovalForExternalData"`
	RequireApprovalForUnknownCost bool   `json:"requireApprovalForUnknownCost"`
	MaxEstimatedCost             float64 `json:"maxEstimatedCost,omitempty"`
	MaxRequests                  int     `json:"maxRequests,omitempty"`
	MaxTokens                    int     `json:"maxTokens,omitempty"`
}

func Default() Policy {
	return Policy{
		Mode: ModeAutomatic,
		AllowExternalProviders: true,
		RequireApprovalForExternalData: true,
		RequireApprovalForUnknownCost: true,
	}
}

func (p Policy) Validate() error {
	switch p.Mode {
	case ModeAutomatic, ModeApproval, ModeManual:
	default:
		return ErrInvalidPolicy
	}
	if p.MaxEstimatedCost < 0 || p.MaxRequests < 0 || p.MaxTokens < 0 {
		return ErrInvalidPolicy
	}
	return nil
}

// Resolve combines policy layers. The strictest mode wins, resource ceilings
// take the smallest positive value, and permissions can only be restricted
// by a lower-level override.
func Resolve(global Policy, project *Policy, task *Policy) (Policy, error) {
	if err := global.Validate(); err != nil {
		return Policy{}, err
	}
	resolved := global
	for _, layer := range []*Policy{project, task} {
		if layer == nil {
			continue
		}
		if err := layer.Validate(); err != nil {
			return Policy{}, err
		}
		if restrictionRank(layer.Mode) > restrictionRank(resolved.Mode) {
			resolved.Mode = layer.Mode
		}
		resolved.AllowExternalProviders = resolved.AllowExternalProviders && layer.AllowExternalProviders
		resolved.RequireApprovalForExternalData = resolved.RequireApprovalForExternalData || layer.RequireApprovalForExternalData
		resolved.RequireApprovalForUnknownCost = resolved.RequireApprovalForUnknownCost || layer.RequireApprovalForUnknownCost
		resolved.MaxEstimatedCost = minimumPositive(resolved.MaxEstimatedCost, layer.MaxEstimatedCost)
		resolved.MaxRequests = minimumPositiveInt(resolved.MaxRequests, layer.MaxRequests)
		resolved.MaxTokens = minimumPositiveInt(resolved.MaxTokens, layer.MaxTokens)
	}
	return resolved, nil
}

func restrictionRank(mode Mode) int {
	switch mode {
	case ModeAutomatic:
		return 0
	case ModeApproval:
		return 1
	case ModeManual:
		return 2
	default:
		return 3
	}
}

func minimumPositive(a, b float64) float64 {
	if a <= 0 { return b }
	if b <= 0 || a < b { return a }
	return b
}

func minimumPositiveInt(a, b int) int {
	if a <= 0 { return b }
	if b <= 0 || a < b { return a }
	return b
}
