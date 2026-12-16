package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/Nirvanjha2004/url-shortener-analytics/internal/idgen"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/model"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/repository"
)

var (
	ErrInvalidURL     = errors.New("long_url must be a valid http or https URL")
	ErrInvalidAlias   = errors.New("custom_alias must be 3-32 alphanumeric, hyphen, or underscore characters")
	ErrReservedAlias  = errors.New("custom_alias uses a reserved path")
	ErrInvalidExpiry  = errors.New("expires_in_hours must be between 1 and 87600")
	ErrLinkNotFound   = errors.New("short link not found")
	ErrLinkExpired    = errors.New("short link has expired")
	ErrAliasTaken     = errors.New("custom alias is already in use")
	validAliasPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{3,32}$`)
	reservedAliases   = map[string]struct{}{
		"api":     {},
		"healthz": {},
		"readyz":  {},
		"metrics": {},
	}
)

// LinkService coordinates link creation and resolution.
type LinkService struct {
	repo    repository.LinkRepository
	idGen   *idgen.Snowflake
	baseURL string
	nowFunc func() time.Time
}

// NewLinkService constructs a LinkService.
func NewLinkService(repo repository.LinkRepository, idGen *idgen.Snowflake, baseURL string) *LinkService {
	return &LinkService{
		repo:    repo,
		idGen:   idGen,
		baseURL: strings.TrimRight(baseURL, "/"),
		nowFunc: func() time.Time { return time.Now().UTC() },
	}
}

// CreateLink validates input, generates a Snowflake ID & Base62 short code, and persists the link.
func (s *LinkService) CreateLink(ctx context.Context, req model.CreateLinkRequest) (*model.CreateLinkResponse, error) {
	longURL := strings.TrimSpace(req.LongURL)
	if err := validateLongURL(longURL); err != nil {
		return nil, err
	}

	var expiresAt *time.Time
	if req.ExpiresInHours != nil {
		hours := *req.ExpiresInHours
		if hours < 1 || hours > 87600 {
			return nil, ErrInvalidExpiry
		}
		t := s.nowFunc().Add(time.Duration(hours) * time.Hour).Truncate(time.Second)
		expiresAt = &t
	}

	id, generatedCode, err := s.idGen.NextCode()
	if err != nil {
		return nil, fmt.Errorf("generate id: %w", err)
	}

	shortCode := generatedCode
	if alias := strings.TrimSpace(req.CustomAlias); alias != "" {
		if err := validateCustomAlias(alias); err != nil {
			return nil, err
		}
		shortCode = alias
	}

	link := &model.Link{
		ID:        id,
		ShortCode: shortCode,
		LongURL:   longURL,
		ExpiresAt: expiresAt,
		IsActive:  true,
	}

	if err := s.repo.Create(ctx, link); err != nil {
		if errors.Is(err, repository.ErrDuplicateAlias) {
			return nil, ErrAliasTaken
		}
		return nil, err
	}

	return &model.CreateLinkResponse{
		ShortCode: link.ShortCode,
		ShortURL:  fmt.Sprintf("%s/%s", s.baseURL, link.ShortCode),
		LongURL:   link.LongURL,
		ExpiresAt: link.ExpiresAt,
	}, nil
}

// ResolveLink looks up a short code and returns the destination URL if active and unexpired.
func (s *LinkService) ResolveLink(ctx context.Context, shortCode string) (string, error) {
	shortCode = strings.TrimSpace(shortCode)
	if shortCode == "" {
		return "", ErrLinkNotFound
	}

	link, err := s.repo.GetByShortCode(ctx, shortCode)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return "", ErrLinkNotFound
		}
		return "", err
	}

	if !link.IsActive {
		return "", ErrLinkNotFound
	}

	if link.ExpiresAt != nil && !s.nowFunc().Before(*link.ExpiresAt) {
		return "", ErrLinkExpired
	}

	return link.LongURL, nil
}

// HealthCheck verifies backing store readiness.
func (s *LinkService) HealthCheck(ctx context.Context) error {
	return s.repo.Ping(ctx)
}

func validateLongURL(raw string) error {
	if raw == "" {
		return ErrInvalidURL
	}
	u, err := url.ParseRequestURI(raw)
	if err != nil {
		return ErrInvalidURL
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ErrInvalidURL
	}
	return nil
}

func validateCustomAlias(alias string) error {
	if !validAliasPattern.MatchString(alias) {
		return ErrInvalidAlias
	}
	if _, reserved := reservedAliases[strings.ToLower(alias)]; reserved {
		return ErrReservedAlias
	}
	return nil
}
