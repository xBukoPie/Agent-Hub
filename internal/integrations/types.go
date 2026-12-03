package integrations

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxServerNameRunes = 80
	maxCommandRunes = 512
	maxArgumentCount = 64
	maxArgumentRunes = 1024
	maxWorkingDirRunes = 512
	maxDiscoveredItems = 500
	maxSchemaBytes = 64 * 1024
)

type MCPServerConfig struct {
	ID string `json:"id"`
	Name string `json:"name"`
	Command string `json:"command"`
	Args []string `json:"args"`
	WorkingDirectory string `json:"workingDirectory,omitempty"`
	Enabled bool `json:"enabled"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (c MCPServerConfig) Validate() error {
	if !validID(c.ID) {
		return errors.New("server ID is invalid")
	}
	if strings.TrimSpace(c.Name) == "" || utf8.RuneCountInString(c.Name) > maxServerNameRunes || strings.ContainsRune(c.Name, 0) {
		return errors.New("server name must contain 1 to 80 characters")
	}
	if strings.TrimSpace(c.Command) == "" || utf8.RuneCountInString(c.Command) > maxCommandRunes || strings.ContainsRune(c.Command, 0) {
		return errors.New("executable must contain 1 to 512 characters")
	}
	if len(c.Args) > maxArgumentCount {
		return errors.New("a server may have at most 64 arguments")
	}
	for _, arg := range c.Args {
		if utf8.RuneCountInString(arg) > maxArgumentRunes || strings.ContainsRune(arg, 0) {
			return errors.New("each argument must be at most 1024 characters and cannot contain NUL")
		}
	}
	if utf8.RuneCountInString(c.WorkingDirectory) > maxWorkingDirRunes || strings.ContainsRune(c.WorkingDirectory, 0) {
		return errors.New("working directory is invalid")
	}
	if c.WorkingDirectory != "" && !filepath.IsAbs(c.WorkingDirectory) {
		return errors.New("working directory must be an absolute path")
	}
	return nil
}

func validID(value string) bool {
	if len(value) != 32 { return false }
	for _, ch := range value {
		if !(ch >= '0' && ch <= '9') && !(ch >= 'a' && ch <= 'f') { return false }
	}
	return true
}

type MCPToolInfo struct {
	ID string `json:"id"`
	Name string `json:"name"`
	Title string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema"`
	Registered bool `json:"registered"`
	RegistrationError string `json:"registrationError,omitempty"`
	ReadOnlyHint *bool `json:"readOnlyHint,omitempty"`
	DestructiveHint *bool `json:"destructiveHint,omitempty"`
}

type MCPResourceInfo struct {
	URI string `json:"uri"`
	Name string `json:"name"`
	Title string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	MIMEType string `json:"mimeType,omitempty"`
	Size int64 `json:"size,omitempty"`
}

type MCPPromptInfo struct {
	Name string `json:"name"`
	Title string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Arguments []MCPPromptArgument `json:"arguments,omitempty"`
}

type MCPPromptArgument struct {
	Name string `json:"name"`
	Title string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Required bool `json:"required,omitempty"`
}

type MCPServerView struct {
	Config MCPServerConfig `json:"config"`
	Status string `json:"status"`
	ServerName string `json:"serverName,omitempty"`
	ServerVersion string `json:"serverVersion,omitempty"`
	ProtocolVersion string `json:"protocolVersion,omitempty"`
	LastConnectedAt *time.Time `json:"lastConnectedAt,omitempty"`
	LastError string `json:"lastError,omitempty"`
	Tools []MCPToolInfo `json:"tools"`
	Resources []MCPResourceInfo `json:"resources"`
	Prompts []MCPPromptInfo `json:"prompts"`
}

type MCPResourcePreview struct {
	URI string `json:"uri"`
	MIMEType string `json:"mimeType,omitempty"`
	Text string `json:"text"`
	TrustNotice string `json:"trustNotice"`
}

type MCPPromptPreview struct {
	Name string `json:"name"`
	Description string `json:"description,omitempty"`
	Content json.RawMessage `json:"content"`
	TrustNotice string `json:"trustNotice"`
}
