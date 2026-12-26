import { FormEvent, useState } from 'react';
import { Card, Payment } from './api';
import { CardBrandLogo, ContactlessIcon, EmvChipIcon } from './CardIcons';

export type ActivityItem = {
  id: string;
  label: string;
  detail: string;
  kind: 'card' | 'payment' | 'refund' | 'error';
  at: string;
};

type MobileTab = 'wallet' | 'pay' | 'activity';

type MobileViewProps = {
  customerId: string;
  apiKey: string;
  onChangeCustomerId: (v: string) => void;
  onChangeApiKey: (v: string) => void;
  onRefresh: () => void;
  cards: Card[];
  selectedCardId: string;
  selectedCard: Card | null;
  onSelectCard: (id: string) => void;
  onDeleteCard: (card: Card) => void;
  pan: string;
  expMonth: string;
  expYear: string;
  cvc: string;
  onChangePan: (v: string) => void;
  onChangeExpMonth: (v: string) => void;
  onChangeExpYear: (v: string) => void;
  onChangeCvc: (v: string) => void;
  onSaveCard: (e: FormEvent) => void;
  amountMinor: string;
  currency: string;
  onChangeAmountMinor: (v: string) => void;
  onChangeCurrency: (v: string) => void;
  onPay: (e: FormEvent) => void;
  payment: Payment | null;
  refundAmount: string;
  onChangeRefundAmount: (v: string) => void;
  onCapture: () => void;
  onRefund: (e: FormEvent) => void;
  notice: { kind: 'ok' | 'error'; text: string } | null;
  activity: ActivityItem[];
  busy: boolean;
  formatMoney: (minor: number, currency: string) => string;
  brandTheme: (brand: string) => string;
  statusClass: (status: string) => string;
  onSwitchToDesktop: () => void;
};

