import { initializeLogger } from '@livekit/agents';
import { describe, expect, it } from 'vitest';
import { createProviders } from './providers.ts';
import { callContext } from './test-fixtures.ts';

initializeLogger({ pretty: false, level: 'silent' });

describe('createProviders', () => {
  it('creates an HTTP OpenRouter LLM with the configured model', () => {
    const providers = createProviders(
      callContext({ llm: { provider: 'openrouter', model: 'openai/gpt-4.1-mini' } }),
      {
        OPENROUTER_API_KEY: 'test-openrouter-key',
        DEEPGRAM_API_KEY: 'test-deepgram-key',
        ELEVEN_API_KEY: 'test-eleven-key',
      },
    );
    expect(providers.llm.model).toBe('openai/gpt-4.1-mini');
  });

  it('rejects unsupported providers before creating a session', () => {
    expect(() =>
      createProviders(callContext({ llm: { provider: 'anthropic', model: 'claude' } })),
    ).toThrow('unsupported LLM provider');
  });
});
