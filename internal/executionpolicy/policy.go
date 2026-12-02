package executionpolicy

import (
	"errors"
	"math"
)

type Mode string

const (
	ModeAutomatic Mode = "automatic"
	ModeApproval  Mode = "approval"
	ModeManual    Mode = "manual"

	WindowLifetime BudgetWindow = "lifetime"
	WindowDaily    BudgetWindow = "daily"
	WindowMonthly  BudgetWindow = "monthly"
)

type BudgetWindow string

var (
	ErrInvalidPolicy       = errors.New("invalid execution policy")
	ErrIncompatibleCostUnit = errors.New("cost limits use incompatible units")
)

// CostLimit is a ceiling expressed in one explicit unit, such as USD or
// provider:tripo:credits. Values in different units are never compared.
type CostLimit struct {
	Amount float64 `json:"amount"`
	Unit   string  `json:"unit"`
}

// Policy is a fully resolved policy. Use PolicyOverride for partial layers.
type Policy struct {
	Mode                           Mode       `json:"mode"`
	BudgetWindow                   BudgetWindow `json:"budgetWindow,omitempty"`
	AllowExternalProviders         bool       `json:"allowExternalProviders"`
	RequireApprovalForExternalData bool       `json:"requireApprovalForExternalData"`
	RequireApprovalForUnknownCost  bool       `json:"requireApprovalForUnknownCost"`
	MaxEstimatedCost               *CostLimit `json:"maxEstimatedCost,omitempty"`
	MaxRequests                    int        `json:"maxRequests,omitempty"`
	MaxTokens                      int        `json:"maxTokens,omitempty"`
}

// PolicyOverride represents only values explicitly set at a project or task
// level. Pointer fields preserve the difference between omitted and false/zero.
type PolicyOverride struct {
	Mode                           *Mode      `json:"mode,omitempty"`
	AllowExternalProviders         *bool      `json:"allowExternalProviders,omitempty"`
	RequireApprovalForExternalData *bool      `json:"requireApprovalForExternalData,omitempty"`
	RequireApprovalForUnknownCost  *bool      `json:"requireApprovalForUnknownCost,omitempty"`
	MaxEstimatedCost               *CostLimit `json:"maxEstimatedCost,omitempty"`
	MaxRequests                    *int       `json:"maxRequests,omitempty"`
	MaxTokens                      *int       `json:"maxTokens,omitempty"`
}

func Default() Policy {
	return Policy{
		Mode:                           ModeAutomatic,
		BudgetWindow:                   WindowMonthly,
		AllowExternalProviders:         true,
		RequireApprovalForExternalData: true,
		RequireApprovalForUnknownCost:  true,
	}
}

func (p Policy) Validate() error {
	if !validMode(p.Mode) || !validBudgetWindow(p.BudgetWindow) || p.MaxRequests < 0 || p.MaxTokens < 0 {
		return ErrInvalidPolicy
	}
	return validateCostLimit(p.MaxEstimatedCost)
}

func (p PolicyOverride) Validate() error {
	if p.Mode != nil && !validMode(*p.Mode) {
		return ErrInvalidPolicy
	}
	if p.MaxRequests != nil && *p.MaxRequests <= 0 {
		return ErrInvalidPolicy
	}
	if p.MaxTokens != nil && *p.MaxTokens <= 0 {
		return ErrInvalidPolicy
	}
	return validateCostLimit(p.MaxEstimatedCost)
}

// Resolve combines global settings with partial project and task overrides.
// Restrictions can be strengthened but never weakened by lower-level layers.
func Resolve(global Policy, project *PolicyOverride, task *PolicyOverride) (Policy, error) {
	if err := global.Validate(); err != nil {
		return Policy{}, err
	}
	resolved := clonePolicy(global)
	for _, layer := range []*PolicyOverride{project, task} {
		if layer == nil {
			continue
		}
		if err := layer.Validate(); err != nil {
			return Policy{}, err
		}
		if layer.Mode != nil && restrictionRank(*layer.Mode) > restrictionRank(resolved.Mode) {
			resolved.Mode = *layer.Mode
		}
		if layer.AllowExternalProviders != nil {
			resolved.AllowExternalProviders = resolved.AllowExternalProviders && *layer.AllowExternalProviders
		}
		if layer.RequireApprovalForExternalData != nil {
			resolved.RequireApprovalForExternalData = resolved.RequireApprovalForExternalData || *layer.RequireApprovalForExternalData
		}
		if layer.RequireApprovalForUnknownCost != nil {
			resolved.RequireApprovalForUnknownCost = resolved.RequireApprovalForUnknownCost || *layer.RequireApprovalForUnknownCost
		}
		if layer.MaxEstimatedCost != nil {
			if resolved.MaxEstimatedCost == nil {
				resolved.MaxEstimatedCost = cloneCostLimit(layer.MaxEstimatedCost)
			} else {
				if resolved.MaxEstimatedCost.Unit != layer.MaxEstimatedCost.Unit {
					return Policy{}, ErrIncompatibleCostUnit
				}
				if layer.MaxEstimatedCost.Amount < resolved.MaxEstimatedCost.Amount {
					resolved.MaxEstimatedCost.Amount = layer.MaxEstimatedCost.Amount
				}
			}
		}
		if layer.MaxRequests != nil {
			resolved.MaxRequests = minimumPositiveInt(resolved.MaxRequests, *layer.MaxRequests)
		}
		if layer.MaxTokens != nil {
			resolved.MaxTokens = minimumPositiveInt(resolved.MaxTokens, *layer.MaxTokens)
		}
	}
	return resolved, nil
}

func validMode(mode Mode) bool {
	return mode == ModeAutomatic || mode == ModeApproval || mode == ModeManual
}

func validBudgetWindow(window BudgetWindow) bool {
	return window == "" || window == WindowLifetime || window == WindowDaily || window == WindowMonthly
}

func validateCostLimit(limit *CostLimit) error {
	if limit == nil {
		return nil
	}
	if limit.Amount < 0 || math.IsNaN(limit.Amount) || math.IsInf(limit.Amount, 0) || limit.Unit == "" {
		return ErrInvalidPolicy
	}
	return nil
}

func clonePolicy(p Policy) Policy {
	p.MaxEstimatedCost = cloneCostLimit(p.MaxEstimatedCost)
	return p
}

func cloneCostLimit(limit *CostLimit) *CostLimit {
	if limit == nil {
		return nil
	}
	copy := *limit
	return &copy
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

func minimumPositiveInt(a, b int) int {
	if a <= 0 {
		return b
	}
	if b <= 0 || a < b {
		return a
	}
	return b
}
