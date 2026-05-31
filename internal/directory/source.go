package directory

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	corev1 "github.com/agntcy/dir/api/core/v1"
	searchv1 "github.com/agntcy/dir/api/search/v1"
	dirclient "github.com/agntcy/dir/client"
	clientconfig "github.com/agntcy/dir/client/config"
	"github.com/tkircsi/dir-ai-catalog/internal/converter"
)

type Source struct {
	name     string
	address  string
	authMode string
	client   *dirclient.Client
}

type Query struct {
	Name     string
	Skill    string
	Domain   string
	Module   string
	Trusted  string
	Verified string
	Limit    uint32
}

// DefaultSourceLimit keeps demo requests from accidentally pulling an entire
// production Directory source. Clients can override it with the `limit` query
// parameter or `pageSize` in POST /search.
const DefaultSourceLimit uint32 = 10

type SourceConfig struct {
	Name       string
	Context    string
	ConfigPath string
	Address    string
	AuthMode   string
}

type SourceRecords struct {
	Name     string
	Address  string
	AuthMode string
	Records  []converter.ConvertInput
}

func NewInsecureSource(ctx context.Context, name string, address string) (*Source, error) {
	return NewSourceFromConfig(ctx, name, &dirclient.Config{
		ServerAddress: address,
		AuthMode:      "insecure",
	})
}

func NewContextSource(ctx context.Context, contextName string, configPath string) (*Source, error) {
	start := time.Now()
	cfg, resolved, err := clientconfig.Resolve(clientconfig.ResolveOptions{
		Path:               configPath,
		Context:            contextName,
		AllowUnknownFields: true,
	})
	if err != nil {
		return nil, fmt.Errorf("resolve directory context %q: %w", contextName, err)
	}

	name := resolved.Name
	if name == "" {
		name = contextName
	}

	slog.Debug("resolved Directory context",
		"context", contextName,
		"resolved_context", name,
		"source", resolved.Source,
		"config_path", resolved.Path,
		"address", cfg.ServerAddress,
		"auth", cfg.AuthMode,
		"duration", time.Since(start),
	)

	return NewSourceFromConfig(ctx, name, cfg)
}

// NewSourceFromConfig is the common constructor for all Directory sources. It
// accepts the native Directory client config so auth behavior stays delegated to
// the official client, including OIDC token-cache handling.
func NewSourceFromConfig(ctx context.Context, name string, cfg *dirclient.Config) (*Source, error) {
	start := time.Now()
	client, err := dirclient.New(ctx, dirclient.WithConfig(cfg))
	if err != nil {
		return nil, fmt.Errorf("create directory client %q: %w", name, err)
	}

	if name == "" {
		name = cfg.ServerAddress
	}

	source := &Source{
		name:     name,
		address:  cfg.ServerAddress,
		authMode: cfg.AuthMode,
		client:   client,
	}

	slog.Debug("created Directory client",
		"source", source.name,
		"address", source.address,
		"auth", source.authMode,
		"duration", time.Since(start),
	)

	return source, nil
}

func (s *Source) Close() error {
	return s.client.Close()
}

func (s *Source) SourceRecords(ctx context.Context, query Query) (SourceRecords, error) {
	start := time.Now()
	slog.Debug("source query started", "source", s.name, "address", s.address, "auth", s.authMode, "query", query)

	records, err := s.Records(ctx, query)
	if err != nil {
		slog.Debug("source query failed", "source", s.name, "address", s.address, "duration", time.Since(start), "error", err)
		return SourceRecords{}, err
	}

	slog.Debug("source query completed", "source", s.name, "address", s.address, "records", len(records), "duration", time.Since(start))

	return SourceRecords{
		Name:     s.name,
		Address:  s.address,
		AuthMode: s.authMode,
		Records:  records,
	}, nil
}

