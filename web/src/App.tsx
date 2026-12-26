import { FormEvent, useEffect, useMemo, useState } from 'react';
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

import { CardBrandLogo, ContactlessIcon, EmvChipIcon } from './CardIcons';
import { ActivityItem, MobileView } from './MobileView';

function formatMoney(minor: number, currency: string): string {
  const code = (currency || 'GBP').toUpperCase();
  const value = Number.isFinite(minor) ? minor / 100 : 0;
  try {
    return new Intl.NumberFormat('en-GB', { style: 'currency', currency: code }).format(value);
  } catch {
    return `${value.toFixed(2)} ${code}`;
  }
}

function formatPanInput(raw: string): string {
  const digits = raw.replace(/\D/g, '').slice(0, 19);
  return digits.replace(/(.{4})/g, '$1 ').trim();
}

function brandTheme(brand: string): string {
  switch (brand.toLowerCase()) {
    case 'visa':
      return 'brand-visa';
    case 'mastercard':
      return 'brand-mastercard';
    case 'amex':
      return 'brand-amex';
    default:
      return 'brand-default';
  }
}

function statusClass(status: string): string {
  switch (status.toUpperCase()) {
    case 'CAPTURED':
    case 'SETTLED':
      return 'badge-success';
    case 'AUTHORIZED':
      return 'badge-info';
    case 'FAILED':
    case 'VOIDED':
      return 'badge-danger';
    default:
      return 'badge-neutral';
  }
}

function nowTime(): string {
  return new Date().toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit', second: '2-digit' });
}

