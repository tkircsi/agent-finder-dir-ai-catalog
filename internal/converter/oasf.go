package converter

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	corev1 "github.com/agntcy/dir/api/core/v1"
	"github.com/tkircsi/dir-ai-catalog/internal/catalog"
)

const (
	mediaTypeAICatalog = "application/ai-catalog+json"
	mediaTypeA2A       = "application/a2a-agent-card+json"
	mediaTypeMCP       = "application/mcp-server-card+json"
	mediaTypeJSON      = "application/json"
)

var safeIDPart = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

type OASFToAICatalogConverter struct{}

func (OASFToAICatalogConverter) Supports(record *corev1.Record) bool {
	if record == nil || record.GetData() == nil {
		return false
	}

	data := record.GetData().AsMap()
	_, hasName := stringValue(data, "name")
	_, hasSchema := stringValue(data, "schema_version")

	return hasName && hasSchema
}

func (c OASFToAICatalogConverter) Convert(_ context.Context, input ConvertInput) ([]catalog.Entry, error) {
	if !c.Supports(input.Record) {
		return nil, fmt.Errorf("record is not a supported OASF record")
	}

	data := input.Record.GetData().AsMap()
	modules := mapSlice(data, "modules")
	base := c.baseEntry(data, input)

	if len(modules) == 1 {
		entry := c.moduleEntry(base.Identifier, base.DisplayName, modules[0], data)
		entry.Version = base.Version
		entry.Description = base.Description
		entry.Tags = mergeTags(base.Tags, entry.Tags)
		entry.TrustManifest = base.TrustManifest

		return []catalog.Entry{entry}, nil
	}

	children := make([]catalog.Entry, 0, len(modules))
	for _, module := range modules {
		children = append(children, c.moduleEntry(base.Identifier, base.DisplayName, module, data))
	}

	base.MediaType = mediaTypeAICatalog
	base.Data = catalog.Catalog{
		SpecVersion: "1.0",
		Entries:     children,
	}

	return []catalog.Entry{base}, nil
}

func (OASFToAICatalogConverter) baseEntry(data map[string]any, input ConvertInput) catalog.Entry {
	name, _ := stringValue(data, "name")
	version, _ := stringValue(data, "version")
	description, _ := stringValue(data, "description")

	identifier := "urn:ai:agntcy.org:cid:" + input.CID
	entry := catalog.Entry{
		Identifier:  identifier,
		DisplayName: name,
		Version:     version,
		Description: description,
		Tags:        recordTags(data, input.Annotations),
	}

	if input.Trusted != nil || input.Verified != nil {
		metadata := map[string]any{}
		if input.Trusted != nil {
			metadata["trusted"] = *input.Trusted
		}
		if input.Verified != nil {
			metadata["verified"] = *input.Verified
		}
		entry.TrustManifest = &catalog.TrustManifest{
			Identity:     identifier,
			IdentityType: "urn",
			Metadata:     metadata,
		}
	}

	return entry
}

func (OASFToAICatalogConverter) moduleEntry(recordID, recordName string, module map[string]any, record map[string]any) catalog.Entry {
	moduleName, _ := stringValue(module, "name")
	displayName := moduleDisplayName(recordName, module)
	entry := catalog.Entry{
		Identifier:  recordID + ":module:" + safeIdentifierPart(moduleName),
		DisplayName: displayName,
		MediaType:   inferMediaType(moduleName, module),
		Tags:        []string{"module:" + moduleName},
	}

	if url := moduleURL(module, record); url != "" {
		entry.URL = url
	} else if data, ok := module["data"]; ok {
		entry.Data = data
	} else {
		entry.Data = module
	}

	return entry
}

func inferMediaType(moduleName string, module map[string]any) string {
	normalized := strings.ToLower(moduleName)
	switch {
	case strings.Contains(normalized, "a2a"):
		return mediaTypeA2A
	case strings.Contains(normalized, "mcp"):
		data, _ := module["data"].(map[string]any)
		if _, ok := data["card_data"]; ok {
			return mediaTypeMCP
		}

		return mediaTypeJSON
	default:
		return mediaTypeJSON
	}
}

func moduleURL(module map[string]any, record map[string]any) string {
	data, _ := module["data"].(map[string]any)
	if url, ok := stringValue(data, "url"); ok {
		return url
	}

	if card, ok := data["card_data"].(map[string]any); ok {
		if interfaces := mapSlice(card, "supportedInterfaces"); len(interfaces) > 0 {
			if url, ok := stringValue(interfaces[0], "url"); ok {
				return url
			}
		}
	}

	if locators := mapSlice(record, "locators"); len(locators) > 0 {
		if urls, ok := locators[0]["urls"].([]any); ok && len(urls) > 0 {
			if url, ok := urls[0].(string); ok {
				return url
			}
		}
	}

	return ""
}

func moduleDisplayName(recordName string, module map[string]any) string {
	moduleName, _ := stringValue(module, "name")
	data, _ := module["data"].(map[string]any)
	if name, ok := stringValue(data, "name"); ok {
		return name
	}
	if card, ok := data["card_data"].(map[string]any); ok {
		if name, ok := stringValue(card, "name"); ok {
			return name
		}
	}
	if moduleName != "" {
		return recordName + " " + moduleName
	}

	return recordName
}

func recordTags(data map[string]any, annotations map[string]string) []string {
	schemaVersion, _ := stringValue(data, "schema_version")
	prefix := "oasf:" + schemaVersion
	tags := []string{}

	for _, skill := range mapSlice(data, "skills") {
		if name, ok := stringValue(skill, "name"); ok {
			tags = append(tags, prefix+":skill:"+name)
		}
		if id, ok := numericString(skill["id"]); ok {
			tags = append(tags, prefix+":skill-id:"+id)
		}
	}

	for _, domain := range mapSlice(data, "domains") {
		if name, ok := stringValue(domain, "name"); ok {
			tags = append(tags, prefix+":domain:"+name)
		}
	}

	for _, module := range mapSlice(data, "modules") {
		if name, ok := stringValue(module, "name"); ok {
			tags = append(tags, "module:"+name)
		}
	}

	for key, value := range annotations {
		tags = append(tags, key)
		if value != "" {
			tags = append(tags, key+"="+value)
		}
	}

	return uniqueSorted(tags)
}

func stringValue(data map[string]any, key string) (string, bool) {
	value, ok := data[key].(string)
	if !ok || value == "" {
		return "", false
	}

	return value, true
}

func mapSlice(data map[string]any, key string) []map[string]any {
	values, ok := data[key].([]any)
	if !ok {
		return nil
	}

	result := make([]map[string]any, 0, len(values))
	for _, value := range values {
		item, ok := value.(map[string]any)
		if ok {
			result = append(result, item)
		}
	}

	return result
}

func numericString(value any) (string, bool) {
	switch typed := value.(type) {
	case int:
		return fmt.Sprintf("%d", typed), true
	case int64:
		return fmt.Sprintf("%d", typed), true
	case float64:
		return fmt.Sprintf("%.0f", typed), true
	case string:
		return typed, typed != ""
	default:
		return "", false
	}
}

func safeIdentifierPart(value string) string {
	value = strings.Trim(safeIDPart.ReplaceAllString(value, "-"), "-")
	if value == "" {
		return "module"
	}

	return value
}

func mergeTags(left, right []string) []string {
	return uniqueSorted(append(left, right...))
}

func uniqueSorted(values []string) []string {
	seen := map[string]struct{}{}
	result := []string{}
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)

	return result
}
