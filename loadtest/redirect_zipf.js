import http from 'k6/http';
import { check } from 'k6';

// Zipf/Pareto 80/20 hot-link load test for sub-10ms redirect verification.
// Usage: k6 run -e BASE_URL=http://localhost:8080 loadtest/redirect_zipf.js
export const options = {
  scenarios: {
    hot_redirects: {
      executor: 'ramping-arrival-rate',
      startRate: 200,
      timeUnit: '1s',
      preAllocatedVUs: 50,
      maxVUs: 200,
      stages: [
        { target: 1000, duration: '15s' },
        { target: 3500, duration: '30s' },
        { target: 0, duration: '10s' },
      ],
    },
  },
  thresholds: {
    http_req_failed: ['rate<0.001'],
    http_req_duration: ['p(95)<8'], // <8ms p95 redirect latency target
  },
};

const BASE_URL = __ENV.BASE_URL || 'http://localhost:8080';

export function setup() {
  const codes = [];
  for (let i = 0; i < 50; i++) {
    const res = http.post(
      `${BASE_URL}/api/v1/links`,
      JSON.stringify({ long_url: `https://engineering.example.com/articles/${i}` }),
      { headers: { 'Content-Type': 'application/json' } }
    );
    if (res.status === 201) {
      codes.push(res.json('short_code'));
    }
  }
  return { codes };
}

export default function (data) {
  const codes = data.codes;
  // 80% of traffic hits top 20% (hot links); 20% hits the long tail.
  const hotCount = Math.max(1, Math.floor(codes.length * 0.2));
  const idx = Math.random() < 0.8
    ? Math.floor(Math.random() * hotCount)
    : hotCount + Math.floor(Math.random() * (codes.length - hotCount));

  const code = codes[idx];
  const res = http.get(`${BASE_URL}/${code}`, {
    redirects: 0,
    headers: {
      'User-Agent': Math.random() < 0.65
        ? 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_0) Mobile/15E148 Safari/604.1'
        : 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/125.0.0.0 Safari/537.36',
      'Referer': Math.random() < 0.5 ? 'https://www.linkedin.com/feed' : 'https://x.com/golang',
    },
  });

  check(res, {
    'status is 302': (r) => r.status === 302,
    'has Location header': (r) => !!r.headers['Location'],
  });
}
