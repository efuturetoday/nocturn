/** An item's data as the blocks read it: by JSON pointer, the one way any of them looks into it. */

export type Data = { [key: string]: unknown };

/** The value at a JSON pointer ("/ingredients/0/text") in data; undefined when there is none. */
export function lookup(data: unknown, pointer: string | undefined): unknown {
  if (!pointer) return data;
  let v: unknown = data;
  for (const raw of pointer.replace(/^\//, '').split('/')) {
    const part = raw.replace(/~1/g, '/').replace(/~0/g, '~');
    if (Array.isArray(v)) v = v[Number(part)];
    else if (v && typeof v === 'object') v = (v as Data)[part];
    else return undefined;
  }
  return v;
}

/** The strings at a path: a list of them (steps, links), or one alone; empty for anything else. */
export function stringsAt(data: unknown, path: string | undefined): string[] {
  const v = lookup(data, path);
  if (typeof v === 'string') return v.trim() ? [v] : [];
  if (Array.isArray(v)) return v.filter((s): s is string => typeof s === 'string' && !!s.trim());
  return [];
}
