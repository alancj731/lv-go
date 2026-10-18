import {
  Agent,
  ServerOptions,
  cli,
  defineAgent,
  inference,
  llm,
  voice,
} from '@livekit/agents';
import { EnhancerModel, audioEnhancement } from '@livekit/plugins-ai-coustics';
import { fileURLToPath } from 'node:url';
import { BackendClient, BackendResponseError } from './api-client.ts';
import { loadConfig } from './config.ts';
import { buildPrompt } from './prompt.ts';
import { createProviders } from './providers.ts';
import { dispatchMetadataSchema } from './schemas.ts';
import type { LifecycleEvent } from './schemas.ts';
import { SIPCallError, waitForActiveSIPParticipant } from './telephony.ts';
import { TranscriptCollector } from './transcript.ts';

const config = loadConfig();

export default defineAgent({
  // Runs once per warm child process before it accepts a job. The Silero VAD model is
  // otherwise built lazily inside the job during session.start(); eager-initializing it
  // here (and the end-of-turn model, idempotently) moves that native load off the call's
  // critical path. A failure here must not kill the warm child — fall back to lazy init.
  prewarm: async () => {
    try {
      const localInference = await import('@livekit/local-inference');
      const { initVad, initEot } = localInference.default ?? localInference;
      initVad();
      initEot();
    } catch (error) {
      console.error('prewarm: model preload failed; continuing with lazy init', describeCause(error));
    }
  },
  entry: async (ctx) => {
    const roomName = ctx.room.name ?? ctx.job.room?.name ?? '';
    const backend = new BackendClient(config.backendApiUrl, config.internalApiToken);
    // The dispatcher creates the room before dispatching, and the SIP leg may already be dialing,
    // so every abort path has to delete it or a real person can be rung with no agent behind it.
    const discardRoom = async (): Promise<void> => {
      if (roomName) {
        await ctx.deleteRoom(roomName).catch(() => undefined);
      }
    };
    let metadata: ReturnType<typeof dispatchMetadataSchema.parse>;

    try {
      metadata = dispatchMetadataSchema.parse(JSON.parse(ctx.job.metadata));
    } catch (error) {
      console.error('Rejecting job with invalid dispatch metadata', {
        jobId: ctx.job.id,
        room: roomName,
        ...describeCause(error),
      });
      await discardRoom();
      ctx.shutdown('invalid_dispatch_metadata');
      return;
    }

    const expectedRoom = `call-${metadata.call_id}`;
    if (roomName !== expectedRoom) {
      await reportStartupFailure(backend, metadata.call_id, roomName, 'room_mismatch');
      await discardRoom();
      ctx.shutdown('room_mismatch');
      return;
    }

    let callContext;
    try {
      callContext = await backend.getCallContext(metadata.call_id);
      if (
        callContext.call_id !== metadata.call_id ||
        callContext.agent_version_id !== metadata.agent_version_id
      ) {
        throw new Error('dispatch metadata does not match call context');
      }
    } catch (error) {
      console.error('Could not load a valid call context', {
        callId: metadata.call_id,
        jobId: ctx.job.id,
        room: roomName,
        ...describeCause(error),
      });
      await reportStartupFailure(backend, metadata.call_id, roomName, 'invalid_call_context');
      await discardRoom();
      ctx.shutdown('invalid_call_context');
      return;
    }

    let providers;
    try {
      providers = createProviders(callContext);
    } catch (error) {
      console.error('Call context selected an unsupported provider', {
        callId: metadata.call_id,
        jobId: ctx.job.id,
        room: roomName,
        ...describeCause(error),
      });
      await reportStartupFailure(backend, metadata.call_id, roomName, 'unsupported_provider');
      await discardRoom();
      ctx.shutdown('unsupported_provider');
      return;
    }

    const completePrompt = buildPrompt(callContext);

    const agent = Agent.create({
      instructions: completePrompt,
      llm: providers.llm,
      tools: [
        llm.tool({
          name: 'confirm_human_answered',
          description:
            'Confirm that a live person is speaking, as soon as you recognize one and before responding to them. Use after an uncertain greeting or phone menu resolves to a real person. Never use for voicemail, recordings, automated menus, or call-screening assistants. This starts billing; do not announce it.',
          flags: llm.ToolFlag.IGNORE_ON_ENTER,
          execute: async () => {
            const confirmed = await confirmHuman();
            return confirmed
              ? 'Live person confirmed. Continue the conversation.'
              : 'Call ended. Do not speak.';
          },
        }),
        llm.tool({
          name: 'voicemail_detected',
          description:
            'End the call silently when you hear a voicemail greeting or a full/unconfigured mailbox, including after a transfer. Do not use for a live person, a phone menu, or call screening. Do not say anything before calling this tool.',
          flags: llm.ToolFlag.IGNORE_ON_ENTER,
          execute: async () => {
            await endSilently('voicemail_detected');
          },
        }),
        llm.tool({
          name: 'end_call',
          description:
            'End the phone call and hang up. It waits for any words you have already started saying to finish playing, then disconnects. Produce no other text when you call this.',
          flags: llm.ToolFlag.IGNORE_ON_ENTER,
          execute: async () => {
            await endCall();
            return 'Call ended.';
          },
        }),
      ],
    });
    const session = new voice.AgentSession({
      stt: providers.stt,
      tts: providers.tts,
      turnHandling: {
        turnDetection: new inference.TurnDetector(),
        interruption: { mode: 'adaptive' },
        preemptiveGeneration: { enabled: true },
      },
    });

    const state: {
      answeredAt?: number;
      transcript?: TranscriptCollector;
      maxDurationTimer?: NodeJS.Timeout;
      screening: boolean;
      closed: boolean;
      endingReason?: string;
    } = { screening: true, closed: false };
    let sessionFailed = false;
    let finalReport: Promise<void> | undefined;
    let humanConfirmation: Promise<boolean> | undefined;
    let detector: voice.AMD | undefined;
    let prediction: Promise<voice.AMDPredictionEvent | null> | undefined;
    let detectorClose: Promise<void> | undefined;
    const closeDetector = (): Promise<void> => {
      detectorClose ??= detector?.aclose() ?? Promise.resolve();
      return detectorClose;
    };

    const reportFinal = (failed: boolean, code: string, reason: string): Promise<void> => {
      if (finalReport === undefined) {
        const event: LifecycleEvent = {
          event_id: `${roomName}:final`,
          type: failed ? 'failed' : 'completed',
          room: roomName,
          occurred_at: new Date().toISOString(),
          ...(failed ? { failure_code: code } : {}),
          reason,
          transcript: { messages: state.transcript?.snapshot() ?? [] },
        };
        finalReport = backend.reportEvent(metadata.call_id, event);
      }
      return finalReport;
    };

    const endSilently = async (reason: string): Promise<void> => {
      if (state.closed || state.endingReason !== undefined) return;
      state.endingReason = reason;
      if (state.maxDurationTimer !== undefined) clearTimeout(state.maxDurationTimer);
      session.output.setAudioEnabled(false);
      session.pauseReplyAuthorization();
      // Start reporting before shutdown/room webhooks race to finalize the call.
      const report = reportFinal(true, reason, reason).catch(() =>
        console.error('Could not report silent call termination'),
      );
      session.interrupt({ force: true }).await.catch(() => undefined);
      // Do not drain queued speech or invoke the ordinary goodbye tool.
      session.shutdown({ drain: false, reason });
      await Promise.all([report, discardRoom(), closeDetector()]);
      ctx.shutdown(reason);
    };

    // Sentinel stored in state.endingReason for a clean, agent-initiated hang-up. It is not a
    // failure: reportFinal is called with failed=false below, and because reportFinal is
    // memoized, the Close handler / shutdown callback that also read state.endingReason only
    // re-invoke a no-op reportFinal, so they need no special-casing.
    const normalEndReason = 'agent_ended_call';

    // The agent decided the call is over. The model speaks its own closing line (per the
    // system prompt) before calling end_call, so this drains queued speech instead of
    // cutting it: the goodbye plays out, then the Close handler deletes the room and shuts
    // the job down. Recorded as completed (memoized, so the Close handler's later call is a
    // no-op).
    const endCall = async (): Promise<void> => {
      if (state.closed || state.endingReason !== undefined) return;
      state.endingReason = normalEndReason;
      if (state.maxDurationTimer !== undefined) clearTimeout(state.maxDurationTimer);
      const report = reportFinal(false, '', normalEndReason).catch(() =>
        console.error('Could not report completed call'),
      );
      session.shutdown({ drain: true, reason: normalEndReason });
      await Promise.all([report, closeDetector()]);
    };

    const confirmHuman = (): Promise<boolean> => {
      if (state.closed || state.endingReason !== undefined || state.answeredAt === undefined) {
        return Promise.resolve(false);
      }
      // Share the request across AMD and repeated tool calls. A stable event ID
      // also makes retries safe across processes and lost HTTP responses.
      humanConfirmation ??= (async () => {
        session.output.setAudioEnabled(false);
        session.pauseReplyAuthorization();
        try {
          await backend.confirmHuman(metadata.call_id, roomName);
        } catch {
          await endSilently('human_confirmation_failed');
          return false;
        }
        if (state.closed || state.endingReason !== undefined) return false;
        // Initial screening owns the greeting; a later tool may resume its reply.
        if (!state.screening) {
          session.output.setAudioEnabled(true);
          session.resumeReplyAuthorization();
        }
        return true;
      })();
      return humanConfirmation;
    };

    session.on(voice.AgentSessionEventTypes.ConversationItemAdded, (event) =>
      state.transcript?.add(event),
    );
    session.on(voice.AgentSessionEventTypes.Error, () => {
      sessionFailed = true;
    });
    session.on(voice.AgentSessionEventTypes.Close, (event) => {
      state.closed = true;
      if (state.maxDurationTimer !== undefined) {
        clearTimeout(state.maxDurationTimer);
      }
      const failed = state.endingReason !== undefined || sessionFailed || event.error !== null;
      const { code, reason } = describeSessionError(event.error);
      if (sessionFailed || event.error !== null) {
        console.error('Agent session ended with an error', {
          callId: metadata.call_id,
          jobId: ctx.job.id,
          room: roomName,
          code,
          reason,
        });
      }
      if (state.answeredAt !== undefined) {
        void reportFinal(
          failed,
          state.endingReason ?? (failed ? code : ''),
          state.endingReason ?? (failed ? reason : String(event.reason)),
        ).catch(() => console.error('Could not report final call lifecycle event'));
      }
      // Without this the SIP leg stays connected and the callee hears silence until they hang up.
      void discardRoom().then(() =>
        ctx.shutdown(state.endingReason ?? (failed ? code : 'session_closed')),
      );
    });
    ctx.addShutdownCallback(async () => {
      state.closed = true;
      if (state.maxDurationTimer !== undefined) {
        clearTimeout(state.maxDurationTimer);
      }
      await closeDetector();
      if (state.answeredAt !== undefined) {
        await reportFinal(
          state.endingReason !== undefined || sessionFailed,
          state.endingReason ?? (sessionFailed ? 'agent_session_error' : ''),
          state.endingReason ??
            (sessionFailed ? 'agent session ended with an error' : 'job shutdown'),
        );
      }
    });

    try {
      await session.start({
        agent,
        room: ctx.room,
        inputOptions: { noiseCancellation: audioEnhancement({ model: EnhancerModel.QuailVfS }) },
      });
      // Only legal once the session is running; keeps the agent silent until the callee answers.
      session.pauseReplyAuthorization();
      // AMD resumes reply authorization internally; keep audio muted independently
      // until its result and the backend's answered event have both been handled.
      session.output.setAudioEnabled(false);
      await ctx.connect();
      detector = new voice.AMD(session, {
        llm: providers.llm,
        stt: providers.stt,
        participantIdentity: callContext.sip_participant_identity,
        interruptOnMachine: true,
        waitUntilFinished: true,
        // execute() starts before dialing. Allow for the dial API's retry budget
        // as well as ringing; the answered-call timer bounds long greetings.
        detectionTimeoutMs: config.sipAnswerTimeoutMs + 60_000,
      });
      prediction = detector.execute().catch(() => {
        console.error('Could not classify the call greeting');
        return null;
      });
      // Dial only now. The dispatcher deliberately leaves the call undialed so that a slow
      // cold start delays the call instead of ringing someone into an empty room.
      try {
        await backend.dial(metadata.call_id, callContext.agent.max_call_seconds);
      } catch (error) {
        console.error('Backend refused to place the outbound call', {
          callId: metadata.call_id,
          jobId: ctx.job.id,
          room: roomName,
          ...describeCause(error),
        });
        throw new SIPCallError('dial_failed', 'the backend could not place the outbound call');
      }
      await waitForActiveSIPParticipant(
        ctx.room,
        callContext.sip_participant_identity,
        config.sipAnswerTimeoutMs,
      );
    } catch (error) {
      const failure =
        error instanceof SIPCallError
          ? error
          : new SIPCallError('agent_startup_error', 'agent could not start the call');
      await reportStartupFailure(
        backend,
        metadata.call_id,
        roomName,
        failure.code,
        failure.message,
      );
      await closeDetector();
      await ctx.deleteRoom(roomName).catch(() => undefined);
      ctx.shutdown(failure.code);
      return;
    }

    if (state.closed) return;
    state.answeredAt = Date.now();
    state.transcript = new TranscriptCollector(state.answeredAt);
    try {
      await backend.reportEvent(metadata.call_id, {
        event_id: `${roomName}:answered`,
        type: 'answered',
        room: roomName,
        occurred_at: new Date(state.answeredAt).toISOString(),
      });
    } catch {
      console.error('Could not persist answered state; ending call', { callId: metadata.call_id });
      await ctx.deleteRoom(roomName).catch(() => undefined);
      await closeDetector();
      ctx.shutdown('answered_event_failed');
      return;
    }

    if (state.closed || state.endingReason !== undefined) return;
    state.maxDurationTimer = setTimeout(() => {
      if (state.closed || state.endingReason !== undefined) return;
      if (state.screening) {
        void endSilently('voicemail_detection_timeout');
        return;
      }
      void (async () => {
        try {
          await session
            .say('I need to end this call now. Thank you for your time. Goodbye.', {
              allowInterruptions: false,
            })
            .waitForPlayout();
        } finally {
          await ctx.deleteRoom(roomName).catch(() => undefined);
          ctx.shutdown('max_call_duration');
        }
      })();
    }, callContext.agent.max_call_seconds * 1000);

    const result = await prediction;
    await closeDetector();
    if (state.closed || state.endingReason !== undefined) return;
    if (!result) {
      await endSilently('voicemail_detection_failed');
      return;
    }
    if (
      result.category === voice.AMDCategory.MACHINE_VM ||
      result.category === voice.AMDCategory.MACHINE_UNAVAILABLE
    ) {
      await endSilently(
        result.category === voice.AMDCategory.MACHINE_VM
          ? 'voicemail_detected'
          : 'voicemail_unavailable',
      );
      return;
    }
    // Clear any automatic reply generated while AMD was listening before greeting.
    session.pauseReplyAuthorization();
    await session.interrupt({ force: true }).await;
    if (state.closed || state.endingReason !== undefined) return;
    if (result.category === voice.AMDCategory.HUMAN && !(await confirmHuman())) return;
    state.screening = false;
    session.output.setAudioEnabled(true);
    session.resumeReplyAuthorization();
    if (callContext.agent.first_message?.trim()) {
      session.say(callContext.agent.first_message, { allowInterruptions: true });
    } else {
      session.generateReply({
        instructions:
          'You are connected to the person who answered. Greet them once, briefly say who you are calling on behalf of and why, then go straight into the call objective. Do not make small talk, do not ask whether they have time or can help, and do not address them as if they were the caller.',
        allowInterruptions: true,
      });
    }
  },
});

