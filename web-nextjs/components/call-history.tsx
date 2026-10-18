'use client';

import type { Session } from '@supabase/supabase-js';
import { ArrowLeft, AudioLines, CalendarX2, ChevronLeft, ChevronRight, ClipboardList, Clock3, FileText, MessageSquareText, PhoneCall, RefreshCw, Search, Timer, UserRound, X } from 'lucide-react';
import { type FormEvent, useCallback, useEffect, useMemo, useState } from 'react';
import { APIError, apiRequest, errorMessage } from '@/lib/api';
import { formatDate, formatDuration, messageTime, transcriptMessages } from '@/lib/format';
import type { Call, CallDetail, CallRecording, CallRecordingLink, ListResponse } from '@/lib/types';
import { ModalDialog } from './modal-dialog';
import { EmptyState, Notice, Spinner } from './ui';

const filters = ['all', 'scheduled', 'queued', 'ringing', 'active', 'completed', 'failed', 'canceled'] as const;
const PAGE_SIZE = 20;

function phoneDigits(value: string): string {
  return value.replace(/\D/g, '');
}

export function CallHistory({ session, refreshKey }: { session: Session; refreshKey: number }) {
  const [calls, setCalls] = useState<Call[]>([]);
  const [filter, setFilter] = useState<(typeof filters)[number]>('all');
  const [page, setPage] = useState(0);
  const [hasMore, setHasMore] = useState(false);
  const [searchQuery, setSearchQuery] = useState('');
  const [phoneSearch, setPhoneSearch] = useState('');
  const [selectedId, setSelectedId] = useState('');
  const [detail, setDetail] = useState<CallDetail | null>(null);
  const [loading, setLoading] = useState(true);
  const [detailLoading, setDetailLoading] = useState(false);
  const [error, setError] = useState('');
  const [success, setSuccess] = useState('');
  const [pendingCancel, setPendingCancel] = useState<Call | null>(null);
  const [canceling, setCanceling] = useState(false);
  const [cancelError, setCancelError] = useState('');

  const loadCalls = useCallback(async (quiet = false) => {
    if (!quiet) setLoading(true);
    setError('');
    try {
      const query = new URLSearchParams({
        limit: String(PAGE_SIZE),
        offset: String(page * PAGE_SIZE),
      });
      if (filter !== 'all') query.set('status', filter);
      if (phoneSearch) query.set('phone', phoneSearch);
      const result = await apiRequest<ListResponse<Call>>(session, `/v1/calls?${query.toString()}`);
      // The API is the authoritative search layer, but keep mismatched rows off screen during a
      // rolling deploy or local API restart where an older server may ignore the new parameter.
      const searchDigits = phoneDigits(phoneSearch);
      setCalls(searchDigits
        ? result.items.filter((call) => phoneDigits(call.to_phone_e164).includes(searchDigits))
        : result.items);
      setHasMore(result.pagination?.has_more ?? result.items.length === PAGE_SIZE);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : 'Could not load call history.');
    } finally {
      if (!quiet) setLoading(false);
    }
  }, [filter, page, phoneSearch, session]);

  const loadDetail = useCallback(async (id: string, quiet = false) => {
    if (!quiet) setDetailLoading(true);
    setError('');
    try {
      setDetail(await apiRequest<CallDetail>(session, `/v1/calls/${id}`));
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : 'Could not load call details.');
    } finally {
      if (!quiet) setDetailLoading(false);
    }
  }, [session]);

  useEffect(() => {
    const timer = window.setTimeout(() => void loadCalls(), 0);
    return () => window.clearTimeout(timer);
  }, [loadCalls, refreshKey]);
  useEffect(() => {
    if (!selectedId) return;
    const timer = window.setTimeout(() => void loadDetail(selectedId), 0);
    return () => window.clearTimeout(timer);
  }, [loadDetail, selectedId]);

  const hasLiveCalls = calls.some((call) => ['queued', 'starting', 'ringing', 'active'].includes(call.status));
  useEffect(() => {
    if (!hasLiveCalls) return;
    const timer = window.setInterval(() => {
      void loadCalls(true);
      if (selectedId) void loadDetail(selectedId, true);
    }, 8000);
    return () => window.clearInterval(timer);
  }, [hasLiveCalls, loadCalls, loadDetail, selectedId]);

  const messages = useMemo(() => transcriptMessages(detail?.transcript?.document), [detail?.transcript?.document]);

  function openDetail(id: string) {
    setSuccess('');
    setDetail(null);
    setSelectedId(id);
  }

  function closeDetail() {
    setSelectedId('');
    setDetail(null);
  }

  function submitSearch(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const nextSearch = searchQuery.trim();
    if (nextSearch === phoneSearch && page === 0) {
      void loadCalls();
      return;
    }
    setPhoneSearch(nextSearch);
    setPage(0);
  }

  function clearSearch() {
    setSearchQuery('');
    setPhoneSearch('');
    setPage(0);
  }

  function selectFilter(nextFilter: (typeof filters)[number]) {
    setFilter(nextFilter);
    setPage(0);
  }

  function requestCancel(call: Call) {
    if (call.status !== 'scheduled' || !call.scheduled_call_id) return;
    setSuccess('');
    setCancelError('');
    setPendingCancel(call);
  }

  function closeCancelDialog() {
    if (canceling) return;
    setPendingCancel(null);
    setCancelError('');
  }

  async function cancelScheduledCall() {
    if (!pendingCancel?.scheduled_call_id || canceling) return;
    const callToCancel = pendingCancel;
    setCanceling(true);
    setCancelError('');
    setSuccess('');
    try {
      const result = await apiRequest<{ call: Call }>(session, `/v1/schedules/${callToCancel.scheduled_call_id}`, { method: 'DELETE' });
      // The mutation returns the raw calls row, while list/detail responses join scheduled_for.
      // Retain that display field when applying the mutation result optimistically.
      const canceledCall = { ...callToCancel, ...result.call };
      setCalls((current) => filter === 'scheduled'
        ? current.filter((call) => call.id !== canceledCall.id)
        : current.map((call) => call.id === canceledCall.id ? canceledCall : call));
      setDetail((current) => current?.call.id === canceledCall.id ? { ...current, call: canceledCall } : current);
      setPendingCancel(null);
      setSuccess(`The scheduled call to ${canceledCall.to_phone_e164} was canceled.`);
      void loadCalls(true);
    } catch (reason) {
      setCancelError(reason instanceof APIError && reason.status === 404
        ? 'This call is no longer available to cancel. It may have already started; refresh the call history to see its current status.'
        : errorMessage(reason, 'The scheduled call could not be canceled.'));
    } finally {
      setCanceling(false);
    }
  }

  if (selectedId) {
    return (
      <div className="page-shell call-detail-page">
        <button className="back-button" onClick={closeDetail}><ArrowLeft size={17} />Call history</button>
        {error ? <Notice tone="error" title="Call detail unavailable">{error}</Notice> : null}
        {detailLoading || !detail ? <div className="page-loading"><Spinner label="Loading call detail" /></div> : (
          <>
            <div className="page-heading call-detail-heading">
              <div><span className="eyebrow">Call detail</span><h1>{detail.call.to_phone_e164}</h1><p>{detail.call.scheduled_for ? <>Scheduled {formatDate(detail.call.scheduled_for)} · </> : null}Created {formatDate(detail.call.created_at)}</p></div>
              <div className="call-detail-actions">
                <StatusBadge status={detail.call.status} />
                {detail.call.status === 'scheduled' && detail.call.scheduled_call_id ? (
                  <button type="button" className="button button-secondary button-small call-cancel-button" onClick={() => requestCancel(detail.call)} aria-haspopup="dialog"><CalendarX2 size={15} />Cancel call</button>
                ) : null}
              </div>
            </div>
            {success ? <Notice tone="success" title="Scheduled call canceled">{success}</Notice> : null}
            <section className="call-facts" aria-label="Call facts">
              <div><Clock3 size={18} /><span><small>Answered</small><strong>{formatDate(detail.call.answered_at)}</strong></span></div>
              <div><Timer size={18} /><span><small>Conversation</small><strong>{formatDuration(detail.call.conversation_seconds)}</strong></span></div>
            </section>
            <FailureNotice call={detail.call} />
            {detail.analysis?.summary ? (
              <section className="summary-band"><FileText size={20} /><div><span className="eyebrow">Call summary</span><p>{detail.analysis.summary}</p></div></section>
            ) : null}
            {detail.call.instructions?.trim() ? (
              <section className="instruction-band" aria-label="Call instructions"><ClipboardList size={20} /><div><span className="eyebrow">Call instructions</span><p>{detail.call.instructions}</p></div></section>
            ) : null}
            {detail.recording ? <RecordingPanel key={detail.call.id} session={session} callId={detail.call.id} recording={detail.recording} /> : null}
            <section className="transcript-section" aria-labelledby="transcript-title">
              <div className="section-heading"><div><span className="section-icon"><MessageSquareText size={18} /></span><div><h2 id="transcript-title">Transcript</h2><p>{messages.length > 0 ? `${messages.length} conversation turns` : 'Available after the voice agent finalizes the call.'}</p></div></div>{['queued', 'starting', 'ringing', 'active'].includes(detail.call.status) ? <span className="live-indicator"><i />Live status</span> : null}</div>
              {messages.length === 0 ? <EmptyState icon={<MessageSquareText size={22} />} title="No transcript yet" detail={detail.call.status === 'completed' ? 'The call completed without a captured conversation.' : 'Conversation turns will appear here when the call finishes.'} /> : (
                <ol className="transcript-list">
                  {messages.map((message, index) => (
                    <li key={`${message.timestamp_ms}-${index}`} className={`transcript-line ${message.role}`}>
                      <span className="speaker-icon">{message.role === 'assistant' ? <PhoneCall size={15} /> : <UserRound size={15} />}</span>
                      <div><span className="speaker-label">{message.role === 'assistant' ? 'Assistant' : 'Recipient'} <time>{messageTime(message.timestamp_ms)}</time></span><p>{message.text}</p></div>
                    </li>
                  ))}
                </ol>
              )}
            </section>
          </>
        )}
        <CancelCallDialog call={pendingCancel} busy={canceling} error={cancelError} onClose={closeCancelDialog} onConfirm={() => void cancelScheduledCall()} />
      </div>
    );
  }

  return (
    <div className="page-shell">
      <div className="page-heading">
        <div><span className="eyebrow">Operations</span><h1>Call history</h1><p>Track scheduled work, live calls, completed conversations, and canceled plans.</p></div>
        <button className="button button-secondary" onClick={() => void loadCalls()} disabled={loading}><RefreshCw size={16} />Refresh</button>
      </div>
      <div className="history-controls">
        <form className="history-search" role="search" onSubmit={submitSearch}>
          <label className="contact-search history-search-field">
            <span className="sr-only">Search call history by phone number</span>
            <Search size={17} aria-hidden="true" />
            <input type="search" inputMode="tel" value={searchQuery} onChange={(event) => setSearchQuery(event.target.value)} placeholder="Search full or partial phone number" />
          </label>
          <button className="button button-secondary" disabled={loading}><Search size={15} />Search</button>
          {phoneSearch ? <button type="button" className="icon-button subtle" onClick={clearSearch} aria-label="Clear phone search" title="Clear search"><X size={17} /></button> : null}
        </form>
        <div className="filter-row" aria-label="Filter calls by status">
          {filters.map((item) => <button key={item} className={filter === item ? 'filter-chip active' : 'filter-chip'} onClick={() => selectFilter(item)} aria-pressed={filter === item}>{item === 'all' ? 'All calls' : item}</button>)}
        </div>
      </div>
      {success ? <Notice tone="success" title="Scheduled call canceled">{success}</Notice> : null}
      {error ? <Notice tone="error" title="Call history unavailable">{error}</Notice> : null}
      {loading ? <div className="page-loading"><Spinner label="Loading calls" /></div> : calls.length === 0 ? (
        <>
          <EmptyState icon={<PhoneCall size={23} />} title="No calls in this view" detail={phoneSearch ? `No calls match “${phoneSearch}”.` : filter === 'all' ? 'Create a call to start building history.' : 'No calls currently match this status.'} />
          {page > 0 || hasMore ? <Pagination page={page} itemCount={0} hasMore={hasMore} onPage={setPage} /> : null}
        </>
      ) : (
        <>
          <div className="call-table-wrap">
            <table className="call-table">
              <thead><tr><th>Destination</th><th>Status</th><th>Scheduled</th><th>Created</th><th>Duration</th><th><span className="sr-only">Actions</span></th></tr></thead>
              <tbody>{calls.map((call) => (
                <tr key={call.id} onClick={() => openDetail(call.id)}>
                  <td><button className="table-primary" onClick={() => openDetail(call.id)}>{call.to_phone_e164}</button></td>
                  <td><StatusBadge status={call.status} /></td>
                  <td>{call.scheduled_for ? formatDate(call.scheduled_for) : 'Not scheduled'}</td>
                  <td>{formatDate(call.created_at)}</td>
                  <td>{formatDuration(call.duration_seconds)}</td>
                  <td>
                    <div className="call-table-actions">
                      {call.status === 'scheduled' && call.scheduled_call_id ? (
                        <button type="button" className="button button-secondary button-small call-cancel-button" onClick={(event) => { event.stopPropagation(); requestCancel(call); }} aria-label={`Cancel scheduled call to ${call.to_phone_e164}`} aria-haspopup="dialog"><CalendarX2 size={14} />Cancel</button>
                      ) : null}
                      <button className="row-open" aria-label={`Open call to ${call.to_phone_e164}`}>View</button>
                    </div>
                  </td>
                </tr>
              ))}</tbody>
            </table>
          </div>
          <Pagination page={page} itemCount={calls.length} hasMore={hasMore} onPage={setPage} />
        </>
      )}
      <CancelCallDialog call={pendingCancel} busy={canceling} error={cancelError} onClose={closeCancelDialog} onConfirm={() => void cancelScheduledCall()} />
    </div>
  );
}

