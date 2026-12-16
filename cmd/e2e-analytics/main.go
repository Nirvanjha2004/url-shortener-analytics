package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/Nirvanjha2004/url-shortener-analytics/internal/analytics"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/config"
	"github.com/Nirvanjha2004/url-shortener-analytics/internal/model"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	client := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	// 1. Create short link
	payload := []byte(`{"long_url":"https://engineering.example.com/posts/etl-pipeline"}`)
	resp, err := client.Post(cfg.BaseURL+"/api/v1/links", "application/json", bytes.NewReader(payload))
	if err != nil {
		log.Fatalf("POST /api/v1/links: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		log.Fatalf("expected 201 Created, got %d", resp.StatusCode)
	}
	var created model.CreateLinkResponse
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		log.Fatalf("decode created: %v", err)
	}
	fmt.Printf("Created link: %s -> %s\n", created.ShortCode, created.LongURL)

	// 2. Fire 2,000 test clicks concurrently
	const totalClicks = 2000
	const workers = 20
	uas := []string{
		"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0) AppleWebKit/605.1.15 Mobile/15E148 Safari/604.1",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/125.0.0.0 Safari/537.36",
	}
	refs := []string{
		"https://www.linkedin.com/feed",
		"https://x.com/golang",
		"",
	}

	start := time.Now()
	jobs := make(chan int, totalClicks)
	for i := 0; i < totalClicks; i++ {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				req, _ := http.NewRequest(http.MethodGet, cfg.BaseURL+"/"+created.ShortCode, nil)
				req.Header.Set("User-Agent", uas[i%len(uas)])
				if r := refs[i%len(refs)]; r != "" {
					req.Header.Set("Referer", r)
				}
				r, err := client.Do(req)
				if err != nil {
					log.Fatalf("GET redirect %d: %v", i, err)
				}
				r.Body.Close()
				if r.StatusCode != http.StatusFound {
					log.Fatalf("GET redirect %d expected 302, got %d", i, r.StatusCode)
				}
			}
		}()
	}
	wg.Wait()
	fmt.Printf("Fired %d redirects in %s (%.0f RPS)\n", totalClicks, time.Since(start).Round(time.Millisecond), float64(totalClicks)/time.Since(start).Seconds())

	// 3. Poll /api/v1/links/{short_code}/analytics until all 2,000 clicks are aggregated
	var anl analytics.AnalyticsResponse
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		r, err := client.Get(cfg.BaseURL + "/api/v1/links/" + created.ShortCode + "/analytics")
		if err == nil {
			_ = json.NewDecoder(r.Body).Decode(&anl)
			r.Body.Close()
			if anl.TotalClicks >= totalClicks {
				break
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	out, _ := json.MarshalIndent(anl, "", "  ")
	fmt.Printf("Analytics API response:\n%s\n", string(out))
	if anl.TotalClicks < totalClicks {
		log.Fatalf("expected %d aggregated clicks, got %d", totalClicks, anl.TotalClicks)
	}

	// 4. Verify compressed .jsonl.gz files exist in MinIO / S3
	archiver, err := analytics.NewS3Archiver(context.Background(), analytics.S3Config{
		Endpoint:  cfg.S3Endpoint,
		Bucket:    cfg.S3Bucket,
		Region:    cfg.S3Region,
		AccessKey: cfg.S3AccessKey,
		SecretKey: cfg.S3SecretKey,
	})
	if err != nil {
		log.Fatalf("NewS3Archiver: %v", err)
	}
	keys, err := archiver.ListObjects(context.Background(), "clicks/")
	if err != nil {
		log.Fatalf("ListObjects: %v", err)
	}
	fmt.Printf("S3/MinIO archived batch files (%d found):\n", len(keys))
	for _, k := range keys {
		fmt.Printf("  - s3://%s/%s\n", cfg.S3Bucket, k)
	}
	if len(keys) == 0 {
		log.Fatalf("expected at least 1 .jsonl.gz file in S3/MinIO")
	}
}
