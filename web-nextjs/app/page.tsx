'use client';

import { AuthScreen } from '@/components/auth-screen';
import { ResetPassword } from '@/components/reset-password';
import { Workspace } from '@/components/workspace';
import { usePasswordRecovery } from '@/lib/password-recovery';
import { useSupabaseSession } from '@/lib/use-supabase-session';

export default function Home() {
  const { session, loading } = useSupabaseSession();
  const recovering = usePasswordRecovery();

  if (loading) {
    return (
      <main className="boot-screen" aria-live="polite">
        <span className="spinner" />
        <span>Loading workspace</span>
      </main>
    );
  }

  if (!session) return <AuthScreen />;
  return recovering ? <ResetPassword email={session.user.email} /> : <Workspace session={session} />;
}
