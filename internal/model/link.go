package model

import "time"

// Link represents a shortened URL record stored in PostgreSQL.
type Link struct {
	ID        int64      `json:"id"`
	ShortCode string     `json:"short_code"`
	LongURL   string     `json:"long_url"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	IsActive  bool       `json:"is_active"`
	CreatedAt time.Time  `json:"created_at"`
}

// CreateLinkRequest is the JSON payload for POST /api/v1/links.
type CreateLinkRequest struct {
	LongURL        string `json:"long_url"`
	ExpiresInHours *int   `json:"expires_in_hours,omitempty"`
	CustomAlias    string `json:"custom_alias,omitempty"`
}

// CreateLinkResponse is the JSON response for POST /api/v1/links.
type CreateLinkResponse struct {
	ShortCode string     `json:"short_code"`
	ShortURL  string     `json:"short_url"`
	LongURL   string     `json:"long_url"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}
