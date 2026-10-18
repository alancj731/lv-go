import { EventEmitter } from 'node:events';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { callContext } from './test-fixtures.ts';

const mocks = vi.hoisted(() => ({
  getCallContext: vi.fn(),
  dial: vi.fn(),
  reportEvent: vi.fn(),
  confirmHuman: vi.fn(),
  waitForAnswer: vi.fn(),
  predict: vi.fn(),
  closeDetector: vi.fn(),
  detectorOptions: vi.fn(),
  createAgent: vi.fn(),
  session: undefined as any,
}));

class FakeSession extends EventEmitter {
  audioEnabled = true;
  output = {
    setAudioEnabled: vi.fn((enabled: boolean) => {
      this.audioEnabled = enabled;
    }),
  };
  start = vi.fn().mockResolvedValue(undefined);
  pauseReplyAuthorization = vi.fn();
  resumeReplyAuthorization = vi.fn();
  interrupt = vi.fn(() => ({ await: Promise.resolve() }));
  say = vi.fn(() => ({ waitForPlayout: () => Promise.resolve() }));
  generateReply = vi.fn();
  shutdown = vi.fn(({ reason }: { reason: string }) => {
    this.emit('close', { reason, error: null });
  });
}

vi.mock('@livekit/agents', () => ({
  Agent: { create: mocks.createAgent },
  ServerOptions: class {},
  cli: { runApp: vi.fn() },
  defineAgent: (agent: unknown) => agent,
  inference: { TurnDetector: class {} },
  llm: { tool: (tool: unknown) => tool, ToolFlag: { IGNORE_ON_ENTER: 1 } },
  voice: {
    AgentSession: class {
      constructor() {
        return mocks.session;
      }
    },
    AgentSessionEventTypes: {
      ConversationItemAdded: 'conversation_item_added',
      Error: 'error',
      Close: 'close',
    },
    AMDCategory: {
      HUMAN: 'human',
      MACHINE_VM: 'machine-vm',
      MACHINE_UNAVAILABLE: 'machine-unavailable',
    },
    AMD: class {
      constructor(_session: unknown, options: unknown) {
        mocks.detectorOptions(options);
      }
      // Model the SDK's automatic authorization resume, including when AMD fails.
      execute = () => mocks.predict().finally(() => mocks.session.resumeReplyAuthorization());
      aclose = mocks.closeDetector;
    },
  },
}));
vi.mock('@livekit/plugins-ai-coustics', () => ({
  EnhancerModel: { QuailVfS: 'test' },
  audioEnhancement: () => ({}),
}));
vi.mock('./config.ts', () => ({ loadConfig: () => ({ sipAnswerTimeoutMs: 90_000 }) }));
vi.mock('./providers.ts', () => ({
  createProviders: () => ({ llm: 'llm', stt: 'stt', tts: 'tts' }),
}));
vi.mock('./telephony.ts', () => ({
  SIPCallError: class extends Error {},
  waitForActiveSIPParticipant: mocks.waitForAnswer,
}));
vi.mock('./api-client.ts', () => ({
  BackendResponseError: class extends Error {},
  BackendClient: class {
    getCallContext = mocks.getCallContext;
    dial = mocks.dial;
    reportEvent = mocks.reportEvent;
    confirmHuman = mocks.confirmHuman;
  },
}));

