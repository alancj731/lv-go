'use client';

import type { Session } from '@supabase/supabase-js';
import { Bot, Check, Pencil, Plus, RefreshCw, RotateCcw, Search, ShieldCheck, Trash2, X } from 'lucide-react';
import { type FormEvent, useCallback, useEffect, useMemo, useState } from 'react';
import { DEFAULT_AGENT_PROMPT, REUSABLE_PROMPT_PLACEHOLDER } from '@/lib/agent-prompts';
import { apiRequest, errorMessage } from '@/lib/api';
import type { Agent, AgentDetail, AgentVersion, ListResponse, Voice } from '@/lib/types';
import { VoicePreview } from './voice-preview';
import { DefaultToggle } from './default-toggle';
import { ModalDialog } from './modal-dialog';
import { EmptyState, Notice, Spinner } from './ui';

type Props = {
  session: Session;
  isAdmin: boolean;
  onOpenGlobalSettings: () => void;
};

export function AccountSetup({ session, isAdmin, onOpenGlobalSettings }: Props) {
  const [agents, setAgents] = useState<Agent[]>([]);
  const [voices, setVoices] = useState<Voice[]>([]);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState('');
  const [error, setError] = useState('');
  const [success, setSuccess] = useState('');

  const [agentName, setAgentName] = useState('');
  const [agentPrompt, setAgentPrompt] = useState(DEFAULT_AGENT_PROMPT);
  const [agentGreeting, setAgentGreeting] = useState('');
  const [agentVoice, setAgentVoice] = useState('');
  const [showCreateAgent, setShowCreateAgent] = useState(false);
  const [agentDefault, setAgentDefault] = useState(false);
  const [editAgentDefault, setEditAgentDefault] = useState(false);
  const [pendingDelete, setPendingDelete] = useState<Agent | null>(null);
  const [editingAgent, setEditingAgent] = useState<Agent | null>(null);
  const [editAgentVersion, setEditAgentVersion] = useState<AgentVersion | null>(null);
  const [editAgentName, setEditAgentName] = useState('');
  const [editAgentPrompt, setEditAgentPrompt] = useState('');
  const [editAgentGreeting, setEditAgentGreeting] = useState('');
  const [editAgentVoice, setEditAgentVoice] = useState('');
  const [voiceQuery, setVoiceQuery] = useState('');
  const [voiceSearch, setVoiceSearch] = useState('');
  const [voiceTag, setVoiceTag] = useState('');
  const [voiceLocale, setVoiceLocale] = useState('');

  const loadSetup = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      const [agentResult, voiceResult] = await Promise.all([
        apiRequest<ListResponse<Agent>>(session, '/v1/agents'),
        apiRequest<ListResponse<Voice>>(session, '/v1/voices?provider=elevenlabs'),
      ]);
      setAgents(agentResult.items);
      setVoices(voiceResult.items);
      setAgentVoice((current) => current || voiceResult.items[0]?.id || '');
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : 'Could not load Calling Templates.');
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

  async function run(label: string, action: () => Promise<void>) {
    if (saving) return;
    setSaving(label);
    setError('');
    setSuccess('');
    try {
      await action();
      await loadSetup();
    } catch (reason) {
      setError(errorMessage(reason, 'The setup change could not be saved.'));
    } finally {
      setSaving('');
    }
  }

  const voiceTags = useMemo(
    () => [...new Set(voices.flatMap((voice) => voice.style_tags ?? []))].sort(),
    [voices],
  );
  const voiceLocales = useMemo(
    () => [...new Set(voices.flatMap((voice) => voice.supported_locales ?? []))].sort(),
    [voices],
  );

  const filteredVoices = useMemo(() => {
    const needle = voiceSearch.trim().toLowerCase();
    return voices.filter((voice) => {
      // Never filter away the current selection, or the select would silently lose its value.
      if (voice.id === agentVoice) return true;
      if (voiceTag && !(voice.style_tags ?? []).includes(voiceTag)) return false;
      if (voiceLocale && !(voice.supported_locales ?? []).includes(voiceLocale)) return false;
      if (!needle) return true;
      const haystack = [voice.display_name, voice.description ?? '', ...(voice.style_tags ?? [])]
        .join(' ')
        .toLowerCase();
      return haystack.includes(needle);
    });
  }, [voices, voiceSearch, voiceTag, voiceLocale, agentVoice]);

  function applyVoiceSearch() {
    setVoiceSearch(voiceQuery);
  }

  function clearVoiceFilters() {
    setVoiceQuery('');
    setVoiceSearch('');
    setVoiceTag('');
    setVoiceLocale('');
  }

  function createAgent(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    void run('agent', async () => {
      await apiRequest(session, '/v1/agents', {
        method: 'POST',
        body: JSON.stringify({
          name: agentName.trim(),
          description: '',
          is_default: agentDefault || agents.length === 0,
          version: {
            system_prompt: agentPrompt.trim(),
            first_message: agentGreeting.trim(),
            language: 'en',
            max_call_seconds: 600,
            max_hold_seconds: 120,
            allow_voicemail: true,
            allow_transfer: false,
            allow_alternative_time: true,
            llm_provider: 'openrouter',
            llm_model: 'openai/gpt-4.1-mini',
            stt_provider: 'deepgram',
            stt_model: 'nova-3',
            tts_provider: 'elevenlabs',
            tts_model: 'eleven_flash_v2_5',
            default_voice_id: agentVoice,
            provider_config: {},
          },
        }),
      });
      setAgentName('');
      setAgentPrompt(DEFAULT_AGENT_PROMPT);
      setAgentGreeting('');
      setShowCreateAgent(false);
      setAgentDefault(false);
      setSuccess('Calling template created.');
    });
  }

  function startEditAgent(agent: Agent) {
    setError('');
    setSuccess('');
    // The list response carries no prompt or voice — those live on the active version, so fetch
    // the detail before opening the form rather than editing against blank fields.
    void run(`agent-load-${agent.id}`, async () => {
      const detail = await apiRequest<AgentDetail>(session, `/v1/agents/${agent.id}`);
      const active =
        detail.versions.find((version) => version.id === agent.active_version_id) ??
        detail.versions[0];
      if (!active) throw new Error('This template has no published version to edit.');
      setEditingAgent(detail.agent);
      setEditAgentDefault(detail.agent.is_default);
      setEditAgentVersion(active);
      setEditAgentName(agent.name);
      setEditAgentPrompt(active.system_prompt);
      setEditAgentGreeting(active.first_message ?? '');
      setEditAgentVoice(active.default_voice_id);
    });
  }

  function cancelEditAgent() {
    setEditingAgent(null);
    setEditAgentVersion(null);
  }

  function saveAgent(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const agent = editingAgent;
    const version = editAgentVersion;
    if (!agent || !version) return;
    void run(`agent-${agent.id}`, async () => {
      if (editAgentName.trim() !== agent.name) {
        const updated = await apiRequest<Agent>(session, `/v1/agents/${agent.id}`, {
          method: 'PATCH',
          body: JSON.stringify({ name: editAgentName.trim(), description: agent.description ?? '' }),
        });
        setEditingAgent(updated);
      }
      // Versions are immutable call-time snapshots, so changing the prompt, greeting, or voice
      // publishes a new version. Everything not on this form is carried over from the current one
      // so an edit never silently resets timeouts or model choices.
      let published: AgentVersion | null = null;
      if (editVersionChanged) {
        published = await apiRequest<AgentVersion>(session, `/v1/agents/${agent.id}/versions`, {
        method: 'POST',
        body: JSON.stringify({
          system_prompt: editAgentPrompt.trim(),
          first_message: editAgentGreeting.trim(),
          language: version.language,
          max_call_seconds: version.max_call_seconds,
          max_hold_seconds: version.max_hold_seconds,
          allow_voicemail: version.allow_voicemail,
          allow_transfer: version.allow_transfer,
          allow_alternative_time: version.allow_alternative_time,
          llm_provider: version.llm_provider,
          llm_model: version.llm_model,
          stt_provider: version.stt_provider,
          stt_model: version.stt_model,
          tts_provider: version.tts_provider,
          tts_model: version.tts_model,
          default_voice_id: editAgentVoice,
          provider_config: {},
        }),
        });
        setEditAgentVersion(published);
      }
      if (editAgentDefault && !agent.is_default) {
        try {
          await apiRequest(session, `/v1/agents/${agent.id}/default`, { method: 'PUT' });
        } catch (reason) {
          throw new Error(`Could not change the default template. Any saved template details have been kept. ${errorMessage(reason, 'Please try saving again.')}`);
        }
      }
      cancelEditAgent();
      // The server assigns the number, so report what it actually created.
      setSuccess(published ? `Template updated and published as version ${published.version_number}.` : 'Template settings saved.');
    });
  }

  function deleteAgent(agent: Agent) {
    setError('');
    setSuccess('');
    setPendingDelete(agent);
  }

  function closeDeleteDialog() {
    if (saving) return;
    setPendingDelete(null);
    setError('');
  }

  function confirmDeleteAgent() {
    const agent = pendingDelete;
    if (!agent || agent.is_default || agent.template_kind === 'restaurant_booking' || saving) return;
    void run(`agent-${agent.id}`, async () => {
      await apiRequest(session, `/v1/agents/${agent.id}`, { method: 'DELETE' });
      if (editingAgent?.id === agent.id) cancelEditAgent();
      setPendingDelete(null);
      setSuccess('Template deleted.');
    });
  }

  const sortedAgents = [...agents].sort((a, b) => Number(b.is_default) - Number(a.is_default));
  const editVersionChanged = Boolean(editAgentVersion && (
    editAgentPrompt.trim() !== editAgentVersion.system_prompt ||
    editAgentGreeting.trim() !== (editAgentVersion.first_message ?? '') ||
    editAgentVoice !== editAgentVersion.default_voice_id
  ));

  return (
    <div className="page-shell">
      <div className="page-heading">
        <div><span className="eyebrow">Handle Calls</span><h1>Calling Templates</h1><p>Manage reusable instructions and voices for outbound calls.</p></div>
        <button className="button button-secondary" onClick={() => void loadSetup()} disabled={loading}><RefreshCw size={16} />Refresh</button>
      </div>

      {error && !pendingDelete ? <Notice tone="error" title="Setup change failed">{error}</Notice> : null}
      {success ? <Notice tone="success" title="Saved">{success}</Notice> : null}
      {loading ? <div className="page-loading"><Spinner label="Loading Calling Templates" /></div> : (
        <div className="setup-grid agent-settings-grid">
          <section className="setup-panel">
            <div className="section-heading">
              <div><span className="section-icon"><Bot size={18} /></span><div><h2>Calling templates</h2><p>{agents.length} available</p></div></div>
              <div>
                {isAdmin ? <button className="button button-secondary button-small" onClick={onOpenGlobalSettings}><ShieldCheck size={15} />Global settings</button> : null}
                {!isAdmin ? (
                  <button
                    type="button"
                    className="icon-button subtle"
                    onClick={() => { setAgentDefault(false); setShowCreateAgent((open) => !open); }}
                    disabled={Boolean(saving)}
                    aria-expanded={showCreateAgent}
                    aria-label={showCreateAgent ? 'Cancel new template' : 'Create a template'}
                    title={showCreateAgent ? 'Cancel' : 'Create a template'}
                  >
                    {showCreateAgent ? <X size={18} /> : <Plus size={18} />}
                  </button>
                ) : null}
              </div>
            </div>
            {!isAdmin && showCreateAgent ? (
              <form className="setup-form" onSubmit={createAgent}>
                <div className="form-grid two">
                  <label><span>Template name</span><input value={agentName} onChange={(event) => setAgentName(event.target.value)} required /></label>
                  <label><span>Voice</span>
                    <span className="voice-row">
                      <select value={agentVoice} onChange={(event) => setAgentVoice(event.target.value)} required>
                        <option value="">Select voice</option>
                        {filteredVoices.map((voice) => <option key={voice.id} value={voice.id}>{voice.display_name}{voice.style_tags?.length ? ` — ${voice.style_tags.slice(0, 3).join(', ')}` : ''}</option>)}
                      </select>
                      <VoicePreview key={agentVoice} voice={voices.find((voice) => voice.id === agentVoice)} />
                    </span>
                  </label>
                </div>
                <div className="voice-filters" role="search">
                  {/* Enter would otherwise submit the agent form, so search is its own keydown. */}
                  <input
                    type="search"
                    value={voiceQuery}
                    onChange={(event) => setVoiceQuery(event.target.value)}
                    onKeyDown={(event) => { if (event.key === 'Enter') { event.preventDefault(); applyVoiceSearch(); } }}
                    placeholder="Search voices by name, description, or tag"
                    aria-label="Search voices"
                  />
                  <button type="button" className="button button-secondary" onClick={applyVoiceSearch}><Search size={15} />Search</button>
                  <select value={voiceTag} onChange={(event) => setVoiceTag(event.target.value)} aria-label="Filter voices by tag">
                    <option value="">All tags</option>
                    {voiceTags.map((tag) => <option key={tag} value={tag}>{tag}</option>)}
                  </select>
                  <select value={voiceLocale} onChange={(event) => setVoiceLocale(event.target.value)} aria-label="Filter voices by language">
                    <option value="">All languages</option>
                    {voiceLocales.map((locale) => <option key={locale} value={locale}>{locale}</option>)}
                  </select>
                  {voiceSearch || voiceTag || voiceLocale ? (
                    <button type="button" className="button button-secondary" onClick={clearVoiceFilters}><X size={15} />Clear</button>
                  ) : null}
                  <small aria-live="polite">{filteredVoices.length} of {voices.length} voices</small>
                </div>
                <div className="prompt-field">
                  <div className="field-heading">
                    <label htmlFor="new-agent-prompt">Reusable prompt (optional)</label>
                    <button type="button" className="button button-secondary button-small" onClick={() => setAgentPrompt(DEFAULT_AGENT_PROMPT)} disabled={!agentPrompt}><RotateCcw size={15} />Clear prompt</button>
                  </div>
                  <textarea id="new-agent-prompt" value={agentPrompt} onChange={(event) => setAgentPrompt(event.target.value)} placeholder={REUSABLE_PROMPT_PLACEHOLDER} rows={10} />
                  <small>Optional. Add only guidance that should apply to every call using this template; put call-specific facts in Call instructions.</small>
                </div>
                <label><span>Opening message</span><input value={agentGreeting} onChange={(event) => setAgentGreeting(event.target.value)} /></label>
                <DefaultToggle label="Make default calling template" checked={agentDefault || agents.length === 0} onChange={setAgentDefault} disabled={Boolean(saving) || agents.length === 0} help={agents.length === 0 ? 'Your first calling template is automatically the default.' : 'Use this template by default for new calls.'} />
                <button className="button button-primary" disabled={saving === 'agent' || voices.length === 0}>{saving === 'agent' ? <Spinner label="Saving" /> : <><Plus size={16} />Create template</>}</button>
              </form>
            ) : agents.length === 0 ? (
              <EmptyState
                icon={<Bot size={22} />}
                title="No calling template"
                detail={isAdmin ? 'No calling template is configured for this administrator account.' : 'Use the + button above to create your first template.'}
              />
            ) : null}
            <div className="setup-list">{sortedAgents.map((agent) => editingAgent?.id === agent.id ? (
              <form className="setup-form" key={agent.id} onSubmit={saveAgent}>
                <div className="form-grid two">
                  <label><span>Template name</span><input value={editAgentName} onChange={(event) => setEditAgentName(event.target.value)} required /></label>
                  <label><span>Voice</span>
                    <span className="voice-row">
                      <select value={editAgentVoice} onChange={(event) => setEditAgentVoice(event.target.value)} required>
                        {voices.map((voice) => <option key={voice.id} value={voice.id}>{voice.display_name}</option>)}
                      </select>
                      <VoicePreview key={editAgentVoice} voice={voices.find((voice) => voice.id === editAgentVoice)} />
                    </span>
                  </label>
                </div>
                <div className="prompt-field">
                  <div className="field-heading">
                    <label htmlFor="edit-agent-prompt">Reusable prompt (optional)</label>
                    <button type="button" className="button button-secondary button-small" onClick={() => setEditAgentPrompt(DEFAULT_AGENT_PROMPT)} disabled={!editAgentPrompt}><RotateCcw size={15} />Clear prompt</button>
                  </div>
                  <textarea id="edit-agent-prompt" value={editAgentPrompt} onChange={(event) => setEditAgentPrompt(event.target.value)} placeholder={REUSABLE_PROMPT_PLACEHOLDER} rows={10} />
                  <small>Optional. Add only guidance that should apply to every call using this template; put call-specific facts in Call instructions.</small>
                </div>
                <label><span>Opening message</span><input value={editAgentGreeting} onChange={(event) => setEditAgentGreeting(event.target.value)} /></label>
                <DefaultToggle label="Make default calling template" checked={editAgentDefault || agent.is_default} onChange={setEditAgentDefault} disabled={Boolean(saving) || agent.is_default} help={agent.is_default ? 'This is your default calling template. To change it, make another template the default.' : 'Use this template by default for new calls.'} />
                {editVersionChanged ? <Notice tone="info" title={`Saving publishes version ${(editAgentVersion?.version_number ?? 0) + 1}`}>
                  Versions are immutable, so edits publish a new one and make it active. Calls already in progress keep the version they started on.
                </Notice> : null}
                <div className="row-actions">
                  <button className="button button-primary" disabled={saving === `agent-${agent.id}`}>{saving === `agent-${agent.id}` ? <Spinner label="Saving" /> : <><Check size={16} />Save changes</>}</button>
                  <button type="button" className="button button-secondary" onClick={cancelEditAgent}><X size={16} />Cancel</button>
                </div>
              </form>
            ) : (
              <div className="setup-row" key={agent.id}>
                <span className="row-symbol"><Bot size={16} /></span>
                <span><strong>{agent.name}</strong><small>Version {agent.active_version_number ?? '—'}{agent.template_kind === 'restaurant_booking' ? <> · <b>Prebuilt</b></> : null}{agent.is_default ? <> · <b>Default</b></> : null}</small></span>
                <span className="row-actions">
                  <button className="icon-button subtle" onClick={() => startEditAgent(agent)} disabled={Boolean(saving)} aria-label={`Edit ${agent.name}`} title="Edit"><Pencil size={16} /></button>
                  {agent.template_kind !== 'restaurant_booking' ? <button className="icon-button subtle" onClick={() => deleteAgent(agent)} disabled={Boolean(saving)} aria-label={`Delete ${agent.name}`} title="Delete" aria-haspopup="dialog"><Trash2 size={16} /></button> : null}
                </span>
              </div>
            ))}</div>
          </section>
        </div>
      )}
      <ModalDialog open={Boolean(pendingDelete)} title={pendingDelete?.is_default ? 'Cannot delete default calling template' : 'Delete calling template?'} description={pendingDelete && !pendingDelete.is_default ? `Delete ${pendingDelete.name}? Existing call history will be kept.` : undefined} busy={Boolean(saving)} onClose={closeDeleteDialog}>
        {pendingDelete?.is_default ? <Notice tone="warning" title={`${pendingDelete.name} is your default calling template`}>{agents.length === 1 ? 'Add another calling template and make it the default before deleting this one.' : 'Make another calling template the default before deleting this one.'}</Notice> : null}
        {error && pendingDelete ? <Notice tone="error" title="Template could not be deleted">{error}</Notice> : null}
        <div className="dialog-actions">
          <button type="button" className="button button-secondary" onClick={closeDeleteDialog} disabled={Boolean(saving)}>{pendingDelete?.is_default ? 'Got it' : 'Cancel'}</button>
          {!pendingDelete?.is_default ? <button type="button" className="button button-danger" onClick={confirmDeleteAgent} disabled={Boolean(saving)}>{saving ? <Spinner label="Deleting template" /> : <><Trash2 size={16} />Delete template</>}</button> : null}
        </div>
      </ModalDialog>
    </div>
  );
}
