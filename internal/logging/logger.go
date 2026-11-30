package logging

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
)

const ApplicationDirectory = "AgentHub"

// Open creates a JSON logger in the current user's cache directory.
func Open() (*slog.Logger, io.Closer, string, error) {
	root, err := os.UserCacheDir()
	if err != nil {
		return nil, nil, "", fmt.Errorf("resolve user cache directory: %w", err)
	}

	dir := filepath.Join(root, ApplicationDirectory, "logs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, "", fmt.Errorf("create log directory: %w", err)
	}

	path := filepath.Join(dir, "agent-hub.log")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, nil, "", fmt.Errorf("open application log: %w", err)
	}

	logger := slog.New(slog.NewJSONHandler(file, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	return logger, file, path, nil
}