import agent from './main.ts';

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (error: Error) => void;
  const promise = new Promise<T>((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return { promise, resolve, reject };
}

function job() {
  const context = callContext();
  const callbacks: Array<() => Promise<void>> = [];
  return {
    room: { name: `call-${context.call_id}` },
    job: {
      id: 'job',
      metadata: JSON.stringify({
        call_id: context.call_id,
        agent_version_id: context.agent_version_id,
      }),
    },
    connect: vi.fn().mockResolvedValue(undefined),
    deleteRoom: vi.fn().mockResolvedValue(undefined),
    shutdown: vi.fn(),
    addShutdownCallback: (callback: () => Promise<void>) => callbacks.push(callback),
    callbacks,
  };
}

function start(ctx: ReturnType<typeof job>) {
  return agent.entry(ctx as unknown as Parameters<typeof agent.entry>[0]);
}

function finalEvents() {
  return mocks.reportEvent.mock.calls
    .map(([, event]) => event)
    .filter((event) => event.type === 'completed' || event.type === 'failed');
}

beforeEach(() => {
  vi.useFakeTimers();
  vi.resetAllMocks();
  mocks.session = new FakeSession();
  mocks.getCallContext.mockResolvedValue(callContext());
  mocks.dial.mockResolvedValue(undefined);
  mocks.waitForAnswer.mockResolvedValue(undefined);
  mocks.reportEvent.mockResolvedValue(undefined);
  mocks.confirmHuman.mockResolvedValue(undefined);
  mocks.closeDetector.mockResolvedValue(undefined);
  mocks.predict.mockResolvedValue({ category: 'human' });
  vi.spyOn(console, 'error').mockImplementation(() => undefined);
});

afterEach(() => {
  vi.clearAllTimers();
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe('outbound voicemail handling', () => {
  it.each([
    ['machine-vm', 'voicemail_detected'],
    ['machine-unavailable', 'voicemail_unavailable'],
  ])(
    'ends %s silently and preserves one final event across close/shutdown',
    async (category, reason) => {
      const ctx = job();
      mocks.predict.mockResolvedValue({ category });
      await start(ctx);
      for (const callback of ctx.callbacks) await callback();

      expect(mocks.session.say).not.toHaveBeenCalled();
      expect(mocks.session.generateReply).not.toHaveBeenCalled();
      expect(mocks.session.audioEnabled).toBe(false);
      expect(mocks.session.interrupt).toHaveBeenCalledWith({ force: true });
      expect(mocks.session.shutdown).toHaveBeenCalledWith({ drain: false, reason });
      expect(ctx.deleteRoom).toHaveBeenCalledWith(ctx.room.name);
      expect(finalEvents()).toEqual([
        expect.objectContaining({ type: 'failed', failure_code: reason, reason }),
      ]);
      expect(mocks.reportEvent.mock.calls[0]?.[1].type).toBe('answered');
      expect(mocks.closeDetector).toHaveBeenCalledTimes(1);
      await vi.advanceTimersByTimeAsync(1_000_000);
      expect(mocks.session.say).not.toHaveBeenCalled();
    },
  );

  it.each(['human', 'machine-ivr', 'uncertain'])('allows %s to continue', async (category) => {
    const ctx = job();
    mocks.predict.mockResolvedValue({ category });
    await start(ctx);
    expect(mocks.session.audioEnabled).toBe(true);
    expect(mocks.session.say).toHaveBeenCalledWith(callContext().agent.first_message, {
      allowInterruptions: true,
    });
    expect(ctx.deleteRoom).not.toHaveBeenCalled();
    expect(finalEvents()).toEqual([]);
    expect(mocks.closeDetector).toHaveBeenCalledTimes(1);
    expect(mocks.confirmHuman).toHaveBeenCalledTimes(category === 'human' ? 1 : 0);
  });

  it('greets via generateReply when no first_message is configured, without treating the answerer as the caller', async () => {
    const ctx = job();
    mocks.getCallContext.mockResolvedValue(
      callContext({ agent: { ...callContext().agent, first_message: '' } }),
    );
    mocks.predict.mockResolvedValue({ category: 'human' });
    await start(ctx);
    expect(mocks.session.say).not.toHaveBeenCalled();
    expect(mocks.session.generateReply).toHaveBeenCalledWith({
      instructions:
        'You are connected to the person who answered. Greet them once, briefly say who you are calling on behalf of and why, then go straight into the call objective. Do not make small talk, do not ask whether they have time or can help, and do not address them as if they were the caller.',
      allowInterruptions: true,
    });
  });

  it('ends silently if initial human confirmation cannot be persisted', async () => {
    const ctx = job();
    mocks.predict.mockResolvedValue({ category: 'human' });
    mocks.confirmHuman.mockRejectedValue(new Error('backend unavailable'));
    await start(ctx);
    expect(mocks.session.say).not.toHaveBeenCalled();
    expect(mocks.session.audioEnabled).toBe(false);
    expect(finalEvents()[0]).toMatchObject({ failure_code: 'human_confirmation_failed' });
    expect(ctx.deleteRoom).toHaveBeenCalled();
  });

  it('starts detection before dialing and stays muted until a verdict', async () => {
    const ctx = job();
    const pending = deferred<{ category: string }>();
    mocks.predict.mockReturnValue(pending.promise);
    const run = start(ctx);
    await vi.advanceTimersByTimeAsync(0);
    expect(mocks.predict.mock.invocationCallOrder[0]).toBeLessThan(
      mocks.dial.mock.invocationCallOrder[0]!,
    );
    expect(mocks.detectorOptions).toHaveBeenCalledWith(
      expect.objectContaining({
        participantIdentity: callContext().sip_participant_identity,
        llm: 'llm',
        stt: 'stt',
        waitUntilFinished: true,
        interruptOnMachine: true,
        detectionTimeoutMs: 150_000,
      }),
    );
    expect(mocks.session.audioEnabled).toBe(false);
    expect(mocks.session.say).not.toHaveBeenCalled();
    pending.resolve({ category: 'machine-vm' });
    await run;
    expect(mocks.session.say).not.toHaveBeenCalled();
  });

  it('keeps audio muted when AMD resumes authorization before answer persistence finishes', async () => {
    const ctx = job();
    const answered = deferred<void>();
    mocks.reportEvent.mockImplementation((_id, event) =>
      event.type === 'answered' ? answered.promise : Promise.resolve(),
    );
    const run = start(ctx);
    await vi.advanceTimersByTimeAsync(0);
    expect(mocks.session.resumeReplyAuthorization).toHaveBeenCalled();
    expect(mocks.session.audioEnabled).toBe(false);
    expect(mocks.session.say).not.toHaveBeenCalled();
    answered.resolve();
    await run;
    expect(mocks.session.audioEnabled).toBe(true);
  });

  it('ends silently on a detection error', async () => {
    const ctx = job();
    mocks.predict.mockRejectedValue(new Error('classifier unavailable'));
    await start(ctx);
    expect(mocks.session.say).not.toHaveBeenCalled();
    expect(mocks.session.audioEnabled).toBe(false);
    expect(finalEvents()[0]).toMatchObject({ failure_code: 'voicemail_detection_failed' });
    expect(ctx.deleteRoom).toHaveBeenCalled();
  });

  it('does not wait for backend retries before silencing and disconnecting', async () => {
    const ctx = job();
    const final = deferred<void>();
    mocks.predict.mockResolvedValue({ category: 'machine-vm' });
    mocks.reportEvent.mockImplementation((_id, event) =>
      event.type === 'answered' ? Promise.resolve() : final.promise,
    );
    const run = start(ctx);
    await vi.advanceTimersByTimeAsync(0);
    expect(mocks.session.shutdown).toHaveBeenCalled();
    expect(ctx.deleteRoom).toHaveBeenCalled();
    expect(mocks.session.audioEnabled).toBe(false);
    final.resolve();
    await run;
  });

  it('closes the detector and never greets after dialing fails', async () => {
    const ctx = job();
    mocks.dial.mockRejectedValue(new Error('dial failed'));
    await start(ctx);
    expect(mocks.closeDetector).toHaveBeenCalledTimes(1);
    expect(mocks.session.say).not.toHaveBeenCalled();
    expect(ctx.deleteRoom).toHaveBeenCalled();
  });

  it('never greets if the answered event cannot be saved', async () => {
    const ctx = job();
    mocks.reportEvent.mockRejectedValue(new Error('backend unavailable'));
    await start(ctx);
    expect(mocks.session.say).not.toHaveBeenCalled();
    expect(mocks.session.audioEnabled).toBe(false);
    expect(mocks.closeDetector).toHaveBeenCalledTimes(1);
    expect(ctx.deleteRoom).toHaveBeenCalled();
  });

  it('still disconnects voicemail when final reporting fails', async () => {
    const ctx = job();
    mocks.predict.mockResolvedValue({ category: 'machine-vm' });
    mocks.reportEvent.mockImplementation((_id, event) =>
      event.type === 'answered'
        ? Promise.resolve()
        : Promise.reject(new Error('backend unavailable')),
    );
    await start(ctx);
    expect(mocks.session.audioEnabled).toBe(false);
    expect(mocks.session.say).not.toHaveBeenCalled();
    expect(ctx.deleteRoom).toHaveBeenCalled();
    expect(ctx.shutdown).toHaveBeenCalledWith('voicemail_detected');
  });

  it('does not resume a call that closed while detection was pending', async () => {
    const ctx = job();
    const pending = deferred<{ category: string }>();
    mocks.predict.mockReturnValue(pending.promise);
    const run = start(ctx);
    await vi.advanceTimersByTimeAsync(0);
    mocks.session.emit('close', { reason: 'disconnected', error: null });
    pending.resolve({ category: 'uncertain' });
    await run;
    expect(mocks.session.say).not.toHaveBeenCalled();
    expect(mocks.session.audioEnabled).toBe(false);
  });

  it('ends silently if the call limit is reached while still classifying', async () => {
    const ctx = job();
    const pending = deferred<{ category: string }>();
    mocks.predict.mockReturnValue(pending.promise);
    mocks.closeDetector.mockImplementation(async () => pending.reject(new Error('AMD closed')));
    const run = start(ctx);
    await vi.advanceTimersByTimeAsync(900_000);
    await run;
    expect(mocks.session.say).not.toHaveBeenCalled();
    expect(finalEvents()[0]).toMatchObject({ failure_code: 'voicemail_detection_timeout' });
  });

  it('offers a silent hangup tool for voicemail reached after an initial human greeting', async () => {
    const ctx = job();
    await start(ctx);
    const tool = mocks.createAgent.mock.calls[0]?.[0].tools.find(
      (tool: { name: string }) => tool.name === 'voicemail_detected',
    );
    expect(tool).toBeDefined();
    await tool.execute();
    await tool.execute();
    for (const callback of ctx.callbacks) await callback();
    expect(mocks.session.audioEnabled).toBe(false);
    expect(mocks.session.say).toHaveBeenCalledTimes(1); // Only the original greeting.
    expect(finalEvents()).toHaveLength(1);
    expect(finalEvents()[0]).toMatchObject({ failure_code: 'voicemail_detected' });
    expect(mocks.session.shutdown).toHaveBeenCalledWith({
      drain: false,
      reason: 'voicemail_detected',
    });
  });

  it('offers one idempotent human-confirmation request after an uncertain greeting', async () => {
    const ctx = job();
    mocks.predict.mockResolvedValue({ category: 'uncertain' });
    await start(ctx);
    const tool = mocks.createAgent.mock.calls[0]?.[0].tools.find(
      (candidate: { name: string }) => candidate.name === 'confirm_human_answered',
    );
    expect(tool).toBeDefined();
    await expect(tool.execute()).resolves.toContain('confirmed');
    await expect(tool.execute()).resolves.toContain('confirmed');
    expect(mocks.confirmHuman).toHaveBeenCalledTimes(1);
    expect(mocks.confirmHuman).toHaveBeenCalledWith(callContext().call_id, ctx.room.name);
    expect(mocks.session.audioEnabled).toBe(true);
  });

  it('drains the model closing line then hangs up and reports one completed event when end_call is invoked', async () => {
    const ctx = job();
    await start(ctx);
    const tool = mocks.createAgent.mock.calls[0]?.[0].tools.find(
      (candidate: { name: string }) => candidate.name === 'end_call',
    );
    expect(tool).toBeDefined();
    await tool.execute();
    await tool.execute();
    for (const callback of ctx.callbacks) await callback();

    // The tool speaks nothing itself; the goodbye is the model's own turn, drained before close.
    expect(mocks.session.say).toHaveBeenCalledTimes(1); // Only the original greeting.
    expect(mocks.session.shutdown).toHaveBeenCalledWith({ drain: true, reason: 'agent_ended_call' });
    expect(ctx.deleteRoom).toHaveBeenCalledWith(ctx.room.name);
    expect(ctx.shutdown).toHaveBeenCalledWith('agent_ended_call');
    expect(finalEvents()).toHaveLength(1);
    expect(finalEvents()[0]).toMatchObject({ type: 'completed', reason: 'agent_ended_call' });
    expect(finalEvents()[0].failure_code).toBeUndefined();
  });
});
