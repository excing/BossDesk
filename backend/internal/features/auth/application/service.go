package application

import (
	"context"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"bossdesk/internal/features/auth/domain"
	"bossdesk/internal/shared/crypto"
	"bossdesk/internal/shared/db"
	apperr "bossdesk/internal/shared/errors"
	"bossdesk/internal/shared/httpkit"
)

const (
	AdminActorID = httpkit.AdminActorID
	tokenTTL     = 7 * 24 * time.Hour
)

type claims struct {
	Username     string `json:"username"`
	TokenVersion int    `json:"ver"`
	jwt.RegisteredClaims
}

// Service orchestrates single-admin authentication and token verification.
type Service struct {
	repo      domain.Repository
	jwtSecret []byte
}

// NewService constructs an auth application service.
func NewService(repo domain.Repository, jwtSecret string) *Service {
	return &Service{repo: repo, jwtSecret: []byte(jwtSecret)}
}

// Bootstrap creates the default administrator account if none exists yet.
func (s *Service) Bootstrap(ctx context.Context, username, password string) error {
	hash, err := crypto.HashPassword(password)
	if err != nil {
		return apperr.Internal("hash bootstrap password", err)
	}
	now := db.NowMs()
	return s.repo.EnsureBootstrap(ctx, domain.AdminUser{
		ID:           AdminActorID,
		Username:     username,
		PasswordHash: hash,
		TokenVersion: 1,
		CreatedAt:    now,
		UpdatedAt:    now,
	})
}

// LoginResult returns the issued JWT and admin identity.
type LoginResult struct {
	Token     string `json:"token"`
	ExpiresAt int64  `json:"expires_at"`
	Username  string `json:"username"`
}

// Login validates credentials and returns a signed HS256 JWT.
func (s *Service) Login(ctx context.Context, username, password string) (*LoginResult, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return nil, apperr.InvalidInput("username and password are required")
	}
	user, err := s.repo.FindByUsername(ctx, username)
	if err != nil {
		return nil, err
	}
	if user == nil || !crypto.VerifyPassword(password, user.PasswordHash) {
		return nil, apperr.Unauthorized("invalid username or password")
	}

	now := time.Now().UTC()
	exp := now.Add(tokenTTL)
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims{
		Username:     user.Username,
		TokenVersion: user.TokenVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   user.ID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(exp),
		},
	})
	signed, err := tok.SignedString(s.jwtSecret)
	if err != nil {
		return nil, apperr.Internal("sign jwt token", err)
	}
	return &LoginResult{
		Token:     signed,
		ExpiresAt: exp.UnixMilli(),
		Username:  user.Username,
	}, nil
}

// VerifyToken validates a JWT and ensures its token version matches the current admin record.
func (s *Service) VerifyToken(ctx context.Context, rawToken string) (*domain.AdminUser, error) {
	if strings.TrimSpace(rawToken) == "" {
		return nil, apperr.Unauthorized("missing bearer token")
	}
	parsed, err := jwt.ParseWithClaims(rawToken, &claims{}, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, apperr.Unauthorized("unexpected signing method")
		}
		return s.jwtSecret, nil
	})
	if err != nil || !parsed.Valid {
		return nil, apperr.Unauthorized("invalid or expired token")
	}
	c, ok := parsed.Claims.(*claims)
	if !ok || c.Subject == "" {
		return nil, apperr.Unauthorized("invalid token claims")
	}
	user, err := s.repo.FindByID(ctx, c.Subject)
	if err != nil {
		return nil, err
	}
	if user == nil || user.TokenVersion != c.TokenVersion {
		return nil, apperr.Unauthorized("token has been invalidated")
	}
	return user, nil
}

// ChangePassword updates the admin password and invalidates previously issued tokens.
func (s *Service) ChangePassword(ctx context.Context, adminID, oldPassword, newPassword string) error {
	if len(newPassword) < 8 {
		return apperr.InvalidInput("new password must be at least 8 characters")
	}
	user, err := s.repo.FindByID(ctx, adminID)
	if err != nil {
		return err
	}
	if user == nil {
		return apperr.NotFound("admin user not found")
	}
	if !crypto.VerifyPassword(oldPassword, user.PasswordHash) {
		return apperr.Unauthorized("current password is incorrect")
	}
	newHash, err := crypto.HashPassword(newPassword)
	if err != nil {
		return apperr.Internal("hash new password", err)
	}
	return s.repo.UpdatePassword(ctx, adminID, newHash, db.NowMs())
}
