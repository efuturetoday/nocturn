import type { Block } from '../../core/protocol/nocturn-protocol';
import type { ChatMessageView } from '../../core/services/chat-view';

/**
 * A chat's blocks grouped into versions (ADR-33). A block that names an earlier one in `replaces` is a
 * new version of it, whatever either one's kind: the chat draws the group as one box where the newest
 * stands, and every earlier version, still where the transcript has it, as a line pointing there.
 * Nothing is rewritten: the transcript keeps every version, and this only reads it.
 *
 * The map is keyed by block id, and every member of a group maps to the same list, oldest first. A
 * block without an id, or one that names no block before it, is a group of its own and not in the map.
 */
export type BlockVersions = ReadonlyMap<string, readonly Block[]>;

export const NO_VERSIONS: BlockVersions = new Map();

/** Every block of the chat's messages, in transcript order, grouped by what each replaces. */
export function blockVersions(messages: readonly Pick<ChatMessageView, 'tools'>[]): BlockVersions {
  const groups = new Map<string, Block[]>();
  for (const m of messages)
    for (const t of m.tools)
      for (const b of t.blocks ?? []) {
        if (!b.id || groups.has(b.id)) continue;
        const group = (b.replaces && groups.get(b.replaces)) || [];
        group.push(b);
        groups.set(b.id, group);
      }
  for (const [id, group] of groups) if (group.length < 2) groups.delete(id);
  return groups;
}

const ALONE: readonly Block[] = [];

/** The versions `block` is one of, oldest first; none (the same empty list) when it has none. */
export function versionsOf(versions: BlockVersions, block: Block): readonly Block[] {
  return (block.id && versions.get(block.id)) || ALONE;
}
