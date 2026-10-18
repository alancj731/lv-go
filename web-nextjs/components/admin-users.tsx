'use client';

import type { Session } from '@supabase/supabase-js';
import { ChevronLeft, ChevronRight, Search, Trash2, UserRound, Users, X } from 'lucide-react';
import { type FormEvent, useCallback, useEffect, useState } from 'react';
import { apiRequest, errorMessage } from '@/lib/api';
import type { AdminUser, ListResponse } from '@/lib/types';
import { ModalDialog } from './modal-dialog';
import { EmptyState, Notice, Spinner } from './ui';

const MIN_QUERY_LENGTH = 2;
const PAGE_SIZE = 15;

function fullName(user: AdminUser): string {
  return (
    user.preferred_name?.trim() ||
    [user.legal_first_name, user.legal_last_name].filter(Boolean).join(' ').trim() ||
    'No name on file'
  );
}

export function AdminUsers({ session }: { session: Session }) {
  const [accounts, setAccounts] = useState<AdminUser[]>([]);
  const [page, setPage] = useState(0);
  const [hasMore, setHasMore] = useState(false);
  const [listing, setListing] = useState(true);
  // `search` is the filter the list is showing; `searchDraft` is what the
  // administrator is typing in the dialog, applied only on submit.
  const [search, setSearch] = useState('');
  const [searchOpen, setSearchOpen] = useState(false);
  const [searchDraft, setSearchDraft] = useState('');
  const [error, setError] = useState('');
  const [success, setSuccess] = useState('');
  const [pendingDelete, setPendingDelete] = useState<AdminUser | null>(null);
  const [confirmEmail, setConfirmEmail] = useState('');
  const [deleting, setDeleting] = useState(false);

  const loadAccounts = useCallback(async () => {
    setListing(true);
    try {
      const params = new URLSearchParams({ limit: String(PAGE_SIZE), offset: String(page * PAGE_SIZE) });
      if (search) params.set('q', search);
      const result = await apiRequest<ListResponse<AdminUser>>(session, `/v1/admin/users?${params}`);
      setAccounts(result.items);
      setHasMore(result.pagination?.has_more ?? result.items.length === PAGE_SIZE);
      setError('');
    } catch (reason) {
      setAccounts([]);
      setHasMore(false);
      setError(errorMessage(reason, 'Could not load accounts.'));
    } finally {
      setListing(false);
    }
  }, [page, search, session]);

  useEffect(() => {
    const timer = window.setTimeout(() => void loadAccounts(), 0);
    return () => window.clearTimeout(timer);
  }, [loadAccounts]);

  function openSearch() {
    setSearchDraft(search);
    setSearchOpen(true);
  }

  function applySearch(event: FormEvent) {
    event.preventDefault();
    const next = searchDraft.trim();
    if (next.length < MIN_QUERY_LENGTH) return;
    setSearchOpen(false);
    setSuccess('');
    // A new filter changes what page 1 means, so paging restarts.
    setPage(0);
    setSearch(next);
  }

  function clearSearch() {
    setSuccess('');
    setPage(0);
    setSearch('');
  }

  function askToDelete(user: AdminUser) {
    setError('');
    setSuccess('');
    setConfirmEmail('');
    setPendingDelete(user);
  }

  function closeDeleteDialog() {
    if (deleting) return;
    setPendingDelete(null);
    setConfirmEmail('');
    setError('');
  }

  async function confirmDelete(event: FormEvent) {
    event.preventDefault();
    const user = pendingDelete;
    if (!user || deleting) return;
    setDeleting(true);
    setError('');
    try {
      await apiRequest(session, `/v1/admin/users/${user.id}`, {
        method: 'DELETE',
        body: JSON.stringify({ email: confirmEmail.trim() }),
      });
      setPendingDelete(null);
      setConfirmEmail('');
      setSuccess(`${user.email} and all of its data were permanently deleted.`);
      // Refetch rather than splice: removing a row pulls the next account onto
      // this page, and the last page can disappear entirely.
      await loadAccounts();
    } catch (reason) {
      setError(errorMessage(reason, 'The account could not be deleted.'));
    } finally {
      setDeleting(false);
    }
  }

  const confirmed = confirmEmail.trim().toLowerCase() === (pendingDelete?.email ?? '').trim().toLowerCase();

  return (
    <div className="page-shell narrow-page">
      <div className="page-heading">
        <div><span className="eyebrow">Administration</span><h1>Users</h1><p>Browse every account, or search by email address, and permanently remove one.</p></div>
      </div>

      {error && !pendingDelete ? <Notice tone="error" title="Accounts unavailable">{error}</Notice> : null}
      {success ? <Notice tone="success" title="Account deleted">{success}</Notice> : null}

      <div className="settings-stack">
        <section className="editor-panel" aria-labelledby="all-accounts-title">
          <div className="section-heading">
            <div>
              <span className="section-icon"><Users size={18} /></span>
              <div>
                <h2 id="all-accounts-title">All accounts</h2>
                <p>{search ? `Matching “${search}”` : 'Every account on the platform, ordered by email address.'}</p>
              </div>
            </div>
            <div>
              {search ? (
                <button type="button" className="icon-button subtle" onClick={clearSearch} disabled={listing} aria-label="Clear the email search" title="Clear search"><X size={18} /></button>
              ) : null}
              <button type="button" className="icon-button subtle" onClick={openSearch} aria-label="Search accounts by email" title="Search by email" aria-haspopup="dialog"><Search size={18} /></button>
            </div>
          </div>
          {listing ? (
            <div className="settings-loading"><Spinner label="Loading accounts" /></div>
          ) : accounts.length === 0 ? (
            <EmptyState
              icon={search ? <Search size={20} /> : <Users size={20} />}
              title={search ? 'No matching accounts' : 'No accounts on this page'}
              detail={search ? 'No account’s email address contains that text.' : page === 0 ? 'No accounts exist yet.' : 'Go back to an earlier page.'}
            />
          ) : (
            <div className="setup-list">{accounts.map((user) => (
              <UserRow key={user.id} user={user} disabled={deleting} onDelete={askToDelete} />
            ))}</div>
          )}
          <nav className="pagination-bar" aria-label="Account list pagination">
            <span>{accounts.length > 0 ? `Showing ${page * PAGE_SIZE + 1}–${page * PAGE_SIZE + accounts.length}` : 'No accounts on this page'} · {PAGE_SIZE} per page</span>
            <div>
              <button type="button" className="button button-secondary button-small" onClick={() => setPage((value) => Math.max(0, value - 1))} disabled={page === 0 || listing}><ChevronLeft size={15} />Previous</button>
              <span className="pagination-page" aria-current="page">Page {page + 1}</span>
              <button type="button" className="button button-secondary button-small" onClick={() => setPage((value) => value + 1)} disabled={!hasMore || listing}>Next<ChevronRight size={15} /></button>
            </div>
          </nav>
        </section>
      </div>

      <ModalDialog
        open={searchOpen}
        title="Search accounts"
        description="Find accounts whose email address contains the text you enter."
        onClose={() => setSearchOpen(false)}
      >
        <form className="form-stack" onSubmit={applySearch}>
          <label>
            <span>Email address</span>
            <input
              type="search"
              value={searchDraft}
              onChange={(event) => setSearchDraft(event.target.value)}
              placeholder="person@example.com"
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
              aria-describedby="account-search-help"
            />
            <small id="account-search-help">Enter at least {MIN_QUERY_LENGTH} characters. Partial addresses match.</small>
          </label>
          <div className="dialog-actions">
            <button type="button" className="button button-secondary" onClick={() => setSearchOpen(false)}><X size={16} />Cancel</button>
            <button className="button button-primary" disabled={searchDraft.trim().length < MIN_QUERY_LENGTH}><Search size={16} />Search</button>
          </div>
        </form>
      </ModalDialog>

      <ModalDialog
        open={Boolean(pendingDelete)}
        title="Permanently delete this account?"
        description={pendingDelete ? `${pendingDelete.email} will be removed from the platform.` : undefined}
        busy={deleting}
        onClose={closeDeleteDialog}
      >
        <form className="form-stack" onSubmit={confirmDelete}>
          <Notice tone="warning" title="This cannot be undone">
            Every contact, calling template, caller profile, call recording, and billing ledger entry for
            this account is destroyed, and its sign-in is removed. Deleting your own account or another
            administrator is not allowed.
          </Notice>
          {error && pendingDelete ? <Notice tone="error" title="Account could not be deleted">{error}</Notice> : null}
          <label>
            <span>Type {pendingDelete?.email} to confirm</span>
            <input
              value={confirmEmail}
              onChange={(event) => setConfirmEmail(event.target.value)}
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
              disabled={deleting}
              required
            />
          </label>
          <div className="dialog-actions">
            <button type="button" className="button button-secondary" onClick={closeDeleteDialog} disabled={deleting}>Cancel</button>
            <button className="button button-danger" disabled={deleting || !confirmed}>
              {deleting ? <Spinner label="Deleting account" /> : <><Trash2 size={16} />Delete account</>}
            </button>
          </div>
        </form>
      </ModalDialog>
    </div>
  );
}

function UserRow({ user, disabled, onDelete }: { user: AdminUser; disabled: boolean; onDelete: (user: AdminUser) => void }) {
  return (
    <div className="setup-row">
      <span className="row-symbol"><UserRound size={16} /></span>
      <span><strong>{user.email}</strong><small>{fullName(user)} · {user.status} · joined {new Date(user.created_at).toLocaleDateString()}</small></span>
      <span className="row-actions">
        <button
          type="button"
          className="icon-button subtle"
          onClick={() => onDelete(user)}
          disabled={disabled}
          aria-label={`Delete ${user.email}`}
          title="Delete account"
          aria-haspopup="dialog"
        ><Trash2 size={16} /></button>
      </span>
    </div>
  );
}
