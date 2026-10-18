import type { CallContext } from './schemas.ts';

export function callContext(overrides: Partial<CallContext> = {}): CallContext {
  return {
    call_id: '11111111-1111-4111-8111-111111111111',
    agent_version_id: '22222222-2222-4222-8222-222222222222',
    sip_participant_identity: 'sip-11111111-1111-4111-8111-111111111111',
    agent: {
      system_prompt: 'Book an appointment.',
      first_message: 'Hello, I am calling to book an appointment.',
      language: 'en',
      max_call_seconds: 900,
      max_hold_seconds: 300,
    },
    call: {
      to_phone_e164: '+12045550101',
      from_phone_e164: '+12045550102',
      instructions: 'Ask for Tuesday afternoon.',
      caller_context: { preferred_name: 'Alan' },
      contact: { kind: 'business', display_name: 'Clinic' },
    },
    llm: { provider: 'openrouter', model: 'openai/gpt-4.1-mini' },
    stt: { provider: 'deepgram', model: 'nova-3' },
    tts: { provider: 'elevenlabs', model: 'eleven_flash_v2_5', voice_id: 'voice-1' },
    provider_config: {},
    ...overrides,
  };
}
