import type { RemoteParticipant, Room } from '@livekit/rtc-node';
import { RoomEvent } from '@livekit/rtc-node';

type ParticipantLike = Pick<RemoteParticipant, 'identity' | 'attributes' | 'disconnectReason'>;

export type RoomLike = {
  remoteParticipants: Map<string, ParticipantLike>;
  on(event: RoomEvent, listener: (...args: any[]) => void): unknown;
  off(event: RoomEvent, listener: (...args: any[]) => void): unknown;
};

export class SIPCallError extends Error {
  readonly code: string;

  constructor(code: string, message: string) {
    super(message);
    this.code = code;
  }
}

export async function waitForActiveSIPParticipant(
  room: Room,
  identity: string,
  timeoutMs: number,
): Promise<RemoteParticipant> {
  return waitForSIPParticipant(room, identity, timeoutMs) as Promise<RemoteParticipant>;
}

export function waitForSIPParticipant(
  room: RoomLike,
  identity: string,
  timeoutMs: number,
): Promise<ParticipantLike> {
  return new Promise((resolve, reject) => {
    let participant = findParticipant(room, identity);

    const cleanup = () => {
      clearTimeout(timeout);
      room.off(RoomEvent.ParticipantConnected, onConnected);
      room.off(RoomEvent.ParticipantDisconnected, onDisconnected);
      room.off(RoomEvent.ParticipantAttributesChanged, onAttributesChanged);
    };
    const succeedIfActive = (candidate: ParticipantLike): boolean => {
      const status = candidate.attributes['sip.callStatus'];
      if (status === 'active') {
        cleanup();
        resolve(candidate);
        return true;
      }
      if (status === 'hangup') {
        cleanup();
        reject(new SIPCallError('sip_hangup', 'SIP call ended before it became active'));
        return true;
      }
      return false;
    };
    const onConnected = (candidate: ParticipantLike) => {
      if (candidate.identity === identity) {
        participant = candidate;
        succeedIfActive(candidate);
      }
    };
    const onDisconnected = (candidate: ParticipantLike) => {
      if (candidate.identity === identity) {
        cleanup();
        reject(
          new SIPCallError(
            'sip_disconnected',
            `SIP participant disconnected before answer${candidate.disconnectReason === undefined ? '' : `: ${candidate.disconnectReason}`}`,
          ),
        );
      }
    };
    const onAttributesChanged = (_changed: Record<string, string>, candidate: ParticipantLike) => {
      if (candidate.identity === identity) {
        participant = candidate;
        succeedIfActive(candidate);
      }
    };
    const timeout = setTimeout(() => {
      cleanup();
      reject(new SIPCallError('answer_timeout', 'SIP participant did not answer before timeout'));
    }, timeoutMs);

    room.on(RoomEvent.ParticipantConnected, onConnected);
    room.on(RoomEvent.ParticipantDisconnected, onDisconnected);
    room.on(RoomEvent.ParticipantAttributesChanged, onAttributesChanged);

    if (participant !== undefined) {
      succeedIfActive(participant);
    }
  });
}

function findParticipant(room: RoomLike, identity: string): ParticipantLike | undefined {
  for (const participant of room.remoteParticipants.values()) {
    if (participant.identity === identity) {
      return participant;
    }
  }
  return undefined;
}
