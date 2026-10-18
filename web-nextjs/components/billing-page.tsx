'use client';

import type { Session } from '@supabase/supabase-js';
import { ArrowDownLeft, ArrowUpRight, ChevronLeft, ChevronRight, Coins, CreditCard, Gift, LockKeyhole, PhoneCall, RefreshCw, WalletCards } from 'lucide-react';
import { type FormEvent, type KeyboardEvent, useCallback, useEffect, useRef, useState } from 'react';
import { apiRequest, errorMessage } from '@/lib/api';
import { formatDate, formatMoney } from '@/lib/format';
import type { CreditAccount, CreditCheckout, CreditLedgerEntry, ListResponse } from '@/lib/types';
import { EmptyState, Notice, Spinner } from './ui';

const packages = [
  { amount: 500, label: '$5' },
  { amount: 1500, label: '$15', note: 'Popular' },
  { amount: 5000, label: '$50' },
];

const MIN_CUSTOM_DOLLARS = 5;
const MAX_CUSTOM_DOLLARS = 500;

const PAGE_SIZE = 10;
type HistoryKind = 'usage' | 'payment';
type HistoryState = {
  items: CreditLedgerEntry[];
  page: number;
  hasMore: boolean;
  loading: boolean;
  error: string;
};

function emptyHistory(): HistoryState {
  return { items: [], page: 0, hasMore: false, loading: true, error: '' };
}

// Whole minutes a call was billed for — matches the per-minute charge
// (ceil, minimum 1). Returns 0 when the length is unknown so callers can skip it.
function billedMinutes(seconds: number | null | undefined): number {
  if (!seconds || seconds <= 0) return 0;
  return Math.max(1, Math.ceil(seconds / 60));
}

const entryLabels: Record<CreditLedgerEntry['entry_type'], string> = {
  purchase: 'Credit purchase',
  coupon_grant: 'Promotional credit',
  call_debit: 'Call usage',
  refund: 'Refund',
  adjustment: 'Credit adjustment',
};

