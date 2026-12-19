import { useSyncExternalStore } from 'react';
import { supabase } from './supabase';

const storageKey = 'callperator.password-recovery';
const listeners = new Set<() => void>();

function setRecovering(recovering: boolean) {
  if (recovering) window.sessionStorage.setItem(storageKey, '1');
  else window.sessionStorage.removeItem(storageKey);
  listeners.forEach((notify) => notify());
}

// Subscribed when the module loads, not in an effect: the client consumes the recovery link as soon
// as it is created and announces it only once. The flag lives in sessionStorage so that reloading
// the page midway still asks for the new password instead of opening the workspace.
if (typeof window !== 'undefined') {
  supabase.auth.onAuthStateChange((event) => {
    if (event === 'PASSWORD_RECOVERY') setRecovering(true);
    if (event === 'USER_UPDATED' || event === 'SIGNED_OUT') setRecovering(false);
  });
}

function subscribe(notify: () => void) {
  listeners.add(notify);
  return () => {
    listeners.delete(notify);
  };
}

/** True from opening a password recovery link until the password is changed or the user signs out. */
export function usePasswordRecovery(): boolean {
  return useSyncExternalStore(
    subscribe,
    () => window.sessionStorage.getItem(storageKey) !== null,
    () => false,
  );
}

/** Supabase reports an expired or already used email link in the URL fragment. */
export function emailLinkFailed(): boolean {
  return new URLSearchParams(window.location.hash.slice(1)).has('error_code');
}
