'use client';

import type { Session } from '@supabase/supabase-js';
import { Bot, Building2, CalendarClock, CheckCircle2, ContactRound, Mic, Phone, Plus, Send, Sparkles, Trash2, UserRound, UserRoundPlus, Utensils, WalletCards } from 'lucide-react';
import { type FormEvent, type KeyboardEvent, type PointerEvent, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { apiRequest, errorMessage } from '@/lib/api';
import { buildRestaurantBookingInstructions, type RestaurantBookingDraft, validateRestaurantBookingDraft } from '@/lib/calling-templates';
import { formatMoney } from '@/lib/format';
import type { Agent, CallerProfile, Contact, CreditAccount, ListResponse, PhoneNumber } from '@/lib/types';
import { useSpeechDictation } from '@/lib/use-speech-dictation';
import { ModalDialog } from './modal-dialog';
import { PhoneField } from './phone-field';
import { Notice, Spinner } from './ui';

type DestinationMode = 'contact' | 'number';
type TimingMode = 'now' | 'later';

function localDateTimeValue(date: Date): string {
  const pad = (value: number) => value.toString().padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

export function CallComposer({ session, onCreated, onAgents, onCallerSetup }: { session: Session; onCreated: () => void; onAgents: () => void; onCallerSetup: () => void }) {
  const [agents, setAgents] = useState<Agent[]>([]);
  const [profiles, setProfiles] = useState<CallerProfile[]>([]);
  const [phoneNumbers, setPhoneNumbers] = useState<PhoneNumber[]>([]);
  const [contacts, setContacts] = useState<Contact[]>([]);
  const [credit, setCredit] = useState<CreditAccount | null>(null);
  const [agentId, setAgentId] = useState('');
  const [profileId, setProfileId] = useState('');
  const [destinationMode, setDestinationMode] = useState<DestinationMode>('contact');
  const [contactId, setContactId] = useState('');
  const [directNumber, setDirectNumber] = useState('');
  const [contactName, setContactName] = useState('');
  const [savingContact, setSavingContact] = useState(false);
  const [contactSuccess, setContactSuccess] = useState('');
  const [contactDialogOpen, setContactDialogOpen] = useState(false);
  const [pendingContactKind, setPendingContactKind] = useState<Contact['kind']>('person');
  const [instructions, setInstructions] = useState('');
  const [restaurantDialogOpen, setRestaurantDialogOpen] = useState(false);
  const [restaurantError, setRestaurantError] = useState('');
  const [replaceInstructions, setReplaceInstructions] = useState(false);
  const [restaurantDraftKey, setRestaurantDraftKey] = useState('');
  const [restaurantDraft, setRestaurantDraft] = useState<RestaurantBookingDraft>({
    destinationName: '', partySize: '2', reservationName: '', preferredTimes: [''],
  });
  const [timing, setTiming] = useState<TimingMode>('now');
  const [scheduledFor, setScheduledFor] = useState('');
  const [loading, setLoading] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState('');
  const [contactError, setContactError] = useState('');
  const [minimumSchedule, setMinimumSchedule] = useState('');
  const [cooldown, setCooldown] = useState(false);
  // Identifies the call *intent*, not the attempt. Held across retries so that a submit which
  // succeeded server-side but whose response was lost replays instead of placing a second real
  // call, and rotated whenever the payload changes so an edited retry is not rejected as an
  // idempotency conflict.
  const idempotencyKey = useRef('');
  const cooldownTimer = useRef<number | undefined>(undefined);
  const instructionsRef = useRef<HTMLTextAreaElement>(null);
  const dictation = useSpeechDictation({
    language: 'en-US',
    textareaRef: instructionsRef,
    value: instructions,
    onChange: setInstructions,
  });

  const loadSetup = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      const [agentResult, profileResult, phoneResult, contactResult, creditResult] = await Promise.all([
        apiRequest<ListResponse<Agent>>(session, '/v1/agents'),
        apiRequest<ListResponse<CallerProfile>>(session, '/v1/caller-profiles'),
        apiRequest<ListResponse<PhoneNumber>>(session, '/v1/phone-numbers'),
        apiRequest<ListResponse<Contact>>(session, '/v1/contacts?limit=100&sort=recent'),
        apiRequest<CreditAccount>(session, '/v1/billing/credits'),
      ]);
      setAgents(agentResult.items);
      setProfiles(profileResult.items);
      setPhoneNumbers(phoneResult.items);
      setContacts(contactResult.items);
      setCredit(creditResult);
      setAgentId((current) => agentResult.items.some((agent) => agent.id === current) ? current : agentResult.items.find((agent) => agent.is_default)?.id || agentResult.items[0]?.id || '');
      setProfileId((current) => current || profileResult.items.find((item) => item.is_default)?.id || profileResult.items[0]?.id || '');
      setContactId((current) => current || contactResult.items.find((item) => !item.do_not_call_at)?.id || '');
      // Saved contacts are the default, but the toggle is disabled without any, which would
      // strand a new user on an empty required select. Only ever force the fallback direction,
      // so refocusing the tab never overrides a choice the user made.
      if (contactResult.items.length === 0) {
        setDestinationMode('number');
      }
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : 'Could not load call setup.');
    } finally {
      setLoading(false);
    }
  }, [session]);

  useEffect(() => {
    const timer = window.setTimeout(() => void loadSetup(), 0);
    return () => window.clearTimeout(timer);
  }, [loadSetup]);

  useEffect(() => {
    const refreshOnFocus = () => void loadSetup();
    window.addEventListener('focus', refreshOnFocus);
    return () => window.removeEventListener('focus', refreshOnFocus);
  }, [loadSetup]);

  // Any change to what would be sent starts a new intent, so the next submit must not reuse the
  // previous key against a different request fingerprint.
  useEffect(() => {
    idempotencyKey.current = '';
  }, [agentId, profileId, destinationMode, contactId, directNumber, contactName, instructions, timing, scheduledFor]);

  useEffect(() => () => window.clearTimeout(cooldownTimer.current), []);

  useEffect(() => {
    const refreshMinimumSchedule = () => {
      setMinimumSchedule(localDateTimeValue(new Date(Date.now() + 2 * 60_000)));
    };
    const initialRefresh = window.setTimeout(refreshMinimumSchedule, 0);
    const refreshInterval = window.setInterval(refreshMinimumSchedule, 60_000);
    return () => {
      window.clearTimeout(initialRefresh);
      window.clearInterval(refreshInterval);
    };
  }, []);

  const activePhoneNumbers = useMemo(
    () => phoneNumbers.filter((number) => number.status === 'active'),
    [phoneNumbers],
  );
  const lineStatus = activePhoneNumbers.length > 0
    ? 'Active'
    : phoneNumbers[0]?.status ?? 'Unavailable';

  const selectedAgent = agents.find((agent) => agent.id === agentId);
  const selectedProfile = profiles.find((profile) => profile.id === profileId);
  const selectedContact = destinationMode === 'contact'
    ? contacts.find((contact) => contact.id === contactId)
    : undefined;

  const missing = useMemo(() => [
    agents.length === 0 ? 'An active calling template' : '',
    profiles.length === 0 ? 'A caller profile' : '',
    activePhoneNumbers.length === 0 ? 'An active platform outbound phone number' : '',
  ].filter(Boolean), [activePhoneNumbers.length, agents.length, profiles.length]);

  function openRestaurantDialog(templateID = agentId) {
    const destinationName = selectedContact?.display_name || contactName.trim() || 'the restaurant';
    const draftKey = `${templateID}:${selectedContact?.id || directNumber}:${profileId}`;
    if (restaurantDraftKey !== draftKey) {
      setRestaurantDraft({
        destinationName,
        partySize: '2',
        reservationName: selectedProfile?.display_name || '',
        preferredTimes: [''],
      });
      setRestaurantDraftKey(draftKey);
    }
    setRestaurantError('');
    setReplaceInstructions(false);
    setRestaurantDialogOpen(true);
  }

  function closeRestaurantDialog() {
    setRestaurantDialogOpen(false);
    setRestaurantError('');
    setReplaceInstructions(false);
  }

  function updateRestaurantDraft(change: Partial<RestaurantBookingDraft>) {
    setRestaurantDraft((current) => ({ ...current, ...change }));
    setRestaurantError('');
    setReplaceInstructions(false);
  }

  function generateRestaurantInstructions(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const validationError = validateRestaurantBookingDraft(restaurantDraft);
    if (validationError) {
      setRestaurantError(validationError);
      return;
    }
    if (instructions.trim() && !replaceInstructions) {
      setReplaceInstructions(true);
      return;
    }
    setInstructions(buildRestaurantBookingInstructions(restaurantDraft));
    closeRestaurantDialog();
  }

  function selectAgent(nextAgentID: string) {
    setAgentId(nextAgentID);
    if (agents.find((agent) => agent.id === nextAgentID)?.template_kind === 'restaurant_booking') {
      openRestaurantDialog(nextAgentID);
    }
  }

  function openSaveContactDialog() {
    if (!directNumber || !contactName.trim()) return;
    setContactError('');
    setContactSuccess('');
    setPendingContactKind('person');
    setContactDialogOpen(true);
  }

  function closeSaveContactDialog() {
    if (savingContact) return;
    setContactDialogOpen(false);
    setContactError('');
  }

  async function saveDirectContact(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!directNumber || !contactName.trim() || savingContact) return;
    setSavingContact(true);
    setContactError('');
    setContactSuccess('');
    try {
      const existing = contacts.find((contact) => contact.phone_e164 === directNumber);
      const contact = existing ?? await apiRequest<Contact>(session, '/v1/contacts', {
        method: 'POST',
        body: JSON.stringify({
          kind: pendingContactKind,
          display_name: contactName.trim(),
          phone_e164: directNumber,
        }),
      });
      if (!existing) setContacts((current) => [...current, contact]);
      setContactId(contact.id);
      setDestinationMode('contact');
      setDirectNumber('');
      setContactName('');
      setContactDialogOpen(false);
      setContactSuccess(existing
        ? `${contact.display_name} is already in Contacts and has been selected.`
        : `${contact.display_name} was saved to Contacts and selected.`);
    } catch (reason) {
      setContactError(errorMessage(reason, 'Could not save the contact.'));
    } finally {
      setSavingContact(false);
    }
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (missing.length > 0) return;
    if (cooldown) return;
    if (dictation.isBusy) return;
    setSubmitting(true);
    setError('');
    try {
      const finalContactId = destinationMode === 'contact' ? contactId : '';
      const call = {
        agent_id: agentId,
        caller_profile_id: profileId,
        contact_id: finalContactId,
        to_phone_e164: finalContactId ? '' : directNumber.trim(),
        instructions: instructions.trim(),
        // Share the caller's callback number with the agent only when the selected profile
        // actually has one, so it can give it out if the destination asks.
        caller_context_fields: [
          'preferred_name',
          'business_name',
          ...(selectedProfile?.callback_phone_e164?.trim() ? ['callback_phone'] : []),
        ],
      };
      const path = timing === 'now' ? '/v1/calls' : '/v1/schedules';
      const body = timing === 'now'
        ? call
        : {
            scheduled_for: new Date(scheduledFor).toISOString(),
            timezone: Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC',
            call,
          };
      if (!idempotencyKey.current) {
        idempotencyKey.current = crypto.randomUUID();
      }
      await apiRequest(session, path, {
        method: 'POST',
        headers: { 'Idempotency-Key': idempotencyKey.current },
        body: JSON.stringify(body),
      });
      idempotencyKey.current = '';
      onCreated();
    } catch (reason) {
      setError(errorMessage(reason, 'Could not create the call.'));
    } finally {
      setSubmitting(false);
      setCooldown(true);
      window.clearTimeout(cooldownTimer.current);
      cooldownTimer.current = window.setTimeout(() => setCooldown(false), 3_000);
    }
  }

  function startDictation(event: PointerEvent<HTMLButtonElement>) {
    if (event.button !== 0) return;
    event.currentTarget.setPointerCapture(event.pointerId);
    void dictation.begin();
  }

  function stopDictation(event: PointerEvent<HTMLButtonElement>) {
    if (event.currentTarget.hasPointerCapture(event.pointerId)) {
      event.currentTarget.releasePointerCapture(event.pointerId);
    }
    dictation.end();
  }

  function startDictationFromKeyboard(event: KeyboardEvent<HTMLButtonElement>) {
    if ((event.key !== ' ' && event.key !== 'Enter') || event.repeat) return;
    event.preventDefault();
    void dictation.begin();
  }

  function stopDictationFromKeyboard(event: KeyboardEvent<HTMLButtonElement>) {
    if (event.key !== ' ' && event.key !== 'Enter') return;
    event.preventDefault();
    dictation.end();
  }

  return (
    <div className="page-shell narrow-page">
      <div className="page-heading call-page-heading">
        <div><span className="eyebrow">Outbound workspace</span><h1>Place a call</h1><p>Choose the recipient, timing, and objective. The call continues in the cloud.</p></div>
        <div className="page-heading-meta">
          {!loading ? (
            <div className="line-display" aria-label={`Outbound line status: ${lineStatus}`}><Phone size={18} /><strong className={activePhoneNumbers.length > 0 ? 'status-badge line-active' : 'status-badge'}><i />{lineStatus}</strong></div>
          ) : null}
          {credit ? <div className="credit-display"><WalletCards size={18} /><span><small>Credit</small><strong>{formatMoney(credit.balance_cents - credit.reserved_cents, credit.currency)}</strong></span></div> : null}
        </div>
      </div>

      {error ? <Notice tone="error" title="Call could not be prepared">{error}</Notice> : null}
      {contactSuccess ? <Notice tone="success" title="Contact saved">{contactSuccess}</Notice> : null}
      {loading ? <div className="page-loading"><Spinner label="Loading call setup" /></div> : (
        <form className="call-form" onSubmit={submit}>
          {missing.length > 0 ? (
            <Notice tone="warning" title="Setup required before calling">
              <span>{missing.join(', ')}.</span>
              <button type="button" className="button button-secondary notice-action" onClick={onAgents}><Bot size={15} />Open Calling Templates</button>
              {profiles.length === 0 ? <button type="button" className="button button-secondary notice-action" onClick={onCallerSetup}><UserRound size={15} />Open Caller Profiles</button> : null}
            </Notice>
          ) : null}

          <section className="form-section" aria-labelledby="recipient-title">
            <div className="step-heading"><span>1</span><div><h2 id="recipient-title">Who should we call?</h2><p>Select a saved contact or enter a number in E.164 format.</p></div></div>
            <div className="segmented compact" aria-label="Recipient type">
              <button type="button" className={destinationMode === 'contact' ? 'active' : ''} onClick={() => setDestinationMode('contact')} disabled={contacts.length === 0}><ContactRound size={16} />Call by Contact</button>
              <button type="button" className={destinationMode === 'number' ? 'active' : ''} onClick={() => setDestinationMode('number')}><Phone size={16} />Call by Number</button>
            </div>
            {destinationMode === 'contact' ? (
              <label><span>Contact</span><select value={contactId} onChange={(event) => setContactId(event.target.value)} required><option value="">Choose a contact</option>{contacts.map((contact) => <option key={contact.id} value={contact.id} disabled={Boolean(contact.do_not_call_at)}>{contact.display_name} · {contact.phone_e164}{contact.do_not_call_at ? ' · Do not call' : ''}</option>)}</select></label>
            ) : (
              <div className="form-grid two">
                <PhoneField label="Phone number" value={directNumber} onChange={setDirectNumber} required />
                <label><span>Name (*)</span><input value={contactName} onChange={(event) => setContactName(event.target.value)} placeholder="John Doe" /></label>
                <div className="direct-contact-action">
                  <button type="button" className="button button-secondary" onClick={openSaveContactDialog} disabled={!directNumber || !contactName.trim() || savingContact || submitting}>
                    <UserRoundPlus size={15} />Save as a contact
                  </button>
                </div>
              </div>
            )}
          </section>

          <section className="form-section" aria-labelledby="objective-title">
            <div className="step-heading"><span>2</span><div><h2 id="objective-title">What should the call accomplish?</h2><p>Give the agent specific facts, constraints, and the desired outcome.</p></div></div>
            <div className="prompt-field call-instruction-field">
              <div className="field-heading">
                <label htmlFor="call-instructions">Call instructions</label>
                {selectedAgent?.template_kind === 'restaurant_booking' ? (
                  <button type="button" className="button button-secondary button-small" onClick={() => openRestaurantDialog()}><Utensils size={15} />Configure Restaurant Booking</button>
                ) : null}
              </div>
              <textarea ref={instructionsRef} id="call-instructions" value={instructions} onChange={(event) => setInstructions(event.target.value)} rows={7} required placeholder="Call to confirm tomorrow's 2:30 PM appointment. If that time no longer works, ask for an alternative weekday afternoon." aria-describedby="call-instructions-help dictation-status" />
              <div className="dictation-controls">
                <button
                  type="button"
                  className={`button button-secondary dictation-button${dictation.isListening ? ' active' : ''}`}
                  disabled={dictation.supported !== true || submitting}
                  aria-pressed={dictation.isListening}
                  aria-describedby="dictation-status"
                  aria-label={dictation.isListening ? 'Listening for call instructions; release to stop' : 'Hold to dictate call instructions'}
                  onPointerDown={startDictation}
                  onPointerUp={stopDictation}
                  onPointerCancel={stopDictation}
                  onLostPointerCapture={dictation.end}
                  onKeyDown={startDictationFromKeyboard}
                  onKeyUp={stopDictationFromKeyboard}
                  onClick={(event) => event.preventDefault()}
                ><Mic size={16} aria-hidden="true" />{dictation.status === 'requesting-permission' ? 'Requesting access…' : dictation.status === 'starting' ? 'Starting…' : dictation.status === 'listening' ? 'Listening…' : dictation.status === 'stopping' ? 'Finishing…' : 'Hold to speak'}</button>
              </div>
              <small id="call-instructions-help">Avoid including secrets or information the recipient does not need.</small>
              <small id="dictation-status" className={`dictation-status ${dictation.messageTone}`} role={dictation.messageTone === 'error' ? 'alert' : 'status'}>{dictation.message}</small>
            </div>
            <div className="form-grid three">
              <label><span>Calling template</span><select value={agentId} onChange={(event) => selectAgent(event.target.value)} required><option value="">Select template</option>{agents.map((agent) => <option key={agent.id} value={agent.id}>{agent.name}</option>)}</select></label>
              <label><span>Caller identity</span><select value={profileId} onChange={(event) => setProfileId(event.target.value)} required><option value="">Select profile</option>{profiles.map((profile) => <option key={profile.id} value={profile.id}>{profile.display_name}</option>)}</select></label>
            </div>
          </section>

          <section className="form-section" aria-labelledby="timing-title">
            <div className="step-heading"><span>3</span><div><h2 id="timing-title">When should it run?</h2><p>Immediate calls are queued as soon as you confirm.</p></div></div>
            <div className="timing-options">
              <label className={timing === 'now' ? 'timing-option selected' : 'timing-option'}><input type="radio" name="timing" checked={timing === 'now'} onChange={() => setTiming('now')} /><span className="timing-icon"><Send size={18} /></span><span><strong>Call now</strong><small>Send to the dispatcher immediately</small></span><CheckCircle2 size={18} className="selected-check" /></label>
              <label className={timing === 'later' ? 'timing-option selected' : 'timing-option'}><input type="radio" name="timing" checked={timing === 'later'} onChange={() => setTiming('later')} /><span className="timing-icon"><CalendarClock size={18} /></span><span><strong>Schedule</strong><small>Choose a local date and time</small></span><CheckCircle2 size={18} className="selected-check" /></label>
            </div>
            {timing === 'later' ? <label className="schedule-field"><span>Local start time</span><input type="datetime-local" value={scheduledFor} min={minimumSchedule || undefined} onChange={(event) => setScheduledFor(event.target.value)} required /><small>Saved with timezone {Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'}.</small></label> : null}
          </section>

          <div className="call-submit-bar">
            <div><Sparkles size={18} /><span><strong>{timing === 'now' ? 'Ready to queue' : 'Ready to schedule'}</strong><small>Review the recipient and instructions before confirming.</small></span></div>
            <button className="button button-primary" disabled={submitting || cooldown || dictation.isBusy || missing.length > 0}>{submitting ? <Spinner label="Submitting" /> : <><Phone size={16} />{cooldown ? 'Just a moment…' : timing === 'now' ? 'Start call' : 'Schedule call'}</>}</button>
          </div>
        </form>
      )}
      <ModalDialog
        open={restaurantDialogOpen}
        title="Configure Restaurant Booking"
        description="Add the reservation details and ranked times. The generated instructions remain editable."
        onClose={closeRestaurantDialog}
      >
        <form className="form-stack" onSubmit={generateRestaurantInstructions}>
          {restaurantError ? <Notice tone="error" title="Check the booking details">{restaurantError}</Notice> : null}
          {replaceInstructions ? <Notice tone="warning" title="Replace current instructions?">Generating from this template will replace the instructions already in the call. Select Replace instructions to continue.</Notice> : null}
          <label><span>Restaurant</span><input value={restaurantDraft.destinationName} onChange={(event) => updateRestaurantDraft({ destinationName: event.target.value })} required /></label>
          <div className="form-grid two">
            <label><span>Number of people</span><input type="number" min="1" step="1" value={restaurantDraft.partySize} onChange={(event) => updateRestaurantDraft({ partySize: event.target.value })} required /></label>
            <label><span>Reservation name</span><input value={restaurantDraft.reservationName} onChange={(event) => updateRestaurantDraft({ reservationName: event.target.value })} required /></label>
          </div>
          <fieldset className="restaurant-times">
            <legend>Preferred times, in priority order</legend>
            <small>Add one to three choices, in the restaurant&apos;s local clock time. The agent will choose the highest available option.</small>
            {restaurantDraft.preferredTimes.map((time, index) => (
              <div className="restaurant-time-row" key={index}>
                <span>{index + 1}</span>
                <input type="datetime-local" value={time} aria-label={`Preferred time ${index + 1}`} onChange={(event) => updateRestaurantDraft({ preferredTimes: restaurantDraft.preferredTimes.map((value, slot) => slot === index ? event.target.value : value) })} required />
                {restaurantDraft.preferredTimes.length > 1 ? <button type="button" className="icon-button subtle" aria-label={`Remove preferred time ${index + 1}`} onClick={() => updateRestaurantDraft({ preferredTimes: restaurantDraft.preferredTimes.filter((_, slot) => slot !== index) })}><Trash2 size={16} /></button> : null}
              </div>
            ))}
            {restaurantDraft.preferredTimes.length < 3 ? <button type="button" className="button button-secondary button-small" onClick={() => updateRestaurantDraft({ preferredTimes: [...restaurantDraft.preferredTimes, ''] })}><Plus size={15} />Add another time</button> : null}
          </fieldset>
          <div className="dialog-actions">
            <button type="button" className="button button-secondary" onClick={closeRestaurantDialog}>Cancel</button>
            <button className="button button-primary"><Utensils size={15} />{replaceInstructions ? 'Replace instructions' : 'Generate instructions'}</button>
          </div>
        </form>
      </ModalDialog>
      <ModalDialog
        open={contactDialogOpen}
        title="Choose contact type"
        description={`How should ${contactName.trim() || 'this contact'} be organized in Contacts?`}
        busy={savingContact}
        onClose={closeSaveContactDialog}
      >
        <form className="form-stack" onSubmit={(event) => void saveDirectContact(event)}>
          {contactError ? <Notice tone="error" title="Contact could not be saved">{contactError}</Notice> : null}
          <fieldset className="dialog-choice-grid">
            <legend className="sr-only">Contact type</legend>
            <label className="dialog-choice">
              <input type="radio" name="contact-kind" value="person" checked={pendingContactKind === 'person'} onChange={() => setPendingContactKind('person')} />
              <span className="dialog-choice-icon"><UserRound size={18} /></span>
              <span><strong>Personal</strong><small>An individual contact</small></span>
            </label>
            <label className="dialog-choice">
              <input type="radio" name="contact-kind" value="business" checked={pendingContactKind === 'business'} onChange={() => setPendingContactKind('business')} />
              <span className="dialog-choice-icon"><Building2 size={18} /></span>
              <span><strong>Business</strong><small>A company or organization</small></span>
            </label>
          </fieldset>
          <div className="dialog-actions">
            <button type="button" className="button button-secondary" onClick={closeSaveContactDialog} disabled={savingContact}>Cancel</button>
            <button className="button button-primary" disabled={savingContact}>{savingContact ? <Spinner label="Saving contact" /> : <><UserRoundPlus size={15} />Save contact</>}</button>
          </div>
        </form>
      </ModalDialog>
    </div>
  );
}
