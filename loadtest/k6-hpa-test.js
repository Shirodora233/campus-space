import http from 'k6/http';
import { check, sleep } from 'k6';

const BASE = __ENV.BASE_URL || 'http://8.163.119.43';

export const options = {
  stages: [
    { duration: '20s', target: 10 },  // Baseline traffic
    { duration: '90s', target: 35 },  // Sustained CPU stress -> trigger HPA 2 -> 6 Pods
    { duration: '30s', target: 5 },   // Cool down
  ],
  thresholds: {
    http_req_failed: ['rate<0.02'],
    http_req_duration: ['p(95)<1500'],
  },
};

export default function () {
  const r1 = http.get(`${BASE}/api/core/spaces`);
  check(r1, { 'spaces 200': (r) => r.status === 200 });

  const r2 = http.get(`${BASE}/api/core/stress?rounds=45000`);
  check(r2, { 'stress 200': (r) => r.status === 200 });

  sleep(0.2);
}
