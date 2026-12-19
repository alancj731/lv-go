'use client';

import { ArrowRight, Check, LockKeyhole, PhoneCall } from 'lucide-react';
import { type FormEvent, type ReactNode, useState } from 'react';
import { emailLinkFailed } from '@/lib/password-recovery';
import { supabase } from '@/lib/supabase';
import { Notice, Spinner } from './ui';

type Mode = 'sign-in' | 'sign-up' | 'forgot';
type AuthPurpose = 'workspace' | 'oauth';

export function AuthLayout({ purpose = 'workspace', children }: { purpose?: AuthPurpose; children: ReactNode }) {
  const oauth = purpose === 'oauth';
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
          {children}
        </div>
      </section>
    </main>
  );
}

export function AuthScreen({ purpose = 'workspace' }: { purpose?: AuthPurpose }) {
  const [mode, setMode] = useState<Mode>('sign-in');
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [preferredName, setPreferredName] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState(() =>
    emailLinkFailed() ? 'That email link has expired or was already used. Request a new one.' : '');
  const [message, setMessage] = useState<{ title: string; detail: string } | null>(null);
  const oauth = purpose === 'oauth';
  const copy = {
    'sign-in': {
      title: oauth ? 'Sign in to continue' : 'Welcome back',
      detail: oauth ? 'Your authorization request will remain open after sign-in.' : 'Use your Supabase account credentials.',
      action: 'Sign in',
    },
    'sign-up': { title: 'Create your workspace', detail: 'Start with an email and secure password.', action: 'Create account' },
    forgot: { title: 'Reset your password', detail: 'We will email you a link to choose a new one.', action: 'Send reset link' },
  }[mode];

  function changeMode(nextMode: Mode) {
    setMode(nextMode);
    setError('');
    setMessage(null);
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setBusy(true);
    setError('');
    setMessage(null);

    if (mode === 'forgot') {
      const { error: resetError } = await supabase.auth.resetPasswordForEmail(email, {
        redirectTo: window.location.origin,
      });
      setBusy(false);
      if (resetError) setError(resetError.message);
      else setMessage({ title: 'Check your inbox', detail: `If ${email} has an account, a link to choose a new password is on its way.` });
      return;
    }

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
      setMessage({ title: 'Account created', detail: 'Check your inbox to confirm your account, then sign in.' });
    }
  }

  return (
    <AuthLayout purpose={purpose}>
      <div className="segmented" aria-label="Authentication mode">
        <button type="button" className={mode === 'sign-in' ? 'active' : ''} onClick={() => changeMode('sign-in')}>Sign in</button>
        <button type="button" className={mode === 'sign-up' ? 'active' : ''} onClick={() => changeMode('sign-up')}>Create account</button>
      </div>
      <div className="auth-heading">
        <LockKeyhole size={22} aria-hidden="true" />
        <div>
          <h2 id="auth-title">{copy.title}</h2>
          <p>{copy.detail}</p>
        </div>
      </div>

      {error ? <Notice tone="error" title="Could not continue">{error}</Notice> : null}
      {message ? <Notice tone="success" title={message.title}>{message.detail}</Notice> : null}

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
        {mode !== 'forgot' ? (
          <label>
            <span>Password</span>
            <input type="password" value={password} onChange={(event) => setPassword(event.target.value)} autoComplete={mode === 'sign-in' ? 'current-password' : 'new-password'} minLength={8} required />
            {mode === 'sign-up' ? <small>Use at least 8 characters.</small> : null}
          </label>
        ) : null}
        <button className="button button-primary button-wide" disabled={busy}>
          {busy ? <Spinner label="Working" /> : <>{copy.action}<ArrowRight size={17} /></>}
        </button>
        {mode === 'sign-in' ? <button type="button" className="text-button" disabled={busy} onClick={() => changeMode('forgot')}>Forgot password?</button> : null}
        {mode === 'forgot' ? <button type="button" className="text-button" disabled={busy} onClick={() => changeMode('sign-in')}>Back to sign in</button> : null}
      </form>
    </AuthLayout>
  );
}
