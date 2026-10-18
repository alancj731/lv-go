import { z } from 'zod';

export const dispatchMetadataSchema = z.object({
  call_id: z.uuid(),
  agent_version_id: z.uuid(),
});

const modelSchema = z.object({
  provider: z.string().min(1),
  model: z.string().min(1),
});

export const callContextSchema = z.object({
  call_id: z.uuid(),
  agent_version_id: z.uuid(),
  sip_participant_identity: z.string().min(1),
  agent: z.object({
    // Optional supplementary text: template agents (e.g. restaurant booking) publish an
    // empty prompt because the platform rules now live in buildPrompt itself.
    system_prompt: z.string(),
    first_message: z.string().nullable(),
    language: z.string().min(1),
    max_call_seconds: z.number().int().min(30).max(14_400),
    max_hold_seconds: z.number().int().min(0),
  }),
  call: z.object({
    to_phone_e164: z.string().min(1),
    from_phone_e164: z.string().min(1),
    instructions: z.string().nullable(),
    caller_context: z.record(z.string(), z.unknown()),
    contact: z.record(z.string(), z.unknown()),
  }),
  llm: modelSchema,
  stt: modelSchema,
  tts: modelSchema.extend({ voice_id: z.string().min(1) }),
  provider_config: z.record(z.string(), z.unknown()),
});

export type DispatchMetadata = z.infer<typeof dispatchMetadataSchema>;
export type CallContext = z.infer<typeof callContextSchema>;

export const transcriptMessageSchema = z.object({
  role: z.enum(['user', 'assistant']),
  text: z.string().min(1).max(20_000),
  timestamp_ms: z.number().int().nonnegative(),
});

export type TranscriptMessage = z.infer<typeof transcriptMessageSchema>;

export const lifecycleEventSchema = z.object({
  event_id: z.string().min(1).max(255),
  type: z.enum(['answered', 'human_confirmed', 'completed', 'failed']),
  room: z.string().min(1).max(255),
  occurred_at: z.iso.datetime(),
  failure_code: z.string().max(255).optional(),
  reason: z.string().max(1000).optional(),
  transcript: z.object({ messages: z.array(transcriptMessageSchema).max(2000) }).optional(),
});

export type LifecycleEvent = z.infer<typeof lifecycleEventSchema>;
