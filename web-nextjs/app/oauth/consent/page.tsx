import { OAuthConsent } from '@/components/oauth-consent';

type ConsentPageProps = {
  searchParams: Promise<Record<string, string | string[] | undefined>>;
};

export default async function ConsentPage({ searchParams }: ConsentPageProps) {
  const params = await searchParams;
  const rawAuthorizationId = params.authorization_id;
  const authorizationId = typeof rawAuthorizationId === 'string' && rawAuthorizationId.trim()
    ? rawAuthorizationId
    : null;

  return <OAuthConsent authorizationId={authorizationId} />;
}
