import http from 'k6/http';
import { check, sleep } from 'k6';

const BASE_URL = __ENV.BASE_URL || 'http://127.0.0.1:8080';

export const options = {
  stages: [
    { duration: '10s', target: 25 },
    { duration: '30s', target: 50 },
    { duration: '10s', target: 0 },
  ],
  thresholds: {
    http_req_failed: ['rate<0.01'],
    'http_req_duration{scenario:redirect}': ['p(95)<15', 'p(99)<35'],
  },
};

export function setup() {
  const payload = JSON.stringify({
    original_url: 'https://go.dev/doc/effective_go',
    title: 'k6 Hot Redirect Target',
  });
  const res = http.post(`${BASE_URL}/api/v1/links`, payload, {
    headers: { 'Content-Type': 'application/json' },
  });
  check(res, { 'seed link created (201)': (r) => r.status === 201 });
  const body = res.json();
  return { code: body.code };
}

export default function (data) {
  const res = http.get(`${BASE_URL}/${data.code}`, {
    redirects: 0,
    tags: { scenario: 'redirect' },
  });

  check(res, {
    'redirect returns 302': (r) => r.status === 302,
    'location header matches': (r) => r.headers.Location === 'https://go.dev/doc/effective_go',
  });

  sleep(0.05);
}