// Records searches matching CIDs first and then batch-fetches only those records
// and their metadata. This keeps search requests bounded and avoids preloading
// all records into Agent Finder.
func (s *Source) Records(ctx context.Context, query Query) ([]converter.ConvertInput, error) {
	start := time.Now()
	query = withDefaultLimit(query)
	refs, err := s.searchCIDs(ctx, query)
	if err != nil {
		return nil, err
	}
	slog.Debug("source CID search returned", "source", s.name, "refs", len(refs), "duration", time.Since(start))

	inputs := make([]converter.ConvertInput, 0, len(refs))
	if len(refs) == 0 {
		return inputs, nil
	}

	pullStart := time.Now()
	slog.Debug("batch pulling Directory records", "source", s.name, "refs", len(refs))
	records, err := s.client.PullBatch(ctx, refs)
	if err != nil {
		return nil, fmt.Errorf("pull records batch: %w", err)
	}
	slog.Debug("batch pulled Directory records", "source", s.name, "records", len(records), "duration", time.Since(pullStart))

	lookupStart := time.Now()
	slog.Debug("batch looking up Directory record metadata", "source", s.name, "refs", len(refs))
	metas, err := s.client.LookupBatch(ctx, refs)
	if err != nil {
		return nil, fmt.Errorf("lookup records batch: %w", err)
	}
	slog.Debug("batch looked up Directory record metadata", "source", s.name, "metas", len(metas), "duration", time.Since(lookupStart))

	if len(records) != len(refs) {
		return nil, fmt.Errorf("pull records batch returned %d records for %d refs", len(records), len(refs))
	}
	if len(metas) != len(refs) {
		return nil, fmt.Errorf("lookup records batch returned %d metadata records for %d refs", len(metas), len(refs))
	}

	for i, ref := range refs {
		annotations := map[string]string{}
		for key, value := range metas[i].GetAnnotations() {
			annotations[key] = value
		}
		annotations["agent-finder.source"] = s.name

		inputs = append(inputs, converter.ConvertInput{
			Record:      records[i],
			CID:         ref.GetCid(),
			Annotations: annotations,
		})
	}

	slog.Debug("source records materialized", "source", s.name, "records", len(inputs), "duration", time.Since(start))

	return inputs, nil
}

func (s *Source) searchCIDs(ctx context.Context, query Query) ([]*corev1.RecordRef, error) {
	start := time.Now()
	request := &searchv1.SearchCIDsRequest{
		Queries: buildQueries(query),
		Limit:   optionalLimit(query.Limit),
	}
	slog.Debug("searching Directory CIDs", "source", s.name, "queries", len(request.GetQueries()), "limit", query.Limit)

	result, err := s.client.SearchCIDs(ctx, request)
	if err != nil {
		return nil, grpcEndpointError("search CIDs", err)
	}

	var errs error
	refs := []*corev1.RecordRef{}
	for {
		select {
		case err := <-result.ErrCh():
			errs = errors.Join(errs, err)
		case response := <-result.ResCh():
			refs = append(refs, &corev1.RecordRef{Cid: response.GetRecordCid()})
		case <-result.DoneCh():
			slog.Debug("Directory CID search completed", "source", s.name, "refs", len(refs), "duration", time.Since(start), "error", errs)
			return refs, errs
		case <-ctx.Done():
			return refs, ctx.Err()
		}
	}
}

func grpcEndpointError(operation string, err error) error {
	message := err.Error()
	if strings.Contains(message, "http2: frame too large") ||
		strings.Contains(message, "HTTP/1.1 header") ||
		strings.Contains(message, "server preface") {
		return fmt.Errorf("%s: Directory endpoint is not speaking gRPC; check AGENT_FINDER_DIRECTORY_ADDRESS points to the Directory API server, usually localhost:8888, not the Agent Finder HTTP port or OCI registry port: %w", operation, err)
	}

	return fmt.Errorf("%s: %w", operation, err)
}

func buildQueries(query Query) []*searchv1.RecordQuery {
	queries := []*searchv1.RecordQuery{}
	add := func(queryType searchv1.RecordQueryType, value string) {
		if value == "" {
			return
		}
		queries = append(queries, &searchv1.RecordQuery{Type: queryType, Value: value})
	}

	add(searchv1.RecordQueryType_RECORD_QUERY_TYPE_NAME, query.Name)
	add(searchv1.RecordQueryType_RECORD_QUERY_TYPE_SKILL_NAME, query.Skill)
	add(searchv1.RecordQueryType_RECORD_QUERY_TYPE_DOMAIN_NAME, query.Domain)
	add(searchv1.RecordQueryType_RECORD_QUERY_TYPE_MODULE_NAME, query.Module)
	add(searchv1.RecordQueryType_RECORD_QUERY_TYPE_TRUSTED, query.Trusted)
	add(searchv1.RecordQueryType_RECORD_QUERY_TYPE_VERIFIED, query.Verified)

	if len(queries) == 0 {
		add(searchv1.RecordQueryType_RECORD_QUERY_TYPE_NAME, "*")
	}

	return queries
}

func optionalLimit(limit uint32) *uint32 {
	if limit == 0 {
		return nil
	}

	return &limit
}

func withDefaultLimit(query Query) Query {
	if query.Limit == 0 {
		query.Limit = DefaultSourceLimit
	}

	return query
}
