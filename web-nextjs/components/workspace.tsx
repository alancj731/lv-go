'use client';

import type { Session } from '@supabase/supabase-js';
import { Bot, ContactRound, CreditCard, History, LogOut, Menu, PhoneCall, Plus, Shield, SlidersHorizontal, UserRound, Users, X } from 'lucide-react';
import { useEffect, useState } from 'react';
import { supabase } from '@/lib/supabase';
import { AccountSetup } from './account-setup';
import { CallComposer } from './call-composer';
import { CallHistory } from './call-history';
import { CallerSetup } from './caller-setup';
import { ContactsPage } from './contacts-page';
import { AdminUsers } from './admin-users';
import { GlobalSettings } from './global-settings';
import { BillingPage } from './billing-page';

type View = 'new-call' | 'history' | 'contacts' | 'calling-from' | 'setup' | 'billing' | 'admin' | 'admin-users';

export function Workspace({ session }: { session: Session }) {
  const appMetadata = session.user.app_metadata as Record<string, unknown>;
  const isAdmin = appMetadata.role === 'admin' || appMetadata.is_admin === true;
  const [view, setView] = useState<View>(isAdmin ? 'admin' : 'new-call');
  const [menuOpen, setMenuOpen] = useState(false);
  const [refreshKey, setRefreshKey] = useState(0);
  const displayName =
    (session.user.user_metadata.preferred_name as string | undefined) ||
    session.user.email?.split('@')[0] ||
    'Account';

  const items: Array<{ id: View; label: string; icon: typeof Plus }> = isAdmin
    ? [
        { id: 'admin', label: 'Global Settings', icon: SlidersHorizontal },
        { id: 'admin-users', label: 'Users', icon: Users },
      ]
    : [
        { id: 'new-call', label: 'New call', icon: Plus },
        { id: 'history', label: 'Call history', icon: History },
        { id: 'contacts', label: 'Contacts', icon: ContactRound },
        { id: 'calling-from', label: 'Caller Profiles', icon: UserRound },
        { id: 'setup', label: 'Calling Templates', icon: Bot },
        { id: 'billing', label: 'Billing & Credit', icon: CreditCard },
      ];

  useEffect(() => {
    const billing = new URLSearchParams(window.location.search).get('billing');
    const timer = window.setTimeout(() => {
      if (!isAdmin && (billing === 'success' || billing === 'canceled')) setView('billing');
    }, 0);
    return () => window.clearTimeout(timer);
  }, [isAdmin]);

  function navigate(next: View) {
    setView(next);
    setMenuOpen(false);
  }

  return (
    <div className="workspace-shell">
      <header className="mobile-header">
        <div className="app-brand"><PhoneCall size={20} /><span>Callperator</span></div>
        <button className="icon-button" onClick={() => setMenuOpen((value) => !value)} aria-label={menuOpen ? 'Close navigation' : 'Open navigation'}>
          {menuOpen ? <X size={21} /> : <Menu size={21} />}
        </button>
      </header>

      <aside className={`sidebar ${menuOpen ? 'sidebar-open' : ''}`}>
        <div className="sidebar-brand">
          <div className="brand-mark small"><PhoneCall size={19} /></div>
          <div><strong>Callperator</strong><span>Free up your time</span></div>
        </div>
        <nav aria-label="Workspace navigation">
          {items.map((item) => {
            const Icon = item.icon;
            return (
              <button key={item.id} className={view === item.id ? 'nav-item active' : 'nav-item'} aria-current={view === item.id ? 'page' : undefined} onClick={() => navigate(item.id)}>
                <Icon size={18} aria-hidden="true" />{item.label}
              </button>
            );
          })}
        </nav>
        <div className="sidebar-account">
          <span className="account-avatar">{displayName.slice(0, 1).toUpperCase()}</span>
          <div className="account-copy"><strong>{displayName}</strong><span>{isAdmin ? <><Shield size={12} /> Administrator</> : session.user.email}</span></div>
          <button className="icon-button subtle" onClick={() => void supabase.auth.signOut()} aria-label="Sign out" title="Sign out"><LogOut size={17} /></button>
        </div>
      </aside>

      <main className="workspace-main">
        {!isAdmin && view === 'new-call' ? (
          <CallComposer session={session} onAgents={() => navigate('setup')} onCallerSetup={() => navigate('calling-from')} onCreated={() => { setRefreshKey((value) => value + 1); setView('history'); }} />
        ) : null}
        {!isAdmin && view === 'history' ? <CallHistory session={session} refreshKey={refreshKey} /> : null}
        {!isAdmin && view === 'contacts' ? <ContactsPage session={session} /> : null}
        {!isAdmin && view === 'calling-from' ? <CallerSetup session={session} /> : null}
        {!isAdmin && view === 'setup' ? (
          <AccountSetup session={session} isAdmin={false} onOpenGlobalSettings={() => undefined} />
        ) : null}
        {!isAdmin && view === 'billing' ? <BillingPage session={session} /> : null}
        {isAdmin && view === 'admin' ? <GlobalSettings session={session} /> : null}
        {isAdmin && view === 'admin-users' ? <AdminUsers session={session} /> : null}
      </main>
      {menuOpen ? <button className="menu-scrim" aria-label="Close navigation" onClick={() => setMenuOpen(false)} /> : null}
    </div>
  );
}
