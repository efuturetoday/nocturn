/**
 * A parked call's arguments as a form, made from the tool's input schema (JSON Schema, as
 * agentkit renders it): a string is a field, a long one (a body, a message) a text area, one whose
 * format the field registry draws (rich text for `format: "markdown"`) that kind's field, a list of
 * strings chips (e-mail addresses where the schema says so: `format: "email"` on the property or its
 * items), a list of files (items of `format: "attachment"`) rows of what each file is, last, under
 * the long text, a number or a yes/no its own control, and anything the schema does not describe — or
 * a call whose tool has no schema — a key with its JSON value. The arguments are the model's words:
 * they are shown as data, edited as data, and sent back whole.
 */

export type Json = { [key: string]: unknown };

/** A file a call names (`format: "attachment"`, agentkit.FormatAttachment): a workspace path, or the
    ref of a file the daemon keeps, with the name it goes out under. */
export interface FileArg {
  path?: string;
  ref?: string;
  name?: string;
}

export type CallField =
  | {
      kind: 'text';
      key: string;
      label: string;
      value: string;
      long: boolean;
      required: boolean;
      hint?: string;
      /** What the string holds, where the schema says (`markdown`, `email`): the field registry
          (shared/form, `FORM_FIELDS`) draws one it has a kind for. */
      format?: string;
    }
  | { kind: 'chips'; key: string; label: string; values: string[]; required: boolean; email: boolean; hint?: string }
  | { kind: 'files'; key: string; label: string; values: FileArg[]; required: boolean; hint?: string }
  | { kind: 'number'; key: string; label: string; value: string; required: boolean; hint?: string }
  | { kind: 'bool'; key: string; label: string; value: boolean; required: boolean; hint?: string }
  | { kind: 'raw'; key: string; label: string; value: string; required: boolean; hint?: string };

/** The keys that read first, in this order; the long text last. Go renders a schema's properties in
    alphabetical order, which would put a mail's body above its recipients. */
const FIRST = ['to', 'cc', 'bcc', 'recipients', 'subject', 'title', 'name'];
const LONG = /^(body|text|message|content|description|markdown|note|notes)$/;

/** A field's label: its key, spaced. */
function labelOf(key: string): string {
  return key.replace(/_/g, ' ').replace(/([a-z])([A-Z])/g, '$1 $2');
}

function orderKeys(keys: string[]): string[] {
  const rank = (k: string) => {
    const i = FIRST.indexOf(k);
    if (i >= 0) return i;
    return LONG.test(k) ? 1000 : 100;
  };
  return [...keys].sort((a, b) => rank(a) - rank(b) || a.localeCompare(b));
}

/** The form of a call: its schema's properties, then whatever else its arguments hold. */
export function fieldsOf(schema: Json | undefined, args: string): CallField[] {
  let values: Json = {};
  try {
    const parsed: unknown = JSON.parse(args || '{}');
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) values = parsed as Json;
  } catch {
    return [{ kind: 'raw', key: '', label: 'Arguments', value: args, required: true }];
  }
  const props = (schema?.['properties'] as Record<string, Json> | undefined) ?? {};
  const required = new Set((schema?.['required'] as string[] | undefined) ?? []);
  const keys = orderKeys([...new Set([...Object.keys(props), ...Object.keys(values)])]);
  const fields = keys.map((key) => fieldOf(key, props[key], values[key], required.has(key)));
  // What a message carries stands under what it says.
  return [...fields.filter((f) => f.kind !== 'files'), ...fields.filter((f) => f.kind === 'files')];
}

function fieldOf(key: string, s: Json | undefined, v: unknown, required: boolean): CallField {
  const label = labelOf(key);
  const hint = typeof s?.['description'] === 'string' ? (s['description'] as string) : undefined;
  const raw = (): CallField => ({
    kind: 'raw',
    key,
    label,
    value: v === undefined ? '' : JSON.stringify(v, null, 2),
    required,
    hint,
  });
  switch (s?.['type']) {
    case 'string':
      if (v !== undefined && typeof v !== 'string') return raw();
      return {
        kind: 'text',
        key,
        label,
        value: (v as string) ?? '',
        long: LONG.test(key) || ((v as string) ?? '').length > 80 || ((v as string) ?? '').includes('\n'),
        required,
        hint,
        ...(typeof s['format'] === 'string' ? { format: s['format'] } : {}),
      };
    case 'array': {
      const items = s['items'] as Json | undefined;
      if (items?.['format'] === 'attachment') {
        if (v !== undefined && !isFiles(v)) return raw();
        return { kind: 'files', key, label, values: (v as FileArg[]) ?? [], required, hint };
      }
      if (items?.['type'] !== 'string' || (v !== undefined && !isStrings(v))) return raw();
      return {
        kind: 'chips',
        key,
        label,
        values: (v as string[]) ?? [],
        required,
        email: s['format'] === 'email' || items['format'] === 'email',
        hint,
      };
    }
    case 'number':
    case 'integer':
      if (v !== undefined && typeof v !== 'number') return raw();
      return { kind: 'number', key, label, value: v === undefined ? '' : String(v), required, hint };
    case 'boolean':
      if (v !== undefined && typeof v !== 'boolean') return raw();
      return { kind: 'bool', key, label, value: v === true, required, hint };
  }
  return raw();
}

