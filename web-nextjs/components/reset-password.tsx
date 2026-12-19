'use client';

import { ArrowRight, LockKeyhole } from 'lucide-react';
import { type FormEvent, useState } from 'react';
import { supabase } from '@/lib/supabase';
import { AuthLayout } from './auth-screen';
import { Notice, Spinner } from './ui';

export function ResetPassword({ email }: { email?: string }) {
  const [password, setPassword] = useState('');
  const [confirmation, setConfirmation] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (password !== confirmation) {
      setError('The passwords do not match.');
      return;
    }
    setBusy(true);
    setError('');
    // Success ends the recovery state, which replaces this screen with the workspace.
    const { error: updateError } = await supabase.auth.updateUser({ password });
    setBusy(false);
    if (updateError) setError(updateError.message);
  }

  return (
    <AuthLayout>
      <div className="auth-heading">
        <LockKeyhole size={22} aria-hidden="true" />
        <div>
          <h2 id="auth-title">Choose a new password</h2>
          <p>{email ? `For ${email}.` : 'This replaces your current password.'}</p>
        </div>
      </div>

      {error ? <Notice tone="error" title="Password not changed">{error}</Notice> : null}

      <form className="form-stack" onSubmit={submit}>
        <input type="email" value={email ?? ''} autoComplete="username" readOnly hidden />
        <label>
          <span>New password</span>
          <input type="password" value={password} onChange={(event) => setPassword(event.target.value)} autoComplete="new-password" minLength={8} required />
          <small>Use at least 8 characters.</small>
        </label>
        <label>
          <span>Confirm new password</span>
          <input type="password" value={confirmation} onChange={(event) => setConfirmation(event.target.value)} autoComplete="new-password" minLength={8} required />
        </label>
        <button className="button button-primary button-wide" disabled={busy}>
          {busy ? <Spinner label="Saving" /> : <>Save new password<ArrowRight size={17} /></>}
        </button>
        <button type="button" className="text-button" disabled={busy} onClick={() => void supabase.auth.signOut({ scope: 'local' })}>Cancel and sign out</button>
      </form>
    </AuthLayout>
  );
}
