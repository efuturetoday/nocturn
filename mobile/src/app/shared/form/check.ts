import type { FormProperty, FormSchema } from '../../core/protocol/nocturn-protocol';

/** What is wrong with one value against its property, as internal/form's Check says it, or null.
    The daemon checks again; this only answers in the field that holds the mistake. */
export function propertyProblem(p: FormProperty, raw: string): string | null {
  if (raw.length > 512) return 'Too long.';
  if (/[\u0000-\u001f\u007f]/.test(raw)) return 'One line, please.';
  switch (p.type) {
    case 'string':
      if (p.maxLength && [...raw].length > p.maxLength) return `At most ${p.maxLength} characters.`;
      if (p.enum?.length && !p.enum.includes(raw)) return `One of ${p.enum.join(', ')}.`;
      if (p.format === 'uri') {
        try {
          const u = new URL(raw);
          if ((u.protocol !== 'http:' && u.protocol !== 'https:') || !u.host) return 'An http(s) address.';
        } catch {
          return 'An http(s) address.';
        }
      }
      if (p.format === 'hostname' && /[/ \t?#@]/.test(raw)) return 'A bare host name.';
      return null;
    case 'integer':
    case 'number': {
      const n = Number(raw);
      if (raw.trim() === '' || !Number.isFinite(n)) return 'A number.';
      if (p.type === 'integer' && !Number.isInteger(n)) return 'A whole number.';
      if (p.minimum !== undefined && n < p.minimum) return `At least ${p.minimum}.`;
      if (p.maximum !== undefined && n > p.maximum) return `At most ${p.maximum}.`;
      return null;
    }
    case 'boolean':
      return raw === 'true' || raw === 'false' ? null : 'Yes or no.';
  }
  return null;
}

/** The problems of a whole form by property name: a required value missing, or a value its property
    refuses. Empty when the form can be sent. */
export function formProblems(
  schema: FormSchema | null | undefined,
  values: Readonly<Record<string, string>>,
): Record<string, string> {
  const out: Record<string, string> = {};
  if (!schema) return out;
  for (const [name, p] of Object.entries(schema.properties ?? {})) {
    const raw = values[name] ?? '';
    if (raw.trim() === '') {
      if (schema.required?.includes(name) && p.default === undefined) out[name] = 'Required.';
      continue;
    }
    const why = propertyProblem(p, raw);
    if (why) out[name] = why;
  }
  return out;
}

/** The values worth sending: set ones, trimmed; an empty field is left out so its default holds. */
export function filledValues(values: Readonly<Record<string, string>>): Record<string, string> {
  const out: Record<string, string> = {};
  for (const [k, v] of Object.entries(values)) if (v.trim() !== '') out[k] = v.trim();
  return out;
}

/** A schema's property names in the order a form shows them, as internal/form's `Ordered`: the ones
    its `order` names first, as named, then the rest required first and by name. */
export function fieldOrder(schema: FormSchema): string[] {
  const req = schema.required ?? [];
  const order = (schema.order ?? []).filter((n) => n in (schema.properties ?? {}));
  const rest = Object.keys(schema.properties ?? {})
    .filter((n) => !order.includes(n))
    .sort((a, b) => Number(req.includes(b)) - Number(req.includes(a)) || a.localeCompare(b));
  return [...order, ...rest];
}