export function MobileView(props: MobileViewProps) {
  const [tab, setTab] = useState<MobileTab>('wallet');
  const [showAddCard, setShowAddCard] = useState(false);
  const [showSettings, setShowSettings] = useState(false);

  const formattedTotal = props.formatMoney(Number(props.amountMinor) || 0, props.currency);

  return (
    <div className="mobile-stage">
      <div className="mobile-stage-bar">
        <span className="muted">Mobile app preview</span>
        <button type="button" className="btn-ghost" onClick={props.onSwitchToDesktop}>
          Switch to Desktop view
        </button>
      </div>

      <div className="phone-frame" aria-label="Mobile wallet view">
        <header className="m-header">
          <div className="m-header-left">
            <div className="m-avatar" aria-hidden="true">M</div>
            <div>
              <div className="m-title">Wallet</div>
              <div className="m-sub">{props.customerId} · Tokenised</div>
            </div>
          </div>
          <button
            type="button"
            className="m-icon-btn"
            onClick={() => setShowSettings((v) => !v)}
            aria-label="Settings"
          >
            ⚙
          </button>
        </header>

        {showSettings && (
          <div className="m-sheet">
            <div className="form-stack">
              <label>
                Customer ID
                <input
                  value={props.customerId}
                  onChange={(e) => props.onChangeCustomerId(e.target.value)}
                />
              </label>
              <label>
                API Key
                <input
                  type="password"
                  value={props.apiKey}
                  onChange={(e) => props.onChangeApiKey(e.target.value)}
                />
              </label>
              <button
                type="button"
                className="btn-secondary btn-full"
                onClick={() => {
                  props.onRefresh();
                  setShowSettings(false);
                }}
                disabled={props.busy}
              >
                Sync wallet
              </button>
            </div>
          </div>
        )}

        {props.notice && (
          <div role="status" className={`m-notice ${props.notice.kind}`}>
            <span>{props.notice.kind === 'ok' ? '✓' : '!'}</span>
            <span>{props.notice.text}</span>
          </div>
        )}

        <div className="m-body">
          {tab === 'wallet' && (
            <>
              {props.cards.length === 0 ? (
                <div className="m-empty">
                  <div className="empty-card-outline" aria-hidden="true">
                    <span>•••• •••• •••• ••••</span>
                  </div>
                  <p className="muted">No cards in wallet yet.</p>
                </div>
              ) : (
                <div className="m-deck" role="list" aria-label="Saved wallet cards">
                  {props.cards.map((c) => {
                    const selected = props.selectedCardId === c.id;
                    return (
                      <article
                        key={c.id}
                        role="listitem"
                        className={`m-card ${props.brandTheme(c.brand)} ${selected ? 'selected' : ''}`}
                        onClick={() => props.onSelectCard(c.id)}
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
                            <span className="select-pill">{selected ? 'Active' : 'Tap to use'}</span>
                            <button
                              type="button"
                              className="btn-card-delete"
                              onClick={() => props.onDeleteCard(c)}
                              disabled={props.busy}
                            >
                              Remove
                            </button>
                          </div>
                        </div>
                      </article>
                    );
                  })}
                </div>
              )}

              <div className="m-quick-actions">
                <button
                  type="button"
                  className="m-action-pill primary"
                  onClick={() => setTab('pay')}
                  disabled={!props.selectedCardId}
                >
                  Pay now
                </button>
                <button
                  type="button"
                  className="m-action-pill"
                  onClick={() => setShowAddCard((v) => !v)}
                >
                  {showAddCard ? 'Close form' : '+ Add card'}
                </button>
                <button
                  type="button"
                  className="m-action-pill"
                  onClick={props.onRefresh}
                  disabled={props.busy}
                >
                  Refresh
                </button>
              </div>

              {showAddCard && (
                <section className="m-section">
                  <h3>Add a card</h3>
                  <form
                    onSubmit={(e) => {
                      props.onSaveCard(e);
                    }}
                    className="form-stack"
                  >
                    <label>
                      Card number
                      <input
                        name="pan"
                        inputMode="numeric"
                        autoComplete="off"
                        placeholder="4242 4242 4242 4242"
                        value={props.pan}
                        onChange={(e) => props.onChangePan(e.target.value)}
                        required
                      />
                    </label>
                    <div className="form-row-3">
                      <label>
                        Month
                        <input
                          type="number"
                          min={1}
                          max={12}
                          value={props.expMonth}
                          onChange={(e) => props.onChangeExpMonth(e.target.value)}
                          required
                        />
                      </label>
                      <label>
                        Year
                        <input
                          type="number"
                          min={2000}
                          max={2099}
                          value={props.expYear}
                          onChange={(e) => props.onChangeExpYear(e.target.value)}
                          required
                        />
                      </label>
                      <label>
                        CVC
                        <input
                          inputMode="numeric"
                          autoComplete="off"
                          maxLength={4}
                          placeholder="123"
                          value={props.cvc}
                          onChange={(e) => props.onChangeCvc(e.target.value)}
                          required
                        />
                      </label>
                    </div>
                    <button type="submit" className="btn-primary btn-full" disabled={props.busy}>
                      Save card
                    </button>
                  </form>
                </section>
              )}

              {props.activity.length > 0 && (
                <section className="m-section">
                  <div className="m-section-head">
                    <h3>Latest</h3>
                    <button type="button" className="btn-ghost-sm" onClick={() => setTab('activity')}>
                      See all
                    </button>
                  </div>
                  <ul className="m-feed">
                    {props.activity.slice(0, 3).map((item) => (
                      <li key={item.id} className="m-feed-item">
                        <span className={`activity-dot dot-${item.kind}`} />
                        <div className="m-feed-text">
                          <strong>{item.label}</strong>
                          <span className="muted">{item.detail}</span>
                        </div>
                        <span className="mono-sm">{item.at}</span>
                      </li>
                    ))}
                  </ul>
                </section>
              )}
            </>
          )}

          {tab === 'pay' && (
            <section className="m-section">
              <div className="m-amount-hero">{formattedTotal}</div>
              <div className="m-currency-pills" role="group" aria-label="Currency">
                {['GBP', 'USD', 'EUR'].map((cur) => (
                  <button
                    key={cur}
                    type="button"
                    className={`m-chip ${props.currency === cur ? 'active' : ''}`}
                    onClick={() => props.onChangeCurrency(cur)}
                  >
                    {cur}
                  </button>
                ))}
              </div>

              <div className="selected-method">
                <span className="micro-label">Paying with</span>
                {props.selectedCard ? (
                  <div className="method-preview">
                    <span className={`method-dot ${props.brandTheme(props.selectedCard.brand)}`} />
                    <strong>{props.selectedCard.brand.toUpperCase()}</strong>
                    <span>•••• {props.selectedCard.last4}</span>
                  </div>
                ) : (
                  <p className="muted">Select a card in Wallet first</p>
                )}
              </div>

              <form onSubmit={props.onPay} className="form-stack">
                <label>
                  Amount (minor units)
                  <input
                    type="number"
                    min={1}
                    value={props.amountMinor}
                    onChange={(e) => props.onChangeAmountMinor(e.target.value)}
                    required
                  />
                </label>
                <button
                  type="submit"
                  className="btn-primary btn-full"
                  disabled={props.busy || !props.selectedCardId}
                >
                  {props.busy ? 'Processing…' : `Pay ${formattedTotal}`}
                </button>
              </form>

              {props.payment && (
                <div className="m-receipt">
                  <div className="panel-head">
                    <div>
                      <strong>Receipt</strong>
                      <p className="mono-sm">{props.payment.id.slice(0, 14)}…</p>
                    </div>
                    <span className={`status-badge ${props.statusClass(props.payment.status)}`}>
                      {props.payment.status}
                    </span>
                  </div>

                  <div className="receipt-stats">
                    <div className="stat">
                      <span className="micro-label">Auth</span>
                      <strong>{props.formatMoney(props.payment.amount_minor, props.payment.currency)}</strong>
                    </div>
                    <div className="stat">
                      <span className="micro-label">Cap</span>
                      <strong>{props.formatMoney(props.payment.captured_minor, props.payment.currency)}</strong>
                    </div>
                    <div className="stat">
                      <span className="micro-label">Ref</span>
                      <strong>{props.formatMoney(props.payment.refunded_minor, props.payment.currency)}</strong>
                    </div>
                  </div>

                  {props.payment.status === 'AUTHORIZED' && (
                    <button
                      type="button"
                      className="btn-primary btn-full"
                      onClick={props.onCapture}
                      disabled={props.busy}
                    >
                      Capture now
                    </button>
                  )}

                  {(props.payment.status === 'CAPTURED' || props.payment.status === 'SETTLED') && (
                    <form onSubmit={props.onRefund} className="refund-row">
                      <input
                        type="number"
                        min={1}
                        value={props.refundAmount}
                        onChange={(e) => props.onChangeRefundAmount(e.target.value)}
                        aria-label="Refund amount"
                      />
                      <button type="submit" className="btn-secondary" disabled={props.busy}>
                        Refund
                      </button>
                    </form>
                  )}
                </div>
              )}
            </section>
          )}

          {tab === 'activity' && (
            <section className="m-section">
              <h3>Activity</h3>
              {props.activity.length === 0 ? (
                <p className="muted">No activity yet in this session.</p>
              ) : (
                <ul className="m-feed">
                  {props.activity.map((item) => (
                    <li key={item.id} className="m-feed-item">
                      <span className={`activity-dot dot-${item.kind}`} />
                      <div className="m-feed-text">
                        <strong>{item.label}</strong>
                        <span className="muted">{item.detail}</span>
                      </div>
                      <span className="mono-sm">{item.at}</span>
                    </li>
                  ))}
                </ul>
              )}
            </section>
          )}
        </div>

        <nav className="m-tabbar" aria-label="Mobile navigation">
          <button
            type="button"
            className={`m-tab ${tab === 'wallet' ? 'active' : ''}`}
            onClick={() => setTab('wallet')}
          >
            Wallet
          </button>
          <button
            type="button"
            className={`m-tab ${tab === 'pay' ? 'active' : ''}`}
            onClick={() => setTab('pay')}
          >
            Pay
          </button>
          <button
            type="button"
            className={`m-tab ${tab === 'activity' ? 'active' : ''}`}
            onClick={() => setTab('activity')}
          >
            Activity
          </button>
        </nav>
      </div>
    </div>
  );
}
