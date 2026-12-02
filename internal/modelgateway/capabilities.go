package modelgateway

import (
	"errors"
	"strings"
	"time"
)

// Modality identifies the data type consumed or produced by an operation.
type Modality string

const (
	ModalityText  Modality = "text"
	ModalityImage Modality = "image"
	ModalityAudio Modality = "audio"
	ModalityVideo Modality = "video"
	Modality3D    Modality = "3d"
	ModalityData  Modality = "data"
)

// CapabilityOperation is intentionally operation-specific. Input support does
// not imply output support, and one operation (for example transcription) does
// not imply every operation within the same modality.
type CapabilityOperation string

const (
	OperationTextGeneration       CapabilityOperation = "text-generation"
	OperationImageUnderstanding   CapabilityOperation = "image-understanding"
	OperationImageGeneration      CapabilityOperation = "image-generation"
	OperationImageEditing         CapabilityOperation = "image-editing"
	OperationAudioUnderstanding   CapabilityOperation = "audio-understanding"
	OperationTranscription        CapabilityOperation = "transcription"
	OperationSpeechGeneration     CapabilityOperation = "speech-generation"
	OperationAudioGeneration      CapabilityOperation = "audio-generation"
	OperationVideoUnderstanding   CapabilityOperation = "video-understanding"
	OperationVideoGeneration      CapabilityOperation = "video-generation"
	OperationVideoTransformation  CapabilityOperation = "video-transformation"
	Operation3DGeneration         CapabilityOperation = "3d-generation"
	OperationTextureGeneration    CapabilityOperation = "texture-generation"
	OperationRigging              CapabilityOperation = "rigging"
	OperationAnimation            CapabilityOperation = "animation"
	OperationEmbeddings           CapabilityOperation = "embeddings"
	OperationReranking            CapabilityOperation = "reranking"
	OperationToolCalling          CapabilityOperation = "tool-calling"
	OperationStructuredOutput     CapabilityOperation = "structured-output"
)

type CapabilityDirection string

const (
	CapabilityInput  CapabilityDirection = "input"
	CapabilityOutput CapabilityDirection = "output"
)

type CapabilitySource string

const (
	CapabilitySourceProviderAPI      CapabilitySource = "provider-api"
	CapabilitySourceProviderDocs     CapabilitySource = "provider-docs"
	CapabilitySourceAdapter          CapabilitySource = "adapter"
	CapabilitySourceUser             CapabilitySource = "user"
	CapabilitySourceRuntime          CapabilitySource = "runtime"
)

type CapabilityVerification string

const (
	CapabilityUnknown     CapabilityVerification = "unknown"
	CapabilityDeclared    CapabilityVerification = "declared"
	CapabilityVerified    CapabilityVerification = "verified"
	CapabilityUnsupported CapabilityVerification = "unsupported"
	CapabilityStale       CapabilityVerification = "stale"
)

// CapabilityDetail records one supported operation and how that claim was
// obtained. LastObservedAt is omitted when no observation timestamp exists.
type CapabilityDetail struct {
	Operation      CapabilityOperation  `json:"operation"`
	Direction      CapabilityDirection  `json:"direction"`
	Modality       Modality              `json:"modality"`
	Verification   CapabilityVerification `json:"verification"`
	Source         CapabilitySource      `json:"source"`
	LastObservedAt *time.Time             `json:"lastObservedAt,omitempty"`
}

func (c CapabilityDetail) Validate() error {
	if strings.TrimSpace(string(c.Operation)) == "" {
		return errors.New("capability operation is required")
	}
	if c.Direction != CapabilityInput && c.Direction != CapabilityOutput {
		return errors.New("capability direction must be input or output")
	}
	switch c.Modality {
	case ModalityText, ModalityImage, ModalityAudio, ModalityVideo, Modality3D, ModalityData:
	default:
		return errors.New("unsupported capability modality")
	}
	switch c.Verification {
	case CapabilityUnknown, CapabilityDeclared, CapabilityVerified, CapabilityUnsupported, CapabilityStale:
	default:
		return errors.New("unsupported capability verification state")
	}
	switch c.Source {
	case CapabilitySourceProviderAPI, CapabilitySourceProviderDocs, CapabilitySourceAdapter, CapabilitySourceUser, CapabilitySourceRuntime:
	default:
		return errors.New("unsupported capability source")
	}
	return nil
}
