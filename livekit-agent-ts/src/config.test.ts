import { describe, expect, it } from 'vitest';
import { loadConfig } from './config.ts';

const validEnvironment = {
  BACKEND_API_URL: 'https://api.example.com/',
  INTERNAL_API_TOKEN: 'test-token-at-least-sixteen',
  LIVEKIT_URL: 'wss://example.livekit.cloud',
  LIVEKIT_API_KEY: 'key',
  LIVEKIT_API_SECRET: 'secret',
  LIVEKIT_AGENT_NAME: 'outbound-agent',
  OPENROUTER_API_KEY: 'openrouter',
  DEEPGRAM_API_KEY: 'deepgram',
  ELEVEN_API_KEY: 'eleven',
};

describe('loadConfig', () => {
  it('normalizes the backend URL and applies the answer timeout default', () => {
    const config = loadConfig(validEnvironment);
    expect(config.backendApiUrl).toBe('https://api.example.com');
    expect(config.sipAnswerTimeoutMs).toBe(90_000);
  });

  it('rejects missing provider credentials', () => {
    expect(() => loadConfig({ ...validEnvironment, OPENROUTER_API_KEY: '' })).toThrow();
  });

  it('accepts the HTTPS URL injected by LiveKit managed hosting', () => {
    expect(
      loadConfig({ ...validEnvironment, LIVEKIT_URL: 'https://example.livekit.cloud' }),
    ).toBeDefined();
  });
});