function CancelCallDialog({ call, busy, error, onClose, onConfirm }: { call: Call | null; busy: boolean; error: string; onClose: () => void; onConfirm: () => void }) {
  return (
    <ModalDialog
      open={Boolean(call)}
      title="Cancel scheduled call?"
      description={call ? `The call to ${call.to_phone_e164} is scheduled for ${formatDate(call.scheduled_for)}.` : undefined}
      busy={busy}
      onClose={onClose}
    >
      <p>The call will not be placed, and its reserved credit will be returned to your available balance.</p>
      {error ? <Notice tone="error" title="Scheduled call could not be canceled">{error}</Notice> : null}
      <div className="dialog-actions">
        <button type="button" className="button button-secondary" onClick={onClose} disabled={busy}>Keep call</button>
        <button type="button" className="button button-danger" onClick={onConfirm} disabled={busy}>
          {busy ? <Spinner label="Canceling call" /> : <><CalendarX2 size={16} />Cancel call</>}
        </button>
      </div>
    </ModalDialog>
  );
}

function Pagination({ page, itemCount, hasMore, onPage }: { page: number; itemCount: number; hasMore: boolean; onPage: (page: number) => void }) {
  const first = page * PAGE_SIZE + 1;
  const last = page * PAGE_SIZE + itemCount;
  return (
    <nav className="pagination-bar" aria-label="Call history pagination">
      <span>{itemCount > 0 ? `Showing ${first}–${last}` : 'No records on this page'} · {PAGE_SIZE} per page</span>
      <div>
        <button type="button" className="button button-secondary button-small" onClick={() => onPage(page - 1)} disabled={page === 0}><ChevronLeft size={15} />Previous</button>
        <span className="pagination-page" aria-current="page">Page {page + 1}</span>
        <button type="button" className="button button-secondary button-small" onClick={() => onPage(page + 1)} disabled={!hasMore}>Next<ChevronRight size={15} /></button>
      </div>
    </nav>
  );
}

