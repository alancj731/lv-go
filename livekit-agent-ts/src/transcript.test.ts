import { ChatMessage, voice } from '@livekit/agents';
import { describe, expect, it } from 'vitest';
import { TranscriptCollector } from './transcript.ts';

describe('TranscriptCollector', () => {
  it('captures only user and assistant text once with relative timestamps', () => {
    const collector = new TranscriptCollector(1000);
    const message = ChatMessage.create({ id: 'message-1', role: 'user', content: ' Hello ' });
    const event = voice.createConversationItemAddedEvent(message, 1250);
    collector.add(event);
    collector.add(event);
    collector.add(
      voice.createConversationItemAddedEvent(
        ChatMessage.create({ id: 'system-1', role: 'system', content: 'hidden' }),
        1300,
      ),
    );
    expect(collector.snapshot()).toEqual([{ role: 'user', text: 'Hello', timestamp_ms: 250 }]);
  });
});
