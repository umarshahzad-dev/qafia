import http from 'k6/http';
import { check, sleep } from 'k6';
import { SharedArray } from 'k6/data';
import { Counter } from 'k6/metrics';
import exec from 'k6/execution';

const BASE_URL = __ENV.API_BASE_URL || 'http://host.docker.internal:8080/api/v1';
const TOKENS_FILE = __ENV.TOKENS_FILE || './.tokens.json';
const QUERIES_FILE = __ENV.QUERIES_FILE || './queries.json';

const tokens = new SharedArray('seed_tokens', () => JSON.parse(open(TOKENS_FILE)));
const queries = new SharedArray('search_queries', () => JSON.parse(open(QUERIES_FILE)));

const status429 = new Counter('status_429');
const status5xx = new Counter('status_5xx');

export const options = {
  scenarios: {
    warmup: {
      executor: 'ramping-vus',
      startVUs: 2,
      stages: [
        { duration: '9s', target: 20 },
        { duration: '1s', target: 0 },
      ],
      gracefulRampDown: '1s',
      exec: 'searchAuth',
    },
    sustained_auth: {
      executor: 'constant-vus',
      vus: 20,
      duration: '60s',
      startTime: '11s',
      exec: 'searchAuth',
    },
  },
  thresholds: {
    http_req_failed: ['rate<0.01'],
    status_429: ['count==0'],
    status_5xx: ['count==0'],
    http_req_duration: ['p(95)<150'],
    'http_req_duration{scenario:sustained_auth}': ['p(95)<150'],
  },
};

function recordStatus(res) {
  if (res.status === 429) {
    status429.add(1);
  }
  if (res.status >= 500) {
    status5xx.add(1);
  }
}

export function searchAuth() {
  const iter = exec.scenario.iterationInTest;
  const entry = tokens[iter % tokens.length];
  const item = queries[iter % queries.length];

  let url = `${BASE_URL}/search?q=${encodeURIComponent(item.q)}&type=${encodeURIComponent(item.type)}&limit=20`;
  if (item.language) {
    url += `&language=${encodeURIComponent(item.language)}`;
  }

  const res = http.get(url, {
    headers: {
      Authorization: `Bearer ${entry.token}`,
      Accept: 'application/json',
    },
    tags: { name: `search_${item.lang}_${item.type}` },
  });
  recordStatus(res);
  check(res, {
    'search 200': (r) => r.status === 200,
  });
  sleep(0.28);
}
