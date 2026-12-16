package analytics

import "testing"

func TestParseUserAgent(t *testing.T) {
	cases := []struct {
		name        string
		ua          string
		wantDevice  string
		wantBrowser string
	}{
		{
			name:        "iPhone Safari",
			ua:          "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1",
			wantDevice:  "mobile",
			wantBrowser: "safari",
		},
		{
			name:        "Android Chrome",
			ua:          "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/125.0.0.0 Mobile Safari/537.36",
			wantDevice:  "mobile",
			wantBrowser: "chrome",
		},
		{
			name:        "Windows Desktop Edge",
			ua:          "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/125.0.0.0 Safari/537.36 Edg/125.0.0.0",
			wantDevice:  "desktop",
			wantBrowser: "edge",
		},
		{
			name:        "macOS Firefox",
			ua:          "Mozilla/5.0 (Macintosh; Intel Mac OS X 14.5; rv:126.0) Gecko/20100101 Firefox/126.0",
			wantDevice:  "desktop",
			wantBrowser: "firefox",
		},
		{
			name:        "Bot crawler",
			ua:          "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)",
			wantDevice:  "bot",
			wantBrowser: "bot",
		},
		{
			name:        "Empty UA",
			ua:          "",
			wantDevice:  "unknown",
			wantBrowser: "unknown",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotDevice, gotBrowser := ParseUserAgent(tc.ua)
			if gotDevice != tc.wantDevice || gotBrowser != tc.wantBrowser {
				t.Fatalf("ParseUserAgent(%q) = (%q, %q), want (%q, %q)", tc.ua, gotDevice, gotBrowser, tc.wantDevice, tc.wantBrowser)
			}
		})
	}
}

func TestParseReferrerDomain(t *testing.T) {
	cases := []struct {
		ref  string
		want string
	}{
		{"", "direct"},
		{"   ", "direct"},
		{"https://www.linkedin.com/feed/update/123", "linkedin.com"},
		{"https://x.com/golang/status/999", "x.com"},
		{"http://Sub.Example.COM:8080/path", "sub.example.com"},
		{"not-a-valid-url", "direct"},
	}

	for _, tc := range cases {
		if got := ParseReferrerDomain(tc.ref); got != tc.want {
			t.Fatalf("ParseReferrerDomain(%q) = %q, want %q", tc.ref, got, tc.want)
		}
	}
}

func TestHashIP(t *testing.T) {
	h1 := HashIP("203.0.113.42", "salt-1")
	h2 := HashIP("203.0.113.42", "salt-1")
	h3 := HashIP("203.0.113.43", "salt-1")

	if h1 == "" || h1 == "203.0.113.42" {
		t.Fatalf("expected hashed IP, got %q", h1)
	}
	if h1 != h2 {
		t.Fatalf("expected deterministic hash: %q != %q", h1, h2)
	}
	if h1 == h3 {
		t.Fatalf("expected different IPs to hash differently")
	}
}
