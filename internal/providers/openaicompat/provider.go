package openaicompat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
)

const (
	defaultTimeout = 60 * time.Second
	maxResponseSize = 8 << 20
)

type APIKeySource interface {
	APIKey(ctx context.Context) (string, error)
}

type APIKeySourceFunc func(context.Context) (string, error)

func (f APIKeySourceFunc) APIKey(ctx context.Context) (string, error) {
	return f(ctx)
}

type Config struct {
	ID       modelgateway.ProviderID
	Name     string
	BaseURL  string
	APIKey   APIKeySource
	HTTPClient *http.Client
}

type Provider struct {
	id       modelgateway.ProviderID
	name     string
	baseURL  *url.URL
	apiKey   APIKeySource
	client   *http.Client
}

func New(config Config) (*Provider, error) {
	if strings.TrimSpace(string(config.ID)) == "" {
		return nil, errors.New("provider ID is required")
	}
	if strings.TrimSpace(config.Name) == "" {
		return nil, errors.New("provider name is required")
	}

	parsed, err := url.Parse(strings.TrimSpace(config.BaseURL))
	if err != nil {
		return nil, fmt.Errorf("parse provider base URL: %w", err)
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, errors.New("provider base URL must be an absolute HTTP or HTTPS URL")
	}
	if parsed.Scheme == "http" {
		hostname := strings.ToLower(parsed.Hostname())
		if hostname != "localhost" && net.ParseIP(hostname) == nil {
			return nil, errors.New("unencrypted HTTP is only allowed for localhost or loopback provider endpoints")
		}
		if ip := net.ParseIP(hostname); ip != nil && !ip.IsLoopback() {
			return nil, errors.New("unencrypted HTTP is only allowed for localhost or loopback provider endpoints")
		}
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("provider base URL must not contain credentials, query parameters, or a fragment")
	}
	if strings.Contains(parsed.Path, "..") {
		return nil, errors.New("provider base URL must not contain parent path segments")
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")

	client := config.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: defaultTimeout}
	}

	return &Provider{
		id: config.ID,
		name: strings.TrimSpace(config.Name),
		baseURL: parsed,
		apiKey: config.APIKey,
		client: client,
	}, nil
}

func (p *Provider) Descriptor() modelgateway.ProviderDescriptor {
	return modelgateway.ProviderDescriptor{ID: p.id, Name: p.name}
}

func (p *Provider) ListModels(ctx context.Context) ([]modelgateway.Model, error) {
	var payload struct {
		Data []struct {
			ID string `json:"id"`
			ContextLength int `json:"context_length"`
			ContextWindow int `json:"context_window"`
			MaxOutputTokens int `json:"max_output_tokens"`
			SupportedParameters []string `json:"supported_parameters"`
			Architecture *struct {
				InputModalities []string `json:"input_modalities"`
				OutputModalities []string `json:"output_modalities"`
			} `json:"architecture"`
			Capabilities *struct {
				ToolCalling *bool `json:"tool_calling"`
			} `json:"capabilities"`
		} `json:"data"`
	}
	if err := p.doJSON(ctx, http.MethodGet, "models", nil, &payload); err != nil {
		return nil, fmt.Errorf("discover models: %w", err)
	}

	models := make([]modelgateway.Model, 0, len(payload.Data))
	for _, item := range payload.Data {
		id := strings.TrimSpace(item.ID)
		if id == "" {
			return nil, errors.New("discover models: provider returned a model without an ID")
		}
		contextWindow := item.ContextWindow
		if contextWindow <= 0 {
			contextWindow = item.ContextLength
		}
		model := modelgateway.Model{
			Ref: modelgateway.ModelRef{ProviderID: p.id, ID: id},
			Name: id,
			ContextWindow: contextWindow,
			MaxOutputTokens: item.MaxOutputTokens,
			Availability: modelgateway.AvailabilityUnknown,
			Pricing: modelgateway.ModelPricing{Status: modelgateway.PricingUnknown},
		}

		// Architecture modality lists are provider-declared model metadata.
		// They describe input and output independently; missing lists stay unknown.
		if item.Architecture != nil {
			model.CapabilityDetails = append(model.CapabilityDetails,
				modalityCapabilityDetails(item.Architecture.InputModalities, modelgateway.CapabilityInput)...)
			model.CapabilityDetails = append(model.CapabilityDetails,
				modalityCapabilityDetails(item.Architecture.OutputModalities, modelgateway.CapabilityOutput)...)
		}
		// Only explicit model-level metadata is accepted. Adapter support for
		// the tool-calling API does not prove every model supports that feature.
		toolCallingDeclared := false
		if item.Capabilities != nil && item.Capabilities.ToolCalling != nil {
			toolCallingDeclared = true
			verification := modelgateway.CapabilityDeclared
			if !*item.Capabilities.ToolCalling {
				verification = modelgateway.CapabilityUnsupported
			}
			model.CapabilityDetails = append(model.CapabilityDetails, modelgateway.CapabilityDetail{
				Operation: modelgateway.OperationToolCalling,
				Direction: modelgateway.CapabilityInput,
				Modality: modelgateway.ModalityData,
				Verification: verification,
				Source: modelgateway.CapabilitySourceProviderAPI,
			})
		}
		if item.SupportedParameters != nil && !toolCallingDeclared {
			supportsTools := false
			for _, parameter := range item.SupportedParameters {
				switch strings.ToLower(strings.TrimSpace(parameter)) {
				case "tools", "tool_choice":
					supportsTools = true
				}
			}
			verification := modelgateway.CapabilityUnsupported
			if supportsTools {
				verification = modelgateway.CapabilityDeclared
			}
			model.CapabilityDetails = append(model.CapabilityDetails, modelgateway.CapabilityDetail{
				Operation: modelgateway.OperationToolCalling,
				Direction: modelgateway.CapabilityInput,
				Modality: modelgateway.ModalityData,
				Verification: verification,
				Source: modelgateway.CapabilitySourceProviderAPI,
			})
		}
		models = append(models, model)
	}
	return models, nil
}

