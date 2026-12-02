package chatservice

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/xBukoPie/Agent-Hub/internal/conversationstore"
	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
	"github.com/xBukoPie/Agent-Hub/internal/providerservice"
)

type Service struct {
	store *conversationstore.Store
	providers *providerservice.Service
}

type SendMessageResult struct {
	Status string `json:"status"`
	Message string `json:"message"`
	Conversation conversationstore.Conversation `json:"conversation"`
}

func New(store *conversationstore.Store, providers *providerservice.Service) *Service {
	return &Service{store: store, providers: providers}
}

func (s *Service) ServiceStartup(_ context.Context, _ application.ServiceOptions) error {
	if s.store == nil || s.providers == nil {
		return errors.New("chat service dependencies are unavailable")
	}
	return nil
}

func (s *Service) ServiceShutdown() error {
	if s.store == nil { return nil }
	return s.store.Close()
}

func (s *Service) ListConversations() ([]conversationstore.Summary, error) {
	return s.store.List(100)
}

func (s *Service) GetConversation(id string) (conversationstore.Conversation, error) {
	return s.store.Get(id)
}

func (s *Service) DeleteConversation(id string) error {
	return s.store.Delete(id)
}

// SendMessage performs one explicit text-generation turn. The provider service
// independently enforces execution policy, consent, and usage ceilings.
func (s *Service) SendMessage(conversationID, providerID, modelID, content string, consent bool) (SendMessageResult, error) {
	content = strings.TrimSpace(content)
	if content == "" { return SendMessageResult{}, errors.New("message cannot be empty") }
	if len(content) > 1_000_000 { return SendMessageResult{}, errors.New("message exceeds the 1 MB limit") }
	if strings.TrimSpace(providerID) == "" || strings.TrimSpace(modelID) == "" {
		return SendMessageResult{}, errors.New("select a provider and model before sending a message")
	}

	var history []modelgateway.Message
	if strings.TrimSpace(conversationID) != "" {
		conversation, err := s.store.Get(conversationID)
		if err != nil { return SendMessageResult{}, err }
		if len(conversation.Messages) > 100 { conversation.Messages = conversation.Messages[len(conversation.Messages)-100:] }
		history = make([]modelgateway.Message, 0, len(conversation.Messages)+1)
		for _, message := range conversation.Messages {
			if message.Role != "user" && message.Role != "assistant" { continue }
			history = append(history, modelgateway.Message{Role:modelgateway.MessageRole(message.Role),Content:message.Content})
		}
	}
	history = append(history, modelgateway.Message{Role:modelgateway.RoleUser,Content:content})
	generation := s.providers.GenerateChat(providerID, modelID, history, consent)
	if generation.Status != "generated" {
		return SendMessageResult{Status:generation.Status,Message:generation.Message},nil
	}
	saved, err := s.store.SaveExchange(conversationID,providerID,modelID,content,generation.Text,generation.InputTokens,generation.OutputTokens,time.Now().UTC())
	if err != nil {
		return SendMessageResult{},fmt.Errorf("the model responded, but the conversation could not be saved locally: %w",err)
	}
	return SendMessageResult{Status:"generated",Message:"Response generated and saved locally.",Conversation:saved},nil
}
