/** The daemon's own rule (discovery.ValidName). */
const VALID_NAME = /^[a-z0-9][a-z0-9_-]*$/;

/** The rule, in words, as the field shows it. */
export const NAME_RULE = 'Lowercase letters, digits, - and _, starting with a letter or digit.';

/**
 * Why a name is refused, or null when it may be created. The daemon still validates; this answers in
 * the field that holds the typo instead of by a toast a second later.
 */
export function nameProblem(name: string, taken: readonly string[]): string | null {
  const n = name.trim();
  if (!n) return `A name is needed. ${NAME_RULE}`;
  if (!VALID_NAME.test(n)) return NAME_RULE;
  if (taken.includes(n)) return `“${n}” already exists.`;
  return null;
}
