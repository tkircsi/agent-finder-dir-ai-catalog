package planner

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/tkircsi/dir-ai-catalog/internal/search"
)

func TestOllamaPlanParsesDirectoryQuery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"response":"{\"skill\":\"*code*review*\",\"limit\":10}"}`))
	}))
	defer server.Close()

	planner := NewOllama(server.URL, "test-model")
	query, err := planner.Plan(context.Background(), search.Request{
		Query:    search.Query{Text: "find me a code review agent"},
		PageSize: 5,
	})
	if err != nil {
		t.Fatalf("Plan returned error: %v", err)
	}

	if query.Skill != "*code*review*" {
		t.Fatalf("expected skill wildcard, got %q", query.Skill)
	}
	if query.Limit != 5 {
		t.Fatalf("expected page size override 5, got %d", query.Limit)
	}
}

func TestOllamaPlanNormalizesSpaceSeparatedQueryValues(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"response":"{\"skill\":\"natural language processing\",\"limit\":10}"}`))
	}))
	defer server.Close()

	planner := NewOllama(server.URL, "test-model")
	query, err := planner.Plan(context.Background(), search.Request{
		Query: search.Query{Text: "find me a natural language processing agent"},
	})
	if err != nil {
		t.Fatalf("Plan returned error: %v", err)
	}

	if query.Skill != "*natural*language*processing*" {
		t.Fatalf("expected normalized wildcard skill, got %q", query.Skill)
	}
}

func TestOllamaPlanRejectsInvalidJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"response":"not json"}`))
	}))
	defer server.Close()

	planner := NewOllama(server.URL, "test-model")
	if _, err := planner.Plan(context.Background(), search.Request{Query: search.Query{Text: "find me a code review agent"}}); err == nil {
		t.Fatal("expected invalid JSON error")
	}
}
