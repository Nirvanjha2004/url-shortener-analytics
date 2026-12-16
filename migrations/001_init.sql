-- Initial schema for URL Shortener & Click Analytics Platform

CREATE TABLE IF NOT EXISTS links (
    id          BIGINT PRIMARY KEY,
    short_code  VARCHAR(32) NOT NULL UNIQUE,
    long_url    TEXT NOT NULL,
    expires_at  TIMESTAMPTZ,
    is_active   BOOLEAN NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_links_short_code_active
    ON links (short_code)
    WHERE is_active = TRUE;

CREATE TABLE IF NOT EXISTS click_stats_hourly (
    short_code      VARCHAR(32) NOT NULL,
    hour_bucket     TIMESTAMPTZ NOT NULL,
    device_type     VARCHAR(32) NOT NULL DEFAULT 'unknown',
    country_code    VARCHAR(8)  NOT NULL DEFAULT 'XX',
    referrer_domain VARCHAR(255) NOT NULL DEFAULT 'direct',
    click_count     BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (short_code, hour_bucket, device_type, country_code, referrer_domain)
);

CREATE INDEX IF NOT EXISTS idx_click_stats_hourly_code_hour
    ON click_stats_hourly (short_code, hour_bucket DESC);
