'use client';

import type { Session } from '@supabase/supabase-js';
import { BadgeCheck, CheckCircle2, CircleX, Clock3, Link2, LoaderCircle, RefreshCw, Save, SlidersHorizontal } from 'lucide-react';
import { type FormEvent, type KeyboardEvent, useCallback, useEffect, useId, useRef, useState } from 'react';
import { apiRequest, errorMessage } from '@/lib/api';
import type { ModelSearchResults, ModelSuggestion, ModelVerification, PlatformSettings } from '@/lib/types';
import { Notice, Spinner } from './ui';

const ttlChoices: { label: string; seconds: number }[] = [
  { label: '15 minutes', seconds: 900 },
  { label: '1 hour', seconds: 3600 },
  { label: '1 day', seconds: 86_400 },
  { label: '7 days', seconds: 604_800 },
  { label: '30 days', seconds: 2_592_000 },
  { label: '90 days', seconds: 7_776_000 },
];

// Curated Deepgram (STT) and ElevenLabs (TTS) models. The API still accepts any valid model
// name, so a value set out of band is shown as an extra option rather than being dropped.
const sttModelChoices: { label: string; value: string }[] = [
  { label: 'Nova-3 — latest, recommended', value: 'nova-3' },
  { label: 'Nova-2 Phone call — tuned for telephony', value: 'nova-2-phonecall' },
  { label: 'Nova-2 Conversational AI', value: 'nova-2-conversationalai' },
  { label: 'Nova-2 — general', value: 'nova-2' },
];

const ttsModelChoices: { label: string; value: string }[] = [
  { label: 'Flash v2.5 — lowest latency, recommended', value: 'eleven_flash_v2_5' },
  { label: 'Turbo v2.5 — low latency, higher quality', value: 'eleven_turbo_v2_5' },
  { label: 'Multilingual v2 — highest quality', value: 'eleven_multilingual_v2' },
  { label: 'Flash v2 — English only', value: 'eleven_flash_v2' },
];

type Saving = '' | 'calls' | 'recordings';
type VerificationState = {
  status: 'idle' | 'checking' | 'valid' | 'invalid' | 'error';
  message: string;
};
type ModelSetting = 'voice' | 'analyze';

const idleVerification: VerificationState = { status: 'idle', message: '' };
const idleVerifications = (): Record<ModelSetting, VerificationState> => ({
  voice: idleVerification,
  analyze: idleVerification,
});

function modelInputValue(modelID: string) {
  const normalized = modelID.trim().toLowerCase();
  return normalized.startsWith('openai/') ? normalized.slice('openai/'.length) : normalized;
}

function canonicalModelID(value: string) {
  const normalized = value.trim().toLowerCase();
  return normalized !== '' && !normalized.includes('/') ? `openai/${normalized}` : normalized;
}