func modalityCapabilityDetails(modalities []string, direction modelgateway.CapabilityDirection) []modelgateway.CapabilityDetail {
	if modalities == nil {
		return nil
	}
	details := make([]modelgateway.CapabilityDetail, 0, len(modalities))
	for _, raw := range modalities {
		modality := strings.ToLower(strings.TrimSpace(raw))
		var operation modelgateway.CapabilityOperation
		var kind modelgateway.Modality
		switch modality {
		case "text":
			continue // Text generation is already the adapter's baseline contract.
		case "image":
			kind = modelgateway.ModalityImage
			if direction == modelgateway.CapabilityInput {
				operation = modelgateway.OperationImageUnderstanding
			} else {
				operation = modelgateway.OperationImageGeneration
			}
		case "audio":
			kind = modelgateway.ModalityAudio
			if direction == modelgateway.CapabilityInput {
				operation = modelgateway.OperationAudioUnderstanding
			} else {
				operation = modelgateway.OperationSpeechGeneration
			}
		case "video":
			kind = modelgateway.ModalityVideo
			if direction == modelgateway.CapabilityInput {
				operation = modelgateway.OperationVideoUnderstanding
			} else {
				operation = modelgateway.OperationVideoGeneration
			}
		default:
			continue
		}
		details = append(details, modelgateway.CapabilityDetail{
			Operation: operation,
			Direction: direction,
			Modality: kind,
			Verification: modelgateway.CapabilityDeclared,
			Source: modelgateway.CapabilitySourceProviderAPI,
		})
	}
	return details
}

