package providerservice

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
)

// validateAudioRequest enforces both halves of audio compatibility:
// the selected model must declare audio input, and the adapter must be able
// to transmit every exact MIME type attached to this request.
func (s *Service) validateAudioRequest(
	ctx context.Context,
	provider providerconfig.Provider,
	adapter modelgateway.Provider,
	modelID string,
	messages []modelgateway.Message,
) error {
	var requiredTypes []string
	seen := make(map[string]struct{})
	var totalBytes int
	for _, message := range messages {
		for _, attachment := range message.AudioAttachments {
			if len(attachment.Data) == 0 {
				return errors.New("audio attachment is empty")
			}
			totalBytes += len(attachment.Data)
			if totalBytes > modelgateway.MaxAudioInputBytes {
				return errors.New("combined audio attachments exceed the 25 MiB provider request limit")
			}
			mediaType := strings.ToLower(strings.TrimSpace(attachment.MIMEType))
			if mediaType == "" {
				return errors.New("audio attachment MIME type is missing")
			}
			if _, exists := seen[mediaType]; !exists {
				seen[mediaType] = struct{}{}
				requiredTypes = append(requiredTypes, mediaType)
			}
		}
	}
	if len(requiredTypes) == 0 {
		return nil
	}

	transport, ok := adapter.(modelgateway.AudioInputProvider)
	if !ok {
		return errors.New("the selected provider adapter does not support audio input transport")
	}
	for _, mediaType := range requiredTypes {
		if !transport.SupportsAudioInput(mediaType) {
			return fmt.Errorf("the selected provider adapter cannot transport audio MIME type %q", mediaType)
		}
	}

	models, err := s.providerModels(ctx, provider, false)
	if err != nil {
		return fmt.Errorf("verify selected model audio capability: %w", err)
	}
	for _, model := range models {
		if model.Ref.ID != modelID {
			continue
		}
		if !modelDeclaresAudioInput(model) {
			return errors.New("the selected model does not explicitly declare audio input support")
		}
		return nil
	}
	return errors.New("the selected model is no longer present in the provider catalog")
}

func modelDeclaresAudioInput(model modelgateway.Model) bool {
	supported := model.CapabilitiesKnown && model.Capabilities.AudioInput
	for _, detail := range model.CapabilityDetails {
		if detail.Operation != modelgateway.OperationAudioUnderstanding ||
			detail.Direction != modelgateway.CapabilityInput ||
			detail.Modality != modelgateway.ModalityAudio {
			continue
		}
		if detail.Verification == modelgateway.CapabilityUnsupported ||
			detail.Verification == modelgateway.CapabilityStale {
			return false
		}
		if detail.Verification == modelgateway.CapabilityDeclared ||
			detail.Verification == modelgateway.CapabilityVerified {
			supported = true
		}
	}
	return supported
}