function isStrings(v: unknown): v is string[] {
  return Array.isArray(v) && v.every((x) => typeof x === 'string');
}

/** A list of file references: objects whose fields are the three strings a file is named by. */
function isFiles(v: unknown): v is FileArg[] {
  return (
    Array.isArray(v) &&
    v.every(
      (x) =>
        !!x &&
        typeof x === 'object' &&
        !Array.isArray(x) &&
        Object.entries(x as Json).every(([k, s]) => ['path', 'ref', 'name'].includes(k) && typeof s === 'string'),
    )
  );
}

/** The arguments a form holds, as the JSON object the call is made with; the problem, if any. A
    field left empty that the call did not hold and the schema does not require is left out. */
export function argsOf(fields: readonly CallField[], original: string): { json: string; problem: string | null } {
  let had: Json = {};
  try {
    had = (JSON.parse(original || '{}') as Json) ?? {};
  } catch {
    had = {};
  }
  if (fields.length === 1 && fields[0].key === '' && fields[0].kind === 'raw') {
    try {
      const v: unknown = JSON.parse(fields[0].value);
      if (!v || typeof v !== 'object' || Array.isArray(v))
        return { json: original, problem: 'The arguments must be an object.' };
      return { json: JSON.stringify(v), problem: null };
    } catch {
      return { json: original, problem: 'The arguments are not valid JSON.' };
    }
  }
  const out: Json = {};
  for (const f of fields) {
    const keep = f.required || f.key in had;
    switch (f.kind) {
      case 'text':
        if (f.value !== '' || keep) out[f.key] = f.value;
        break;
      case 'chips':
        if (f.values.length || keep) out[f.key] = f.values;
        if (f.required && !f.values.length) return { json: original, problem: `${f.label} needs at least one entry.` };
        break;
      case 'files':
        if (f.values.length || keep) out[f.key] = f.values;
        break;
      case 'number':
        if (f.value.trim() === '') {
          if (f.required) return { json: original, problem: `${f.label} needs a number.` };
          break;
        }
        if (Number.isNaN(Number(f.value))) return { json: original, problem: `${f.label} is not a number.` };
        out[f.key] = Number(f.value);
        break;
      case 'bool':
        if (f.value || keep) out[f.key] = f.value;
        break;
      case 'raw':
        if (f.value.trim() === '') {
          if (keep) return { json: original, problem: `${f.label} needs a value.` };
          break;
        }
        try {
          out[f.key] = JSON.parse(f.value);
        } catch {
          return { json: original, problem: `${f.label} is not valid JSON.` };
        }
    }
  }
  return { json: JSON.stringify(out), problem: null };
}

/** Whether two argument objects say the same, whatever the order of their keys. */
export function sameArgs(a: string, b: string): boolean {
  try {
    return canonical(JSON.parse(a || '{}')) === canonical(JSON.parse(b || '{}'));
  } catch {
    return a === b;
  }
}

function canonical(v: unknown): string {
  if (Array.isArray(v)) return `[${v.map(canonical).join(',')}]`;
  if (v && typeof v === 'object') {
    return `{${Object.keys(v as Json)
      .sort()
      .map((k) => `${JSON.stringify(k)}:${canonical((v as Json)[k])}`)
      .join(',')}}`;
  }
  return JSON.stringify(v);
}

/** What a chip field takes from what was typed: the entries split at commas, spaces and semicolons. */
export function chipsFrom(typed: string): string[] {
  return typed
    .split(/[\s,;]+/)
    .map((s) => s.trim())
    .filter(Boolean);
}

/** A plausible address, for a chip's outline: something@something.tld. Not a check that refuses. */
export function looksLikeAddress(s: string): boolean {
  return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(s);
}
