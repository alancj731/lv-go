import * as deepgram from '@livekit/agents-plugin-deepgram';
import * as elevenlabs from '@livekit/agents-plugin-elevenlabs';
import * as openai from '@livekit/agents-plugin-openai';
import type { CallContext } from './schemas.ts';

const openRouterBaseURL = 'https://openrouter.ai/api/v1';

function requireCredential(environment: NodeJS.ProcessEnv, name: string): string {
  const value = environment[name];
  if (!value) {
    throw new Error(`${name} is required`);
  }
  return value;
}

export function createProviders(
  context: CallContext,
  environment: NodeJS.ProcessEnv = process.env,
) {
  if (context.llm.provider !== 'openrouter') {
    throw new Error(`unsupported LLM provider: ${context.llm.provider}`);
  }
  if (context.stt.provider !== 'deepgram') {
    throw new Error(`unsupported STT provider: ${context.stt.provider}`);
  }
  if (context.tts.provider !== 'elevenlabs') {
    throw new Error(`unsupported TTS provider: ${context.tts.provider}`);
  }

  const temperature = context.provider_config.temperature;
  const openRouterAPIKey = requireCredential(environment, 'OPENROUTER_API_KEY');
  const deepgramAPIKey = requireCredential(environment, 'DEEPGRAM_API_KEY');
  const elevenAPIKey = requireCredential(environment, 'ELEVEN_API_KEY');
  return {
    llm: new openai.responses.LLM({
      model: context.llm.model,
      apiKey: openRouterAPIKey,
      baseURL: openRouterBaseURL,
      useWebSocket: false,
      ...(typeof temperature === 'number' ? { temperature } : {}),
    }),
    stt: new deepgram.STT({
      model: context.stt.model,
      language: context.agent.language,
      apiKey: deepgramAPIKey,
    }),
    tts: new elevenlabs.TTS({
      model: context.tts.model,
      voiceId: context.tts.voice_id,
      language: context.agent.language,
      apiKey: elevenAPIKey,
    }),
  };
}
