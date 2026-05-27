package search

import (
	"context"
	"errors"

	"github.com/tkircsi/dir-ai-catalog/internal/catalog"
	"github.com/tkircsi/dir-ai-catalog/internal/directory"
)

var ErrPlannerUnavailable = errors.New("search planner unavailable")

type Request struct {
	Query    Query `json:"query"`
	PageSize int   `json:"pageSize,omitempty"`
}

type Query struct {
	Text     string `json:"text"`
	Type     string `json:"type,omitempty"`
	Trusted  string `json:"trusted,omitempty"`
	Verified string `json:"verified,omitempty"`
}

type Response struct {
	Results []Result `json:"results"`
}

type Result struct {
	catalog.Entry
	Score  int    `json:"score"`
	Source string `json:"source"`
}

type Planner interface {
	Plan(ctx context.Context, req Request) (directory.Query, error)
}
