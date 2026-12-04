package modelgateway

import (
	"context"
	"errors"
	"encoding/json"
)

// ErrStreamingUnsupported indicates the endpoint explicitly rejected the
// streaming mode before producing a completion. Callers may safely retry once
// through the provider's ordinary generation method.
var ErrStreamingUnsupported = errors.New("provider does not support streaming")

type ProviderID string

type MessageRole string

const (
	RoleSystem    MessageRole = "system"
	RoleUser      MessageRole = "user"
	RoleAssistant MessageRole = "assistant"
	RoleTool      MessageRole = "tool"
)

type ModelRef struct {
	ProviderID ProviderID `json:"providerId"`
	ID         string     `json:"id"`
}

type ProviderDescriptor struct {
	ID   ProviderID `json:"id"`
	Name string     `json:"name"`
}

type ModelCapabilities struct {
	TextInput       bool `json:"textInput"`
	TextOutput      bool `json:"textOutput"`
	ImageInput      bool `json:"imageInput"`
	AudioInput      bool `json:"audioInput"`
	AudioOutput     bool `json:"audioOutput"`
	ToolCalling     bool `json:"toolCalling"`
	StructuredOutput bool `json:"structuredOutput"`
}

type ModelAvailability string

const (
	AvailabilityUnknown     ModelAvailability = "unknown"
	AvailabilityAvailable   ModelAvailability = "available"
	AvailabilityUnavailable ModelAvailability = "unavailable"
)

// ModelStatus describes what is currently known about a model. Provider
// discovery alone produces LISTED, not READY; READY requires a successful
// user-requested generation. Pricing remains a separate, authoritative axis.
type ModelStatus string

const (
	ModelStatusListed ModelStatus = "listed"
	ModelStatusReady ModelStatus = "ready"
	ModelStatusPaid ModelStatus = "paid"
	ModelStatusExhausted ModelStatus = "exhausted"
	ModelStatusUnavailable ModelStatus = "unavailable"
	ModelStatusTemporaryError ModelStatus = "temporary_error"
)

type PricingStatus string

const (
	PricingUnknown PricingStatus = "unknown"
	PricingFree    PricingStatus = "free"
	PricingPaid    PricingStatus = "paid"
)

type ModelPricing struct {
	Status          PricingStatus `json:"status"`
	Currency        string        `json:"currency,omitempty"`
	InputPerMillion  *float64      `json:"inputPerMillion,omitempty"`
	OutputPerMillion *float64      `json:"outputPerMillion,omitempty"`
}

type Model struct {
	Ref          ModelRef           `json:"ref"`
	Status       ModelStatus        `json:"status,omitempty"`
	Name         string             `json:"name"`
	Description  string             `json:"description,omitempty"`
	Capabilities ModelCapabilities  `json:"capabilities"`
	CapabilitiesKnown bool           `json:"capabilitiesKnown"`
	CapabilityDetails []CapabilityDetail `json:"capabilityDetails,omitempty"`
	Availability ModelAvailability  `json:"availability"`
	Pricing      ModelPricing       `json:"pricing"`
	ContextWindow int               `json:"contextWindow,omitempty"`
	MaxOutputTokens int             `json:"maxOutputTokens,omitempty"`
}

// ImageAttachment carries a validated image data URL through the provider-neutral
// message contract. Provider adapters reject formats they do not support.
type ImageAttachment struct {
	Name string `json:"name"`
	MIMEType string `json:"mimeType"`
	DataURL string `json:"dataUrl"`
}

// AudioAttachment carries original audio bytes and their declared MIME type.
// The bytes are never transcoded by the gateway or provider adapters.
type AudioAttachment struct {
	Name string `json:"name"`
	MIMEType string `json:"mimeType"`
	Data []byte `json:"data"`
}

// VideoAttachment carries original video bytes; adapters must explicitly support its container.
type VideoAttachment struct {
	Name string `json:"name"`
	MIMEType string `json:"mimeType"`
	Data []byte `json:"data"`
}

type Message struct {
	Role       MessageRole `json:"role"`
	Content    string      `json:"content"`
	Attachments []ImageAttachment `json:"attachments,omitempty"`
	AudioAttachments []AudioAttachment `json:"audioAttachments,omitempty"`
	VideoAttachments []VideoAttachment `json:"videoAttachments,omitempty"`
	Name       string      `json:"name,omitempty"`
	ToolCallID string      `json:"toolCallId,omitempty"`
	ToolCalls  []ToolCall  `json:"toolCalls,omitempty"`
}

type ToolDefinition struct {
	Type     string         `json:"type"`
	Function ToolFunction   `json:"function"`
}

type ToolFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

type ToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function ToolCallFunction `json:"function"`
}

type ToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// AudioInputProvider is optional. It describes transport support separately
// from model capability metadata; both must be satisfied before routing audio.
type AudioInputProvider interface {
	SupportsAudioInput(mimeType string) bool
}

// VideoInputProvider advertises native transport support independently of model metadata.
type VideoInputProvider interface {
	SupportsVideoInput(mimeType string) bool
}

// ToolCallingProvider is optional. Providers without this interface continue
// to support ordinary text generation but are not advertised as tool-capable.
type ToolCallingProvider interface {
	GenerateWithTools(ctx context.Context, request GenerateRequest) (GenerateResponse, error)
}

type GenerateRequest struct {
	Model            ModelRef  `json:"model"`
	Messages         []Message `json:"messages"`
	Temperature      *float64  `json:"temperature,omitempty"`
	MaxOutputTokens  *int      `json:"maxOutputTokens,omitempty"`
	Tools            []ToolDefinition `json:"tools,omitempty"`
	ToolChoice       string            `json:"toolChoice,omitempty"`
}

type TokenUsage struct {
	InputTokens  int `json:"inputTokens"`
	OutputTokens int `json:"outputTokens"`
}

type GenerateResponse struct {
	Model ModelRef   `json:"model"`
	Text  string     `json:"text"`
	ToolCalls []ToolCall `json:"toolCalls,omitempty"`
	Usage TokenUsage `json:"usage"`
}

// Provider is the adapter boundary between the gateway and a provider API.
// Implementations own provider-specific authentication, HTTP behavior,
// response mapping, and model discovery.
type Provider interface {
	Descriptor() ProviderDescriptor
	ListModels(ctx context.Context) ([]Model, error)
	Generate(ctx context.Context, request GenerateRequest) (GenerateResponse, error)
}

// StreamingProvider is an optional provider capability. Adapters that do not
// implement it continue to use Provider.Generate without a second request.
type StreamingProvider interface {
	GenerateStream(ctx context.Context, request GenerateRequest, onChunk func(string)) (GenerateResponse, error)
}


// ProviderAPIError is implemented by adapters to expose provider-neutral
// HTTP/API failure details to the gateway without leaking adapter-specific
// error types into routing and service code.
type ProviderAPIError interface {
	error
	HTTPStatusCode() int
	ProviderCode() string
	ProviderMessage() string
	RetryDelay() string
}

// EffectiveStatus returns the explicit status when present, otherwise a
// conservative compatibility mapping for catalogs written before status
// tracking existed. A provider-listed model is never assumed READY.
func (m Model) EffectiveStatus() ModelStatus {
	switch m.Status {
	case ModelStatusListed, ModelStatusReady, ModelStatusPaid, ModelStatusExhausted, ModelStatusUnavailable, ModelStatusTemporaryError:
		return m.Status
	}
	if m.Pricing.Status == PricingPaid {
		return ModelStatusPaid
	}
	if m.Availability == AvailabilityUnavailable {
		return ModelStatusUnavailable
	}
	return ModelStatusListed
}
