const elevenAPIKey = process.env.ELEVEN_API_KEY;
const internalAPIToken = process.env.INTERNAL_API_TOKEN;
const backendURL = (process.env.VOICE_SYNC_API_URL || process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080').replace(/\/$/, '');

if (!elevenAPIKey || !internalAPIToken) {
  throw new Error('ELEVEN_API_KEY and INTERNAL_API_TOKEN are required');
}

function uniqueStrings(values) {
  return [...new Set(values.filter((value) => typeof value === 'string').map((value) => value.trim()).filter(Boolean))];
}

const providerVoices = [];
const seenPageTokens = new Set();
let nextPageToken;

do {
  const url = new URL('/v2/voices', 'https://api.elevenlabs.io');
  url.searchParams.set('page_size', '100');
  url.searchParams.set('include_total_count', 'false');
  if (nextPageToken) url.searchParams.set('next_page_token', nextPageToken);

  const response = await fetch(url, {
    headers: { 'xi-api-key': elevenAPIKey },
    signal: AbortSignal.timeout(20_000),
  });
  if (!response.ok) {
    let detail = '';
    try {
      const body = await response.json();
      detail = typeof body.detail?.message === 'string' ? `: ${body.detail.message}` : '';
    } catch {
      // Keep the status-only fallback for non-JSON provider responses.
    }
    throw new Error(`ElevenLabs voice lookup failed with status ${response.status}${detail}`);
  }

  const page = await response.json();
  if (!Array.isArray(page.voices)) {
    throw new Error('ElevenLabs returned an invalid voice list');
  }
  providerVoices.push(...page.voices);

  nextPageToken = page.has_more ? page.next_page_token : undefined;
  if (page.has_more && !nextPageToken) {
    throw new Error('ElevenLabs indicated another page without returning a page token');
  }
  if (nextPageToken && seenPageTokens.has(nextPageToken)) {
    throw new Error('ElevenLabs returned a repeated page token');
  }
  if (nextPageToken) seenPageTokens.add(nextPageToken);
} while (nextPageToken);

const voices = providerVoices.map((voice) => {
  const labels = voice.labels && typeof voice.labels === 'object' ? voice.labels : {};
  const verifiedLanguages = Array.isArray(voice.verified_languages) ? voice.verified_languages : [];
  const supportedLocales = uniqueStrings([
    labels.language,
    ...verifiedLanguages.flatMap((language) => [language?.locale, language?.language]),
  ]);
  const compatibleModels = uniqueStrings(
    Array.isArray(voice.high_quality_base_model_ids) ? voice.high_quality_base_model_ids : [],
  );

  return {
    provider_voice_id: voice.voice_id,
    display_name: voice.name,
    description: voice.description || labels.description || '',
    supported_locales: supportedLocales,
    style_tags: uniqueStrings(Object.values(labels)),
    preview_url: voice.preview_url || verifiedLanguages.find((language) => language?.preview_url)?.preview_url || '',
    compatible_models: compatibleModels.length > 0 ? compatibleModels : ['eleven_flash_v2_5'],
    capabilities: {
      category: voice.category || null,
      labels,
      is_owner: voice.is_owner === true,
      is_legacy: voice.is_legacy === true,
    },
  };
});

if (voices.length === 0) {
  throw new Error('ElevenLabs returned no voices for this account');
}

const syncResponse = await fetch(`${backendURL}/internal/v1/voices/sync`, {
  method: 'POST',
  headers: {
    Authorization: `Bearer ${internalAPIToken}`,
    'Content-Type': 'application/json',
  },
  body: JSON.stringify({ provider: 'elevenlabs', voices }),
  signal: AbortSignal.timeout(30_000),
});
if (!syncResponse.ok) {
  throw new Error(`Voice catalog sync failed with status ${syncResponse.status}`);
}

const result = await syncResponse.json();
console.log(`Synchronized ${result.items?.length ?? voices.length} ElevenLabs voices.`);
