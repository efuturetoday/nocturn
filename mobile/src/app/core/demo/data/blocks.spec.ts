import { describe, expect, it } from 'vitest';
import { buildSnapshotMessages } from '../../services/chat-model';
import { blockVersions, versionsOf } from '../../../shared/blocks/versions';
import { BLOCKS_CHAT_ID, blocksChat } from './blocks';

describe('the demo chat with blocks', () => {
  it('has one block of every kind and a new version of the chart, each on its call, back through the app’s own fold', () => {
    const chat = blocksChat(Date.UTC(2026, 7, 7));
    expect(chat.meta.id).toBe(BLOCKS_CHAT_ID);
    const messages = buildSnapshotMessages(chat.messages, chat.tools);
    const answers = messages.filter((m) => m.role === 'assistant');
    expect(answers.map((m) => m.tools[0].blocks?.[0].kind)).toEqual(['chart', 'chart', 'table', 'diagram', 'html']);
    expect(answers.every((m) => m.tools[0].tool.startsWith('show_'))).toBe(true);
    const [first, second] = answers.map((m) => m.tools[0].blocks![0]);
    expect(versionsOf(blockVersions(messages), first)).toEqual([first, second]);
  });

  it('holds bodies of the forms their kinds name', () => {
    const blocks = blocksChat(0).tools.map((t) => t[0].blocks![0]);
    expect(() => JSON.parse(blocks[0].body)).not.toThrow();
    expect(() => JSON.parse(blocks[1].body)).not.toThrow();
    expect(JSON.parse(blocks[2].body).rows).toHaveLength(6);
    expect(blocks[3].body.startsWith('flowchart')).toBe(true);
    expect(blocks[4].body).toContain('<script>');
  });
});