/**
 * Recording objects live in a private Supabase Storage bucket, so the player needs a
 * short-lived signed URL fetched on demand rather than a stored public link.
 */
function RecordingPanel({ session, callId, recording }: { session: Session; callId: string; recording: CallRecording }) {
  const [link, setLink] = useState<CallRecordingLink | null>(null);
  const [error, setError] = useState('');
  const ready = recording.status === 'ready';

  useEffect(() => {
    if (!ready) return;
    let cancelled = false;
    void apiRequest<CallRecordingLink>(session, `/v1/calls/${callId}/recording`)
      .then((result) => { if (!cancelled) { setError(''); setLink(result); } })
      .catch((reason) => { if (!cancelled) setError(errorMessage(reason, 'The recording link could not be created.')); });
    return () => { cancelled = true; };
  }, [callId, ready, session]);

  const duration = recording.duration_seconds ?? link?.duration_seconds ?? null;
  return (
    <section className="recording-band" aria-labelledby="recording-title">
      <span className="recording-icon"><AudioLines size={20} /></span>
      <div>
        <span className="eyebrow" id="recording-title">Call recording</span>
        {!ready ? (
          <p>{recording.status === 'failed' ? 'The recording could not be stored for this call.' : recording.status === 'deleted' ? 'This recording has been deleted.' : 'The recording is still being processed.'}</p>
        ) : error ? (
          <p className="recording-error" role="status">{error}</p>
        ) : !link ? (
          <p role="status">Preparing a secure playback link…</p>
        ) : (
          <>
            {/* The transcript rendered directly below is the text alternative for this audio. */}
            <audio className="recording-player" controls preload="none" src={link.url} aria-label="Call recording player" />
            <p className="recording-meta">
              {/* Reads the real TTL rather than a fixed string, so it cannot drift from
                  whatever an administrator has configured. */}
              <span>Private link, will expire after {formatExpiry(link.expires_in)}</span>
              {duration !== null ? <span> · {formatDuration(duration)}</span> : null}
            </p>
          </>
        )}
      </div>
    </section>
  );
}