export function App() {
  const [apiKey, setApiKey] = useState('dev-key');
  const [customerId, setCustomerId] = useState('cust_1');
  const [showDevConfig, setShowDevConfig] = useState(false);

  const [cards, setCards] = useState<Card[]>([]);
  const [selectedCardId, setSelectedCardId] = useState('');

  // Card form state (never persisted to storage or logged).
  const [pan, setPan] = useState('');
  const [expMonth, setExpMonth] = useState('12');
  const [expYear, setExpYear] = useState('2028');
  const [cvc, setCvc] = useState('');

  // Checkout state.
  const [amountMinor, setAmountMinor] = useState('2500');
  const [currency, setCurrency] = useState('GBP');
  const [payment, setPayment] = useState<Payment | null>(null);
  const [refundAmount, setRefundAmount] = useState('500');

  const [notice, setNotice] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null);
  const [activity, setActivity] = useState<ActivityItem[]>([]);
  const [busy, setBusy] = useState(false);
  const [isMobileView, setIsMobileView] = useState(
    () => typeof window !== 'undefined' && window.location.pathname === '/mobile',
  );

  useEffect(() => {
    const onPopState = () => setIsMobileView(window.location.pathname === '/mobile');
    window.addEventListener('popstate', onPopState);
    return () => window.removeEventListener('popstate', onPopState);
  }, []);

  function navigateTo(mobile: boolean) {
    const nextPath = mobile ? '/mobile' : '/';
    if (window.location.pathname !== nextPath) {
      window.history.pushState({}, '', nextPath);
    }
    setIsMobileView(mobile);
  }

  const selectedCard = useMemo(
    () => cards.find((c) => c.id === selectedCardId) ?? null,
    [cards, selectedCardId],
  );

  function pushActivity(kind: ActivityItem['kind'], label: string, detail: string) {
    setActivity((prev) => [
      { id: `${Date.now()}-${Math.random()}`, kind, label, detail, at: nowTime() },
      ...prev.slice(0, 5),
    ]);
  }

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
      const text = `${err.body.code}: ${err.body.message}${extra}`;
      setNotice({ kind: 'error', text });
      pushActivity('error', err.body.code, err.body.message);
      return;
    }
    const text = String(err);
    setNotice({ kind: 'error', text });
    pushActivity('error', 'Request failed', text);
  }

  async function onSaveCard(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setNotice(null);
    try {
      const card = await saveCard(apiKey, customerId, {
        number: pan.replace(/\s+/g, ''),
        exp_month: Number(expMonth),
        exp_year: Number(expYear),
        cvc,
      });
      // Clear sensitive inputs immediately after tokenisation.
      setPan('');
      setCvc('');
      setSelectedCardId(card.id);
      const msg = `Saved ${card.brand} •••• ${card.last4}`;
      setNotice({ kind: 'ok', text: msg });
      pushActivity('card', 'Card added to wallet', `${card.brand.toUpperCase()} •••• ${card.last4}`);
      await refreshCards();
    } catch (err) {
      showError(err);
    } finally {
      setBusy(false);
    }
  }

  async function onDeleteCard(card: Card) {
    setBusy(true);
    setNotice(null);
    try {
      await deleteCard(apiKey, customerId, card.id);
      if (selectedCardId === card.id) setSelectedCardId('');
      setNotice({ kind: 'ok', text: `Removed ${card.brand} •••• ${card.last4}` });
      pushActivity('card', 'Card removed', `${card.brand.toUpperCase()} •••• ${card.last4}`);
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
      setNotice({ kind: 'error', text: 'Select a saved card from your wallet first' });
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
      setNotice({ kind: 'ok', text: `Payment ${p.status.toLowerCase()} for ${formatMoney(p.amount_minor, p.currency)}` });
      pushActivity('payment', `Payment ${p.status}`, `${formatMoney(p.amount_minor, p.currency)} · ${p.id.slice(0, 8)}`);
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
      setNotice({ kind: 'ok', text: `Captured ${formatMoney(p.captured_minor, p.currency)}` });
      pushActivity('payment', 'Payment captured', `${formatMoney(p.captured_minor, p.currency)} · ${p.id.slice(0, 8)}`);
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
      const amt = Number(refundAmount);
      await refundPayment(apiKey, payment.id, amt);
      const updated = await getPayment(apiKey, payment.id);
      setPayment(updated);
      setNotice({ kind: 'ok', text: `Refunded ${formatMoney(amt, updated.currency)}` });
      pushActivity('refund', 'Refund issued', `${formatMoney(amt, updated.currency)} · ${updated.id.slice(0, 8)}`);
    } catch (err) {
      showError(err);
    } finally {
      setBusy(false);
    }
  }

  const formattedOrderTotal = formatMoney(Number(amountMinor) || 0, currency);

  if (isMobileView) {
    return (
      <MobileView
        customerId={customerId}
        apiKey={apiKey}
        onChangeCustomerId={setCustomerId}
        onChangeApiKey={setApiKey}
        onRefresh={refreshCards}
        cards={cards}
        selectedCardId={selectedCardId}
        selectedCard={selectedCard}
        onSelectCard={setSelectedCardId}
        onDeleteCard={onDeleteCard}
        pan={pan}
        expMonth={expMonth}
        expYear={expYear}
        cvc={cvc}
        onChangePan={(v) => setPan(formatPanInput(v))}
        onChangeExpMonth={setExpMonth}
        onChangeExpYear={setExpYear}
        onChangeCvc={(v) => setCvc(v.replace(/\D/g, '').slice(0, 4))}
        onSaveCard={onSaveCard}
        amountMinor={amountMinor}
        currency={currency}
        onChangeAmountMinor={setAmountMinor}
        onChangeCurrency={setCurrency}
        onPay={onPay}
        payment={payment}
        refundAmount={refundAmount}
        onChangeRefundAmount={setRefundAmount}
        onCapture={onCapture}
        onRefund={onRefund}
        notice={notice}
        activity={activity}
        busy={busy}
        formatMoney={formatMoney}
        brandTheme={brandTheme}
        statusClass={statusClass}
        onSwitchToDesktop={() => navigateTo(false)}
      />
    );
  }

  return (
    <div className="app-shell">
      <header className="topbar">
        <div className="brand">
          <div className="brand-mark" aria-hidden="true">M</div>
          <div>
            <h1>Payments Checkout</h1>
            <p className="brand-sub">Tokenised wallet · Double-entry ledger</p>
          </div>
        </div>

        <div className="topbar-actions">
          <span className="security-pill">🔒 No raw PAN stored</span>
          <button
            type="button"
            className="btn-ghost"
            onClick={() => navigateTo(true)}
          >
            Mobile view
          </button>
          <button
            type="button"
            className="btn-ghost"
            onClick={() => setShowDevConfig((v) => !v)}
            aria-expanded={showDevConfig}
          >
            {showDevConfig ? 'Hide settings' : `Customer: ${customerId}`}
          </button>
        </div>
      </header>

      {showDevConfig && (
        <section className="dev-drawer">
          <label>
            Customer ID
            <input value={customerId} onChange={(e) => setCustomerId(e.target.value)} />
          </label>
          <label>
            API Key
            <input type="password" value={apiKey} onChange={(e) => setApiKey(e.target.value)} />
          </label>
          <button type="button" className="btn-secondary" onClick={refreshCards} disabled={busy}>
            Refresh wallet
          </button>
        </section>
      )}

      {notice && (
        <div role="status" className={`notice ${notice.kind}`}>
          <span>{notice.kind === 'ok' ? '✓' : '!'}</span>
          <span>{notice.text}</span>
        </div>
      )}

      <main className="layout">
        {/* LEFT COLUMN: WALLET */}
        <div className="col">
          <section className="panel">
            <div className="panel-head">
              <div>
                <h2>Your Wallet</h2>
                <p className="muted">
                  {cards.length === 0
                    ? 'Add a card below to start checking out'
                    : `${cards.length} saved ${cards.length === 1 ? 'card' : 'cards'} · select one to pay`}
                </p>
              </div>
              <button type="button" className="btn-ghost-sm" onClick={refreshCards} disabled={busy}>
                Refresh
              </button>
            </div>

            {cards.length === 0 ? (
              <div className="empty-wallet">
                <div className="empty-card-outline" aria-hidden="true">
                  <span>•••• •••• •••• ••••</span>
                </div>
                <p className="muted">No saved cards for <strong>{customerId}</strong>.</p>
              </div>
            ) : (
              <ul className="wallet-grid">
                {cards.map((c) => {
                  const selected = selectedCardId === c.id;
                  return (
                    <li
                      key={c.id}
                      className={`wallet-card ${brandTheme(c.brand)} ${selected ? 'selected' : ''}`}
                      onClick={() => setSelectedCardId(c.id)}
                    >
                      <div className="wallet-card-top">
                        <div className="chip-group">
                          <EmvChipIcon />
                          <ContactlessIcon />
                        </div>
                        <CardBrandLogo brand={c.brand} />
                      </div>

                      <div className="wallet-card-number">
                        •••• &nbsp;•••• &nbsp;•••• &nbsp;<strong>{c.last4}</strong>
                      </div>

                      <div className="wallet-card-bottom">
                        <div>
                          <span className="micro-label">Expires</span>
                          <div className="expiry">
                            {String(c.exp_month).padStart(2, '0')}/{String(c.exp_year).slice(-2)}
                          </div>
                        </div>

                        <div className="wallet-card-actions" onClick={(e) => e.stopPropagation()}>
                          <label className="select-pill">
                            <input
                              type="radio"
                              name="selected_card"
                              checked={selected}
                              onChange={() => setSelectedCardId(c.id)}
                            />
                            <span>{selected ? 'Selected' : 'Use'}</span>
                          </label>
                          <button
                            type="button"
                            className="btn-card-delete"
                            onClick={() => onDeleteCard(c)}
                            disabled={busy}
                            aria-label={`Delete ${c.brand} ending ${c.last4}`}
                          >
                            Remove
                          </button>
                        </div>
                      </div>
                    </li>
                  );
                })}
              </ul>
            )}
          </section>

          <section className="panel">
            <div className="panel-head">
              <div>
                <h2>Add a card</h2>
                <p className="muted">Tokenised via gateway vault. PAN &amp; CVC are cleared immediately.</p>
              </div>
            </div>

            <form onSubmit={onSaveCard} className="form-stack">
              <label>
                Card number
                <input
                  name="pan"
                  inputMode="numeric"
                  autoComplete="off"
                  placeholder="4242 4242 4242 4242"
                  value={pan}
                  onChange={(e) => setPan(formatPanInput(e.target.value))}
                  required
                />
              </label>

              <div className="form-row-3">
                <label>
                  Exp month
                  <input
                    name="exp_month"
                    type="number"
                    min={1}
                    max={12}
                    value={expMonth}
                    onChange={(e) => setExpMonth(e.target.value)}
                    required
                  />
                </label>
                <label>
                  Exp year
                  <input
                    name="exp_year"
                    type="number"
                    min={2000}
                    max={2099}
                    value={expYear}
                    onChange={(e) => setExpYear(e.target.value)}
                    required
                  />
                </label>
                <label>
                  CVC
                  <input
                    name="cvc"
                    inputMode="numeric"
                    autoComplete="off"
                    maxLength={4}
                    placeholder="123"
                    value={cvc}
                    onChange={(e) => setCvc(e.target.value.replace(/\D/g, '').slice(0, 4))}
                    required
                  />
                </label>
              </div>

              <button type="submit" className="btn-secondary btn-full" disabled={busy}>
                Save card
              </button>
            </form>
          </section>
        </div>

        {/* RIGHT COLUMN: CHECKOUT & RECEIPT */}
        <div className="col">
          <section className="panel checkout-panel">
            <div className="panel-head">
              <div>
                <h2>Order Summary</h2>
                <p className="muted">Demo merchant checkout</p>
              </div>
              <div className="order-total">{formattedOrderTotal}</div>
            </div>

            <div className="selected-method">
              <span className="micro-label">Payment method</span>
              {selectedCard ? (
                <div className="method-preview">
                  <span className={`method-dot ${brandTheme(selectedCard.brand)}`} />
                  <strong>{selectedCard.brand.toUpperCase()}</strong>
                  <span>•••• {selectedCard.last4}</span>
                  <span className="muted">
                    ({String(selectedCard.exp_month).padStart(2, '0')}/{selectedCard.exp_year})
                  </span>
                </div>
              ) : (
                <p className="muted">No card selected</p>
              )}
            </div>

            <form onSubmit={onPay} className="form-stack">
              <div className="form-row-2">
                <label>
                  Amount (minor units)
                  <input
                    name="amount_minor"
                    type="number"
                    min={1}
                    value={amountMinor}
                    onChange={(e) => setAmountMinor(e.target.value)}
                    required
                  />
                </label>
                <label>
                  Currency
                  <select
                    name="currency"
                    value={currency}
                    onChange={(e) => setCurrency(e.target.value)}
                  >
                    <option value="GBP">GBP (£)</option>
                    <option value="USD">USD ($)</option>
                    <option value="EUR">EUR (€)</option>
                  </select>
                </label>
              </div>

              <button type="submit" className="btn-primary btn-full" disabled={busy || !selectedCardId}>
                {busy ? 'Processing…' : `Pay ${formattedOrderTotal}`}
              </button>
            </form>
          </section>

          {payment && (
            <section className="panel receipt-panel">
              <div className="panel-head">
                <div>
                  <h2>Payment receipt</h2>
                  <p className="mono-sm">{payment.id}</p>
                </div>
                <span className={`status-badge ${statusClass(payment.status)}`}>
                  {payment.status}
                </span>
              </div>

              <div className="receipt-stats">
                <div className="stat">
                  <span className="micro-label">Authorised</span>
                  <strong>{formatMoney(payment.amount_minor, payment.currency)}</strong>
                </div>
                <div className="stat">
                  <span className="micro-label">Captured</span>
                  <strong>{formatMoney(payment.captured_minor, payment.currency)}</strong>
                </div>
                <div className="stat">
                  <span className="micro-label">Refunded</span>
                  <strong>{formatMoney(payment.refunded_minor, payment.currency)}</strong>
                </div>
              </div>

              {payment.failure_reason && (
                <div className="failure-box">
                  Decline reason: <code>{payment.failure_reason}</code>
                </div>
              )}

              <div className="receipt-actions">
                {payment.status === 'AUTHORIZED' && (
                  <button type="button" className="btn-primary btn-full" onClick={onCapture} disabled={busy}>
                    Capture {formatMoney(payment.amount_minor, payment.currency)}
                  </button>
                )}

                {(payment.status === 'CAPTURED' || payment.status === 'SETTLED') && (
                  <form onSubmit={onRefund} className="refund-row">
                    <label className="grow">
                      Refund (minor units)
                      <input
                        type="number"
                        min={1}
                        value={refundAmount}
                        onChange={(e) => setRefundAmount(e.target.value)}
                        aria-label="Refund amount"
                      />
                    </label>
                    <button type="submit" className="btn-secondary" disabled={busy}>
                      Issue refund
                    </button>
                  </form>
                )}
              </div>
            </section>
          )}

          {activity.length > 0 && (
            <section className="panel">
              <h2>Recent activity</h2>
              <ul className="activity-list">
                {activity.map((item) => (
                  <li key={item.id} className="activity-item">
                    <div>
                      <span className={`activity-dot dot-${item.kind}`} />
                      <strong>{item.label}</strong>
                      <span className="muted"> · {item.detail}</span>
                    </div>
                    <span className="mono-sm muted">{item.at}</span>
                  </li>
                ))}
              </ul>
            </section>
          )}
        </div>
      </main>
    </div>
  );
}