// A session error carries the provider that failed (`label`) and its message, which is far more
// actionable than the fixed string this used to report — an exhausted LLM quota, a TTS outage,
// and a dropped STT socket are all distinguishable.
// LLM/STT/TTS/realtime errors wrap the cause in `.error`; InterruptionDetectionError extends Error
// directly and carries its own `.message`. Accept both shapes.
type SessionError = { type: string; label: string; error?: Error; message?: string };

function describeSessionError(error: SessionError | null): { code: string; reason: string } {
  if (error === null) {
    return { code: 'agent_session_error', reason: 'agent session ended with an error' };
  }
  const message = error.error?.message ?? error.message ?? 'unknown error';
  return {
    code: error.type.slice(0, 255),
    reason: `${error.label}: ${message}`.slice(0, 1000),
  };
}

// Never include response bodies here: the call context carries caller and contact PII.
function describeCause(error: unknown): Record<string, string | number> {
  if (error instanceof BackendResponseError) {
    return { status: error.status, cause: error.message };
  }
  if (error instanceof Error) {
    return { cause: `${error.name}: ${error.message}` };
  }
  return { cause: String(error) };
}

async function reportStartupFailure(
  backend: BackendClient,
  callId: string,
  room: string,
  code: string,
  reason = 'agent could not start the call',
): Promise<void> {
  if (!room) {
    return;
  }
  await backend
    .reportEvent(callId, {
      event_id: `${room}:startup-failed`,
      type: 'failed',
      room,
      occurred_at: new Date().toISOString(),
      failure_code: code,
      reason,
    })
    .catch(() => console.error('Could not report call startup failure'));
}

cli.runApp(
  new ServerOptions({
    agent: fileURLToPath(import.meta.url),
    agentName: config.livekitAgentName,
  }),
);