// The agent and the dispatcher both report a machine-readable code, and often no prose
// with it, so a call that failed before anyone spoke needs the code to say anything at all.
const failureCopy: Record<string, string> = {
  agent_unavailable: 'No voice agent was available, so the call was never placed.',
  dial_failed: 'The voice agent was ready but the outbound call could not be placed.',
  invalid_call_context: 'The voice agent could not load this call from the API.',
  unsupported_provider: 'This agent is configured with a model provider the worker does not support.',
  agent_startup_error: 'The voice agent could not start the call.',
  answer_timeout: 'Nobody answered before the ring timeout.',
  sip_hangup: 'The call was ended by the network before the agent could speak.',
  sip_disconnected: 'The phone leg disconnected before the call was answered.',
  room_mismatch: 'The voice agent was dispatched to the wrong call.',
};

function FailureNotice({ call }: { call: Call }) {
  const code = call.failure_code?.trim();
  const reason = call.failure_reason?.trim();
  if (!code && !reason) {
    return null;
  }
  return (
    <Notice tone="error" title="Call failed">
      <p>{reason || (code ? failureCopy[code] : '') || 'The call ended before it could complete.'}</p>
      {code ? <code className="failure-code">{code}</code> : null}
    </Notice>
  );
}

// Signed-link lifetimes range from minutes to months, so pick the unit that reads naturally
// instead of showing "43200 min".
function formatExpiry(seconds: number) {
  const units: [number, string][] = [
    [86_400, 'day'],
    [3_600, 'hour'],
    [60, 'minute'],
  ];
  for (const [size, name] of units) {
    if (seconds >= size) {
      const value = Math.round(seconds / size);
      return `${value} ${name}${value === 1 ? '' : 's'}`;
    }
  }
  return `${seconds} seconds`;
}

function StatusBadge({ status }: { status: string }) {
  return <span className={`status-badge status-${status}`}><i />{status}</span>;
}
