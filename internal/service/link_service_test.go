package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Nirvanjha2004/url-shortener-analytics/internal/idgen"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/model"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/repository"
)

type memoryRepo struct {
	links map[string]*model.Link
}

func newMemoryRepo() *memoryRepo {
	return &memoryRepo{links: make(map[string]*model.Link)}
}

func (m *memoryRepo) Create(_ context.Context, link *model.Link) error {
	if _, exists := m.links[link.ShortCode]; exists {
		return repository.ErrDuplicateAlias
	}
	cp := *link
	cp.CreatedAt = time.Now().UTC()
	m.links[link.ShortCode] = &cp
	return nil
}

func (m *memoryRepo) GetByShortCode(_ context.Context, shortCode string) (*model.Link, error) {
	link, ok := m.links[shortCode]
	if !ok {
		return nil, repository.ErrNotFound
	}
	cp := *link
	return &cp, nil
}

func (m *memoryRepo) Ping(_ context.Context) error { return nil }

func TestCreateAndResolveLink(t *testing.T) {
	repo := newMemoryRepo()
	gen, err := idgen.NewSnowflake(1)
	if err != nil {
		t.Fatalf("NewSnowflake: %v", err)
	}
	svc := NewLinkService(repo, gen, "http://localhost:8080")

	hours := 24
	resp, err := svc.CreateLink(context.Background(), model.CreateLinkRequest{
		LongURL:        "https://engineering.example.com/posts/go-concurrency",
		ExpiresInHours: &hours,
	})
	if err != nil {
		t.Fatalf("CreateLink failed: %v", err)
	}
	if resp.ShortCode == "" {
		t.Fatal("expected non-empty short_code")
	}
	if resp.ShortURL != "http://localhost:8080/"+resp.ShortCode {
		t.Fatalf("unexpected short_url: %s", resp.ShortURL)
	}
	if resp.ExpiresAt == nil {
		t.Fatal("expected expires_at to be set")
	}

	dest, err := svc.ResolveLink(context.Background(), resp.ShortCode)
	if err != nil {
		t.Fatalf("ResolveLink failed: %v", err)
	}
	if dest != "https://engineering.example.com/posts/go-concurrency" {
		t.Fatalf("unexpected resolved URL: %s", dest)
	}
}

func TestCustomAliasAndDuplicateRejection(t *testing.T) {
	repo := newMemoryRepo()
	gen, _ := idgen.NewSnowflake(1)
	svc := NewLinkService(repo, gen, "http://localhost:8080")

	_, err := svc.CreateLink(context.Background(), model.CreateLinkRequest{
		LongURL:     "https://example.com/first",
		CustomAlias: "my-link",
	})
	if err != nil {
		t.Fatalf("first custom alias failed: %v", err)
	}

	_, err = svc.CreateLink(context.Background(), model.CreateLinkRequest{
		LongURL:     "https://example.com/second",
		CustomAlias: "my-link",
	})
	if !errors.Is(err, ErrAliasTaken) {
		t.Fatalf("expected ErrAliasTaken, got %v", err)
	}
}

func TestValidationAndExpiry(t *testing.T) {
	repo := newMemoryRepo()
	gen, _ := idgen.NewSnowflake(1)
	svc := NewLinkService(repo, gen, "http://localhost:8080")

	now := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	svc.nowFunc = func() time.Time { return now }

	if _, err := svc.CreateLink(context.Background(), model.CreateLinkRequest{LongURL: "ftp://bad.example.com"}); !errors.Is(err, ErrInvalidURL) {
		t.Fatalf("expected ErrInvalidURL, got %v", err)
	}
	if _, err := svc.CreateLink(context.Background(), model.CreateLinkRequest{LongURL: "https://example.com", CustomAlias: "api"}); !errors.Is(err, ErrReservedAlias) {
		t.Fatalf("expected ErrReservedAlias, got %v", err)
	}

	hours := 1
	resp, err := svc.CreateLink(context.Background(), model.CreateLinkRequest{
		LongURL:        "https://example.com/temp",
		ExpiresInHours: &hours,
	})
	if err != nil {
		t.Fatalf("CreateLink failed: %v", err)
	}

	// Advance clock past expiry
	now = now.Add(2 * time.Hour)
	if _, err := svc.ResolveLink(context.Background(), resp.ShortCode); !errors.Is(err, ErrLinkExpired) {
		t.Fatalf("expected ErrLinkExpired, got %v", err)
	}
}
