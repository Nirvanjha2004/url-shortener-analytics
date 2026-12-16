package analytics

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strings"
	"time"
)

// ClickEvent is the raw event emitted on every redirect without blocking the caller.
type ClickEvent struct {
	ShortCode   string    `json:"short_code"`
	Timestamp   time.Time `json:"timestamp"`
	UserAgent   string    `json:"user_agent"`
	Referrer    string    `json:"referrer"`
	HashedIP    string    `json:"hashed_ip"`
	CountryCode string    `json:"country_code"`
}

// HourlyStatRow represents one pre-aggregated bucket in PostgreSQL `click_stats_hourly`.
type HourlyStatRow struct {
	ShortCode      string
	HourBucket     time.Time
	DeviceType     string
	CountryCode    string
	ReferrerDomain string
	ClickCount     int64
}

// HourlyPoint is one data point in the analytics API time-series.
type HourlyPoint struct {
	Hour   time.Time `json:"hour"`
	Clicks int64     `json:"clicks"`
}

// AnalyticsResponse is the JSON response for GET /api/v1/links/{short_code}/analytics.
type AnalyticsResponse struct {
	ShortCode    string           `json:"short_code"`
	TotalClicks  int64            `json:"total_clicks"`
	ByDevice     map[string]int64 `json:"by_device"`
	TopReferrers map[string]int64 `json:"top_referrers"`
	HourlySeries []HourlyPoint    `json:"hourly_series"`
}

// ParseUserAgent extracts a normalized device type (mobile/desktop/bot/unknown)
// and browser name (chrome/safari/firefox/edge/bot/other/unknown).
func ParseUserAgent(ua string) (deviceType, browser string) {
	ua = strings.TrimSpace(ua)
	if ua == "" {
		return "unknown", "unknown"
	}
	lower := strings.ToLower(ua)

	// Detect bots first
	if strings.Contains(lower, "bot") ||
		strings.Contains(lower, "crawler") ||
		strings.Contains(lower, "spider") ||
		strings.Contains(lower, "curl/") ||
		strings.Contains(lower, "wget/") {
		return "bot", "bot"
	}

	// Device classification
	switch {
	case strings.Contains(lower, "iphone"),
		strings.Contains(lower, "android"),
		strings.Contains(lower, "mobile"),
		strings.Contains(lower, "ipad"):
		deviceType = "mobile"
	case strings.Contains(lower, "windows"),
		strings.Contains(lower, "macintosh"),
		strings.Contains(lower, "mac os"),
		strings.Contains(lower, "linux"),
		strings.Contains(lower, "x11"):
		deviceType = "desktop"
	default:
		deviceType = "unknown"
	}

	// Browser classification (order matters: Edge contains Chrome, Chrome contains Safari)
	switch {
	case strings.Contains(lower, "edg/") || strings.Contains(lower, "edge/"):
		browser = "edge"
	case strings.Contains(lower, "firefox/"):
		browser = "firefox"
	case strings.Contains(lower, "chrome/") || strings.Contains(lower, "crios/"):
		browser = "chrome"
	case strings.Contains(lower, "safari/"):
		browser = "safari"
	default:
		browser = "other"
	}

	return deviceType, browser
}

// ParseReferrerDomain extracts a normalized lowercase host without leading "www.".
// Returns "direct" for empty or unparseable referrers.
func ParseReferrerDomain(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "direct"
	}
	u, err := url.Parse(ref)
	if err != nil || u.Host == "" {
		return "direct"
	}
	host := strings.ToLower(u.Hostname())
	host = strings.TrimPrefix(host, "www.")
	if host == "" {
		return "direct"
	}
	return host
}

// HashIP produces a privacy-safe deterministic SHA-256 hex digest of an IP + salt.
func HashIP(ip, salt string) string {
	sum := sha256.Sum256([]byte(salt + ":" + strings.TrimSpace(ip)))
	return hex.EncodeToString(sum[:16]) // 128-bit hex prefix
}
