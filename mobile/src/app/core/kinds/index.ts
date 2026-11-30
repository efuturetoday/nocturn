import { COLLECTION } from './collection';
import { FILE } from './file';
import { FILE_READ } from './file-read';
import { IMAGE } from './image';
import type { KindWords } from './kind';
import { MAIL_SEND } from './mail-send';
import { MEMORY } from './memory';
import { NET } from './net';
import { NOTIFY } from './notify';
import { PROFILE } from './profile';
import { SECRET } from './secret';
import { SSH } from './ssh';
import { SSH_HOSTKEY } from './ssh-hostkey';
import { WIDGET } from './widget';
import { WORK } from './work';
import { WORK_RESTORE } from './work-restore';

export type { KindWords, Phrase } from './kind';
export { hostKeyTarget, type HostKeyTarget } from './ssh-hostkey';
export { secretTarget } from './secret';
export { sshPhrase, sshTarget, type SshTarget } from './ssh';

/**
 * Every gate kind the app words. A new kind is a file in this folder and one line here, mirroring
 * the daemon's register (a kinds.Spec beside its constant, one line in gateKindSpecs); kinds.spec.ts
 * checks this list against GATE_KINDS, which a Go test writes from that register.
 */
const ALL: readonly KindWords[] = [
  COLLECTION,
  FILE,
  FILE_READ,
  IMAGE,
  MAIL_SEND,
  MEMORY,
  NET,
  NOTIFY,
  PROFILE,
  SECRET,
  SSH,
  SSH_HOSTKEY,
  WIDGET,
  WORK,
  WORK_RESTORE,
];

export const KINDS: ReadonlyMap<string, KindWords> = new Map(ALL.map((k) => [k.kind, k]));

/** A kind's label, or the raw key for a kind the daemon added after this build: never dropped, never
    guessed. */
export function kindLabel(kind: string): string {
  return KINDS.get(kind)?.label ?? kind;
}

/** A kind's question with its target, or "<label>: <target>?" for a kind without words here. */
export function kindQuestion(kind: string, target: string | undefined): string {
  const k = KINDS.get(kind);
  if (k) return k.ask(target);
  return target ? `${kind}: ${target}?` : `${kind}?`;
}
