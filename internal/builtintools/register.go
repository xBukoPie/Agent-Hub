package builtintools

import "github.com/xBukoPie/Agent-Hub/internal/toolregistry"

// Register installs the compiled-in, local-only utility adapters.
func Register(registry *toolregistry.Registry) error {
	if err := registerCalculator(registry); err != nil {
		return err
	}
	if err := registerText(registry); err != nil {
		return err
	}
	return registerJSON(registry)
}
