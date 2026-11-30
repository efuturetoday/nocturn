/** A sentence about an action, worded from its target alone. */
export type Phrase = (target: string | undefined) => string;

/**
 * How the app words one gate kind. The daemon sends a kind as a bare key and no prose (ADR-22), so
 * every word a person reads about an action of the kind is here, where nothing the model wrote can
 * reach it. One file per kind in this folder, registered in index.ts.
 */
export interface KindWords {
  /** The key the daemon checks and sends: `net`, `mail.send`, `ssh.hostkey`. */
  kind: string;
  /** What the kind is, as a fact or a column names it: "Network access". */
  label: string;
  /** The question, when the tool has no phrase of its own: "Reach api.github.com?". */
  ask: Phrase;
  /** The kind's question wins over the tool's: what is asked is the kind's object (a secret, a host
      key), not what the tool does. */
  asksFirst?: boolean;
  /** Where a secret used for an action of this kind goes, read from the target; the target as it
      stands when absent. */
  destination?: (target: string | undefined) => string | undefined;
}
