'use client';

import { AuthScreen } from '@/components/auth-screen';
import { Workspace } from '@/components/workspace';
import { useSupabaseSession } from '@/lib/use-supabase-session';

export default function Home() {
  const { session, loading } = useSupabaseSession();

  if (loading) {
    return (
      <main className="boot-screen" aria-live="polite">
        <span className="spinner" />
        <span>Loading workspace</span>
      </main>
    );
  }

  return session ? <Workspace session={session} /> : <AuthScreen />;
}
