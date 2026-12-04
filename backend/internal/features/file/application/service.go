package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"bossdesk/internal/features/file/domain"
	rbacdomain "bossdesk/internal/features/rbac/domain"
	"bossdesk/internal/shared/db"
	apperr "bossdesk/internal/shared/errors"
	"bossdesk/internal/shared/httpkit"
)

// Service manages localfile upload/download with strict path sanitization and RBAC checks.
type Service struct {
	repo           domain.Repository
	storageRoot    string
	maxUploadBytes int64
}

func NewService(repo domain.Repository, storageRoot string, maxUploadBytes int64) (*Service, error) {
	abs, err := filepath.Abs(storageRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve storage root: %w", err)
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, fmt.Errorf("create storage root: %w", err)
	}
	return &Service{repo: repo, storageRoot: abs, maxUploadBytes: maxUploadBytes}, nil
}

// MaxUploadBytes returns the configured maximum allowed single upload size.
func (s *Service) MaxUploadBytes() int64 {
	return s.maxUploadBytes
}

// Upload saves a stream to local disk and records metadata.
func (s *Service) Upload(ctx context.Context, principal httpkit.Principal, originalName, contentType string, sizeHint int64, r io.Reader) (*domain.StoredFile, error) {
	if !principal.HasPermission(rbacdomain.PermFileUpload) {
		return nil, apperr.Forbidden("missing permission: " + rbacdomain.PermFileUpload)
	}
	if sizeHint > s.maxUploadBytes {
		return nil, apperr.New(apperr.CodePayloadTooLarge, http.StatusRequestEntityTooLarge, "file exceeds maximum upload limit")
	}

	safeName := filepath.Base(strings.TrimSpace(originalName))
	if safeName == "" || safeName == "." || safeName == ".." {
		safeName = "attachment.bin"
	}

	id := db.NewID()
	now := time.Now().UTC()
	relDir := filepath.Join(now.Format("2006"), now.Format("01"), now.Format("02"))
	absDir := filepath.Join(s.storageRoot, relDir)
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return nil, apperr.Internal("create storage subdir", err)
	}

	storageKey := filepath.ToSlash(filepath.Join(relDir, id+".dat"))
	absPath := filepath.Join(s.storageRoot, filepath.FromSlash(storageKey))

	out, err := os.OpenFile(absPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, apperr.Internal("create local file", err)
	}
	cleanupOnErr := func() {
		_ = out.Close()
		_ = os.Remove(absPath)
	}

	hasher := sha256.New()
	limited := io.LimitReader(r, s.maxUploadBytes+1)
	written, copyErr := io.Copy(io.MultiWriter(out, hasher), limited)
	if copyErr != nil {
		cleanupOnErr()
		return nil, apperr.Internal("write local file", copyErr)
	}
	if written > s.maxUploadBytes {
		cleanupOnErr()
		return nil, apperr.New(apperr.CodePayloadTooLarge, http.StatusRequestEntityTooLarge, "file exceeds maximum upload limit")
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(absPath)
		return nil, apperr.Internal("close local file", err)
	}

	mimeType := strings.TrimSpace(contentType)
	if mimeType == "" {
		mimeType = mime.TypeByExtension(filepath.Ext(safeName))
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	record := domain.StoredFile{
		ID:           id,
		StorageKey:   storageKey,
		OriginalName: safeName,
		MimeType:     mimeType,
		SizeBytes:    written,
		SHA256:       hex.EncodeToString(hasher.Sum(nil)),
		UploaderID:   principal.ActorID,
		CreatedAt:    db.NowMs(),
	}
	if err := s.repo.Create(ctx, record); err != nil {
		_ = os.Remove(absPath)
		return nil, err
	}
	return &record, nil
}

// OpenForDownload validates permissions and returns metadata plus an opened read-only file handle.
func (s *Service) OpenForDownload(ctx context.Context, principal httpkit.Principal, fileID string) (*domain.StoredFile, *os.File, error) {
	if !principal.HasPermission(rbacdomain.PermFileDownload) {
		return nil, nil, apperr.Forbidden("missing permission: " + rbacdomain.PermFileDownload)
	}
	meta, err := s.repo.FindByID(ctx, fileID)
	if err != nil {
		return nil, nil, err
	}
	if meta == nil {
		return nil, nil, apperr.NotFound("file not found")
	}
	if !principal.IsAdmin {
		allowed, err := s.repo.CanAgentAccessFile(ctx, principal.ActorID, fileID)
		if err != nil {
			return nil, nil, err
		}
		if !allowed {
			return nil, nil, apperr.Forbidden("file is not accessible to this agent")
		}
	}

	absPath := filepath.Join(s.storageRoot, filepath.FromSlash(meta.StorageKey))
	cleaned := filepath.Clean(absPath)
	if !strings.HasPrefix(cleaned, s.storageRoot+string(filepath.Separator)) {
		return nil, nil, apperr.Forbidden("invalid file storage path")
	}
	f, err := os.Open(cleaned)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, apperr.NotFound("physical file missing on disk")
		}
		return nil, nil, apperr.Internal("open local file", err)
	}
	return meta, f, nil
}
