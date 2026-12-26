import { FormEvent, useEffect, useState } from 'react';
import {
  ApiError,
  Card,
  Payment,
  capturePayment,
  createPayment,
  deleteCard,
  getPayment,
  listCards,
  refundPayment,
  saveCard,
} from './api';

export function App() {
  const [apiKey, setApiKey] = useState('dev-key');
  const [customerId, setCustomerId] = useState('cust_1');
  const [cards, setCards] = useState<Card[]>([]);
  const [selectedCardId, setSelectedCardId] = useState('');

  // Card form state (never persisted to storage or logged).
  const [pan, setPan] = useState('');
  const [expMonth, setExpMonth] = useState('12');
  const [expYear, setExpYear] = useState('2028');
  const [cvc, setCvc] = useState('');

  // Checkout state.
  const [amountMinor, setAmountMinor] = useState('1000');
  const [currency, setCurrency] = useState('USD');
  const [payment, setPayment] = useState<Payment | null>(null);
  const [refundAmount, setRefundAmount] = useState('250');

  const [notice, setNotice] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null);
  const [busy, setBusy] = useState(false);

  async function refreshCards() {
    try {
      const res = await listCards(apiKey, customerId);
      setCards(res.cards);
      if (res.cards.length > 0 && !res.cards.some((c) => c.id === selectedCardId)) {
        setSelectedCardId(res.cards[0].id);
      }
    } catch (err) {
      showError(err);
    }
  }

  useEffect(() => {
    refreshCards();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [customerId]);

  function showError(err: unknown) {
    if (err instanceof ApiError) {
      const extra = err.body.existing_card_id
        ? ` (existing card: ${err.body.existing_card_id})`
        : err.body.reason
          ? ` (reason: ${err.body.reason})`
          : '';
      if (err.payment) {
        setPayment(err.payment);
      }
      setNotice({ kind: 'error', text: `${err.body.code}: ${err.body.message}${extra}` });
      return;
    }
    setNotice({ kind: 'error', text: String(err) });
  }

  async function onSaveCard(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setNotice(null);
    try {
      const card = await saveCard(apiKey, customerId, {
        number: pan,
        exp_month: Number(expMonth),
        exp_year: Number(expYear),
        cvc,
      });
      // Clear sensitive inputs immediately after tokenisation.
      setPan('');
      setCvc('');
      setSelectedCardId(card.id);
      setNotice({ kind: 'ok', text: `Saved ${card.brand} •••• ${card.last4}` });
      await refreshCards();
    } catch (err) {
      showError(err);
    } finally {
      setBusy(false);
    }
  }

  async function onDeleteCard(cardId: string) {
    setBusy(true);
    setNotice(null);
    try {
      await deleteCard(apiKey, customerId, cardId);
      if (selectedCardId === cardId) setSelectedCardId('');
      setNotice({ kind: 'ok', text: 'Card removed' });
      await refreshCards();
    } catch (err) {
      showError(err);
    } finally {
      setBusy(false);
    }
  }

  async function onPay(e: FormEvent) {
    e.preventDefault();
    if (!selectedCardId) {
      setNotice({ kind: 'error', text: 'Select a saved card first' });
      return;
    }
    setBusy(true);
    setNotice(null);
    try {
      const p = await createPayment(apiKey, {
        customer_id: customerId,
        card_id: selectedCardId,
        amount_minor: Number(amountMinor),
        currency: currency.toUpperCase(),
      });
      setPayment(p);
      setNotice({ kind: 'ok', text: `Payment ${p.status}` });
    } catch (err) {
      showError(err);
    } finally {
      setBusy(false);
    }
  }

  async function onCapture() {
    if (!payment) return;
    setBusy(true);
    setNotice(null);
    try {
      const p = await capturePayment(apiKey, payment.id);
      setPayment(p);
      setNotice({ kind: 'ok', text: `Captured ${p.captured_minor} ${p.currency}` });
    } catch (err) {
      showError(err);
    } finally {
      setBusy(false);
    }
  }

  async function onRefund(e: FormEvent) {
    e.preventDefault();
    if (!payment) return;
    setBusy(true);
    setNotice(null);
    try {
      await refundPayment(apiKey, payment.id, Number(refundAmount));
      const updated = await getPayment(apiKey, payment.id);
      setPayment(updated);
      setNotice({ kind: 'ok', text: `Refunded ${refundAmount} ${updated.currency}` });
    } catch (err) {
      showError(err);
    } finally {
      setBusy(false);
    }
  }

  return (
    <main className="container">
      <header>
        <h1>Payments Demo Checkout</h1>
        <div className="row">
          <label>
            Customer ID
            <input value={customerId} onChange={(e) => setCustomerId(e.target.value)} />
          </label>
          <label>
            API Key
            <input type="password" value={apiKey} onChange={(e) => setApiKey(e.target.value)} />
          </label>
          <button type="button" onClick={refreshCards} disabled={busy}>
            Refresh
          </button>
        </div>
      </header>

      {notice && (
        <div role="status" className={`notice ${notice.kind}`}>
          {notice.text}
        </div>
      )}

      <section className="card">
        <h2>Save a card</h2>
        <form onSubmit={onSaveCard} className="grid">
          <label>
            Card number
            <input
              name="pan"
              inputMode="numeric"
              autoComplete="off"
              placeholder="4242 4242 4242 4242"
              value={pan}
              onChange={(e) => setPan(e.target.value)}
              required
            />
          </label>
          <label>
            Exp month
            <input name="exp_month" type="number" min={1} max={12} value={expMonth} onChange={(e) => setExpMonth(e.target.value)} required />
          </label>
          <label>
            Exp year
            <input name="exp_year" type="number" min={2000} max={2099} value={expYear} onChange={(e) => setExpYear(e.target.value)} required />
          </label>
          <label>
            CVC
            <input name="cvc" inputMode="numeric" autoComplete="off" maxLength={4} value={cvc} onChange={(e) => setCvc(e.target.value)} required />
          </label>
          <button type="submit" disabled={busy}>
            Save card
          </button>
        </form>
      </section>

      <section className="card">
        <h2>Saved cards</h2>
        {cards.length === 0 ? (
          <p className="muted">No saved cards for {customerId}.</p>
        ) : (
          <ul className="list">
            {cards.map((c) => (
              <li key={c.id} className="list-item">
                <label className="radio">
                  <input
                    type="radio"
                    name="selected_card"
                    checked={selectedCardId === c.id}
                    onChange={() => setSelectedCardId(c.id)}
                  />
                  <span>
                    {c.brand} •••• {c.last4} ({String(c.exp_month).padStart(2, '0')}/{c.exp_year})
                  </span>
                </label>
                <button type="button" className="secondary" onClick={() => onDeleteCard(c.id)} disabled={busy}>
                  Delete
                </button>
              </li>
            ))}
          </ul>
        )}
      </section>

      <section className="card">
        <h2>Checkout</h2>
        <form onSubmit={onPay} className="row">
          <label>
            Amount (minor units)
            <input name="amount_minor" type="number" min={1} value={amountMinor} onChange={(e) => setAmountMinor(e.target.value)} required />
          </label>
          <label>
            Currency
            <input name="currency" maxLength={3} value={currency} onChange={(e) => setCurrency(e.target.value)} required />
          </label>
          <button type="submit" disabled={busy || !selectedCardId}>
            Pay
          </button>
        </form>
      </section>

      {payment && (
        <section className="card">
          <h2>Payment status</h2>
          <dl className="kv">
            <dt>ID</dt>
            <dd>{payment.id}</dd>
            <dt>Status</dt>
            <dd>{payment.status}</dd>
            {payment.failure_reason && (
              <>
                <dt>Reason</dt>
                <dd>{payment.failure_reason}</dd>
              </>
            )}
            <dt>Amount</dt>
            <dd>
              {payment.amount_minor} {payment.currency}
            </dd>
            <dt>Captured</dt>
            <dd>{payment.captured_minor}</dd>
            <dt>Refunded</dt>
            <dd>{payment.refunded_minor}</dd>
          </dl>

          <div className="row">
            {payment.status === 'AUTHORIZED' && (
              <button type="button" onClick={onCapture} disabled={busy}>
                Capture
              </button>
            )}
            {(payment.status === 'CAPTURED' || payment.status === 'SETTLED') && (
              <form onSubmit={onRefund} className="row">
                <input
                  type="number"
                  min={1}
                  value={refundAmount}
                  onChange={(e) => setRefundAmount(e.target.value)}
                  aria-label="Refund amount"
                />
                <button type="submit" disabled={busy}>
                  Refund
                </button>
              </form>
            )}
          </div>
        </section>
      )}
    </main>
  );
}
