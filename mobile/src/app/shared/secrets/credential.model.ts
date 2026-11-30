import type { SecretChoice } from '../../core/protocol/nocturn-protocol';
import type { Signal } from '../ui';

/** What a credential without a consumer of its own hands its form: a secret by alias, or a pasted
    value the form keeps in nocturn's vault when it is sent (named then, after what it adds). */
export type SecretPick = { alias: string } | { value: string };

/** What a person calls a secret: its source's own name for it (a Vaultwarden item's name, what an
    extension calls its credential), else its alias without the store's prefix. */
export function choiceName(c: Pick<SecretChoice, 'alias' | 'label'>): string {
  return c.label || c.alias.replace(/^(vault|ext)\//, '');
}

/**
 * Where a secret is kept, in a person's words: nocturn's vault, the extension that keeps it (by its
 * title), or a source by its provider's title and its name (`Vaultwarden · vault-home`). `sources` are
 * the workspace's, each with its provider's title.
 */
export function choiceWhere(
  c: Pick<SecretChoice, 'source' | 'owner'>,
  sources: readonly { name: string; title: string }[],
  titleOf: (extension: string) => string = (e) => e,
): string {
  if (c.source === 'vault') return 'nocturn’s vault';
  if (c.source === 'extension') return c.owner ? titleOf(c.owner) : 'an extension';
  const s = sources.find((x) => x.name === c.source);
  return s ? `${s.title} · ${c.source}` : c.source;
}

/** How a credential stands, as its line shows it: an LED, the word, and where its value comes from. */
export interface CredentialState {
  led: Signal;
  word: string;
  where?: string;
}

/**
 * A credential's state from what the consumer has: the secret it points at (`alias`, looked up among
 * `choices`), a value kept with the consumer itself (`set` without an alias), or nothing; `unusable`
 * when the secret it points at cannot be used for it.
 */
export function credentialState(
  has: { alias?: string; set?: boolean; unusable?: boolean; keptBy?: string },
  choices: readonly SecretChoice[],
  where: (c: SecretChoice) => string,
): CredentialState {
  const c = has.alias ? choices.find((x) => x.alias === has.alias) : undefined;
  const name = c ? choiceName(c) : has.alias ? choiceName({ alias: has.alias }) : '';
  if (has.unusable) return { led: 'ask', word: name ? `${name} cannot be used` : 'cannot be used' };
  if (has.alias) {
    if (has.alias.startsWith('vault/')) return { led: 'allow', word: 'set', where: 'nocturn’s vault' };
    return { led: 'allow', word: name, where: c ? where(c) : undefined };
  }
  if (has.set) return { led: 'allow', word: 'set', where: has.keptBy ? `kept with ${has.keptBy}` : undefined };
  return { led: 'ask', word: 'missing' };
}

/** The word a sentence uses for a credential: a single word lower-cased (`Token` is "the token"), a
    name of several as written ("the Tankerkönig API key"). */
export function phraseOf(word: string): string {
  return /\s/.test(word.trim()) ? word.trim() : word.trim().toLowerCase();
}

/** The short noun a key says (`Set token`, `Save key`): the last word, lower-cased unless it is an
    acronym. */
export function nounOf(word: string): string {
  const last = word.trim().split(/\s+/).at(-1) ?? '';
  return /^[A-Z0-9]{2,}$/.test(last) ? last : last.toLowerCase();
}
