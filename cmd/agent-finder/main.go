package main

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/tkircsi/dir-ai-catalog/internal/converter"
	"github.com/tkircsi/dir-ai-catalog/internal/directory"
	"github.com/tkircsi/dir-ai-catalog/internal/planner"
	"github.com/tkircsi/dir-ai-catalog/internal/server"
)

func main() {
	ctx := context.Background()
	setupLogger()

	httpAddress := env("AGENT_FINDER_HTTP_ADDRESS", ":8080")

	source, err := directorySource(ctx)
	if err != nil {
		slog.Error("failed to create directory source", "error", err)
		os.Exit(1)
	}
	defer source.Close()

	searchPlanner := planner.NewOllama(env("AGENT_FINDER_PLANNER_URL", "http://localhost:11434"), env("AGENT_FINDER_PLANNER_MODEL", "llama3.2"))
	app := server.New(source, searchPlanner, converter.OASFToAICatalogConverter{})
	slog.Info("starting Agent Finder facade",
		"http", httpAddress,
		"planner_url", env("AGENT_FINDER_PLANNER_URL", "http://localhost:11434"),
		"planner_model", env("AGENT_FINDER_PLANNER_MODEL", "llama3.2"),
	)

	if err := http.ListenAndServe(httpAddress, app.Handler()); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func env(key, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}

	return value
}

func setupLogger() {
	level := slog.LevelInfo
	switch strings.ToLower(env("AGENT_FINDER_LOG_LEVEL", "info")) {
	case "debug":
		level = slog.LevelDebug
	case "warn", "warning":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}

	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: level,
	})))
}

func directorySource(ctx context.Context) (*directory.MultiSource, error) {
	contexts := directory.ParseContextList(env("AGENT_FINDER_DIRECTORY_CONTEXTS", ""))
	if len(contexts) > 0 {
		source, err := directory.NewMultiSourceFromContexts(ctx, contexts, env("AGENT_FINDER_DIRECTORY_CONFIG_PATH", ""))
		if err != nil {
			return nil, err
		}
		for _, contextName := range contexts {
			slog.Info("configured Directory source from context", "context", contextName)
		}

		return source, nil
	}

	dirAddress := directoryAddress()
	slog.Info("configured fallback Directory source", "address", dirAddress, "auth", "insecure")

	return directory.NewFallbackMultiSource(ctx, dirAddress)
}

func directoryAddress() string {
	value := env("AGENT_FINDER_DIRECTORY_ADDRESS", "")
	if value == "" {
		// Backward-compatible fallback for the first PoC version.
		value = env("DIRECTORY_SERVER_ADDRESS", "localhost:8888")
	}

	parsed, err := url.Parse(value)
	if err == nil && parsed.Host != "" {
		return parsed.Host
	}

	return value
}
