package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	corev1 "github.com/agntcy/dir/api/core/v1"
	"github.com/tkircsi/dir-ai-catalog/internal/catalog"
	"github.com/tkircsi/dir-ai-catalog/internal/converter"
	"github.com/tkircsi/dir-ai-catalog/internal/directory"
	"github.com/tkircsi/dir-ai-catalog/internal/search"
	"google.golang.org/protobuf/types/known/structpb"
)

func TestAgentsReturnsNestedCatalogPerSource(t *testing.T) {
	source := fakeSource{
		groups: []directory.SourceRecords{
			{
				Name:     "local",
				Address:  "localhost:8888",
				AuthMode: "insecure",
				Records:  []converter.ConvertInput{fakeInput(t, "local-agent")},
			},
			{
				Name:     "prod",
				Address:  "prod.example.com:443",
				AuthMode: "oidc",
				Records:  []converter.ConvertInput{fakeInput(t, "prod-agent")},
			},
		},
	}

	request := httptest.NewRequest(http.MethodGet, "/agents", nil)
	recorder := httptest.NewRecorder()

	New(source, nil, fakeConverter{}).Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", recorder.Code, recorder.Body.String())
	}

	var response catalog.Catalog
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}

	if len(response.Entries) != 2 {
		t.Fatalf("expected two nested source catalogs, got %d", len(response.Entries))
	}
	for _, entry := range response.Entries {
		if entry.MediaType != "application/ai-catalog+json" {
			t.Fatalf("expected nested catalog media type, got %q", entry.MediaType)
		}
		if entry.Data == nil {
			t.Fatal("expected inline nested catalog data")
		}
	}
}

func TestSearchReturnsFlatResults(t *testing.T) {
	source := fakeSource{
		groups: []directory.SourceRecords{
			{
				Name:    "prod",
				Records: []converter.ConvertInput{fakeInput(t, "code-review-agent")},
			},
		},
	}

	body := `{"query":{"text":"find me a code review agent","type":"application/json"},"pageSize":5}`
	request := httptest.NewRequest(http.MethodPost, "/search", strings.NewReader(body))
	recorder := httptest.NewRecorder()

	New(source, fakePlanner{}, fakeConverter{}).Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", recorder.Code, recorder.Body.String())
	}

	var response search.Response
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}

	if len(response.Results) != 1 {
		t.Fatalf("expected one search result, got %d", len(response.Results))
	}
	if response.Results[0].Source != "prod" {
		t.Fatalf("expected source prod, got %q", response.Results[0].Source)
	}
	if response.Results[0].Score != 100 {
		t.Fatalf("expected placeholder score 100, got %d", response.Results[0].Score)
	}
}

type fakeSource struct {
	groups []directory.SourceRecords
}

func (f fakeSource) RecordsBySource(context.Context, directory.Query) ([]directory.SourceRecords, error) {
	return f.groups, nil
}

type fakeConverter struct{}

func (fakeConverter) Supports(*corev1.Record) bool {
	return true
}

func (fakeConverter) Convert(_ context.Context, input converter.ConvertInput) ([]catalog.Entry, error) {
	return []catalog.Entry{
		{
			Identifier:  "urn:ai:test:" + input.CID,
			DisplayName: input.CID,
			MediaType:   "application/json",
			Data:        map[string]string{"cid": input.CID},
		},
	}, nil
}

type fakePlanner struct{}

func (fakePlanner) Plan(_ context.Context, req search.Request) (directory.Query, error) {
	return directory.Query{
		Skill: "*code*review*",
		Limit: uint32(req.PageSize),
	}, nil
}

func fakeInput(t *testing.T, cid string) converter.ConvertInput {
	t.Helper()

	data, err := structpb.NewStruct(map[string]any{"name": cid, "schema_version": "1.0.0"})
	if err != nil {
		t.Fatalf("new struct: %v", err)
	}

	return converter.ConvertInput{
		CID:    cid,
		Record: &corev1.Record{Data: data},
	}
}
