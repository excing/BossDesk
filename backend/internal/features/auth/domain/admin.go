package domain

import "context"

// AdminUser represents the single workspace administrator account.
type AdminUser struct {
	ID           string
	Username     string
	PasswordHash string
	TokenVersion int
	CreatedAt    int64
	UpdatedAt    int64
}

// Repository defines persistence operations for the administrator account.
type Repository interface {
	EnsureBootstrap(ctx context.Context, user AdminUser) error
	FindByUsername(ctx context.Context, username string) (*AdminUser, error)
	FindByID(ctx context.Context, id string) (*AdminUser, error)
	UpdatePassword(ctx context.Context, id, newHash string, updatedAt int64) error
}
