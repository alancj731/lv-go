'use client';

import { ExternalLink, LockKeyhole, PhoneCall, ShieldCheck } from 'lucide-react';
import { useEffect, useState } from 'react';
import { supabase } from '@/lib/supabase';
import { useSupabaseSession } from '@/lib/use-supabase-session';
import { AuthScreen } from './auth-screen';
import { Notice, Spinner } from './ui';

type AuthorizationDetails = {
  authorization_id: string;
  redirect_uri: string;
  scope: string;
  client: {
    id: string;
    name: string;
    uri: string;
  };
};

type ConsentAction = 'approve' | 'deny' | null;

const scopeDescriptions: Record<string, string> = {
  openid: 'Confirm your account identity',
  email: 'Read your email address and verification status',
  profile: 'Read basic profile information',
  phone: 'Read your phone number and verification status',
};

function safeExternalUrl(value: string): string | null {
  try {
    const url = new URL(value);
    return url.protocol === 'https:' || url.protocol === 'http:' ? url.toString() : null;
  } catch {
    return null;
  }
}

export function OAuthConsent({ authorizationId }: { authorizationId: string | null }) {
  const { session, loading: sessionLoading } = useSupabaseSession();
  const [details, setDetails] = useState<AuthorizationDetails | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [action, setAction] = useState<ConsentAction>(null);

  useEffect(() => {
    if (sessionLoading || !session || !authorizationId) {
      return;
    }

    let active = true;
    void supabase.auth.oauth.getAuthorizationDetails(authorizationId).then(({ data, error: requestError }) => {
      if (!active) return;
      if (requestError || !data) {
        setError(requestError?.message || 'The authorization request could not be loaded.');
        setLoading(false);
        return;
      }
      if (!('authorization_id' in data)) {
        window.location.assign(data.redirect_url);
        return;
      }
      setDetails(data);
      setLoading(false);
    });

    return () => {
      active = false;
    };
  }, [authorizationId, session, sessionLoading]);

  async function decide(nextAction: Exclude<ConsentAction, null>) {
    if (!details || action) return;
    setAction(nextAction);
    setError('');
    const result = nextAction === 'approve'
      ? await supabase.auth.oauth.approveAuthorization(details.authorization_id, { skipBrowserRedirect: true })
      : await supabase.auth.oauth.denyAuthorization(details.authorization_id, { skipBrowserRedirect: true });

    if (result.error || !result.data) {
      setError(result.error?.message || 'The authorization decision could not be saved.');
      setAction(null);
      return;
    }
    window.location.assign(result.data.redirect_url);
  }

  if (sessionLoading) {
    return <main className="boot-screen"><Spinner label="Loading authorization" /></main>;
  }
  if (!session) return <AuthScreen purpose="oauth" />;

  const clientUrl = details ? safeExternalUrl(details.client.uri) : null;
  const requestedScopes = details?.scope.split(/\s+/).filter(Boolean) ?? [];

  return (
    <main className="consent-layout">
      <section className="consent-card" aria-label="OAuth authorization">
        <header className="consent-brand">
          <span className="brand-mark small"><PhoneCall size={18} aria-hidden="true" /></span>
          <strong>Callperator</strong>
          <span className="secure-badge"><LockKeyhole size={13} aria-hidden="true" /> Secure connection</span>
        </header>

        {!authorizationId ? (
          <Notice tone="error" title="Invalid authorization request">
            The authorization link is missing its request identifier. Return to your MCP client and start authentication again.
          </Notice>
        ) : loading ? (
          <div className="consent-loading"><Spinner label="Loading authorization request" /></div>
        ) : details ? (
          <>
            <div className="consent-heading">
              <span className="consent-icon"><ShieldCheck size={27} aria-hidden="true" /></span>
              <span className="eyebrow">Authorization request</span>
              <h1 id="consent-title">Allow {details.client.name} to connect?</h1>
              <p>Only approve clients you recognize. You can deny this request without changing your Callperator account.</p>
            </div>

            {error ? <Notice tone="error" title="Could not continue">{error}</Notice> : null}

            <div className="consent-client">
              <div>
                <span>Application</span>
                <strong>{details.client.name}</strong>
              </div>
              {clientUrl ? <a href={clientUrl} target="_blank" rel="noreferrer">Visit site <ExternalLink size={13} aria-hidden="true" /></a> : null}
            </div>

            <div className="consent-permissions">
              <h2>This application is requesting:</h2>
              <ul>
                {requestedScopes.length > 0 ? requestedScopes.map((scope) => (
                  <li key={scope}><ShieldCheck size={17} aria-hidden="true" /><span>{scopeDescriptions[scope] || `Access granted by the ${scope} scope`}</span></li>
                )) : (
                  <li><ShieldCheck size={17} aria-hidden="true" /><span>Basic authenticated account access</span></li>
                )}
                <li><ShieldCheck size={17} aria-hidden="true" /><span>Use the authenticated Callperator MCP tools available to this client</span></li>
              </ul>
            </div>

            <p className="consent-redirect">After approval, you will return to <code>{details.redirect_uri}</code>.</p>
            <div className="consent-actions">
              <button type="button" className="button button-secondary" onClick={() => void decide('deny')} disabled={action !== null}>
                {action === 'deny' ? <Spinner label="Denying" /> : 'Deny'}
              </button>
              <button type="button" className="button button-primary" onClick={() => void decide('approve')} disabled={action !== null}>
                {action === 'approve' ? <Spinner label="Approving" /> : 'Approve connection'}
              </button>
            </div>
          </>
        ) : (
          <Notice tone="error" title="Authorization unavailable">{error || 'The authorization request is no longer available.'}</Notice>
        )}
      </section>
    </main>
  );
}
