package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tkircsi/dir-ai-catalog/internal/catalog"
	"github.com/tkircsi/dir-ai-catalog/internal/converter"
	"github.com/tkircsi/dir-ai-catalog/internal/directory"
	"github.com/tkircsi/dir-ai-catalog/internal/search"
)

type DirectorySource interface {
	RecordsBySource(ctx context.Context, query directory.Query) ([]directory.SourceRecords, error)
}

type Server struct {
	source     DirectorySource
	planner    search.Planner
	converters []converter.Converter
}

func New(source DirectorySource, planner search.Planner, converters ...converter.Converter) *Server {
	return &Server{
		source:     source,
		planner:    planner,
		converters: converters,
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /agents", s.handleAgents)
	mux.HandleFunc("POST /search", s.handleSearch)
	mux.HandleFunc("GET /.well-known/ai-catalog.json", s.handleWellKnown)

	return mux
}

func (s *Server) handleAgents(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	query, err := parseQuery(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	slog.Info("handling /agents request",
		"remote", r.RemoteAddr,
		"query", r.URL.RawQuery,
		"name", query.Name,
		"skill", query.Skill,
		"domain", query.Domain,
		"module", query.Module,
		"trusted", query.Trusted,
		"verified", query.Verified,
		"limit", query.Limit,
	)

	fetchStart := time.Now()
	groups, err := s.source.RecordsBySource(r.Context(), query)
	if err != nil {
		slog.Warn("failed to fetch Directory records", "duration", time.Since(fetchStart), "error", err)
		writeError(w, http.StatusBadGateway, err)
		return
	}
	slog.Debug("fetched Directory source groups", "groups", len(groups), "duration", time.Since(fetchStart))

	entries := []catalog.Entry{}
	totalRecords := 0
	totalEntries := 0
	for _, group := range groups {
		sourceStart := time.Now()
		sourceEntries := []catalog.Entry{}
		for _, input := range group.Records {
			totalRecords++
			convertStart := time.Now()
			converted, err := s.convert(r.Context(), input)
			if err != nil {
				slog.Warn("skipping record that cannot be converted", "cid", input.CID, "source", group.Name, "error", err)
				continue
			}
			sourceEntries = append(sourceEntries, converted...)
			totalEntries += len(converted)
			slog.Debug("converted record",
				"source", group.Name,
				"cid", input.CID,
				"entries", len(converted),
				"duration", time.Since(convertStart),
			)
		}

		entries = append(entries, sourceCatalogEntry(group, sourceEntries))
		slog.Debug("built nested source catalog",
			"source", group.Name,
			"records", len(group.Records),
			"entries", len(sourceEntries),
			"duration", time.Since(sourceStart),
		)
	}

	writeJSON(w, http.StatusOK, catalog.Catalog{
		SpecVersion: "1.0",
		Host: &catalog.Host{
			DisplayName: "Directory Agent Finder PoC",
			Identifier:  "urn:ai:agntcy.org:registry:local-dir",
		},
		Entries: entries,
	})
	slog.Info("completed /agents request",
		"groups", len(groups),
		"records", totalRecords,
		"converted_entries", totalEntries,
		"nested_catalogs", len(entries),
		"duration", time.Since(start),
	)
}

// handleSearch returns a flat result list because intent search is about
// candidate matches. Source hierarchy is still available through GET /agents.
func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	if s.planner == nil {
		writeError(w, http.StatusServiceUnavailable, search.ErrPlannerUnavailable)
		return
	}

	var req search.Request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	planned, err := s.planner.Plan(r.Context(), req)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, search.ErrPlannerUnavailable) {
			status = http.StatusServiceUnavailable
		}
		writeError(w, status, err)
		return
	}

	slog.Info("handling /search request",
		"remote", r.RemoteAddr,
		"text", req.Query.Text,
		"mediaType", req.Query.Type,
		"planned_name", planned.Name,
		"planned_skill", planned.Skill,
		"planned_domain", planned.Domain,
		"planned_module", planned.Module,
		"planned_trusted", planned.Trusted,
		"planned_verified", planned.Verified,
		"planned_limit", planned.Limit,
	)

	groups, err := s.source.RecordsBySource(r.Context(), planned)
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}

	results := []search.Result{}
	for _, group := range groups {
		for _, input := range group.Records {
			converted, err := s.convert(r.Context(), input)
			if err != nil {
				slog.Warn("skipping search record that cannot be converted", "cid", input.CID, "source", group.Name, "error", err)
				continue
			}

			for _, entry := range flattenEntries(converted) {
				if req.Query.Type != "" && entry.MediaType != req.Query.Type {
					continue
				}
				results = append(results, search.Result{
					Entry:  entry,
					Score:  100,
					Source: group.Name,
				})
			}
		}
	}

	writeGenericJSON(w, http.StatusOK, search.Response{Results: results})
	slog.Info("completed /search request", "results", len(results), "sources", len(groups), "duration", time.Since(start))
}

