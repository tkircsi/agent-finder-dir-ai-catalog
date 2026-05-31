package planner

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/tkircsi/dir-ai-catalog/internal/directory"
	"github.com/tkircsi/dir-ai-catalog/internal/search"
)

const defaultTimeout = 30 * time.Second

type Ollama struct {
	baseURL string
	model   string
	client  *http.Client
}

type OllamaOption func(*Ollama)

func NewOllama(baseURL, model string, opts ...OllamaOption) *Ollama {
	planner := &Ollama{
		baseURL: strings.TrimRight(baseURL, "/"),
		model:   model,
		client:  &http.Client{Timeout: defaultTimeout},
	}
	for _, opt := range opts {
		opt(planner)
	}

	return planner
}

func WithHTTPClient(client *http.Client) OllamaOption {
	return func(planner *Ollama) {
		planner.client = client
	}
}

func (o *Ollama) Plan(ctx context.Context, req search.Request) (directory.Query, error) {
	if strings.TrimSpace(req.Query.Text) == "" {
		return directory.Query{}, fmt.Errorf("query.text is required")
	}
	if o.baseURL == "" || o.model == "" {
		return directory.Query{}, search.ErrPlannerUnavailable
	}

	body := ollamaGenerateRequest{
		Model:  o.model,
		Prompt: prompt(req),
		Stream: false,
		Format: "json",
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return directory.Query{}, fmt.Errorf("marshal planner request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, o.baseURL+"/api/generate", bytes.NewReader(raw))
	if err != nil {
		return directory.Query{}, fmt.Errorf("create planner request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := o.client.Do(httpReq)
	if err != nil {
		return directory.Query{}, fmt.Errorf("%w: %v", search.ErrPlannerUnavailable, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return directory.Query{}, fmt.Errorf("%w: planner returned status %d: %s", search.ErrPlannerUnavailable, resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var out ollamaGenerateResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return directory.Query{}, fmt.Errorf("decode planner response: %w", err)
	}

	query, err := parsePlannerQuery(out.Response)
	if err != nil {
		return directory.Query{}, err
	}
	if req.PageSize > 0 {
		query.Limit = uint32(req.PageSize)
	} else if query.Limit == 0 {
		query.Limit = directory.DefaultSourceLimit
	}
	if req.Query.Trusted != "" {
		query.Trusted = req.Query.Trusted
	}
	if req.Query.Verified != "" {
		query.Verified = req.Query.Verified
	}
	query = normalizeQueryPatterns(query)

	return query, nil
}

type ollamaGenerateRequest struct {
	Model  string `json:"model"`
	Prompt string `json:"prompt"`
	Stream bool   `json:"stream"`
	Format string `json:"format"`
}

type ollamaGenerateResponse struct {
	Response string `json:"response"`
}

func parsePlannerQuery(raw string) (directory.Query, error) {
	cleaned := strings.TrimSpace(raw)
	cleaned = strings.TrimPrefix(cleaned, "```json")
	cleaned = strings.TrimPrefix(cleaned, "```")
	cleaned = strings.TrimSuffix(cleaned, "```")
	cleaned = strings.TrimSpace(cleaned)

	var query directory.Query
	if err := json.Unmarshal([]byte(cleaned), &query); err != nil {
		return directory.Query{}, fmt.Errorf("planner returned invalid query JSON: %w", err)
	}

	return query, nil
}

var searchTokenPattern = regexp.MustCompile(`[A-Za-z0-9]+`)

// normalizeQueryPatterns protects Directory from planner output that is natural
// language-shaped rather than OASF-shaped. For example, it turns
// "natural language processing" into "*natural*language*processing*" so it can
// match taxonomy paths containing underscores or slash-delimited segments.
func normalizeQueryPatterns(query directory.Query) directory.Query {
	query.Name = normalizeSearchPattern(query.Name)
	query.Skill = normalizeSearchPattern(query.Skill)
	query.Domain = normalizeSearchPattern(query.Domain)
	query.Module = normalizeSearchPattern(query.Module)

	return query
}

func normalizeSearchPattern(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if strings.ContainsAny(value, "*?") {
		return strings.ReplaceAll(value, " ", "*")
	}

	tokens := searchTokenPattern.FindAllString(value, -1)
	if len(tokens) == 0 {
		return ""
	}

	return "*" + strings.Join(tokens, "*") + "*"
}

func prompt(req search.Request) string {
	limit := req.PageSize
	if limit == 0 {
		limit = int(directory.DefaultSourceLimit)
	}

	return fmt.Sprintf(`Convert the user request into Directory search query JSON.

Allowed JSON fields:
- name: string
- skill: string
- domain: string
- module: string
- trusted: string, either "true", "false", or ""
- verified: string, either "true", "false", or ""
- limit: integer

Rules:
- Return JSON only. No markdown. No explanation.
- Do not invent unsupported fields.
- Use wildcard strings for fuzzy matching, for example "*code*review*".
- Never use spaces in query values. OASF taxonomy values use underscores and slash-delimited paths, so "natural language processing" must become "*natural*language*processing*".
- Prefer skill for capability requests.
- Prefer domain for industry or subject areas.
- Prefer module only when the user asks for a protocol or integration such as MCP or A2A.
- Use empty strings for unused fields.
- Set limit to %d unless the user clearly asks for fewer results.

User request: %q`, limit, req.Query.Text)
}
