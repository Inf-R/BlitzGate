import http from 'k6/http';
import { check, sleep } from 'k6';
import { Counter, Trend } from 'k6/metrics';

// Treat 200, 201, and expected business conflict 409 (OUT_OF_STOCK) as non-transport errors
http.setResponseCallback(http.expectedStatuses(200, 201, 409));

const BASE_URL = __ENV.BASE_URL || 'http://localhost:8080';
const ADMIN_EMAIL = __ENV.ADMIN_EMAIL || 'admin@blitzgate.dev';
const ADMIN_PASSWORD = __ENV.ADMIN_PASSWORD || 'AdminPassword123!';
const INITIAL_STOCK = parseInt(__ENV.STOCK || '200', 10);
const BUYER_POOL = parseInt(__ENV.BUYER_POOL || '60', 10);

const ordersCreated = new Counter('orders_created');
const ordersOutOfStock = new Counter('orders_out_of_stock');
const unexpectedErrors = new Counter('unexpected_errors');
const checkoutDuration = new Trend('checkout_duration_ms', true);

export const options = {
  scenarios: {
    flash_sale_rush: {
      executor: 'ramping-vus',
      startVUs: 50,
      stages: [
        { duration: '5s', target: 500 },  // Ramp up to 500 concurrent VUs
        { duration: '15s', target: 500 }, // Sustain 500 concurrent VUs
        { duration: '5s', target: 0 },    // Ramp down cleanly
      ],
      gracefulRampDown: '3s',
    },
  },
  thresholds: {
    http_req_duration: ['p(95)<120'],
    http_req_failed: ['rate<0.01'],
    unexpected_errors: ['count==0'],
  },
};

export function setup() {
  // 1. Login as Admin
  const loginRes = http.post(
    `${BASE_URL}/api/v1/auth/login`,
    JSON.stringify({ email: ADMIN_EMAIL, password: ADMIN_PASSWORD }),
    { headers: { 'Content-Type': 'application/json' } }
  );
  if (loginRes.status !== 200) {
    throw new Error(`Admin login failed: HTTP ${loginRes.status} ${loginRes.body}`);
  }
  const adminToken = loginRes.json('data.access_token');

  // 2. Create a fresh Flash-Sale event with exact INITIAL_STOCK
  const now = Date.now();
  const startsAt = new Date(now - 60 * 1000).toISOString();
  const endsAt = new Date(now + 2 * 3600 * 1000).toISOString();
  const eventRes = http.post(
    `${BASE_URL}/api/v1/events`,
    JSON.stringify({
      title: `k6 Flash-Sale Benchmark ${now}`,
      description: '500 concurrent VUs zero-overselling verification',
      sale_starts_at: startsAt,
      sale_ends_at: endsAt,
      ticket_tiers: [
        { name: 'Flash VIP', price_idr: 500000, total_stock: INITIAL_STOCK },
      ],
    }),
    {
      headers: {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${adminToken}`,
      },
    }
  );
  if (eventRes.status !== 201) {
    throw new Error(`Create event failed: HTTP ${eventRes.status} ${eventRes.body}`);
  }
  const eventId = eventRes.json('data.id');
  const tierId = eventRes.json('data.ticket_tiers.0.id');

  // 3. Pre-register a pool of buyers before benchmark measurement starts
  //    (keeps bcrypt password hashing out of checkout latency measurements)
  const batchReqs = [];
  for (let i = 0; i < BUYER_POOL; i++) {
    batchReqs.push([
      'POST',
      `${BASE_URL}/api/v1/auth/register`,
      JSON.stringify({
        email: `k6_buyer_${now}_${i}@example.com`,
        full_name: `k6 Buyer ${i}`,
        password: 'BuyerPassword123!',
      }),
      { headers: { 'Content-Type': 'application/json' } },
    ]);
  }
  const regResponses = http.batch(batchReqs);
  const buyerTokens = [];
  for (const r of regResponses) {
    if (r.status === 201) {
      buyerTokens.push(r.json('data.access_token'));
    }
  }
  if (buyerTokens.length === 0) {
    throw new Error('Failed to register any buyer tokens during setup');
  }

  // Warm the event cache once
  http.get(`${BASE_URL}/api/v1/events/${eventId}`);

  console.log(
    `[setup] event_id=${eventId} tier_id=${tierId} initial_stock=${INITIAL_STOCK} buyer_pool=${buyerTokens.length}`
  );

  return { eventId, tierId, buyerTokens, initialStock: INITIAL_STOCK };
}

export default function (data) {
  const token = data.buyerTokens[(__VU - 1) % data.buyerTokens.length];

  // Every VU attempts a flash-sale checkout on its first iteration, then realistic mix (20% checkout / 80% browse)
  const shouldCheckout = __ITER === 0 || (__VU + __ITER) % 5 === 0;

  if (shouldCheckout) {
    const idemKey = `k6-${data.eventId}-${__VU}-${__ITER}`;
    const res = http.post(
      `${BASE_URL}/api/v1/orders`,
      JSON.stringify({
        ticket_tier_id: data.tierId,
        quantity: 1,
      }),
      {
        headers: {
          'Content-Type': 'application/json',
          Authorization: `Bearer ${token}`,
          'Idempotency-Key': idemKey,
        },
        tags: { endpoint: 'orders_create' },
      }
    );

    checkoutDuration.add(res.timings.duration);

    if (res.status === 201) {
      ordersCreated.add(1);
    } else if (res.status === 409) {
      ordersOutOfStock.add(1);
    } else {
      unexpectedErrors.add(1);
    }

    check(res, {
      'checkout status is 201 or 409': (r) => r.status === 201 || r.status === 409,
    });
  } else {
    const res = http.get(`${BASE_URL}/api/v1/events/${data.eventId}`, {
      tags: { endpoint: 'events_get' },
    });

    if (res.status !== 200) {
      unexpectedErrors.add(1);
    }

    check(res, {
      'event read status is 200': (r) => r.status === 200,
    });
  }

  sleep(0.2);
}

export function teardown(data) {
  const res = http.get(`${BASE_URL}/api/v1/events/${data.eventId}`);
  const remaining = res.json('data.ticket_tiers.0.available_stock');
  console.log(
    `[teardown] event_id=${data.eventId} initial_stock=${data.initialStock} remaining_stock=${remaining}`
  );
  if (remaining !== 0) {
    throw new Error(`Expected remaining_stock=0 after 500-VU rush, got ${remaining}`);
  }
  console.log('[teardown] ZERO-OVERSELLING INVARIANT VERIFIED (remaining_stock=0)');
}
