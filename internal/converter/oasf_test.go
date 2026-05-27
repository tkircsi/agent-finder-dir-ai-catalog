package converter

import (
	"context"
	"encoding/json"
	"testing"

	"google.golang.org/protobuf/types/known/structpb"

	corev1 "github.com/agntcy/dir/api/core/v1"
)

func TestOASFToAICatalogConverterMultiModuleRecord(t *testing.T) {
	record := recordFromJSON(t, `{
		"name": "burger_seller_agent",
		"schema_version": "1.0.0",
		"version": "1.0.0",
		"description": "Helps with creating burger orders",
		"skills": [{"name": "natural_language_processing/contextual_comprehension", "id": 10101}],
		"locators": [{"type": "container_image", "urls": ["https://ghcr.io/agntcy/burger-seller-agent"]}],
		"modules": [
			{
				"name": "integration/mcp",
				"data": {"name": "github-mcp-server"}
			},
			{
				"name": "integration/a2a",
				"data": {
					"card_data": {
						"name": "burger_seller_agent",
						"supportedInterfaces": [{"url": "https://burger.example.com", "protocolBinding": "HTTP+JSON"}]
					}
				}
			}
		]
	}`)

	entries, err := OASFToAICatalogConverter{}.Convert(context.Background(), ConvertInput{
		Record: record,
		CID:    "bafy-demo",
	})
	if err != nil {
		t.Fatalf("Convert returned error: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected one outer entry, got %d", len(entries))
	}

	outer := entries[0]
	if outer.Identifier != "urn:ai:agntcy.org:cid:bafy-demo" {
		t.Fatalf("unexpected identifier: %s", outer.Identifier)
	}
	if outer.MediaType != "application/ai-catalog+json" {
		t.Fatalf("unexpected media type: %s", outer.MediaType)
	}
	if outer.Data == nil {
		t.Fatal("expected nested catalog data")
	}
}

func TestOASFToAICatalogConverterSingleModuleRecord(t *testing.T) {
	record := recordFromJSON(t, `{
		"name": "research_agent",
		"schema_version": "1.0.0",
		"version": "0.1.0",
		"description": "Research assistant",
		"modules": [
			{
				"name": "integration/a2a",
				"data": {
					"card_data": {
						"name": "research_agent",
						"supportedInterfaces": [{"url": "https://agent.example.com", "protocolBinding": "HTTP+JSON"}]
					}
				}
			}
		]
	}`)

	entries, err := OASFToAICatalogConverter{}.Convert(context.Background(), ConvertInput{
		Record: record,
		CID:    "bafy-single",
	})
	if err != nil {
		t.Fatalf("Convert returned error: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected one entry, got %d", len(entries))
	}

	entry := entries[0]
	if entry.MediaType != "application/a2a-agent-card+json" {
		t.Fatalf("unexpected media type: %s", entry.MediaType)
	}
	if entry.URL != "https://agent.example.com" {
		t.Fatalf("unexpected URL: %s", entry.URL)
	}
	if entry.Data != nil {
		t.Fatal("expected URL reference, not inline data")
	}
}

func recordFromJSON(t *testing.T, raw string) *corev1.Record {
	t.Helper()

	data := map[string]any{}
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		t.Fatalf("unmarshal JSON: %v", err)
	}

	st, err := structpb.NewStruct(data)
	if err != nil {
		t.Fatalf("new struct: %v", err)
	}

	return &corev1.Record{Data: st}
}
