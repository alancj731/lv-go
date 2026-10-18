import { RoomEvent } from '@livekit/rtc-node';
import { EventEmitter } from 'node:events';
import { describe, expect, it, vi } from 'vitest';
import { SIPCallError, waitForSIPParticipant } from './telephony.ts';
import type { RoomLike } from './telephony.ts';

type FakeParticipant = {
  identity: string;
  attributes: Record<string, string>;
  disconnectReason: undefined;
};

class FakeRoom extends EventEmitter implements RoomLike {
  remoteParticipants = new Map<string, FakeParticipant>();

  override on(event: RoomEvent, listener: (...args: any[]) => void): this {
    return super.on(event, listener);
  }

  override off(event: RoomEvent, listener: (...args: any[]) => void): this {
    return super.off(event, listener);
  }
}

describe('waitForSIPParticipant', () => {
  it('returns an already-active participant', async () => {
    const room = new FakeRoom();
    const participant = {
      identity: 'sip-call',
      attributes: { 'sip.callStatus': 'active' },
      disconnectReason: undefined,
    };
    room.remoteParticipants.set(participant.identity, participant);
    await expect(waitForSIPParticipant(room, participant.identity, 1000)).resolves.toBe(
      participant,
    );
  });

  it('waits for the active attribute and rejects a pre-answer disconnect', async () => {
    const room = new FakeRoom();
    const participant = {
      identity: 'sip-call',
      attributes: { 'sip.callStatus': 'dialing' },
      disconnectReason: undefined,
    };
    room.remoteParticipants.set(participant.identity, participant);
    const active = waitForSIPParticipant(room, participant.identity, 1000);
    participant.attributes['sip.callStatus'] = 'active';
    room.emit(RoomEvent.ParticipantAttributesChanged, { 'sip.callStatus': 'active' }, participant);
    await expect(active).resolves.toBe(participant);

    const secondRoom = new FakeRoom();
    const disconnected = waitForSIPParticipant(secondRoom, participant.identity, 1000);
    secondRoom.emit(RoomEvent.ParticipantDisconnected, participant);
    await expect(disconnected).rejects.toBeInstanceOf(SIPCallError);
  });

  it('times out deterministically', async () => {
    vi.useFakeTimers();
    const room = new FakeRoom();
    const pending = waitForSIPParticipant(room, 'sip-call', 90_000);
    const assertion = expect(pending).rejects.toMatchObject({ code: 'answer_timeout' });
    await vi.advanceTimersByTimeAsync(90_000);
    await assertion;
    vi.useRealTimers();
  });
});
