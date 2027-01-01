// Package domain contains shared value and artifact types.
package domain

type ToolSource string

const (
	ToolSourceBuiltin ToolSource = "builtin"
	ToolSourceMCP     ToolSource = "mcp"
	ToolSourceBrowser ToolSource = "browser"
)

type ArtifactKind string

const (
	ArtifactKindLoom ArtifactKind = "loom"
)

type CharacterValue struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type Artifact struct {
	ID             string       `json:"id"`
	Kind           ArtifactKind `json:"kind"`
	MediaType      string       `json:"media_type"`
	ByteSize       int64        `json:"byte_size"`
	SHA256         string       `json:"sha256"`
	BlobKey        string       `json:"blob_key"`
	SourceMetaJSON string       `json:"source_meta_json,omitempty"`
	Pinned         bool         `json:"pinned"`
	CreatedAt      int64        `json:"created_at"`
	LastAccessedAt int64        `json:"last_accessed_at"`
}
