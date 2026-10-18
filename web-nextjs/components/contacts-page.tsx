'use client';

import type { Session } from '@supabase/supabase-js';
import { Building2, Check, ChevronDown, Pencil, Plus, RefreshCw, Search, Trash2, UserRound, X } from 'lucide-react';
import { type FormEvent, useCallback, useEffect, useMemo, useState } from 'react';
import { apiRequest, errorMessage } from '@/lib/api';
import type { Contact, ListResponse } from '@/lib/types';
import { ModalDialog } from './modal-dialog';
import { PhoneField } from './phone-field';
import { EmptyState, Notice, Spinner } from './ui';

export function ContactsPage({ session }: { session: Session }) {
  const [contacts, setContacts] = useState<Contact[]>([]);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState('');
  const [error, setError] = useState('');
  const [success, setSuccess] = useState('');
  const [contactKind, setContactKind] = useState<'person' | 'business'>('person');
  const [contactName, setContactName] = useState('');
  const [contactPhone, setContactPhone] = useState('');
  const [contactSearch, setContactSearch] = useState('');
  const [contactFilter, setContactFilter] = useState<'all' | Contact['kind']>('all');
  const [editingContact, setEditingContact] = useState<Contact | null>(null);
  const [editKind, setEditKind] = useState<'person' | 'business'>('person');
  const [editName, setEditName] = useState('');
  const [editPhone, setEditPhone] = useState('');
  const [contactPendingDelete, setContactPendingDelete] = useState<Contact | null>(null);

  const loadContacts = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      const result = await apiRequest<ListResponse<Contact>>(session, '/v1/contacts?limit=100');
      setContacts(result.items);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : 'Could not load contacts.');
    } finally {
      setLoading(false);
    }
  }, [session]);

  useEffect(() => {
    const timer = window.setTimeout(() => void loadContacts(), 0);
    return () => window.clearTimeout(timer);
  }, [loadContacts]);

  useEffect(() => {
    const refreshOnFocus = () => void loadContacts();
    window.addEventListener('focus', refreshOnFocus);
    return () => window.removeEventListener('focus', refreshOnFocus);
  }, [loadContacts]);

  async function run(label: string, action: () => Promise<void>) {
    setSaving(label);
    setError('');
    setSuccess('');
    try {
      await action();
      await loadContacts();
    } catch (reason) {
      setError(errorMessage(reason, 'The contact change could not be saved.'));
    } finally {
      setSaving('');
    }
  }

  function createContact(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    void run('contact', async () => {
      await apiRequest(session, '/v1/contacts', {
        method: 'POST',
        body: JSON.stringify({ kind: contactKind, display_name: contactName.trim(), phone_e164: contactPhone.trim() }),
      });
      setContactName('');
      setContactPhone('');
      setSuccess('Contact saved.');
    });
  }

  const filteredContacts = useMemo(() => {
    const needle = contactSearch.trim().toLowerCase();
    return contacts.filter((contact) => {
      if (contactFilter !== 'all' && contact.kind !== contactFilter) return false;
      if (!needle) return true;
      return `${contact.display_name} ${contact.phone_e164}`.toLowerCase().includes(needle);
    });
  }, [contacts, contactFilter, contactSearch]);

  const contactGroups = [
    {
      kind: 'person' as const,
      label: 'Personal',
      icon: UserRound,
      items: filteredContacts.filter((contact) => contact.kind === 'person'),
    },
    {
      kind: 'business' as const,
      label: 'Business',
      icon: Building2,
      items: filteredContacts.filter((contact) => contact.kind === 'business'),
    },
  ].filter((group) => group.items.length > 0);

  function startEditContact(contact: Contact) {
    setEditingContact(contact);
    setEditKind(contact.kind);
    setEditName(contact.display_name);
    setEditPhone(contact.phone_e164);
    setError('');
    setSuccess('');
  }

  function saveContact(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const contact = editingContact;
    if (!contact) return;
    void run(`contact-${contact.id}`, async () => {
      await apiRequest(session, `/v1/contacts/${contact.id}`, {
        method: 'PATCH',
        // The API replaces every column, so pass the untouched fields straight back through.
        body: JSON.stringify({
          kind: editKind,
          display_name: editName.trim(),
          phone_e164: editPhone.trim(),
          business_category: contact.business_category ?? '',
          description: contact.description ?? '',
          website: contact.website ?? '',
          timezone: contact.timezone ?? '',
          address_line1: contact.address_line1 ?? '',
          address_line2: contact.address_line2 ?? '',
          locality: contact.locality ?? '',
          region: contact.region ?? '',
          postal_code: contact.postal_code ?? '',
          country_code: contact.country_code ?? '',
          formatted_address: contact.formatted_address ?? '',
          latitude: contact.latitude ?? null,
          longitude: contact.longitude ?? null,
        }),
      });
      setEditingContact(null);
      setSuccess('Contact updated.');
    });
  }

  function requestRemoveContact(contact: Contact) {
    setError('');
    setSuccess('');
    setContactPendingDelete(contact);
  }

  function confirmRemoveContact() {
    const contact = contactPendingDelete;
    if (!contact) return;
    void run(`contact-${contact.id}`, async () => {
      await apiRequest(session, `/v1/contacts/${contact.id}`, { method: 'DELETE' });
      if (editingContact?.id === contact.id) setEditingContact(null);
      setContactPendingDelete(null);
      setSuccess('Contact removed.');
    });
  }

  return (
    <div className="page-shell narrow-page">
      <div className="page-heading">
        <div><span className="eyebrow">Address book</span><h1>Contacts</h1><p>Manage the people and businesses available for outbound calls.</p></div>
        <button className="button button-secondary" onClick={() => void loadContacts()} disabled={loading}><RefreshCw size={16} />Refresh</button>
      </div>

      {error ? <Notice tone="error" title="Contact change failed">{error}</Notice> : null}
      {success ? <Notice tone="success" title="Saved">{success}</Notice> : null}
      {loading ? <div className="page-loading"><Spinner label="Loading contacts" /></div> : (
        <section className="setup-panel">
          <form className="setup-form" onSubmit={createContact}>
            <div className="form-grid two contact-fields">
              <label><span>Name</span><input value={contactName} onChange={(event) => setContactName(event.target.value)} required /></label>
              <label><span>Type</span><select value={contactKind} onChange={(event) => setContactKind(event.target.value as 'person' | 'business')}><option value="person">Personal</option><option value="business">Business</option></select></label>
              <PhoneField label="Phone number" value={contactPhone} onChange={setContactPhone} required />
            </div>
            <button className="button button-primary" disabled={saving === 'contact'}>{saving === 'contact' ? <Spinner label="Saving" /> : <><Plus size={16} />Add contact</>}</button>
          </form>
          <div className="contact-tools">
            <label className="contact-search">
              <span className="sr-only">Search contacts</span>
              <Search size={17} aria-hidden="true" />
              <input type="search" value={contactSearch} onChange={(event) => setContactSearch(event.target.value)} placeholder="Search by name or phone" />
            </label>
            <div className="filter-row" aria-label="Filter contacts by type">
              {([
                ['all', 'All contacts'],
                ['person', 'Personal'],
                ['business', 'Business'],
              ] as const).map(([value, label]) => (
                <button type="button" key={value} className={contactFilter === value ? 'filter-chip active' : 'filter-chip'} onClick={() => setContactFilter(value)} aria-pressed={contactFilter === value}>{label}</button>
              ))}
            </div>
            <small className="contact-filter-count" aria-live="polite">{filteredContacts.length === contacts.length ? `${contacts.length} saved` : `${filteredContacts.length} of ${contacts.length} shown`}</small>
          </div>
          {contactGroups.length === 0 ? (
            <EmptyState icon={<Search size={22} />} title="No matching contacts" detail={contacts.length === 0 ? 'Add a contact to get started.' : 'Try another search or contact type.'} />
          ) : (
            <div className="contact-groups">
              {contactGroups.map((group) => {
                const GroupIcon = group.icon;
                return (
                  <details className="contact-group" key={group.kind} open>
                    <summary>
                      <span className={`contact-group-heading contact-${group.kind}`}><span className="row-symbol"><GroupIcon size={17} /></span><span><strong>{group.label}</strong><small>{group.items.length} {group.items.length === 1 ? 'contact' : 'contacts'}</small></span></span>
                      <ChevronDown size={18} aria-hidden="true" />
                    </summary>
                    <div className="setup-list">{group.items.map((contact) => editingContact?.id === contact.id ? (
                      <form className="setup-form" key={contact.id} onSubmit={saveContact}>
                        <div className="form-grid two contact-fields">
                          <label><span>Name</span><input value={editName} onChange={(event) => setEditName(event.target.value)} required /></label>
                          <label><span>Type</span><select value={editKind} onChange={(event) => setEditKind(event.target.value as 'person' | 'business')}><option value="person">Personal</option><option value="business">Business</option></select></label>
                          <PhoneField label="Phone number" value={editPhone} onChange={setEditPhone} required />
                        </div>
                        <div className="row-actions">
                          <button className="button button-primary" disabled={saving === `contact-${contact.id}`}>{saving === `contact-${contact.id}` ? <Spinner label="Saving" /> : <><Check size={16} />Save changes</>}</button>
                          <button type="button" className="button button-secondary" onClick={() => setEditingContact(null)}><X size={16} />Cancel</button>
                        </div>
                      </form>
                    ) : (
                      <div className="setup-row" key={contact.id}>
                        <span className={`row-symbol contact-${contact.kind}`}>{contact.kind === 'business' ? <Building2 size={16} /> : <UserRound size={16} />}</span>
                        <span><strong>{contact.display_name}</strong><small>{contact.phone_e164}</small></span>
                        <span className="row-actions">
                          <button className="icon-button subtle" onClick={() => startEditContact(contact)} aria-label={`Edit ${contact.display_name}`} title="Edit"><Pencil size={16} /></button>
                          <button className="icon-button subtle" onClick={() => requestRemoveContact(contact)} disabled={saving === `contact-${contact.id}`} aria-label={`Delete ${contact.display_name}`} title="Delete"><Trash2 size={16} /></button>
                        </span>
                      </div>
                    ))}</div>
                  </details>
                );
              })}
            </div>
          )}
        </section>
      )}
      <ModalDialog
        open={Boolean(contactPendingDelete)}
        title="Delete contact?"
        description={contactPendingDelete ? `Remove ${contactPendingDelete.display_name} from Contacts? Existing call history will not be changed.` : undefined}
        busy={Boolean(contactPendingDelete && saving === `contact-${contactPendingDelete.id}`)}
        onClose={() => setContactPendingDelete(null)}
      >
        {error && contactPendingDelete ? <Notice tone="error" title="Contact could not be deleted">{error}</Notice> : null}
        <div className="dialog-actions">
          <button type="button" className="button button-secondary" onClick={() => setContactPendingDelete(null)} disabled={Boolean(contactPendingDelete && saving === `contact-${contactPendingDelete.id}`)}>Cancel</button>
          <button type="button" className="button button-danger" onClick={confirmRemoveContact} disabled={Boolean(contactPendingDelete && saving === `contact-${contactPendingDelete.id}`)}>
            {contactPendingDelete && saving === `contact-${contactPendingDelete.id}` ? <Spinner label="Deleting contact" /> : <><Trash2 size={15} />Delete contact</>}
          </button>
        </div>
      </ModalDialog>
    </div>
  );
}
