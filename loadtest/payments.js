import http from 'k6/http';
import { check, sleep } from 'k6';
import { uuidv4 } from 'https://jslib.k6.io/k6-utils/1.4.0/index.js';

// Load test matching BLUEPRINT.md §7 design figures:
//   Average: 12 payments/s
//   Peak:    120 payments/s
//
// Run with:
//   BASE_URL=http://localhost:8080 API_KEY=dev-key k6 run loadtest/payments.js
//
// Use SCENARIO=average (default) or SCENARIO=peak:
//   SCENARIO=peak BASE_URL=http://localhost:8080 API_KEY=dev-key k6 run loadtest/payments.js

const BASE_URL = __ENV.BASE_URL || 'http://localhost:8080';
const API_KEY = __ENV.API_KEY || 'dev-key';
const SCENARIO = __ENV.SCENARIO || 'average';

const scenarios = {
  average: {
    executor: 'constant-arrival-rate',
    rate: 12,
    timeUnit: '1s',
    duration: '30s',
    preAllocatedVUs: 10,
    maxVUs: 50,
  },
  peak: {
    executor: 'constant-arrival-rate',
    rate: 120,
    timeUnit: '1s',
    duration: '30s',
    preAllocatedVUs: 50,
    maxVUs: 200,
  },
};

export const options = {
  scenarios: {
    payments: scenarios[SCENARIO] || scenarios.average,
  },
  thresholds: {
    http_req_failed: ['rate<0.01'],
    http_req_duration: ['p(95)<250', 'p(99)<500'],
  },
};

function headers(idempotencyKey) {
  const h = {
    'Content-Type': 'application/json',
    Authorization: `Bearer ${API_KEY}`,
  };
  if (idempotencyKey) {
    h['Idempotency-Key'] = idempotencyKey;
  }
  return h;
}

export function setup() {
  const customerId = `loadtest-${uuidv4()}`;
  const res = http.post(
    `${BASE_URL}/customers/${customerId}/cards`,
    JSON.stringify({
      pan: '4242424242424242',
      exp_month: 12,
      exp_year: 2028,
    }),
    { headers: headers(`card-${uuidv4()}`) },
  );
  check(res, { 'setup card created (201)': (r) => r.status === 201 });
  const body = res.json();
  return { customerId, cardId: body.id };
}

export default function (data) {
  const payRes = http.post(
    `${BASE_URL}/payments`,
    JSON.stringify({
      customer_id: data.customerId,
      card_id: data.cardId,
      amount_minor: 1000,
      currency: 'GBP',
    }),
    { headers: headers(`pay-${uuidv4()}`) },
  );

  const ok = check(payRes, {
    'payment created (201)': (r) => r.status === 201,
  });
  if (!ok) {
    sleep(0.1);
    return;
  }

  const payment = payRes.json();
  const capRes = http.post(
    `${BASE_URL}/payments/${payment.id}/capture`,
    JSON.stringify({ amount_minor: 1000 }),
    { headers: headers(`cap-${uuidv4()}`) },
  );
  check(capRes, {
    'payment captured (200)': (r) => r.status === 200,
  });

  const getRes = http.get(`${BASE_URL}/payments/${payment.id}`, {
    headers: headers(),
  });
  check(getRes, {
    'payment fetched (200)': (r) => r.status === 200,
  });
}
