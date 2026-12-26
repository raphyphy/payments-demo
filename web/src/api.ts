export interface Card {
  id: string;
  customer_id: string;
  brand: string;
  last4: string;
  exp_month: number;
  exp_year: number;
  created_at: string;
}

export interface Refund {
  id: string;
  payment_id: string;
  amount_minor: number;
  status: string;
  failure_reason?: string;
  created_at: string;
}

export interface Payment {
  id: string;
  customer_id: string;
  card_id: string;
  amount_minor: number;
  currency: string;
  status: string;
  failure_reason?: string;
  version: number;
  captured_minor: number;
  refunded_minor: number;
  refunds?: Refund[];
}

export interface ApiErrorBody {
  code: string;
  message: string;
  reason?: string;
  existing_card_id?: string;
}

export class ApiError extends Error {
  status: number;
  body: ApiErrorBody;
  payment?: Payment;

  constructor(status: number, body: ApiErrorBody, payment?: Payment) {
    super(body.message || body.code);
    this.status = status;
    this.body = body;
    this.payment = payment;
  }
}

function newIdemKey(): string {
  return crypto.randomUUID ? crypto.randomUUID() : `${Date.now()}-${Math.random()}`;
}

async function request<T>(
  apiKey: string,
  method: string,
  path: string,
  options?: { body?: unknown; idempotencyKey?: string }
): Promise<T> {
  const headers: Record<string, string> = {
    Authorization: `Bearer ${apiKey}`,
  };
  if (options?.body !== undefined) {
    headers['Content-Type'] = 'application/json';
  }
  if (options?.idempotencyKey) {
    headers['Idempotency-Key'] = options.idempotencyKey;
  }
  const res = await fetch(`/api${path}`, {
    method,
    headers,
    body: options?.body !== undefined ? JSON.stringify(options.body) : undefined,
  });
  if (res.status === 204) {
    return undefined as T;
  }
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new ApiError(res.status, data.error ?? { code: 'unknown', message: res.statusText }, data.payment);
  }
  return data as T;
}

export function listCards(apiKey: string, customerId: string): Promise<{ cards: Card[] }> {
  return request(apiKey, 'GET', `/customers/${encodeURIComponent(customerId)}/cards`);
}

export function saveCard(
  apiKey: string,
  customerId: string,
  input: { number: string; exp_month: number; exp_year: number; cvc: string }
): Promise<Card> {
  return request(apiKey, 'POST', `/customers/${encodeURIComponent(customerId)}/cards`, {
    body: input,
    idempotencyKey: newIdemKey(),
  });
}

export function deleteCard(apiKey: string, customerId: string, cardId: string): Promise<void> {
  return request(apiKey, 'DELETE', `/customers/${encodeURIComponent(customerId)}/cards/${encodeURIComponent(cardId)}`);
}

export function createPayment(
  apiKey: string,
  input: { customer_id: string; card_id: string; amount_minor: number; currency: string },
  idempotencyKey?: string
): Promise<Payment> {
  return request(apiKey, 'POST', '/payments', {
    body: input,
    idempotencyKey: idempotencyKey ?? newIdemKey(),
  });
}

export function capturePayment(apiKey: string, paymentId: string): Promise<Payment> {
  return request(apiKey, 'POST', `/payments/${encodeURIComponent(paymentId)}/capture`, {
    idempotencyKey: newIdemKey(),
  });
}

export function refundPayment(apiKey: string, paymentId: string, amountMinor: number): Promise<Refund> {
  return request(apiKey, 'POST', `/payments/${encodeURIComponent(paymentId)}/refunds`, {
    body: { amount_minor: amountMinor },
    idempotencyKey: newIdemKey(),
  });
}

export function getPayment(apiKey: string, paymentId: string): Promise<Payment> {
  return request(apiKey, 'GET', `/payments/${encodeURIComponent(paymentId)}`);
}