func (p *Provider) GenerateWithTools(ctx context.Context, request modelgateway.GenerateRequest) (modelgateway.GenerateResponse, error) {
	if err := rejectVideoAttachments(request.Messages); err != nil {
		return modelgateway.GenerateResponse{}, err
	}
	if err := validateAudioAttachments(request.Messages); err != nil {
		return modelgateway.GenerateResponse{}, err
	}
	if request.Model.ProviderID != p.id {
		return modelgateway.GenerateResponse{}, fmt.Errorf("request provider %q does not match adapter %q", request.Model.ProviderID, p.id)
	}
	if len(request.Tools) == 0 || len(request.Tools) > 16 {
		return modelgateway.GenerateResponse{}, errors.New("tool calling requires between 1 and 16 tool definitions")
	}
	messages := make([]chatMessage, 0, len(request.Messages))
	for _, message := range request.Messages {
		item := chatMessage{Role: string(message.Role), Content: providerMessageContent(message), Name: message.Name, ToolCallID: message.ToolCallID}
		for _, call := range message.ToolCalls {
			item.ToolCalls = append(item.ToolCalls, chatToolCall{
				ID: call.ID, Type: call.Type,
				Function: chatToolCallFunction{Name: call.Function.Name, Arguments: call.Function.Arguments},
			})
		}
		messages = append(messages, item)
	}
	tools := make([]chatTool, 0, len(request.Tools))
	for _, tool := range request.Tools {
		if tool.Type != "function" || strings.TrimSpace(tool.Function.Name) == "" || len(tool.Function.Parameters) == 0 {
			return modelgateway.GenerateResponse{}, errors.New("invalid function tool definition")
		}
		tools = append(tools, chatTool{Type: "function", Function: chatToolFunction{
			Name: tool.Function.Name, Description: tool.Function.Description, Parameters: tool.Function.Parameters,
		}})
	}
	choice := request.ToolChoice
	if choice == "" { choice = "auto" }
	payload := chatCompletionRequest{
		Model: request.Model.ID, Messages: messages, Temperature: request.Temperature,
		MaxTokens: request.MaxOutputTokens, Tools: tools, ToolChoice: choice,
	}
	var result chatCompletionResponse
	if err := p.doJSON(ctx, http.MethodPost, "chat/completions", payload, &result); err != nil {
		return modelgateway.GenerateResponse{}, fmt.Errorf("create tool-enabled chat completion: %w", err)
	}
	if len(result.Choices) == 0 {
		return modelgateway.GenerateResponse{}, errors.New("tool-enabled chat completion returned no choices")
	}
	choiceMessage := result.Choices[0].Message
	modelID := strings.TrimSpace(result.Model)
	if modelID == "" { modelID = request.Model.ID }
	response := modelgateway.GenerateResponse{
		Model: modelgateway.ModelRef{ProviderID: p.id, ID: modelID},
		Text: choiceMessage.Content,
		Usage: modelgateway.TokenUsage{InputTokens: result.Usage.PromptTokens, OutputTokens: result.Usage.CompletionTokens},
	}
	for _, call := range choiceMessage.ToolCalls {
		response.ToolCalls = append(response.ToolCalls, modelgateway.ToolCall{
			ID: call.ID, Type: call.Type,
			Function: modelgateway.ToolCallFunction{Name: call.Function.Name, Arguments: call.Function.Arguments},
		})
	}
	if strings.TrimSpace(response.Text) == "" && len(response.ToolCalls) == 0 {
		return modelgateway.GenerateResponse{}, errors.New("tool-enabled chat completion returned neither text nor tool calls")
	}
	return response, nil
}

func (p *Provider) Generate(ctx context.Context, request modelgateway.GenerateRequest) (modelgateway.GenerateResponse, error) {
	if err := rejectVideoAttachments(request.Messages); err != nil {
		return modelgateway.GenerateResponse{}, err
	}
	if err := validateAudioAttachments(request.Messages); err != nil {
		return modelgateway.GenerateResponse{}, err
	}
	if request.Model.ProviderID != p.id {
		return modelgateway.GenerateResponse{}, fmt.Errorf("request provider %q does not match adapter %q", request.Model.ProviderID, p.id)
	}

	messages := make([]chatMessage, 0, len(request.Messages))
	for _, message := range request.Messages {
		messages = append(messages, chatMessage{Role: string(message.Role), Content: providerMessageContent(message)})
	}
	payload := chatCompletionRequest{
		Model: request.Model.ID,
		Messages: messages,
		Temperature: request.Temperature,
		MaxTokens: request.MaxOutputTokens,
	}

	var result chatCompletionResponse
	if err := p.doJSON(ctx, http.MethodPost, "chat/completions", payload, &result); err != nil {
		return modelgateway.GenerateResponse{}, fmt.Errorf("create chat completion: %w", err)
	}
	if len(result.Choices) == 0 {
		return modelgateway.GenerateResponse{}, errors.New("create chat completion: provider returned no choices")
	}
	text := result.Choices[0].Message.Content
	if strings.TrimSpace(text) == "" {
		return modelgateway.GenerateResponse{}, errors.New("create chat completion: provider returned empty message content")
	}
	modelID := strings.TrimSpace(result.Model)
	if modelID == "" {
		modelID = request.Model.ID
	}

	return modelgateway.GenerateResponse{
		Model: modelgateway.ModelRef{ProviderID: p.id, ID: modelID},
		Text: text,
		Usage: modelgateway.TokenUsage{
			InputTokens: result.Usage.PromptTokens,
			OutputTokens: result.Usage.CompletionTokens,
		},
	}, nil
}


