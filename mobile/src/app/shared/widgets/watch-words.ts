/**
 * What a watch does, in words (ADR-38): the condition it decides after a run and the actions it then
 * runs. Accepting a watch accepts these too (its request's hash covers them), and they create and
 * notify with no call of the tree, so the review sheet says them beside the calls.
 *
 * Read from the watch's description as `widget.list` sends it (`Widget.spec`: `when`, one variant;
 * `then`, a list of them). A kind this does not know is said by its name, never left out.
 */

/** A watch's condition and its actions, one line each. */
export interface WatchWords {
  when: string;
  then: string[];
}

type Config = Record<string, unknown>;

/** The one key of a variant (`{"threshold": {...}}`) and its configuration. */
function variant(v: unknown): [string, Config] | null {
  if (!v || typeof v !== 'object' || Array.isArray(v)) return null;
  const [entry] = Object.entries(v as Record<string, unknown>);
  if (!entry) return null;
  const [kind, cfg] = entry;
  return [kind, cfg && typeof cfg === 'object' && !Array.isArray(cfg) ? (cfg as Config) : {}];
}

const str = (v: unknown): string => (typeof v === 'string' ? v : v === undefined ? '' : JSON.stringify(v));

const OPS: Record<string, string> = {
  eq: 'is',
  ne: 'is not',
  lt: 'is below',
  le: 'is at most',
  gt: 'is above',
  ge: 'is at least',
  contains: 'contains',
  in: 'is one of',
};

function comparison(c: unknown): string {
  const o = (c && typeof c === 'object' ? c : {}) as Config;
  const to = Array.isArray(o['to']) ? (o['to'] as unknown[]).map(str).join(', ') : str(o['to']);
  return `${str(o['value'])} ${OPS[str(o['op'])] ?? str(o['op'])} ${to}`;
}

/** The condition: "price goes below 1.65", "status changes", "status is delivered". */
export function conditionWords(when: unknown): string {
  const v = variant(when);
  if (!v) return 'Nothing';
  const [kind, c] = v;
  const every = c['everyRun'] ? ', on every run' : '';
  switch (kind) {
    case 'changed':
      return `${str(c['value'])} changes`;
    case 'threshold':
      return c['below'] !== undefined
        ? `${str(c['value'])} goes below ${str(c['below'])}${every}`
        : `${str(c['value'])} goes above ${str(c['above'])}${every}`;
    case 'predicate': {
      const all = Array.isArray(c['all']) ? (c['all'] as unknown[]).map(comparison) : [];
      const any = Array.isArray(c['any']) ? (c['any'] as unknown[]).map(comparison) : [];
      const parts = [all.join(' and '), any.length ? any.join(' or ') : ''].filter(Boolean);
      return `${parts.join(', and ') || 'it holds'}${every}`;
    }
  }
  return kind;
}

/** One action: "Notify you: Parcel ready", "Make a task: …", "Update its item: status done". */
export function actionWords(action: unknown): string {
  const v = variant(action);
  if (!v) return 'Nothing';
  const [kind, c] = v;
  switch (kind) {
    case 'notify':
      return `Notify you: ${str(c['title']) || str(c['message'])}`;
    case 'create_item':
      return `Make a ${str(c['type']) || 'work'} item: ${str(c['title'])}`;
    case 'update_item': {
      const fields = c['fields'] && typeof c['fields'] === 'object' ? Object.keys(c['fields'] as Config) : [];
      const what = [c['status'] ? `status ${str(c['status'])}` : '', ...fields].filter(Boolean).join(', ');
      return what ? `Update its item: ${what}` : 'Update its item';
    }
    case 'append_history':
      return `Add to its item’s history: ${str(c['line'])}`;
  }
  return kind;
}

/** A watch's description as the review sheet says it; null for anything that is not a watch's. */
export function watchWords(spec: Record<string, unknown> | undefined): WatchWords | null {
  if (!spec || !('when' in spec)) return null;
  const then = Array.isArray(spec['then']) ? (spec['then'] as unknown[]) : [];
  return { when: conditionWords(spec['when']), then: then.map(actionWords) };
}
