import http from 'k6/http';
import { check, sleep } from 'k6';
import { SharedArray } from 'k6/data';
import { Counter } from 'k6/metrics';
import exec from 'k6/execution';

const BASE_URL = __ENV.API_BASE_URL || 'http://host.docker.internal:8080/api/v1';
const TOKENS_FILE = __ENV.TOKENS_FILE || './.tokens.json';

const tokens = new SharedArray('seed_tokens', () => JSON.parse(open(TOKENS_FILE)));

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
      exec: 'forYouAuth',
    },
    sustained_auth: {
      executor: 'constant-vus',
      vus: 20,
      duration: '60s',
      startTime: '11s',
      exec: 'forYouAuth',
    },
    guest_smoke: {
      executor: 'constant-arrival-rate',
      rate: 30,
      timeUnit: '1m',
      duration: '60s',
      startTime: '11s',
      preAllocatedVUs: 2,
      maxVUs: 4,
      exec: 'forYouGuest',
    },
  },
  thresholds: {
    http_req_failed: ['rate<0.01'],
    status_429: ['count==0'],
    status_5xx: ['count==0'],
    http_req_duration: ['p(95)<100'],
    'http_req_duration{scenario:sustained_auth}': ['p(95)<100'],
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

export function forYouAuth() {
  const iter = exec.scenario.iterationInTest;
  const entry = tokens[iter % tokens.length];
  const headers = {
    Authorization: `Bearer ${entry.token}`,
    Accept: 'application/json',
  };

  const p1 = http.get(`${BASE_URL}/feeds/for-you?limit=20`, {
    headers,
    tags: { name: 'for_you_page1' },
  });
  recordStatus(p1);
  const ok1 = check(p1, {
    'for-you page1 200': (r) => r.status === 200,
  });
  sleep(0.28);

  if (ok1 && iter % 2 === 0) {
    let nextCursor = '';
    try {
      const body = p1.json();
      nextCursor = body?.pagination?.nextCursor || '';
    } catch {
      nextCursor = '';
    }
    if (nextCursor) {
      const p2 = http.get(`${BASE_URL}/feeds/for-you?limit=20&cursor=${encodeURIComponent(nextCursor)}`, {
        headers,
        tags: { name: 'for_you_page2' },
      });
      recordStatus(p2);
      check(p2, {
        'for-you page2 200': (r) => r.status === 200,
      });
      sleep(0.28);
    }
  }

  if (iter % 4 === 0) {
    const langRes = http.get(`${BASE_URL}/feeds/for-you?limit=20&language=${encodeURIComponent(entry.primaryLanguage)}`, {
      headers,
      tags: { name: 'for_you_lang' },
    });
    recordStatus(langRes);
    check(langRes, {
      'for-you lang 200': (r) => r.status === 200,
    });
    sleep(0.28);
  }
}

export function forYouGuest() {
  const res = http.get(`${BASE_URL}/feeds/for-you?limit=20`, {
    headers: { Accept: 'application/json' },
    tags: { name: 'for_you_guest' },
  });
  recordStatus(res);
  check(res, {
    'for-you guest 200': (r) => r.status === 200,
  });
}
