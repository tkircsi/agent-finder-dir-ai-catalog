package catalog

type Catalog struct {
	SpecVersion string  `json:"specVersion"`
	Host        *Host   `json:"host,omitempty"`
	Entries     []Entry `json:"entries"`
}

type Host struct {
	DisplayName      string `json:"displayName"`
	Identifier       string `json:"identifier,omitempty"`
	DocumentationURL string `json:"documentationUrl,omitempty"`
}

type Entry struct {
	Identifier    string         `json:"identifier"`
	DisplayName   string         `json:"displayName"`
	MediaType     string         `json:"mediaType"`
	URL           string         `json:"url,omitempty"`
	Data          any            `json:"data,omitempty"`
	Description   string         `json:"description,omitempty"`
	Tags          []string       `json:"tags,omitempty"`
	Version       string         `json:"version,omitempty"`
	UpdatedAt     string         `json:"updatedAt,omitempty"`
	Metadata      map[string]any `json:"metadata,omitempty"`
	TrustManifest *TrustManifest `json:"trustManifest,omitempty"`
}

type TrustManifest struct {
	Identity     string         `json:"identity"`
	IdentityType string         `json:"identityType,omitempty"`
	Metadata     map[string]any `json:"metadata,omitempty"`
}