func (p *Provider) GenerateStream(ctx context.Context, request modelgateway.GenerateRequest, onChunk func(string)) (modelgateway.GenerateResponse, error) {
	if err := rejectVideoAttachments(request.Messages); err != nil {
		return modelgateway.GenerateResponse{}, err
	}
	if err := validateAudioAttachments(request.Messages); err != nil {
		return modelgateway.GenerateResponse{}, err
	}
	if request.Model.ProviderID != p.id {
		return modelgateway.GenerateResponse{}, fmt.Errorf("request provider %q does not match adapter %q", request.Model.ProviderID, p.id)
	}
	if strings.TrimSpace(request.Model.ID) == "" {
		return modelgateway.GenerateResponse{}, errors.New("model ID is required")
	}
	messages := make([]chatMessage, 0, len(request.Messages))
	for _, message := range request.Messages {
		messages = append(messages, chatMessage{Role: string(message.Role), Content: providerMessageContent(message)})
	}
	payload := chatCompletionRequest{
		Model: request.Model.ID, Messages: messages,
		Temperature: request.Temperature, MaxTokens: request.MaxOutputTokens, Stream: true,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return modelgateway.GenerateResponse{}, fmt.Errorf("encode streaming request: %w", err)
	}
	target := *p.baseURL
	target.Path = strings.TrimRight(target.Path, "/") + "/chat/completions"
	target.RawPath = ""
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(encoded))
	if err != nil {
		return modelgateway.GenerateResponse{}, fmt.Errorf("create streaming request: %w", err)
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Content-Type", "application/json")
	if p.apiKey != nil {
		key, keyErr := p.apiKey.APIKey(ctx)
		if keyErr != nil {
			return modelgateway.GenerateResponse{}, fmt.Errorf("retrieve provider credentials: %w", keyErr)
		}
		if key = strings.TrimSpace(key); key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
	}
	response, err := p.client.Do(req)
	if err != nil {
		return modelgateway.GenerateResponse{}, fmt.Errorf("send streaming request: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		data, readErr := io.ReadAll(io.LimitReader(response.Body, maxResponseSize+1))
		if readErr != nil { return modelgateway.GenerateResponse{}, fmt.Errorf("read provider error response: %w", readErr) }
		if len(data) > maxResponseSize { return modelgateway.GenerateResponse{}, fmt.Errorf("provider error response exceeds %d bytes", maxResponseSize) }
		providerErr := decodeHTTPError(response.StatusCode, response.Header, data)
		if (response.StatusCode == http.StatusBadRequest || response.StatusCode == http.StatusUnprocessableEntity) && streamingUnsupported(providerErr.Error()) {
			return modelgateway.GenerateResponse{}, fmt.Errorf("%w: %v", modelgateway.ErrStreamingUnsupported, providerErr)
		}
		return modelgateway.GenerateResponse{}, providerErr
	}

	if !strings.Contains(strings.ToLower(response.Header.Get("Content-Type")), "text/event-stream") {
		data, readErr := io.ReadAll(io.LimitReader(response.Body, maxResponseSize+1))
		if readErr != nil { return modelgateway.GenerateResponse{}, fmt.Errorf("read non-streaming completion: %w", readErr) }
		if len(data) > maxResponseSize { return modelgateway.GenerateResponse{}, fmt.Errorf("provider response exceeds %d bytes", maxResponseSize) }
		var completed chatCompletionResponse
		if err := json.Unmarshal(data, &completed); err != nil { return modelgateway.GenerateResponse{}, fmt.Errorf("decode non-streaming completion: %w", err) }
		if len(completed.Choices) == 0 { return modelgateway.GenerateResponse{}, errors.New("provider returned no completion choices") }
		text := completed.Choices[0].Message.Content
		if strings.TrimSpace(text) == "" { return modelgateway.GenerateResponse{}, errors.New("provider returned empty message content") }
		modelID := strings.TrimSpace(completed.Model)
		if modelID == "" { modelID = request.Model.ID }
		return modelgateway.GenerateResponse{
			Model: modelgateway.ModelRef{ProviderID:p.id, ID:modelID}, Text:text,
			Usage:modelgateway.TokenUsage{InputTokens:completed.Usage.PromptTokens, OutputTokens:completed.Usage.CompletionTokens},
		}, nil
	}

	var output strings.Builder
	var usage modelgateway.TokenUsage
	scanner := bufio.NewScanner(response.Body)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	totalBytes := 0
	dataLines := make([]string, 0, 1)
	processEvent := func() error {
		if len(dataLines) == 0 { return nil }
		data := strings.Join(dataLines, "\n")
		dataLines = dataLines[:0]
		if data == "[DONE]" { return nil }
		var event struct {
			Choices []struct {
				Delta struct { Content string `json:"content"` } `json:"delta"`
			} `json:"choices"`
			Usage *struct {
				PromptTokens int `json:"prompt_tokens"`
				CompletionTokens int `json:"completion_tokens"`
			} `json:"usage"`
			Error *struct { Message string `json:"message"` } `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			return fmt.Errorf("decode streaming event: %w", err)
		}
		if event.Error != nil {
			return fmt.Errorf("provider streaming error: %s", strings.TrimSpace(event.Error.Message))
		}
		if event.Usage != nil {
			usage = modelgateway.TokenUsage{InputTokens:event.Usage.PromptTokens, OutputTokens:event.Usage.CompletionTokens}
		}
		for _, choice := range event.Choices {
			chunk := choice.Delta.Content
			if chunk == "" { continue }
			output.WriteString(chunk)
			if onChunk != nil { onChunk(chunk) }
		}
		return nil
	}
	for scanner.Scan() {
		line := scanner.Text()
		totalBytes += len(line) + 1
		if totalBytes > maxResponseSize { return modelgateway.GenerateResponse{}, fmt.Errorf("provider stream exceeds %d bytes", maxResponseSize) }
		if line == "" {
			if err := processEvent(); err != nil { return modelgateway.GenerateResponse{Text:output.String(), Usage:usage}, err }
			continue
		}
		if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
		if err := ctx.Err(); err != nil { return modelgateway.GenerateResponse{Text:output.String(), Usage:usage}, err }
	}
	if err := scanner.Err(); err != nil { return modelgateway.GenerateResponse{Text:output.String(), Usage:usage}, fmt.Errorf("read provider stream: %w", err) }
	if err := processEvent(); err != nil { return modelgateway.GenerateResponse{Text:output.String(), Usage:usage}, err }
	if strings.TrimSpace(output.String()) == "" {
		return modelgateway.GenerateResponse{}, errors.New("provider stream returned no message content")
	}
	return modelgateway.GenerateResponse{
		Model:modelgateway.ModelRef{ProviderID:p.id, ID:request.Model.ID},
		Text:output.String(), Usage:usage,
	}, nil
}

func streamingUnsupported(message string) bool {
	message = strings.ToLower(message)
	if !strings.Contains(message, "stream") { return false }
	return strings.Contains(message, "not supported") ||
		strings.Contains(message, "unsupported") ||
		strings.Contains(message, "does not support") ||
		strings.Contains(message, "not support")
}

func (p *Provider) doJSON(ctx context.Context, method, endpoint string, body any, destination any) error {
	target := *p.baseURL
	target.Path = strings.TrimRight(target.Path, "/") + "/" + strings.TrimLeft(endpoint, "/")
	target.RawPath = ""

	var requestBody io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode provider request: %w", err)
		}
		requestBody = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, method, target.String(), requestBody)
	if err != nil {
		return fmt.Errorf("create provider request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if p.apiKey != nil {
		key, err := p.apiKey.APIKey(ctx)
		if err != nil {
			return fmt.Errorf("retrieve provider credentials: %w", err)
		}
		if key = strings.TrimSpace(key); key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
	}

	response, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("send provider request: %w", err)
	}
	defer response.Body.Close()

	data, err := io.ReadAll(io.LimitReader(response.Body, maxResponseSize+1))
	if err != nil {
		return fmt.Errorf("read provider response: %w", err)
	}
	if len(data) > maxResponseSize {
		return fmt.Errorf("provider response exceeds %d bytes", maxResponseSize)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return decodeHTTPError(response.StatusCode, response.Header, data)
	}
	if destination == nil {
		return nil
	}
	if err := json.Unmarshal(data, destination); err != nil {
		return fmt.Errorf("decode provider response: %w", err)
	}
	return nil
}

type HTTPError struct {
	StatusCode int
	Message string
	Type string
	Code string
	RetryAfter string
}

func (e *HTTPError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("provider returned HTTP %d", e.StatusCode)
	}
	return fmt.Sprintf("provider returned HTTP %d: %s", e.StatusCode, e.Message)
}

func (e *HTTPError) HTTPStatusCode() int { return e.StatusCode }
func (e *HTTPError) ProviderCode() string { return e.Code }
func (e *HTTPError) ProviderMessage() string { return e.Message }
func (e *HTTPError) RetryDelay() string { return e.RetryAfter }

func decodeHTTPError(status int, headers http.Header, data []byte) error {
	var payload struct {
		Error struct {
			Message string `json:"message"`
			Type string `json:"type"`
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(data, &payload)
	message := strings.TrimSpace(payload.Error.Message)
	if message == "" {
		message = strings.TrimSpace(string(data))
	}
	if len(message) > 1000 {
		message = message[:1000]
	}
	return &HTTPError{
		StatusCode: status,
		Message: message,
		Type: payload.Error.Type,
		Code: payload.Error.Code,
		RetryAfter: headers.Get("Retry-After"),
	}
}

type chatContentPart struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	ImageURL *chatImageURL `json:"image_url,omitempty"`
	InputAudio *chatInputAudio `json:"input_audio,omitempty"`
}

type chatImageURL struct {
	URL string `json:"url"`
}

type chatInputAudio struct {
	Data string `json:"data"`
	Format string `json:"format"`
}

// SupportsAudioInput reports the exact MIME types this chat-completions
// adapter can encode using the documented input_audio WAV/MP3 payload shape.
func (p *Provider) SupportsAudioInput(mimeType string) bool {
	_, ok := audioFormat(mimeType)
	return ok
}

func audioFormat(mimeType string) (string, bool) {
	return modelgateway.AudioFormatForMIME(mimeType)
}

func rejectVideoAttachments(messages []modelgateway.Message) error {
	for _, message := range messages {
		if len(message.VideoAttachments)>0 { return errors.New("OpenAI-compatible chat-completions transport does not support video attachments; no video bytes were sent") }
	}
	return nil
}

func validateAudioAttachments(messages []modelgateway.Message) error {
	for _, message := range messages {
		for _, attachment := range message.AudioAttachments {
			if _, ok := audioFormat(attachment.MIMEType); !ok {
				return fmt.Errorf("OpenAI-compatible chat transport does not support audio MIME type %q; supported formats are WAV and MP3", attachment.MIMEType)
			}
			if err := modelgateway.ValidateAudioAttachment(attachment); err != nil {
				return fmt.Errorf("validate audio attachment %q: %w", attachment.Name, err)
			}
		}
	}
	return nil
}

// providerMessageContent preserves the string form for text-only turns and
// uses content parts when images or audio are attached.
func providerMessageContent(message modelgateway.Message) any {
	if len(message.Attachments) == 0 && len(message.AudioAttachments) == 0 {
		return message.Content
	}
	parts := make([]chatContentPart, 0, len(message.Attachments)+len(message.AudioAttachments)+1)
	if strings.TrimSpace(message.Content) != "" {
		parts = append(parts, chatContentPart{Type:"text", Text:message.Content})
	}
	for _, attachment := range message.Attachments {
		parts = append(parts, chatContentPart{
			Type:"image_url",
			ImageURL:&chatImageURL{URL:attachment.DataURL},
		})
	}
	for _, attachment := range message.AudioAttachments {
		format, _ := audioFormat(attachment.MIMEType)
		parts = append(parts, chatContentPart{
			Type:"input_audio",
			InputAudio:&chatInputAudio{Data:base64.StdEncoding.EncodeToString(attachment.Data), Format:format},
		})
	}
	return parts
}

type chatMessage struct {
	Role string `json:"role"`
	Content any `json:"content"`
	Name string `json:"name,omitempty"`
	ToolCallID string `json:"tool_call_id,omitempty"`
	ToolCalls []chatToolCall `json:"tool_calls,omitempty"`
}

type chatTool struct {
	Type string `json:"type"`
	Function chatToolFunction `json:"function"`
}

type chatToolFunction struct {
	Name string `json:"name"`
	Description string `json:"description"`
	Parameters json.RawMessage `json:"parameters"`
}

type chatToolCall struct {
	ID string `json:"id"`
	Type string `json:"type"`
	Function chatToolCallFunction `json:"function"`
}

type chatToolCallFunction struct {
	Name string `json:"name"`
	Arguments string `json:"arguments"`
}

type chatCompletionRequest struct {
	Model string `json:"model"`
	Messages []chatMessage `json:"messages"`
	Temperature *float64 `json:"temperature,omitempty"`
	MaxTokens *int `json:"max_tokens,omitempty"`
	Stream bool `json:"stream,omitempty"`
	Tools []chatTool `json:"tools,omitempty"`
	ToolChoice string `json:"tool_choice,omitempty"`
}

type chatCompletionResponse struct {
	Model string `json:"model"`
	Choices []struct {
		Message struct {
			Content string `json:"content"`
			ToolCalls []chatToolCall `json:"tool_calls,omitempty"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}
