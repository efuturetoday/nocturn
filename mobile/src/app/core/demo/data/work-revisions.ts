/**
 * An item's revisions in the demo, as the daemon keeps them (ADR-32): a revision whenever what an
 * item says changes — title, type, data field by field, body, collection, place, time, attachments —
 * never for its status; the item as made is revision 1; a restore is a new revision noted
 * "restored rev N". The labels come from the type's layout, as the daemon's do.
 */

import type {
  WorkCollection,
  WorkFieldChange,
  WorkItem,
  WorkRevision,
  WorkType,
} from '../../protocol/nocturn-protocol';

type Data = { [key: string]: unknown };

/** One kept version: the item as it read, and what the change was. */
interface Kept {
  rev: number;
  at: string;
  by: string;
  note?: string;
  changed: string[];
  item: WorkItem;
}

const CAP = 50;
const FIELDS = ['title', 'type', 'data', 'body', 'collection', 'place', 'remind', 'attachments'] as const;
const LABELS: Record<string, string> = {
  title: 'Title',
  type: 'Type',
  data: 'Data',
  body: 'Body',
  collection: 'Collection',
  place: 'Place',
  remind: 'Time',
  attachments: 'Attachments',
};

function value(it: WorkItem, key: string): unknown {
  if (key.startsWith('data/')) return (it.data as Data | undefined)?.[key.slice(5)];
  switch (key) {
    case 'remind':
      return it.remindAt;
    case 'attachments':
      return it.attachments.length ? it.attachments : undefined;
    default:
      return (it as unknown as Data)[key] || undefined;
  }
}

/** The JSON of a value with its keys sorted, so a reordered object is no change. */
function canon(v: unknown): string {
  if (v === undefined || v === null) return '';
  if (Array.isArray(v)) return `[${v.map(canon).join(',')}]`;
  if (typeof v === 'object') {
    const o = v as Data;
    return `{${Object.keys(o)
      .sort()
      .map((k) => `${k}:${canon(o[k])}`)
      .join(',')}}`;
  }
  return JSON.stringify(v);
}

/** The keys of the fields that differ between two versions of an item. */
export function changedFields(a: WorkItem, b: WorkItem): string[] {
  const out: string[] = [];
  for (const f of FIELDS) {
    if (f === 'data') {
      const keys = [...new Set([...Object.keys(a.data ?? {}), ...Object.keys(b.data ?? {})])].sort();
      out.push(...keys.map((k) => `data/${k}`).filter((k) => canon(value(a, k)) !== canon(value(b, k))));
    } else if (canon(value(a, f)) !== canon(value(b, f))) {
      out.push(f);
    }
  }
  return out;
}

function label(type: WorkType | undefined, key: string): string {
  if (key.startsWith('data/')) {
    const path = `/${key.slice(5)}`;
    for (const b of type?.layout ?? []) {
      if (b.path === path && b.label) return b.label;
      const f = b.facts?.find((x) => x.path === path);
      if (f) return f.label;
    }
    const name = key
      .slice(5)
      .replace(/([A-Z])/g, ' $1')
      .toLowerCase();
    return name.charAt(0).toUpperCase() + name.slice(1);
  }
  if (key === 'body') {
    const md = type?.layout.find((b) => b.block === 'markdown' && !b.path && b.label);
    if (md?.label) return md.label;
  }
  return LABELS[key] ?? key;
}

function text(v: unknown): string {
  if (v === undefined || v === null) return '';
  if (typeof v === 'string') return v;
  if (typeof v === 'boolean') return v ? 'yes' : 'no';
  if (typeof v === 'number') return String(v);
  if (Array.isArray(v)) return v.map(text).join('\n');
  const o = v as Data;
  const keys = Object.keys(o).sort();
  const parts = keys.filter((k) => typeof o[k] !== 'boolean').map((k) => text(o[k]));
  const flags = keys.filter((k) => o[k] === true);
  return [...parts.filter(Boolean), ...flags].join(' · ');
}

function fieldText(it: WorkItem, key: string, collections: WorkCollection[], types: WorkType[]): string {
  switch (key) {
    case 'collection':
      return collections.find((c) => c.id === it.collection)?.name ?? it.collection ?? '';
    case 'type':
      return types.find((t) => t.name === it.type)?.label ?? it.type;
    case 'attachments':
      return it.attachments.map((a) => `${a.name || a.ref.slice(0, 12)} (${a.mime})`).join('\n');
  }
  return text(value(it, key));
}

/** The revisions of every item of the demo. */
export class DemoRevisions {
  private readonly kept = new Map<string, Kept[]>();

  /** Keep the change from before to after when what the item says changed. */
  record(before: WorkItem | undefined, after: WorkItem, by: string, at: string): void {
    if (!before) return;
    const changed = changedFields(before, after);
    if (!changed.length) return;
    const list = this.kept.get(after.id) ?? [
      { rev: 1, at: before.created, by: before.by ?? 'owner', changed: [], item: before },
    ];
    const added = after.history
      .slice(before.history.length)
      .reverse()
      .find((h) => h.note);
    list.push({ rev: list[list.length - 1].rev + 1, at, by, note: added?.note, changed, item: after });
    this.kept.set(after.id, list.slice(-CAP));
  }

  /** The kept version rev of an item. */
  get(it: WorkItem, rev: number): WorkItem | undefined {
    return this.of(it).find((k) => k.rev === rev)?.item;
  }

  /** An item's revisions, newest first, as `work.revisions` carries them. */
  list(it: WorkItem, types: WorkType[], collections: WorkCollection[]): WorkRevision[] {
    const kept = this.of(it);
    return kept
      .map((k, i): WorkRevision => {
        const type = types.find((t) => t.name === k.item.type);
        const before = kept[i - 1]?.item;
        const changes: WorkFieldChange[] = before
          ? k.changed.map((field) => ({
              field,
              label: label(type, field),
              old: fieldText(before, field, collections, types),
              new: fieldText(k.item, field, collections, types),
            }))
          : [];
        const labels = [...new Set(k.changed.map((f) => label(type, f)))];
        return {
          rev: k.rev,
          at: k.at,
          by: k.by,
          byLabel: byLabel(k.by),
          ...(k.note ? { note: k.note } : {}),
          summary: labels.length
            ? labels.slice(0, 3).join(', ') + (labels.length > 3 ? ` +${labels.length - 3}` : '')
            : 'Made',
          ...(changedFields(it, k.item).length ? {} : { current: true }),
          changes,
          item: { ...it, ...content(k.item), history: [] },
        };
      })
      .reverse();
  }

  private of(it: WorkItem): Kept[] {
    return this.kept.get(it.id) ?? [{ rev: 1, at: it.created, by: it.by ?? 'owner', changed: [], item: it }];
  }
}

/** What a revision keeps of an item: its content, never its workflow. */
export function content(it: WorkItem): Partial<WorkItem> {
  return {
    title: it.title,
    type: it.type,
    data: it.data,
    body: it.body,
    collection: it.collection,
    place: it.place,
    remindAt: it.remindAt,
    attachments: it.attachments,
  };
}

function byLabel(by: string): string {
  if (!by || by === 'owner') return 'You';
  if (by.startsWith('agent:')) return by.slice(6);
  if (by.startsWith('chat') || by === 'voice') return 'Assistant';
  return by;
}
