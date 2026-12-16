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

	"github.com/Nirvanjha2004/url-shortener-analytics/internal/model"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/ratelimit"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/service"
)

// Option configures optional dependencies on LinkHandler.
type Option func(*LinkHandler)

// WithRateLimiter enables IP rate limiting on link creation.
func WithRateLimiter(limiter ratelimit.Limiter) Option {
	return func(h *LinkHandler) {
		h.limiter = limiter
	}
}

// LinkHandler exposes HTTP endpoints for creating and resolving short links.
type LinkHandler struct {
	svc     *service.LinkService
	limiter ratelimit.Limiter
	logger  *slog.Logger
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
	mux.HandleFunc("POST /api/v1/links", h.handleCreateLink)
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

	// Limit request body to 16 KB to guard against oversized payloads.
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
	shortCode := r.PathValue("short_code")
	longURL, err := h.svc.ResolveLink(r.Context(), shortCode)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrLinkNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, service.ErrLinkExpired):
			writeError(w, http.StatusGone, err.Error())
		default:
			h.logger.Error("failed to resolve link", "short_code", shortCode, "error", err)
			writeError(w, http.StatusInternalServerError, "internal server error")
		}
		return
	}

	w.Header().Set("Location", longURL)
	w.WriteHeader(http.StatusFound)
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