function ModelField({
  id,
  label,
  value,
  verification,
  disabled,
  session,
  onChange,
  onSelect,
  onVerify,
}: {
  id: string;
  label: string;
  value: string;
  verification: VerificationState;
  disabled: boolean;
  session: Session;
  onChange: (value: string) => void;
  onSelect: (model: ModelSuggestion) => void;
  onVerify: () => void;
}) {
  const statusID = `${id}-status`;
  const listboxID = `${useId()}-models`;
  const [focused, setFocused] = useState(false);
  const [suggestions, setSuggestions] = useState<ModelSuggestion[]>([]);
  const [searchStatus, setSearchStatus] = useState<'idle' | 'searching' | 'error'>('idle');
  const [open, setOpen] = useState(false);
  const [activeIndex, setActiveIndex] = useState(-1);
  const searchSequence = useRef(0);

  useEffect(() => {
    const query = value.trim();
    if (!focused || query.length < 2) return;
    const sequence = ++searchSequence.current;
    const controller = new AbortController();
    const timer = window.setTimeout(() => {
      setSearchStatus('searching');
      setSuggestions([]);
      setOpen(true);
      void apiRequest<ModelSearchResults>(session, `/v1/admin/settings/models?q=${encodeURIComponent(query)}`, {
        signal: controller.signal,
      }).then((result) => {
        if (searchSequence.current !== sequence) return;
        setSuggestions(result.models);
        setSearchStatus('idle');
        setActiveIndex(-1);
      }).catch(() => {
        if (controller.signal.aborted || searchSequence.current !== sequence) return;
        setSuggestions([]);
        setSearchStatus('error');
        setActiveIndex(-1);
      });
    }, 250);
    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [focused, session, value]);

  function changeValue(nextValue: string) {
    onChange(nextValue);
    setFocused(true);
    setActiveIndex(-1);
    if (nextValue.trim().length >= 2) {
      setSuggestions([]);
      setSearchStatus('searching');
      setOpen(true);
    } else {
      searchSequence.current += 1;
      setSuggestions([]);
      setSearchStatus('idle');
      setOpen(false);
    }
  }

  function choose(model: ModelSuggestion) {
    searchSequence.current += 1;
    setFocused(false);
    setOpen(false);
    setSuggestions([]);
    setSearchStatus('idle');
    setActiveIndex(-1);
    onSelect(model);
  }

  function handleKeyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (event.key === 'Escape') {
      setOpen(false);
      setActiveIndex(-1);
      return;
    }
    if (event.key === 'ArrowDown' && suggestions.length > 0) {
      event.preventDefault();
      setOpen(true);
      setActiveIndex((current) => Math.min(current + 1, suggestions.length - 1));
      return;
    }
    if (event.key === 'ArrowUp' && suggestions.length > 0) {
      event.preventDefault();
      setOpen(true);
      setActiveIndex((current) => current <= 0 ? suggestions.length - 1 : current - 1);
      return;
    }
    if (event.key === 'Enter' && open && activeIndex >= 0) {
      event.preventDefault();
      choose(suggestions[activeIndex]);
    }
  }

  return (
    <div className="model-field">
      <label htmlFor={id}><span>{label}</span></label>
      <div className="model-input-row">
        <div className="model-combobox">
          <input id={id} type="text" role="combobox" value={value} onChange={(event) => changeValue(event.target.value)} onFocus={() => { setFocused(true); if (value.trim().length >= 2) { setSearchStatus('searching'); setOpen(true); } }} onBlur={() => { setFocused(false); setOpen(false); setActiveIndex(-1); }} onKeyDown={handleKeyDown} placeholder="Search models, for example gpt-4.1-mini" pattern="(?:[a-z0-9][a-z0-9._~-]*/)?[a-z0-9][a-z0-9._~:-]*" maxLength={200} autoComplete="off" disabled={disabled} aria-autocomplete="list" aria-expanded={open} aria-controls={listboxID} aria-activedescendant={activeIndex >= 0 ? `${listboxID}-${activeIndex}` : undefined} aria-describedby={verification.message ? statusID : undefined} required />
          {open ? (
            <div id={listboxID} className="model-suggestions" role="listbox" aria-label={`${label} suggestions`}>
              {searchStatus === 'searching' ? <div className="model-suggestion-state"><LoaderCircle size={15} className="spin" aria-hidden="true" />Searching OpenRouter…</div> : null}
              {searchStatus === 'error' ? <div className="model-suggestion-state model-suggestion-error">Could not search OpenRouter.</div> : null}
              {searchStatus === 'idle' && suggestions.length === 0 ? <div className="model-suggestion-state">No matching models.</div> : null}
              {searchStatus === 'idle' ? suggestions.map((model, index) => (
                <button key={model.id} id={`${listboxID}-${index}`} type="button" role="option" aria-selected={activeIndex === index} className={activeIndex === index ? 'model-suggestion active' : 'model-suggestion'} onMouseDown={(event) => event.preventDefault()} onMouseEnter={() => setActiveIndex(index)} onClick={() => choose(model)}>
                  <strong>{model.name}</strong><span>{model.id}</span>
                </button>
              )) : null}
            </div>
          ) : null}
        </div>
        <button type="button" className={`icon-button model-verify-button verification-${verification.status}`} onClick={onVerify} disabled={disabled || verification.status === 'checking' || value.trim() === ''} aria-label={verification.status === 'checking' ? `Verifying ${label}` : verification.status === 'valid' ? `${label} verified` : `Verify ${label}`} title={`Verify ${label}`}>
          {verification.status === 'checking' ? <LoaderCircle size={18} className="spin" aria-hidden="true" /> : verification.status === 'valid' ? <CheckCircle2 size={18} aria-hidden="true" /> : verification.status === 'invalid' || verification.status === 'error' ? <CircleX size={18} aria-hidden="true" /> : <BadgeCheck size={18} aria-hidden="true" />}
        </button>
      </div>
      {verification.message ? <small id={statusID} className={`model-verification-status verification-${verification.status}`} aria-live="polite">{verification.message}</small> : null}
    </div>
  );
}

