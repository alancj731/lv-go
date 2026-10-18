import type { voice } from '@livekit/agents';
import type { TranscriptMessage } from './schemas.ts';

export class TranscriptCollector {
  private readonly messages: TranscriptMessage[] = [];
  private readonly ids = new Set<string>();
  private readonly answeredAt: number;

  constructor(answeredAt: number) {
    this.answeredAt = answeredAt;
  }

  add(event: voice.ConversationItemAddedEvent): void {
    if (event.item.type !== 'message') {
      return;
    }
    const { item } = event;
    if ((item.role !== 'user' && item.role !== 'assistant') || this.ids.has(item.id)) {
      return;
    }
    const text = item.textContent?.trim();
    if (!text) {
      return;
    }
    this.ids.add(item.id);
    if (this.messages.length < 2000) {
      this.messages.push({
        role: item.role,
        text: text.slice(0, 20_000),
        timestamp_ms: Math.max(0, Math.round(event.createdAt - this.answeredAt)),
      });
    }
  }

  snapshot(): TranscriptMessage[] {
    return this.messages.map((message) => ({ ...message }));
  }
}
