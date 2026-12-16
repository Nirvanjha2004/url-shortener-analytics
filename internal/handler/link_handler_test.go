package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Nirvanjha2004/url-shortener-analytics/internal/analytics"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/idgen"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/model"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/ratelimit"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/repository"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/service"
)

type stubRepo struct {
	store map[string]*model.Link
}

func (s *stubRepo) Create(_ context.Context, link *model.Link) error {
	if _, exists := s.store[link.ShortCode]; exists {
		return repository.ErrDuplicateAlias
	}
	cp := *link
	s.store[link.ShortCode] = &cp
	return nil
}

func (s *stubRepo) GetByShortCode(_ context.Context, shortCode string) (*model.Link, error) {
	l, ok := s.store[shortCode]
	if !ok {
		return nil, repository.ErrNotFound
	}
	cp := *l
	return &cp, nil
}

func (s *stubRepo) Ping(_ context.Context) error { return nil }

type memoryLimiter struct {
	limit  int
	counts map[string]int
}

func (m *memoryLimiter) Allow(_ context.Context, key string) (ratelimit.Result, error) {
	m.counts[key]++
	c := m.counts[key]
	rem := m.limit - c
	if rem < 0 {
		rem = 0
	}
	return ratelimit.Result{
		Allowed:    c <= m.limit,
		Limit:      m.limit,
		Remaining:  rem,
		RetryAfter: 30 * time.Second,
	}, nil
}

func TestCreateAndRedirectHandlers(t *testing.T) {
	repo := &stubRepo{store: make(map[string]*model.Link)}
	gen, err := idgen.NewSnowflake(1)
	if err != nil {
		t.Fatalf("NewSnowflake: %v", err)
	}
	svc := service.NewLinkService(repo, gen, "http://localhost:8080")
	h := NewLinkHandler(svc, nil).Routes()

	// 1. POST /api/v1/links
	body := bytes.NewBufferString(`{"long_url":"https://golang.org/doc/","expires_in_hours":48}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/links", body)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", rec.Code, rec.Body.String())
	}

	var created model.CreateLinkResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if created.ShortCode == "" {
		t.Fatal("expected non-empty short_code")
	}

	// 2. GET /{short_code} -> 302 Found
	getReq := httptest.NewRequest(http.MethodGet, "/"+created.ShortCode, nil)
	getRec := httptest.NewRecorder()
	h.ServeHTTP(getRec, getReq)

	if getRec.Code != http.StatusFound {
		t.Fatalf("expected 302 Found, got %d", getRec.Code)
	}
	if loc := getRec.Header().Get("Location"); loc != "https://golang.org/doc/" {
		t.Fatalf("expected Location https://golang.org/doc/, got %q", loc)
	}

	// 3. GET unknown code -> 404 Not Found
	missReq := httptest.NewRequest(http.MethodGet, "/doesNotExist", nil)
	missRec := httptest.NewRecorder()
	h.ServeHTTP(missRec, missReq)
	if missRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 Not Found, got %d", missRec.Code)
	}
}

func TestCreateLinkRateLimit(t *testing.T) {
	repo := &stubRepo{store: make(map[string]*model.Link)}
	gen, _ := idgen.NewSnowflake(1)
	svc := service.NewLinkService(repo, gen, "http://localhost:8080")
	limiter := &memoryLimiter{limit: 2, counts: make(map[string]int)}
	h := NewLinkHandler(svc, nil, WithRateLimiter(limiter)).Routes()

	for i := 1; i <= 3; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/links", bytes.NewBufferString(`{"long_url":"https://example.com"}`))
		req.RemoteAddr = "203.0.113.10:54321"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if i <= 2 && rec.Code != http.StatusCreated {
			t.Fatalf("request %d expected 201, got %d", i, rec.Code)
		}
		if i == 3 {
			if rec.Code != http.StatusTooManyRequests {
				t.Fatalf("request 3 expected 429, got %d", rec.Code)
			}
			if rec.Header().Get("Retry-After") == "" {
				t.Fatal("expected Retry-After header on 429")
			}
		}
	}
}

type stubAnalyticsQuerier struct {
	resp *analytics.AnalyticsResponse
}

func (s *stubAnalyticsQuerier) GetLinkAnalytics(_ context.Context, shortCode string, _, _ time.Time) (*analytics.AnalyticsResponse, error) {
	cp := *s.resp
	cp.ShortCode = shortCode
	return &cp, nil
}

type stubClickEmitter struct {
	events []analytics.ClickEvent
}

func (s *stubClickEmitter) Emit(ev analytics.ClickEvent) bool {
	s.events = append(s.events, ev)
	return true
}

func TestAnalyticsEndpointAndRedirectClickEmission(t *testing.T) {
	repo := &stubRepo{store: make(map[string]*model.Link)}
	gen, _ := idgen.NewSnowflake(1)
	svc := service.NewLinkService(repo, gen, "http://localhost:8080")

	emitter := &stubClickEmitter{}
	querier := &stubAnalyticsQuerier{
		resp: &analytics.AnalyticsResponse{
			TotalClicks:  42,
			ByDevice:     map[string]int64{"mobile": 30, "desktop": 12},
			TopReferrers: map[string]int64{"linkedin.com": 25, "direct": 17},
			HourlySeries: []analytics.HourlyPoint{
				{Hour: time.Date(2026, 12, 16, 17, 0, 0, 0, time.UTC), Clicks: 42},
			},
		},
	}

	h := NewLinkHandler(svc, nil,
		WithClickEmitter(emitter, "test-salt"),
		WithAnalyticsQuerier(querier),
	).Routes()

	// Create link and trigger redirect -> should emit 1 click event
	created, err := svc.CreateLink(context.Background(), model.CreateLinkRequest{
		LongURL:     "https://example.com/analytics-test",
		CustomAlias: "anl123",
	})
	if err != nil {
		t.Fatalf("CreateLink: %v", err)
	}

	redirReq := httptest.NewRequest(http.MethodGet, "/"+created.ShortCode, nil)
	redirReq.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0) Mobile Safari")
	redirReq.Header.Set("Referer", "https://www.linkedin.com/feed")
	redirReq.RemoteAddr = "198.51.100.7:12345"
	redirRec := httptest.NewRecorder()
	h.ServeHTTP(redirRec, redirReq)

	if redirRec.Code != http.StatusFound {
		t.Fatalf("expected 302, got %d", redirRec.Code)
	}
	if len(emitter.events) != 1 || emitter.events[0].ShortCode != "anl123" {
		t.Fatalf("expected 1 emitted click event for anl123, got %+v", emitter.events)
	}

	// GET /api/v1/links/anl123/analytics
	anlReq := httptest.NewRequest(http.MethodGet, "/api/v1/links/anl123/analytics?from=2026-12-01&to=2026-12-16", nil)
	anlRec := httptest.NewRecorder()
	h.ServeHTTP(anlRec, anlReq)

	if anlRec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", anlRec.Code, anlRec.Body.String())
	}
	var got analytics.AnalyticsResponse
	if err := json.Unmarshal(anlRec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal analytics: %v", err)
	}
	if got.TotalClicks != 42 || got.ByDevice["mobile"] != 30 {
		t.Fatalf("unexpected analytics payload: %+v", got)
	}

	// Invalid date query param -> 400 Bad Request
	badReq := httptest.NewRequest(http.MethodGet, "/api/v1/links/anl123/analytics?from=not-a-date", nil)
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for bad date, got %d", badRec.Code)
	}
}
