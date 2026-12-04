package domain

import "context"

// StoredFile represents an uploaded local file record.
type StoredFile struct {
	ID           string `json:"id"`
	StorageKey   string `json:"storage_key"`
	OriginalName string `json:"original_name"`
	MimeType     string `json:"mime_type"`
	SizeBytes    int64  `json:"size_bytes"`
	SHA256       string `json:"sha256"`
	UploaderID   string `json:"uploader_id"`
	CreatedAt    int64  `json:"created_at"`
}

// Repository persists StoredFile metadata and checks caller download authorization.
type Repository interface {
	Create(ctx context.Context, f StoredFile) error
	FindByID(ctx context.Context, id string) (*StoredFile, error)
	ExistsAll(ctx context.Context, ids []string) (bool, error)
	CanAgentAccessFile(ctx context.Context, agentID, fileID string) (bool, error)
}