func (s *Server) handleWellKnown(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, catalog.Catalog{
		SpecVersion: "1.0",
		Host: &catalog.Host{
			DisplayName: "Directory Agent Finder PoC",
			Identifier:  "urn:ai:agntcy.org:registry:local-dir",
		},
		Entries: []catalog.Entry{
			{
				Identifier:  "urn:ai:agntcy.org:registry:local-dir",
				DisplayName: "Local Directory Agent Finder",
				MediaType:   "application/ai-registry+json",
				URL:         "/agents",
				Description: "Dynamic AI Catalog facade backed by a local Directory daemon.",
				Tags:        []string{"registry", "directory", "agent-finder"},
			},
		},
	})
}

func flattenEntries(entries []catalog.Entry) []catalog.Entry {
	flattened := []catalog.Entry{}
	for _, entry := range entries {
		if nested, ok := entry.Data.(catalog.Catalog); ok && len(nested.Entries) > 0 {
			flattened = append(flattened, flattenEntries(nested.Entries)...)
			continue
		}
		flattened = append(flattened, entry)
	}

	return flattened
}

var unsafeIdentifierPart = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

func sourceCatalogEntry(group directory.SourceRecords, entries []catalog.Entry) catalog.Entry {
	name := group.Name
	if name == "" {
		name = "directory"
	}

	metadata := map[string]any{
		"address": group.Address,
	}
	if group.AuthMode != "" {
		metadata["authMode"] = group.AuthMode
	}

	return catalog.Entry{
		Identifier:  "urn:ai:agntcy.org:registry:" + safeIdentifierPart(name),
		DisplayName: name + " Directory Catalog",
		MediaType:   "application/ai-catalog+json",
		Description: "Nested AI Catalog view of records from the " + name + " Directory source.",
		Tags:        []string{"directory", "nested-catalog", "source:" + name},
		Metadata:    metadata,
		Data: catalog.Catalog{
			SpecVersion: "1.0",
			Host: &catalog.Host{
				DisplayName: name + " Directory",
				Identifier:  "urn:ai:agntcy.org:registry:" + safeIdentifierPart(name),
			},
			Entries: entries,
		},
	}
}

func safeIdentifierPart(value string) string {
	value = strings.Trim(unsafeIdentifierPart.ReplaceAllString(value, "-"), "-")
	if value == "" {
		return "directory"
	}

	return value
}

func (s *Server) convert(ctx context.Context, input converter.ConvertInput) ([]catalog.Entry, error) {
	for _, candidate := range s.converters {
		if candidate.Supports(input.Record) {
			return candidate.Convert(ctx, input)
		}
	}

	return nil, errors.New("no converter supports record")
}

func parseQuery(r *http.Request) (directory.Query, error) {
	values := r.URL.Query()
	limit := uint32(0)
	if raw := values.Get("limit"); raw != "" {
		parsed, err := strconv.ParseUint(raw, 10, 32)
		if err != nil {
			return directory.Query{}, err
		}
		limit = uint32(parsed)
	}

	return directory.Query{
		Name:     values.Get("name"),
		Skill:    values.Get("skill"),
		Domain:   values.Get("domain"),
		Module:   values.Get("module"),
		Trusted:  values.Get("trusted"),
		Verified: values.Get("verified"),
		Limit:    limit,
	}, nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/ai-catalog+json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.Warn("failed to write JSON response", "error", err)
	}
}

func writeGenericJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.Warn("failed to write JSON response", "error", err)
	}
}

func writeError(w http.ResponseWriter, status int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}
