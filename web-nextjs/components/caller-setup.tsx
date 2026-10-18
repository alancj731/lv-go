'use client';

import type { Session } from '@supabase/supabase-js';
import { Building2, Check, Pencil, Plus, Trash2, UserRound, X } from 'lucide-react';
import { type FormEvent, useCallback, useEffect, useState } from 'react';
import { apiRequest, errorMessage } from '@/lib/api';
import type { CallerProfile, ListResponse } from '@/lib/types';
import { ModalDialog } from './modal-dialog';
import { DefaultToggle } from './default-toggle';
import { EmptyState, Notice, Spinner } from './ui';

type CallerDraft = {
  kind: CallerProfile['kind'];
  display_name: string;
  business_name: string;
  email: string;
  callback_phone_e164: string;
};

const emptyDraft: CallerDraft = {
  kind: 'personal', display_name: '', business_name: '', email: '', callback_phone_e164: '',
};

export function CallerSetup({ session }: { session: Session }) {
  const [profiles, setProfiles] = useState<CallerProfile[]>([]);
  const [loading, setLoading] = useState(true);
  const [loaded, setLoaded] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [success, setSuccess] = useState('');
  const [editing, setEditing] = useState<CallerProfile | null>(null);
  const [dialogOpen, setDialogOpen] = useState(false);
  const [draft, setDraft] = useState<CallerDraft>(emptyDraft);
  const [defaultCaller, setDefaultCaller] = useState(false);
  const [pendingDelete, setPendingDelete] = useState<CallerProfile | null>(null);

  const loadProfiles = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      const result = await apiRequest<ListResponse<CallerProfile>>(session, '/v1/caller-profiles');
      setProfiles(result.items ?? []);
      setLoaded(true);
    } catch (reason) {
      setError(errorMessage(reason, 'Could not load caller profiles.'));
    } finally {
      setLoading(false);
    }
  }, [session]);

  useEffect(() => {
    const timer = window.setTimeout(() => void loadProfiles(), 0);
    return () => window.clearTimeout(timer);
  }, [loadProfiles]);

  function resetForm() {
    setEditing(null);
    setDraft(emptyDraft);
    setDefaultCaller(false);
  }

  function addProfile() {
    resetForm();
    setDefaultCaller(profiles.length === 0);
    setError('');
    setSuccess('');
    setDialogOpen(true);
  }

  function closeDialog() {
    if (saving) return;
    setDialogOpen(false);
    setError('');
    resetForm();
  }

  function editProfile(profile: CallerProfile) {
    setEditing(profile);
    setDefaultCaller(profile.is_default);
    setDraft({
      kind: profile.kind,
      display_name: profile.display_name,
      business_name: profile.business_name ?? '',
      email: profile.email ?? '',
      callback_phone_e164: profile.callback_phone_e164 ?? '',
    });
    setError('');
    setSuccess('');
    setDialogOpen(true);
  }

  async function saveProfile(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (saving || !loaded || !draft.display_name.trim()) return;
    setSaving(true);
    setError('');
    setSuccess('');
    try {
      const profile = await apiRequest<CallerProfile>(session, editing ? `/v1/caller-profiles/${editing.id}` : '/v1/caller-profiles', {
        method: editing ? 'PATCH' : 'POST',
        body: JSON.stringify({
          kind: draft.kind,
          display_name: draft.display_name.trim(),
          business_name: draft.business_name.trim(),
          email: draft.email.trim(),
          callback_phone_e164: draft.callback_phone_e164.trim(),
          // PATCH replaces the full row; retain fields this form does not edit.
          legal_name: editing?.legal_name ?? '',
          business_category: editing?.business_category ?? '',
          description: editing?.description ?? '',
          website: editing?.website ?? '',
          preferred_language: editing?.preferred_language ?? 'en',
          timezone: editing?.timezone ?? Intl.DateTimeFormat().resolvedOptions().timeZone ?? 'UTC',
          default_address_id: editing?.default_address_id ?? '',
          default_phone_number_id: editing?.default_phone_number_id ?? '',
          is_default: editing?.is_default ?? defaultCaller,
        }),
      });
      setProfiles((current) => {
        const updated = editing ? current.map((item) => item.id === profile.id ? profile : item) : [...current, profile];
        return profile.is_default ? updated.map((item) => ({ ...item, is_default: item.id === profile.id })) : updated;
      });
      if (editing && defaultCaller && !profile.is_default) {
        // Keep the saved profile if the separate default update fails, so the dialog can retry.
        setEditing(profile);
        try {
          await apiRequest(session, `/v1/caller-profiles/${profile.id}/default`, { method: 'PUT' });
          setProfiles((current) => current.map((item) => ({ ...item, is_default: item.id === profile.id })));
        } catch (reason) {
          throw new Error(`Caller details were saved, but the default could not be changed. ${errorMessage(reason, 'Please try saving again.')}`);
        }
      }
      setSuccess(editing ? 'Caller profile updated.' : 'Caller profile created. You can now select it when starting a call.');
      setDialogOpen(false);
      resetForm();
    } catch (reason) {
      setError(errorMessage(reason, 'Could not save the caller profile.'));
    } finally {
      setSaving(false);
    }
  }

  function requestDelete(profile: CallerProfile) {
    setError('');
    setSuccess('');
    setPendingDelete(profile);
  }

  function closeDeleteDialog() {
    if (saving) return;
    setPendingDelete(null);
    setError('');
  }

  async function deleteProfile() {
    if (!pendingDelete || pendingDelete.is_default || saving) return;
    setSaving(true);
    setError('');
    try {
      await apiRequest(session, `/v1/caller-profiles/${pendingDelete.id}`, { method: 'DELETE' });
      setProfiles((current) => current.filter((profile) => profile.id !== pendingDelete.id));
      setSuccess(`${pendingDelete.display_name} was deleted.`);
      setPendingDelete(null);
    } catch (reason) {
      setError(errorMessage(reason, 'Could not delete the caller profile.'));
    } finally {
      setSaving(false);
    }
  }

  const sortedProfiles = [...profiles].sort((a, b) => Number(b.is_default) - Number(a.is_default));

  return (
    <div className="page-shell caller-setup-page">
      {error && !dialogOpen && !pendingDelete ? <Notice tone="error" title="Caller setup failed">{error}</Notice> : null}
      {success ? <Notice tone="success" title="Saved">{success}</Notice> : null}
      <section className="setup-panel" aria-labelledby="saved-callers-title">
        <div className="section-heading">
          <div><span className="section-icon"><UserRound size={18} /></span><div><h1 id="saved-callers-title">Caller Profiles</h1>{loaded ? <p>{profiles.length} available</p> : null}</div></div>
          <button type="button" className="icon-button subtle" onClick={addProfile} disabled={loading || !loaded || saving} aria-label="Add a caller" title="Add a caller" aria-haspopup="dialog"><Plus size={18} /></button>
        </div>
        {loading ? <div className="page-loading"><Spinner label="Loading caller profiles" /></div> : loaded ? (
          <>
            {profiles.length === 0 ? <EmptyState icon={<UserRound size={22} />} title="No callers yet" detail="Use the + button above to add your first caller profile. It will become the default for new calls." /> : (
              <div className="setup-list">{sortedProfiles.map((profile) => (
                <div className="setup-row caller-row" key={profile.id}>
                  <span className="row-symbol">{profile.kind === 'business' ? <Building2 size={16} /> : <UserRound size={16} />}</span>
                  <span><strong>{profile.display_name}</strong><small>{profile.kind}{profile.is_default ? <> · <b>Default</b></> : null}</small></span>
                  <span className="row-actions">
                    <button className="icon-button subtle" onClick={() => editProfile(profile)} disabled={saving} aria-label={`Edit ${profile.display_name}`} title="Edit"><Pencil size={16} /></button>
                    <button type="button" className="icon-button subtle" onClick={() => requestDelete(profile)} disabled={saving} aria-label={`Delete ${profile.display_name}`} title="Delete" aria-haspopup="dialog"><Trash2 size={16} /></button>
                  </span>
                </div>
              ))}</div>
            )}
          </>
        ) : null}
      </section>
      <ModalDialog
        open={dialogOpen}
        title={editing ? 'Edit caller' : 'Add a caller'}
        description="Who are you calling on behalf of?"
        busy={saving}
        onClose={closeDialog}
      >
            <form className="form-stack" onSubmit={saveProfile}>
              {error ? <Notice tone="error" title="Caller could not be saved">{error}</Notice> : null}
              <label><span>Caller type</span><select value={draft.kind} onChange={(event) => setDraft({ ...draft, kind: event.target.value as CallerProfile['kind'] })} disabled={saving}><option value="personal">Personal</option><option value="business">Business</option></select></label>
              <label><span>Display name</span><input id="caller-display-name" value={draft.display_name} onChange={(event) => setDraft({ ...draft, display_name: event.target.value })} required disabled={saving} autoComplete="name" placeholder="Your name" /></label>
              {draft.kind === 'business' ? <label><span>Business name</span><input value={draft.business_name} onChange={(event) => setDraft({ ...draft, business_name: event.target.value })} required disabled={saving} autoComplete="organization" /></label> : null}
              <label><span>Email (optional)</span><input type="email" value={draft.email} onChange={(event) => setDraft({ ...draft, email: event.target.value })} disabled={saving} autoComplete="email" /></label>
              <label><span>Callback number (optional)</span><input type="tel" value={draft.callback_phone_e164} onChange={(event) => setDraft({ ...draft, callback_phone_e164: event.target.value })} pattern="\+[1-9][0-9]{7,14}" title="Use international format, such as +12045551234." placeholder="+12045551234" disabled={saving} autoComplete="tel" aria-describedby="caller-phone-help" /><small id="caller-phone-help">Use international format. Outbound calls use the platform’s phone number.</small></label>
              <DefaultToggle label="Make default caller" checked={defaultCaller} onChange={setDefaultCaller} disabled={saving || Boolean(editing?.is_default) || profiles.length === 0} help={editing?.is_default ? 'This is your default caller. To change it, make another caller the default.' : profiles.length === 0 ? 'Your first caller is automatically the default.' : 'Use this caller by default for new calls.'} />
              <div className="dialog-actions">
                <button className="button button-primary" disabled={saving || !draft.display_name.trim() || (draft.kind === 'business' && !draft.business_name.trim())}>{saving ? <Spinner label="Saving" /> : editing ? <><Check size={16} />Save changes</> : <><Plus size={16} />Add caller</>}</button>
                <button type="button" className="button button-secondary" onClick={closeDialog} disabled={saving}><X size={16} />Cancel</button>
              </div>
            </form>
      </ModalDialog>
      <ModalDialog
        open={Boolean(pendingDelete)}
        title={pendingDelete?.is_default ? 'Cannot delete default caller' : 'Delete caller profile?'}
        description={pendingDelete && !pendingDelete.is_default ? `Delete ${pendingDelete.display_name}? Existing call history will be kept.` : undefined}
        busy={saving}
        onClose={closeDeleteDialog}
      >
        {pendingDelete?.is_default ? (
          <Notice tone="warning" title={`${pendingDelete.display_name} is your default caller`}>
            {profiles.length === 1 ? 'Add another caller profile and make it the default before deleting this one.' : 'Make another caller profile the default before deleting this one.'}
          </Notice>
        ) : pendingDelete && profiles.length === 1 ? <p>This is your only caller profile. Add another profile before starting new calls.</p> : null}
        {error && pendingDelete ? <Notice tone="error" title="Caller could not be deleted">{error}</Notice> : null}
        <div className="dialog-actions">
          <button type="button" className="button button-secondary" onClick={closeDeleteDialog} disabled={saving}>{pendingDelete?.is_default ? 'Got it' : 'Cancel'}</button>
          {!pendingDelete?.is_default ? <button type="button" className="button button-danger" onClick={() => void deleteProfile()} disabled={saving}>
            {saving ? <Spinner label="Deleting caller" /> : <><Trash2 size={16} />Delete caller</>}
          </button> : null}
        </div>
      </ModalDialog>
    </div>
  );
}
