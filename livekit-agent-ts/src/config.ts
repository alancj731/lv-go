import { z } from 'zod';

const environmentSchema = z.object({
  BACKEND_API_URL: z.url(),
  INTERNAL_API_TOKEN: z.string().min(16),
  LIVEKIT_URL: z.url(),
  LIVEKIT_API_KEY: z.string().min(1),
  LIVEKIT_API_SECRET: z.string().min(1),
  LIVEKIT_AGENT_NAME: z.string().min(1).default('outbound-calling-agent'),
  OPENROUTER_API_KEY: z.string().min(1),
  DEEPGRAM_API_KEY: z.string().min(1),
  ELEVEN_API_KEY: z.string().min(1),
  SIP_ANSWER_TIMEOUT_SECONDS: z.coerce.number().int().min(10).max(300).default(90),
});

export type AgentConfig = {
  backendApiUrl: string;
  internalApiToken: string;
  livekitAgentName: string;
  sipAnswerTimeoutMs: number;
};

export function loadConfig(environment: NodeJS.ProcessEnv = process.env): AgentConfig {
  const value = environmentSchema.parse(environment);
  return {
    backendApiUrl: value.BACKEND_API_URL.replace(/\/$/, ''),
    internalApiToken: value.INTERNAL_API_TOKEN,
    livekitAgentName: value.LIVEKIT_AGENT_NAME,
    sipAnswerTimeoutMs: value.SIP_ANSWER_TIMEOUT_SECONDS * 1000,
  };
}
