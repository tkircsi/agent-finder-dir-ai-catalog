package directory

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/tkircsi/dir-ai-catalog/internal/converter"
)

type MultiSource struct {
	sources []*Source
}

func NewMultiSource(sources ...*Source) *MultiSource {
	return &MultiSource{sources: sources}
}

func NewMultiSourceFromContexts(ctx context.Context, contextNames []string, configPath string) (*MultiSource, error) {
	start := time.Now()
	sources := make([]*Source, 0, len(contextNames))
	for _, contextName := range contextNames {
		sourceStart := time.Now()
		slog.Debug("creating Directory source from context", "context", contextName, "config_path", configPath)
		source, err := NewContextSource(ctx, contextName, configPath)
		if err != nil {
			closeSources(sources)
			return nil, err
		}
		sources = append(sources, source)
		slog.Debug("created Directory source from context",
			"context", contextName,
			"source", source.name,
			"address", source.address,
			"auth", source.authMode,
			"duration", time.Since(sourceStart),
		)
	}

	slog.Debug("created multi-source Directory client", "sources", len(sources), "duration", time.Since(start))

	return NewMultiSource(sources...), nil
}

func NewFallbackMultiSource(ctx context.Context, address string) (*MultiSource, error) {
	start := time.Now()
	source, err := NewInsecureSource(ctx, "local", address)
	if err != nil {
		return nil, err
	}

	slog.Debug("created fallback multi-source Directory client", "address", address, "duration", time.Since(start))

	return NewMultiSource(source), nil
}

func (m *MultiSource) Close() error {
	return closeSources(m.sources)
}

// RecordsBySource keeps source boundaries intact for GET /agents, where the
// response demonstrates AI Catalog nesting by returning one child catalog per
// Directory source. Sources are queried concurrently, but the final result order
// follows the configured source order.
func (m *MultiSource) RecordsBySource(ctx context.Context, query Query) ([]SourceRecords, error) {
	start := time.Now()
	if len(m.sources) == 0 {
		return nil, errors.New("no directory sources configured")
	}
	slog.Debug("multi-source query started", "sources", len(m.sources), "query", query)

	type sourceResult struct {
		index  int
		source *Source
		result SourceRecords
		err    error
		took   time.Duration
	}

	resultCh := make(chan sourceResult, len(m.sources))
	var wg sync.WaitGroup
	for i, source := range m.sources {
		wg.Add(1)
		go func(index int, source *Source) {
			defer wg.Done()
			sourceStart := time.Now()
			slog.Debug("multi-source querying source", "source", source.name, "address", source.address, "auth", source.authMode)
			result, err := source.SourceRecords(ctx, query)
			resultCh <- sourceResult{
				index:  index,
				source: source,
				result: result,
				err:    err,
				took:   time.Since(sourceStart),
			}
		}(i, source)
	}
	wg.Wait()
	close(resultCh)

	ordered := make([]*sourceResult, len(m.sources))
	for result := range resultCh {
		ordered[result.index] = &result
	}

	results := make([]SourceRecords, 0, len(m.sources))
	var errs error
	for _, result := range ordered {
		if result == nil {
			continue
		}
		if result.err != nil {
			slog.Warn("directory source failed", "source", result.source.name, "address", result.source.address, "duration", result.took, "error", result.err)
			errs = errors.Join(errs, fmt.Errorf("%s: %w", result.source.name, result.err))
			continue
		}
		results = append(results, result.result)
		slog.Debug("multi-source source completed", "source", result.source.name, "address", result.source.address, "records", len(result.result.Records), "duration", result.took)
	}

	if len(results) == 0 {
		return nil, errs
	}

	slog.Debug("multi-source query completed", "sources", len(m.sources), "successful_sources", len(results), "duration", time.Since(start))

	return results, nil
}

// Records flattens and deduplicates records across sources. It is useful for
// search-style flows where the caller wants candidate records rather than a
// browsable source hierarchy.
func (m *MultiSource) Records(ctx context.Context, query Query) ([]converter.ConvertInput, error) {
	grouped, err := m.RecordsBySource(ctx, query)
	if err != nil {
		return nil, err
	}

	seen := map[string]struct{}{}
	records := []converter.ConvertInput{}
	duplicates := 0
	for _, group := range grouped {
		for _, record := range group.Records {
			if _, ok := seen[record.CID]; ok {
				duplicates++
				continue
			}
			seen[record.CID] = struct{}{}
			records = append(records, record)
		}
	}

	slog.Debug("multi-source records flattened", "records", len(records), "duplicates", duplicates)

	return records, nil
}

func ParseContextList(value string) []string {
	parts := strings.Split(value, ",")
	contexts := []string{}
	for _, part := range parts {
		contextName := strings.TrimSpace(part)
		if contextName != "" {
			contexts = append(contexts, contextName)
		}
	}

	return contexts
}

func closeSources(sources []*Source) error {
	var errs error
	for _, source := range sources {
		if source != nil {
			errs = errors.Join(errs, source.Close())
		}
	}

	return errs
}
