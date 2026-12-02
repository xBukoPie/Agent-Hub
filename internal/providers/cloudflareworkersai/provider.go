package cloudflareworkersai

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
)

const (
	apiOrigin       = "https://api.cloudflare.com/client/v4"
	defaultTimeout  = 60 * time.Second
	maxResponseSize = 8 << 20
	pageSize        = 100
	maxPages        = 100
)

type TokenSource interface {
	Token(context.Context) (string, error)
}

type TokenSourceFunc func(context.Context) (string, error)

func (f TokenSourceFunc) Token(ctx context.Context) (string, error) { return f(ctx) }

type Config struct {
	ID         modelgateway.ProviderID
	Name       string
	AccountID  string
	Token      TokenSource
	HTTPClient *http.Client
}

type Provider struct {
	id        modelgateway.ProviderID
	name      string
	accountID string
	token     TokenSource
	client    *http.Client
}

func New(config Config) (*Provider, error) {
	if strings.TrimSpace(string(config.ID)) == "" {
		return nil, errors.New("provider ID is required")
	}
	if strings.TrimSpace(config.Name) == "" {
		return nil, errors.New("provider name is required")
	}
	accountID := strings.TrimSpace(config.AccountID)
	if len(accountID) != 32 {
		return nil, errors.New("Cloudflare Account ID must contain 32 hexadecimal characters")
	}
	if _, err := hex.DecodeString(accountID); err != nil {
		return nil, errors.New("Cloudflare Account ID must contain 32 hexadecimal characters")
	}
	client := config.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: defaultTimeout}
	}
	return &Provider{
		id: config.ID, name: strings.TrimSpace(config.Name), accountID: accountID,
		token: config.Token, client: client,
	}, nil
}

func (p *Provider) Descriptor() modelgateway.ProviderDescriptor {
	return modelgateway.ProviderDescriptor{ID: p.id, Name: p.name}
}

// ListModels asks Cloudflare for text-generation models only. The model API's
// internal UUID is not the inference identifier; the callable model ID is the
// record's name (for example, @cf/meta/llama-3.1-8b-instruct).
func (p *Provider) ListModels(ctx context.Context) ([]modelgateway.Model, error) {
	models := make([]modelgateway.Model, 0)
	for page := 1; page <= maxPages; page++ {
		query := url.Values{}
		query.Set("task", "Text Generation")
		query.Set("per_page", strconv.Itoa(pageSize))
		query.Set("page", strconv.Itoa(page))
		var payload modelSearchResponse
		if err := p.doJSON(ctx, http.MethodGet, "/models/search", query, nil, &payload); err != nil {
			return nil, fmt.Errorf("discover Cloudflare Workers AI models: %w", err)
		}
		if !payload.Success {
			return nil, errors.New("discover Cloudflare Workers AI models: Cloudflare reported an unsuccessful response")
		}
		for _, item := range payload.Result {
			id := strings.TrimSpace(item.Name)
			if id == "" {
				continue
			}
			task := strings.ToLower(strings.TrimSpace(item.Task.Name))
			if task != "" && task != "text generation" {
				continue
			}
			models = append(models, modelgateway.Model{
				Ref: modelgateway.ModelRef{ProviderID: p.id, ID: id},
				Name: id,
				Description: strings.TrimSpace(item.Description),
				Capabilities: modelgateway.ModelCapabilities{TextInput: true, TextOutput: true},
				CapabilitiesKnown: true,
				Availability: modelgateway.AvailabilityUnknown,
				Pricing: modelgateway.ModelPricing{Status: modelgateway.PricingUnknown},
			})
		}
		if len(payload.Result) < pageSize {
			return models, nil
		}
	}
	return nil, fmt.Errorf("discover Cloudflare Workers AI models: exceeded the %d-page safety limit", maxPages)
}

