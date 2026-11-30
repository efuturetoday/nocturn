import type { KindWords } from './kind';

/** A secret's target read back: the alias and the host it would go to (`portainer-api@portainer.lan`). */
export function secretTarget(target: string | undefined): { alias: string; host: string } | undefined {
  const at = target?.lastIndexOf('@') ?? -1;
  if (!target || at <= 0 || at === target.length - 1) return undefined;
  return { alias: target.slice(0, at), host: target.slice(at + 1) };
}

export const SECRET: KindWords = {
  kind: 'secret',
  label: 'Using a secret',
  ask: (t) => {
    const s = secretTarget(t);
    return s ? `Use the secret ${s.alias} for ${s.host}?` : t ? `Use the secret ${t}?` : 'Use a secret?';
  },
  asksFirst: true,
  destination: (t) => secretTarget(t)?.host ?? t,
};
