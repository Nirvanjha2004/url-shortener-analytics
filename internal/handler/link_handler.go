package handler

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Nirvanjha2004/url-shortener-analytics/internal/analytics"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/metrics"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/model"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/ratelimit"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/service"
)

// ClickEmitter enqueues click events asynchronously without blocking redirects.
type ClickEmitter interface {
	Emit(ev analytics.ClickEvent) bool
}

// Option configures optional dependencies on LinkHandler.
type Option func(*LinkHandler)

// WithRateLimiter enables IP rate limiting on link creation.
func WithRateLimiter(limiter ratelimit.Limiter) Option {
	return func(h *LinkHandler) {
		h.limiter = limiter
	}
}

// WithClickEmitter enables non-blocking async click analytics emission on redirects.
func WithClickEmitter(emitter ClickEmitter, ipSalt string) Option {
	return func(h *LinkHandler) {
		h.emitter = emitter
		h.ipSalt = ipSalt
	}
}

// WithAnalyticsQuerier enables the GET /api/v1/links/{short_code}/analytics endpoint.
func WithAnalyticsQuerier(querier analytics.AnalyticsQuerier) Option {
	return func(h *LinkHandler) {
		h.analytics = querier
	}
}

// WithMetrics exposes GET /metrics and records redirect latency & status counters.
func WithMetrics(reg *metrics.Registry) Option {
	return func(h *LinkHandler) {
		h.metrics = reg
	}
}

// LinkHandler exposes HTTP endpoints for creating, resolving, and analyzing short links.
type LinkHandler struct {
	svc       *service.LinkService
	limiter   ratelimit.Limiter
	emitter   ClickEmitter
	ipSalt    string
	analytics analytics.AnalyticsQuerier
	metrics   *metrics.Registry
	logger    *slog.Logger
}

// NewLinkHandler creates a new LinkHandler.
func NewLinkHandler(svc *service.LinkService, logger *slog.Logger, opts ...Option) *LinkHandler {
	if logger == nil {
		logger = slog.Default()
	}
	h := &LinkHandler{svc: svc, logger: logger}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

// Routes registers HTTP routes on a ServeMux.
func (h *LinkHandler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.handleHealthz)
	if h.metrics != nil {
		mux.Handle("GET /metrics", h.metrics.Handler())
	}
	mux.HandleFunc("POST /api/v1/links", h.handleCreateLink)
	mux.HandleFunc("GET /api/v1/links/{short_code}/analytics", h.handleGetAnalytics)
	mux.HandleFunc("GET /{short_code}", h.handleRedirect)
	return mux
}

func (h *LinkHandler) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.HealthCheck(r.Context()); err != nil {
		h.logger.Error("health check failed", "error", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"status": "unhealthy",
			"error":  err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"cache":  h.svc.CacheStats(),
	})
}

func (h *LinkHandler) handleCreateLink(w http.ResponseWriter, r *http.Request) {
	if h.limiter != nil {
		clientIP := extractClientIP(r)
		res, err := h.limiter.Allow(r.Context(), clientIP)
		if err != nil {
			h.logger.Warn("rate limiter error; failing open", "ip", clientIP, "error", err)
		} else {
			w.Header().Set("X-RateLimit-Limit", strconv.Itoa(res.Limit))
			w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(res.Remaining))
			if !res.Allowed {
				retrySec := int(math.Ceil(res.RetryAfter.Seconds()))
				if retrySec < 1 {
					retrySec = 1
				}
				w.Header().Set("Retry-After", strconv.Itoa(retrySec))
				writeError(w, http.StatusTooManyRequests, "rate limit exceeded; please retry later")
				return
			}
		}
	}

	body := http.MaxBytesReader(w, r.Body, 16*1024)
	defer body.Close()

	var req model.CreateLinkRequest
	dec := json.NewDecoder(body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		if errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "request body is required")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	resp, err := h.svc.CreateLink(r.Context(), req)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidURL),
			errors.Is(err, service.ErrInvalidAlias),
			errors.Is(err, service.ErrReservedAlias),
			errors.Is(err, service.ErrInvalidExpiry):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, service.ErrAliasTaken):
			writeError(w, http.StatusConflict, err.Error())
		default:
			h.logger.Error("failed to create link", "error", err)
			writeError(w, http.StatusInternalServerError, "internal server error")
		}
		return
	}

	writeJSON(w, http.StatusCreated, resp)
}

func (h *LinkHandler) handleRedirect(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	shortCode := r.PathValue("short_code")
	longURL, err := h.svc.ResolveLink(r.Context(), shortCode)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrLinkNotFound):
			h.metrics.ObserveRedirect("404", time.Since(start))
			writeError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, service.ErrLinkExpired):
			h.metrics.ObserveRedirect("410", time.Since(start))
			writeError(w, http.StatusGone, err.Error())
		default:
			h.metrics.ObserveRedirect("500", time.Since(start))
			h.logger.Error("failed to resolve link", "short_code", shortCode, "error", err)
			writeError(w, http.StatusInternalServerError, "internal server error")
		}
		return
	}

	if h.emitter != nil {
		country := strings.TrimSpace(r.Header.Get("CF-IPCountry"))
		if country == "" {
			country = strings.TrimSpace(r.Header.Get("X-Country-Code"))
		}
		if country == "" {
			country = "XX"
		}
		h.emitter.Emit(analytics.ClickEvent{
			ShortCode:   shortCode,
			Timestamp:   time.Now().UTC(),
			UserAgent:   r.UserAgent(),
			Referrer:    r.Referer(),
			HashedIP:    analytics.HashIP(extractClientIP(r), h.ipSalt),
			CountryCode: strings.ToUpper(country),
		})
	}

	w.Header().Set("Location", longURL)
	w.WriteHeader(http.StatusFound)
	h.metrics.ObserveRedirect("302", time.Since(start))
}

func (h *LinkHandler) handleGetAnalytics(w http.ResponseWriter, r *http.Request) {
	if h.analytics == nil {
		writeError(w, http.StatusServiceUnavailable, "analytics service not configured")
		return
	}

	shortCode := r.PathValue("short_code")
	now := time.Now().UTC()
	from := now.Add(-30 * 24 * time.Hour).Truncate(time.Hour)
	to := now.Add(time.Hour)

	if fromStr := strings.TrimSpace(r.URL.Query().Get("from")); fromStr != "" {
		parsed, err := parseDateParam(fromStr, false)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid 'from' date; expected YYYY-MM-DD or RFC3339")
			return
		}
		from = parsed
	}
	if toStr := strings.TrimSpace(r.URL.Query().Get("to")); toStr != "" {
		parsed, err := parseDateParam(toStr, true)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid 'to' date; expected YYYY-MM-DD or RFC3339")
			return
		}
		to = parsed
	}

	resp, err := h.analytics.GetLinkAnalytics(r.Context(), shortCode, from, to)
	if err != nil {
		h.logger.Error("failed to query link analytics", "short_code", shortCode, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

func parseDateParam(val string, endOfDay bool) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, val); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.Parse("2006-01-02", val); err == nil {
		if endOfDay {
			return t.UTC().Add(24*time.Hour - time.Nanosecond), nil
		}
		return t.UTC(), nil
	}
	return time.Time{}, errors.New("invalid date format")
}

func extractClientIP(r *http.Request) string {
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		parts := strings.Split(xff, ",")
		if ip := strings.TrimSpace(parts[0]); ip != "" {
			return ip
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
