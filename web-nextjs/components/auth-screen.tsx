'use client';

import { ArrowRight, Check, LockKeyhole, PhoneCall } from 'lucide-react';
import { type FormEvent, useState } from 'react';
import { supabase } from '@/lib/supabase';
import { Notice, Spinner } from './ui';

type Mode = 'sign-in' | 'sign-up';
type AuthPurpose = 'workspace' | 'oauth';

export function AuthScreen({ purpose = 'workspace' }: { purpose?: AuthPurpose }) {
  const [mode, setMode] = useState<Mode>('sign-in');
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [preferredName, setPreferredName] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [message, setMessage] = useState('');
  const oauth = purpose === 'oauth';

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setBusy(true);
    setError('');
    setMessage('');
    const result =
      mode === 'sign-in'
        ? await supabase.auth.signInWithPassword({ email, password })
        : await supabase.auth.signUp({
            email,
            password,
            options: { data: { preferred_name: preferredName.trim() || undefined } },
          });
    setBusy(false);
    if (result.error) {
      setError(result.error.message);
      return;
    }
    if (mode === 'sign-up' && !result.data.session) {
      setMessage('Check your inbox to confirm your account, then sign in.');
    }
  }

  return (
    <main className="auth-layout">
      <section className="auth-brand" aria-labelledby="auth-brand-title">
        <div className="brand-mark"><PhoneCall size={22} aria-hidden="true" /></div>
        <div>
          <span className="eyebrow">Callperator</span>
          <h1 id="auth-brand-title">{oauth ? 'Connect your AI assistant securely.' : 'Outbound calling, under control.'}</h1>
          <p>{oauth ? 'Sign in before reviewing and approving the application requesting access.' : 'Prepare the call, choose the time, and review exactly what happened afterward.'}</p>
        </div>
        <ul className="auth-benefits">
          <li><Check size={17} /> Schedule calls without keeping a browser open</li>
          <li><Check size={17} /> Follow every call from queued to completed</li>
          <li><Check size={17} /> Read a speaker-attributed transcript</li>
        </ul>
      </section>

      <section className="auth-panel" aria-labelledby="auth-title">
        <div className="auth-panel-inner">
          <div className="segmented" aria-label="Authentication mode">
            <button type="button" className={mode === 'sign-in' ? 'active' : ''} onClick={() => setMode('sign-in')}>Sign in</button>
            <button type="button" className={mode === 'sign-up' ? 'active' : ''} onClick={() => setMode('sign-up')}>Create account</button>
          </div>
          <div className="auth-heading">
            <LockKeyhole size={22} aria-hidden="true" />
            <div>
              <h2 id="auth-title">{mode === 'sign-in' ? (oauth ? 'Sign in to continue' : 'Welcome back') : 'Create your workspace'}</h2>
              <p>{mode === 'sign-in' ? (oauth ? 'Your authorization request will remain open after sign-in.' : 'Use your Supabase account credentials.') : 'Start with an email and secure password.'}</p>
            </div>
          </div>

          {error ? <Notice tone="error" title="Could not continue">{error}</Notice> : null}
          {message ? <Notice tone="success" title="Account created">{message}</Notice> : null}

          <form className="form-stack" onSubmit={submit}>
            {mode === 'sign-up' ? (
              <label>
                <span>Preferred name</span>
                <input value={preferredName} onChange={(event) => setPreferredName(event.target.value)} autoComplete="name" placeholder="Alan" />
              </label>
            ) : null}
            <label>
              <span>Email</span>
              <input type="email" value={email} onChange={(event) => setEmail(event.target.value)} autoComplete="email" required placeholder="you@example.com" />
            </label>
            <label>
              <span>Password</span>
              <input type="password" value={password} onChange={(event) => setPassword(event.target.value)} autoComplete={mode === 'sign-in' ? 'current-password' : 'new-password'} minLength={8} required />
              {mode === 'sign-up' ? <small>Use at least 8 characters.</small> : null}
            </label>
            <button className="button button-primary button-wide" disabled={busy}>
              {busy ? <Spinner label="Working" /> : <>{mode === 'sign-in' ? 'Sign in' : 'Create account'}<ArrowRight size={17} /></>}
            </button>
          </form>
        </div>
      </section>
    </main>
  );
}