export function GlobalSettings({ session }: { session: Session }) {
  const [voiceModel, setVoiceModel] = useState('');
  const [analyzeModel, setAnalyzeModel] = useState('');
  const [sttModel, setSttModel] = useState('');
  const [ttsModel, setTtsModel] = useState('');
  const [maxCallSeconds, setMaxCallSeconds] = useState('');
  const [maxHoldSeconds, setMaxHoldSeconds] = useState('');
  const [recordingTTL, setRecordingTTL] = useState('');
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState<Saving>('');
  const [error, setError] = useState('');
  const [success, setSuccess] = useState('');
  const [verifications, setVerifications] = useState<Record<ModelSetting, VerificationState>>(idleVerifications);

  const apply = useCallback((settings: PlatformSettings) => {
    const response = settings as Partial<PlatformSettings>;
    if (typeof response.voice_llm_model !== 'string' || response.voice_llm_model.trim() === '' ||
      typeof response.analyze_llm_model !== 'string' || response.analyze_llm_model.trim() === '' ||
      typeof response.stt_model !== 'string' || response.stt_model.trim() === '' ||
      typeof response.tts_model !== 'string' || response.tts_model.trim() === '') {
      setVoiceModel('');
      setAnalyzeModel('');
      setSttModel('');
      setTtsModel('');
      throw new Error('The API returned an outdated settings format. Apply the latest database migrations and redeploy the Go API.');
    }
    setVoiceModel(modelInputValue(response.voice_llm_model));
    setAnalyzeModel(modelInputValue(response.analyze_llm_model));
    setSttModel(response.stt_model.trim());
    setTtsModel(response.tts_model.trim());
    setMaxCallSeconds(String(settings.max_call_seconds));
    setMaxHoldSeconds(String(settings.max_hold_seconds));
    setRecordingTTL(String(settings.recording_url_ttl_seconds));
  }, []);

  const load = useCallback(async () => {
    setLoading(true);
    setError('');
    setSuccess('');
    try {
      apply(await apiRequest<PlatformSettings>(session, '/v1/admin/settings'));
      setVerifications(idleVerifications());
    } catch (reason) {
      setError(errorMessage(reason, 'Could not load global settings.'));
    } finally {
      setLoading(false);
    }
  }, [apply, session]);

  useEffect(() => {
    const timer = window.setTimeout(() => void load(), 0);
    return () => window.clearTimeout(timer);
  }, [load]);

  function updateModel(setting: ModelSetting, value: string) {
    if (setting === 'voice') setVoiceModel(value);
    else setAnalyzeModel(value);
    setVerifications((current) => ({ ...current, [setting]: idleVerification }));
  }

  function selectModel(setting: ModelSetting, model: ModelSuggestion) {
    updateModel(setting, modelInputValue(model.id));
  }

  async function verifyModel(setting: ModelSetting, value: string) {
    const candidate = canonicalModelID(value);
    if (setting === 'voice') setVoiceModel(modelInputValue(candidate));
    else setAnalyzeModel(modelInputValue(candidate));
    setVerifications((current) => ({ ...current, [setting]: { status: 'checking', message: 'Checking this model with OpenRouter…' } }));
    try {
      const result = await apiRequest<ModelVerification>(session, '/v1/admin/settings/verify-model', {
        method: 'POST',
        body: JSON.stringify({ llm_model: candidate }),
      });
      setVerifications((current) => ({ ...current, [setting]: result.valid
        ? { status: 'valid', message: '' }
        : { status: 'invalid', message: 'OpenRouter could not find this model.' } }));
    } catch (reason) {
      setVerifications((current) => ({ ...current, [setting]: { status: 'error', message: errorMessage(reason, 'Could not verify this model.') } }));
    }
  }

  async function saveCalls(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setSaving('calls');
    setError('');
    setSuccess('');
    try {
      const settings = await apiRequest<PlatformSettings>(session, '/v1/admin/settings', {
        method: 'PATCH',
        body: JSON.stringify({
          llm_provider: 'openrouter',
          voice_llm_model: canonicalModelID(voiceModel),
          analyze_llm_model: canonicalModelID(analyzeModel),
          stt_model: sttModel.trim(),
          tts_model: ttsModel.trim(),
          max_call_seconds: Number(maxCallSeconds),
          max_hold_seconds: Number(maxHoldSeconds),
        }),
      });
      apply(settings);
      setSuccess('Call configuration saved. Queued and scheduled calls will use these settings when they run.');
    } catch (reason) {
      setError(errorMessage(reason, 'Could not save call configuration.'));
    } finally {
      setSaving('');
    }
  }

  async function saveRecordings(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setSaving('recordings');
    setError('');
    setSuccess('');
    try {
      const settings = await apiRequest<PlatformSettings>(session, '/v1/admin/settings', {
        method: 'PATCH',
        body: JSON.stringify({ recording_url_ttl_seconds: Number(recordingTTL) }),
      });
      apply(settings);
      setSuccess('Recording-link lifetime saved.');
    } catch (reason) {
      setError(errorMessage(reason, 'Could not save recording-link settings.'));
    } finally {
      setSaving('');
    }
  }

  return (
    <div className="page-shell narrow-page">
      <div className="page-heading">
        <div><span className="eyebrow">Administration</span><h1>Global Settings</h1><p>Control the language, speech, and analysis models and safety limits used across the platform.</p></div>
        <button className="button button-secondary" onClick={() => void load()} disabled={loading || saving !== ''}><RefreshCw size={16} />Refresh</button>
      </div>

      {error ? <Notice tone="error" title="Global settings unavailable">{error}</Notice> : null}
      {success ? <Notice tone="success" title="Saved">{success}</Notice> : null}

      {loading ? <div className="settings-loading"><Spinner label="Loading global settings" /></div> : (
        <div className="settings-stack">
          <section className="editor-panel" aria-labelledby="call-settings-title">
            <div className="section-heading">
              <div><span className="section-icon"><SlidersHorizontal size={18} /></span><div><h2 id="call-settings-title">Call configuration</h2><p>Queued and scheduled calls use the latest values when they run.</p></div></div>
            </div>
            <form className="editor-form" onSubmit={saveCalls}>
              <div className="form-grid two call-settings-grid">
                <ModelField id="voice-llm-model" label="Voice LLM" value={voiceModel} verification={verifications.voice} disabled={loading || saving !== ''} session={session} onChange={(value) => updateModel('voice', value)} onSelect={(model) => selectModel('voice', model)} onVerify={() => void verifyModel('voice', voiceModel)} />
                <ModelField id="analyze-llm-model" label="Analyze LLM" value={analyzeModel} verification={verifications.analyze} disabled={loading || saving !== ''} session={session} onChange={(value) => updateModel('analyze', value)} onSelect={(model) => selectModel('analyze', model)} onVerify={() => void verifyModel('analyze', analyzeModel)} />
                <label>
                  <span>Speech-to-text model</span>
                  <select value={sttModel} onChange={(event) => setSttModel(event.target.value)} disabled={loading || saving !== ''} aria-describedby="stt-model-help">
                    {sttModelChoices.some((choice) => choice.value === sttModel) ? null : <option value={sttModel}>{sttModel || 'Select a model'}</option>}
                    {sttModelChoices.map((choice) => <option key={choice.value} value={choice.value}>{choice.label}</option>)}
                  </select>
                  <small id="stt-model-help">Deepgram model. Applies to every call platform-wide.</small>
                </label>
                <label>
                  <span>Text-to-speech model</span>
                  <select value={ttsModel} onChange={(event) => setTtsModel(event.target.value)} disabled={loading || saving !== ''} aria-describedby="tts-model-help">
                    {ttsModelChoices.some((choice) => choice.value === ttsModel) ? null : <option value={ttsModel}>{ttsModel || 'Select a model'}</option>}
                    {ttsModelChoices.map((choice) => <option key={choice.value} value={choice.value}>{choice.label}</option>)}
                  </select>
                  <small id="tts-model-help">ElevenLabs model. The voice itself is still chosen per call.</small>
                </label>
                <label><span>Maximum call time</span><div className="input-with-unit"><Clock3 size={16} /><input type="number" value={maxCallSeconds} min={30} max={14400} onChange={(event) => setMaxCallSeconds(event.target.value)} required /><span>seconds</span></div></label>
                <label><span>Maximum hold time</span><div className="input-with-unit"><Clock3 size={16} /><input type="number" value={maxHoldSeconds} min={0} max={Number(maxCallSeconds) || 14400} onChange={(event) => setMaxHoldSeconds(event.target.value)} required /><span>seconds</span></div></label>
              </div>
              <div className="form-actions">
                <span className="form-assurance">Changes apply platform-wide before the next call is dialed.</span>
                <button className="button button-primary" disabled={saving !== ''}>{saving === 'calls' ? <Spinner label="Saving" /> : <><Save size={16} />Save call settings</>}</button>
              </div>
            </form>
          </section>

          <section className="editor-panel" aria-labelledby="recording-settings-title">
            <div className="section-heading">
              <div><span className="section-icon"><Link2 size={18} /></span><div><h2 id="recording-settings-title">Recording links</h2><p>How long a signed playback link stays valid after it is issued.</p></div></div>
            </div>
            <form className="editor-form" onSubmit={saveRecordings}>
              <label>
                <span>Link lifetime</span>
                <select value={recordingTTL} onChange={(event) => setRecordingTTL(event.target.value)}>
                  {ttlChoices.some((choice) => String(choice.seconds) === recordingTTL) ? null : <option value={recordingTTL}>{recordingTTL} seconds</option>}
                  {ttlChoices.map((choice) => <option key={choice.seconds} value={choice.seconds}>{choice.label}</option>)}
                </select>
              </label>
              <div className="form-actions">
                <span className="form-assurance">A recording link needs no sign-in, so a longer lifetime keeps a shared link playable for longer.</span>
                <button className="button button-primary" disabled={saving !== ''}>{saving === 'recordings' ? <Spinner label="Saving" /> : <><Save size={16} />Save recording settings</>}</button>
              </div>
            </form>
          </section>
        </div>
      )}
    </div>
  );
}