func (p *Provider) Generate(ctx context.Context, request modelgateway.GenerateRequest) (modelgateway.GenerateResponse, error) {
	if request.Model.ProviderID != p.id {
		return modelgateway.GenerateResponse{}, fmt.Errorf("request provider %q does not match adapter %q", request.Model.ProviderID, p.id)
	}
	modelID := strings.TrimSpace(request.Model.ID)
	if modelID == "" {
		return modelgateway.GenerateResponse{}, errors.New("Cloudflare Workers AI model ID is required")
	}
	messages := make([]chatMessage, 0, len(request.Messages))
	for _, message := range request.Messages {
		if len(message.VideoAttachments) > 0 {
			return modelgateway.GenerateResponse{}, errors.New("Cloudflare Workers AI chat adapter does not currently support video attachments")
		}
		if len(message.AudioAttachments) > 0 {
			return modelgateway.GenerateResponse{}, errors.New("Cloudflare Workers AI chat adapter does not currently support audio attachments")
		}
		if len(message.Attachments) > 0 {
			return modelgateway.GenerateResponse{}, errors.New("Cloudflare Workers AI adapter does not currently support image attachments")
		}
		messages = append(messages, chatMessage{Role: string(message.Role), Content: message.Content})
	}
	body := chatCompletionRequest{
		Model: modelID, Messages: messages,
		Temperature: request.Temperature, MaxTokens: request.MaxOutputTokens,
	}
	var result chatCompletionResponse
	if err := p.doJSON(ctx, http.MethodPost, "/v1/chat/completions", nil, body, &result); err != nil {
		return modelgateway.GenerateResponse{}, fmt.Errorf("create Cloudflare Workers AI chat completion: %w", err)
	}
	if len(result.Choices) == 0 {
		return modelgateway.GenerateResponse{}, errors.New("Cloudflare Workers AI returned no chat completion choices")
	}
	text := result.Choices[0].Message.Content
	if strings.TrimSpace(text) == "" {
		return modelgateway.GenerateResponse{}, errors.New("Cloudflare Workers AI returned empty message content")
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

func (p *Provider) doJSON(ctx context.Context, method, endpoint string, query url.Values, body, destination any) error {
	target, err := url.Parse(apiOrigin + "/accounts/" + url.PathEscape(p.accountID) + "/ai" + endpoint)
	if err != nil {
		return fmt.Errorf("build Cloudflare request URL: %w", err)
	}
	if query != nil {
		target.RawQuery = query.Encode()
	}
	var requestBody io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode Cloudflare request: %w", err)
		}
		requestBody = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, target.String(), requestBody)
	if err != nil {
		return fmt.Errorf("create Cloudflare request: %w", err)
	}
	token, err := p.accessToken(ctx)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("send Cloudflare request: %w", err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, maxResponseSize+1))
	if err != nil {
		return fmt.Errorf("read Cloudflare response: %w", err)
	}
	if len(data) > maxResponseSize {
		return fmt.Errorf("Cloudflare response exceeds %d bytes", maxResponseSize)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return decodeHTTPError(response.StatusCode, response.Header, data)
	}
	if destination == nil {
		return nil
	}
	if err := json.Unmarshal(data, destination); err != nil {
		return fmt.Errorf("decode Cloudflare response: %w", err)
	}
	return nil
}

func (p *Provider) accessToken(ctx context.Context) (string, error) {
	if p.token == nil {
		return "", errors.New("Cloudflare API token is not configured; save a token with Workers AI permissions")
	}
	token, err := p.token.Token(ctx)
	if err != nil {
		return "", fmt.Errorf("retrieve Cloudflare API token: %w", err)
	}
	if token = strings.TrimSpace(token); token == "" {
		return "", errors.New("Cloudflare API token is not configured; save a token with Workers AI permissions")
	}
	return token, nil
}

type modelSearchResponse struct {
	Success bool `json:"success"`
	Result []struct {
		ID string `json:"id"`
		Name string `json:"name"`
		Description string `json:"description"`
		Task struct {
			Name string `json:"name"`
		} `json:"task"`
	} `json:"result"`
}

type chatMessage struct {
	Role string `json:"role"`
	Content string `json:"content"`
}

type chatCompletionRequest struct {
	Model string `json:"model"`
	Messages []chatMessage `json:"messages"`
	Temperature *float64 `json:"temperature,omitempty"`
	MaxTokens *int `json:"max_tokens,omitempty"`
}

type chatCompletionResponse struct {
	Model string `json:"model"`
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

type HTTPError struct {
	StatusCode int
	Message string
	Code string
	RetryAfter string
}

func (e *HTTPError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("Cloudflare returned HTTP %d", e.StatusCode)
	}
	return fmt.Sprintf("Cloudflare returned HTTP %d: %s", e.StatusCode, e.Message)
}

func (e *HTTPError) HTTPStatusCode() int { return e.StatusCode }
func (e *HTTPError) ProviderCode() string { return e.Code }
func (e *HTTPError) ProviderMessage() string { return e.Message }
func (e *HTTPError) RetryDelay() string { return e.RetryAfter }

func decodeHTTPError(status int, headers http.Header, data []byte) error {
	var payload struct {
		Errors []struct {
			Code json.RawMessage `json:"code"`
			Message string `json:"message"`
		} `json:"errors"`
		Error struct {
			Code json.RawMessage `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(data, &payload)
	code, message := "", ""
	if len(payload.Errors) > 0 {
		code = rawString(payload.Errors[0].Code)
		message = strings.TrimSpace(payload.Errors[0].Message)
	} else {
		code = rawString(payload.Error.Code)
		message = strings.TrimSpace(payload.Error.Message)
	}
	if message == "" {
		message = strings.TrimSpace(string(data))
	}
	if len(message) > 1000 {
		message = message[:1000]
	}
	return &HTTPError{StatusCode: status, Message: message, Code: code, RetryAfter: headers.Get("Retry-After")}
}

func rawString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var value string
	if json.Unmarshal(raw, &value) == nil {
		return value
	}
	return strings.Trim(string(raw), `"`)
}
