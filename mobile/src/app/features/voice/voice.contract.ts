/**
 * What voice needs from the daemon that the generated protocol does not have yet (proposal.md,
 * section 5: "partial transcript events"). The demo daemon serves it (`core/demo/data/voice.ts`);
 * when `internal/serve/voice.go` sends it, the generated type replaces this file and the casts go.
 */

/**
 * VoicePartial is what the recogniser has so far of the sentence the user is speaking, sent as it
 * changes and superseded by the next one. `text` is what it is sure of, `tail` the words it may
 * still change (drawn fainter, before the caret). The committed `voice.said` of the same sentence
 * replaces it; an empty `text` and `tail` withdraws it.
 */
export interface VoicePartial {
  type: 'voice.partial';
  ws: string;
  text: string;
  tail: string;
}