export function BillingPage({ session }: { session: Session }) {
  const [account, setAccount] = useState<CreditAccount | null>(null);
  const [activeHistory, setActiveHistory] = useState<HistoryKind>('usage');
  const [histories, setHistories] = useState<Record<HistoryKind, HistoryState>>({
    usage: emptyHistory(),
    payment: emptyHistory(),
  });
  const [loading, setLoading] = useState(true);
  const [purchasing, setPurchasing] = useState(0);
  const [customOpen, setCustomOpen] = useState(false);
  const [customDollars, setCustomDollars] = useState('');
  const [customError, setCustomError] = useState('');
  const [error, setError] = useState('');
  const [returnState, setReturnState] = useState<'canceled' | null>(null);
  const [creditOutcome, setCreditOutcome] = useState<'pending' | 'arrived' | 'slow' | null>(null);
  const baselineBalance = useRef<number | null>(null);

  const loadAccount = useCallback(async (quiet = false): Promise<CreditAccount | null> => {
    if (!quiet) setLoading(true);
    setError('');
    try {
      const credit = await apiRequest<CreditAccount>(session, '/v1/billing/credits');
      setAccount(credit);
      return credit;
    } catch (reason) {
      setError(errorMessage(reason, 'Could not load billing information.'));
      return null;
    } finally {
      if (!quiet) setLoading(false);
    }
  }, [session]);

  const loadHistory = useCallback(async (kind: HistoryKind, page: number, quiet = false) => {
    setHistories((current) => ({
      ...current,
      [kind]: { ...current[kind], loading: quiet ? current[kind].loading : true, error: '' },
    }));
    try {
      const query = new URLSearchParams({
        history: kind,
        limit: String(PAGE_SIZE),
        offset: String(page * PAGE_SIZE),
      });
      const result = await apiRequest<ListResponse<CreditLedgerEntry>>(session, `/v1/billing/ledger?${query}`);
      setHistories((current) => ({
        ...current,
        [kind]: {
          ...current[kind],
          items: result.items,
          hasMore: result.pagination?.has_more ?? result.items.length === PAGE_SIZE,
          error: '',
        },
      }));
    } catch (reason) {
      setHistories((current) => ({
        ...current,
        [kind]: {
          ...current[kind],
          items: quiet ? current[kind].items : [],
          hasMore: quiet ? current[kind].hasMore : false,
          error: errorMessage(reason, `Could not load ${kind} history.`),
        },
      }));
    } finally {
      setHistories((current) => ({
        ...current,
        [kind]: { ...current[kind], loading: false },
      }));
    }
  }, [session]);

  useEffect(() => {
    const query = new URLSearchParams(window.location.search);
    const billing = query.get('billing');
    if (billing) window.history.replaceState({}, '', window.location.pathname);

    const timers: number[] = [];
    // A slow poll notices the credit that Stripe's webhook applied after the redirect.
    const poll = async () => {
      const acct = await loadAccount(true);
      if (acct && baselineBalance.current !== null && acct.balance_cents > baselineBalance.current) {
        setCreditOutcome('arrived');
        setHistories((current) => ({ ...current, payment: { ...current.payment, page: 0 } }));
        void loadHistory('payment', 0, true);
      }
    };

    timers.push(window.setTimeout(() => {
      if (billing === 'canceled') setReturnState('canceled');
      if (billing === 'success') setCreditOutcome('pending');
      void loadAccount().then((acct) => {
        if (billing === 'success' && acct) baselineBalance.current = acct.balance_cents;
      });
    }, 0));

    if (billing === 'success') {
      timers.push(window.setTimeout(poll, 1500));
      timers.push(window.setTimeout(poll, 4000));
      timers.push(window.setTimeout(() => {
        void poll().then(() => setCreditOutcome((current) => (current === 'arrived' ? current : 'slow')));
      }, 9000));
    }

    return () => timers.forEach((id) => window.clearTimeout(id));
  }, [loadAccount, loadHistory]);

  useEffect(() => {
    const timer = window.setTimeout(() => void loadHistory('usage', histories.usage.page), 0);
    return () => window.clearTimeout(timer);
  }, [histories.usage.page, loadHistory]);

  useEffect(() => {
    const timer = window.setTimeout(() => void loadHistory('payment', histories.payment.page), 0);
    return () => window.clearTimeout(timer);
  }, [histories.payment.page, loadHistory]);

  async function buyCredit(amountCents: number) {
    setPurchasing(amountCents);
    setError('');
    setReturnState(null);
    setCreditOutcome(null);
    try {
      const checkout = await apiRequest<CreditCheckout>(session, '/v1/billing/checkout', {
        method: 'POST',
        headers: { 'Idempotency-Key': crypto.randomUUID() },
        body: JSON.stringify({ amount_cents: amountCents }),
      });
      window.location.assign(checkout.checkout_url);
    } catch (reason) {
      setError(errorMessage(reason, 'Secure checkout could not be started.'));
      setPurchasing(0);
    }
  }

  function submitCustomCredit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const dollars = Number(customDollars);
    if (!Number.isInteger(dollars) || dollars < MIN_CUSTOM_DOLLARS || dollars > MAX_CUSTOM_DOLLARS) {
      setCustomError(`Enter a whole dollar amount between $${MIN_CUSTOM_DOLLARS} and $${MAX_CUSTOM_DOLLARS}.`);
      return;
    }
    setCustomError('');
    void buyCredit(dollars * 100);
  }

  function setHistoryPage(kind: HistoryKind, page: number) {
    setHistories((current) => ({
      ...current,
      [kind]: { ...current[kind], page: Math.max(0, page) },
    }));
  }

  function handleHistoryTabKeyDown(event: KeyboardEvent<HTMLButtonElement>, kind: HistoryKind) {
    if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return;
    event.preventDefault();
    const next: HistoryKind = event.key === 'Home' ? 'usage' : event.key === 'End' ? 'payment' : kind === 'usage' ? 'payment' : 'usage';
    setActiveHistory(next);
    document.getElementById(`billing-${next}-tab`)?.focus();
  }

  function refreshBilling() {
    const history = histories[activeHistory];
    void Promise.all([
      loadAccount(),
      loadHistory(activeHistory, history.page),
    ]);
  }

  const available = account ? account.balance_cents - account.reserved_cents : 0;
  const history = histories[activeHistory];

  return (
    <div className="page-shell narrow-page">
      <div className="page-heading">
        <div><span className="eyebrow">Payments</span><h1>Billing & credit</h1><p>Add call credit securely with your credit card.</p></div>
        <button className="button button-secondary" onClick={refreshBilling} disabled={loading || history.loading || purchasing > 0}><RefreshCw size={16} />Refresh</button>
      </div>

      {error ? <Notice tone="error" title="Billing unavailable">{error}</Notice> : null}
      {creditOutcome === 'pending' ? <Notice tone="success" title="Payment received">Adding your credit now. This page updates automatically.</Notice> : null}
      {creditOutcome === 'arrived' ? <Notice tone="success" title="Credit added">Your balance is up to date.</Notice> : null}
      {creditOutcome === 'slow' ? <Notice tone="info" title="Payment received">Stripe is still confirming it. Your balance updates on its own within a few minutes — use Refresh to check, or leave this page; nothing else is needed.</Notice> : null}
      {returnState === 'canceled' ? <Notice tone="info" title="Checkout canceled">You were not charged. Choose a package whenever you are ready.</Notice> : null}

      {loading ? <div className="page-loading"><Spinner label="Loading billing" /></div> : (
        <div className="billing-layout">
          <section className="billing-balance" aria-labelledby="credit-balance-title">
            <div className="billing-balance-icon"><WalletCards size={24} /></div>
            <div><span id="credit-balance-title">Available credit</span><strong>{formatMoney(available, account?.currency)}</strong></div>
            {account && account.reserved_cents > 0 ? <small>{formatMoney(account.reserved_cents, account.currency)} reserved for active calls</small> : <small></small>}
          </section>

          <section className="billing-panel" aria-labelledby="buy-credit-title">
            <div className="section-heading">
              <div><h2 id="buy-credit-title">Buy call credit</h2><p>Select an amount, then add or reuse a card in Stripe Checkout.</p></div>
              <span className="secure-badge"><LockKeyhole size={14} />Secured by Stripe</span>
            </div>
            <div className="credit-package-grid">
              {packages.map((creditPackage) => (
                <button
                  key={creditPackage.amount}
                  type="button"
                  className="credit-package"
                  onClick={() => void buyCredit(creditPackage.amount)}
                  disabled={purchasing > 0}
                  aria-label={`Buy ${creditPackage.label} of call credit`}
                >
                  <span>{creditPackage.note ?? 'Call credit'}</span>
                  <strong>{creditPackage.label}</strong>
                  <small>{purchasing === creditPackage.amount ? <Spinner label="Opening checkout" /> : <><CreditCard size={14} />Pay by card</>}</small>
                </button>
              ))}
              <button
                type="button"
                className={customOpen ? 'credit-package active' : 'credit-package'}
                onClick={() => {
                  setCustomOpen((open) => !open);
                  setCustomError('');
                }}
                disabled={purchasing > 0}
                aria-expanded={customOpen}
                aria-controls="custom-credit-form"
              >
                <span>Custom</span>
                <strong>...</strong>
                <small><Coins size={14} />${MIN_CUSTOM_DOLLARS}–${MAX_CUSTOM_DOLLARS}</small>
              </button>
            </div>
            {customOpen ? (
              <form id="custom-credit-form" className="credit-custom" onSubmit={submitCustomCredit}>
                <label htmlFor="custom-credit-amount">Custom amount (USD)</label>
                <div className="credit-custom-row">
                  <div className="credit-custom-input">
                    <span aria-hidden="true">$</span>
                    <input
                      id="custom-credit-amount"
                      type="number"
                      inputMode="numeric"
                      min={MIN_CUSTOM_DOLLARS}
                      max={MAX_CUSTOM_DOLLARS}
                      step={1}
                      value={customDollars}
                      onChange={(event) => {
                        setCustomDollars(event.target.value);
                        setCustomError('');
                      }}
                      placeholder="25"
                      aria-describedby={customError ? 'custom-credit-error' : 'custom-credit-hint'}
                    />
                  </div>
                  <button type="submit" className="button button-primary" disabled={purchasing > 0}>
                    {purchasing > 0 ? <Spinner label="Opening checkout" /> : <><CreditCard size={14} />Continue</>}
                  </button>
                </div>
                {customError ? (
                  <small id="custom-credit-error" className="field-error" role="alert">{customError}</small>
                ) : (
                  <small id="custom-credit-hint" className="credit-custom-hint">Whole dollars, ${MIN_CUSTOM_DOLLARS} to ${MAX_CUSTOM_DOLLARS}.</small>
                )}
              </form>
            ) : null}
            <p className="billing-assurance"><LockKeyhole size={13} />Card details are entered on Stripe and never pass through Callperator. A successfully used card is saved to your Stripe customer for faster future purchases.</p>
          </section>

          <section className="billing-panel" aria-labelledby="billing-history-title">
            <div className="section-heading"><div><div><h2 id="billing-history-title">Billing history</h2><p>Review call usage and credit payments separately.</p></div></div></div>
            <div className="billing-history-tabs" role="tablist" aria-label="Billing history">
              {(['usage', 'payment'] as const).map((kind) => (
                <button
                  key={kind}
                  id={`billing-${kind}-tab`}
                  type="button"
                  role="tab"
                  className={activeHistory === kind ? 'billing-history-tab active' : 'billing-history-tab'}
                  aria-selected={activeHistory === kind}
                  aria-controls="billing-history-panel"
                  tabIndex={activeHistory === kind ? 0 : -1}
                  onClick={() => setActiveHistory(kind)}
                  onKeyDown={(event) => handleHistoryTabKeyDown(event, kind)}
                >
                  {kind === 'usage' ? 'Usage' : 'Payment'}
                </button>
              ))}
            </div>
            <div
              id="billing-history-panel"
              role="tabpanel"
              aria-labelledby={`billing-${activeHistory}-tab`}
              aria-busy={history.loading}
              className="billing-history-panel"
            >
              {history.error ? (
                <div className="billing-history-notice"><Notice tone="error" title={`${activeHistory === 'usage' ? 'Usage' : 'Payment'} history unavailable`}>{history.error}</Notice></div>
              ) : history.loading ? (
                <div className="billing-history-loading"><Spinner label={`Loading ${activeHistory} history`} /></div>
              ) : history.items.length === 0 ? (
                <EmptyState
                  icon={activeHistory === 'usage' ? <PhoneCall size={22} /> : <Gift size={22} />}
                  title={activeHistory === 'usage' ? 'No usage history' : 'No payment history'}
                  detail={activeHistory === 'usage' ? 'Charges from completed billable calls will appear here.' : 'Purchases, refunds, promotions, and adjustments will appear here.'}
                />
              ) : (
                <ul className="credit-ledger">
                  {history.items.map((entry) => {
                    const incoming = entry.amount_cents > 0;
                    const Icon = incoming ? ArrowDownLeft : ArrowUpRight;
                    const minutes = billedMinutes(entry.billable_seconds);
                    const details = [formatDate(entry.created_at)];
                    if (entry.to_phone_e164) details.push(entry.to_phone_e164);
                    if (minutes) details.push(`${minutes} min`);
                    return (
                      <li key={entry.id}>
                        <span className={incoming ? 'ledger-icon incoming' : 'ledger-icon outgoing'}><Icon size={16} /></span>
                        <div><strong>{entryLabels[entry.entry_type] ?? 'Credit change'}</strong><small>{details.join(' · ')}</small></div>
                        <strong className={incoming ? 'ledger-amount incoming' : 'ledger-amount outgoing'}>{incoming ? '+' : '−'}{formatMoney(Math.abs(entry.amount_cents), account?.currency)}</strong>
                      </li>
                    );
                  })}
                </ul>
              )}
              {!history.loading && !history.error ? (
                <HistoryPagination
                  kind={activeHistory}
                  page={history.page}
                  itemCount={history.items.length}
                  hasMore={history.hasMore}
                  onPage={setHistoryPage}
                />
              ) : null}
            </div>
          </section>
        </div>
      )}
    </div>
  );
}

function HistoryPagination({ kind, page, itemCount, hasMore, onPage }: { kind: HistoryKind; page: number; itemCount: number; hasMore: boolean; onPage: (kind: HistoryKind, page: number) => void }) {
  const first = page * PAGE_SIZE + 1;
  const last = page * PAGE_SIZE + itemCount;
  return (
    <nav className="pagination-bar billing-history-pagination" aria-label={`${kind === 'usage' ? 'Usage' : 'Payment'} history pagination`}>
      <span>{itemCount > 0 ? `Showing ${first}–${last}` : 'No records on this page'} · {PAGE_SIZE} per page</span>
      <div>
        <button type="button" className="button button-secondary button-small" onClick={() => onPage(kind, page - 1)} disabled={page === 0}><ChevronLeft size={15} />Previous</button>
        <span className="pagination-page" aria-current="page">Page {page + 1}</span>
        <button type="button" className="button button-secondary button-small" onClick={() => onPage(kind, page + 1)} disabled={!hasMore}>Next<ChevronRight size={15} /></button>
      </div>
    </nav>
  );
}
