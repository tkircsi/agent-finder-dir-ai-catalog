package converter

import (
	"context"

	corev1 "github.com/agntcy/dir/api/core/v1"
	"github.com/tkircsi/dir-ai-catalog/internal/catalog"
)

type ConvertInput struct {
	Record      *corev1.Record
	CID         string
	Annotations map[string]string
	Trusted     *bool
	Verified    *bool
}

type Converter interface {
	Supports(record *corev1.Record) bool
	Convert(ctx context.Context, input ConvertInput) ([]catalog.Entry, error)
}
