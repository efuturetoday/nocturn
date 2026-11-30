/**
 * What the transcript needs from the daemon that the generated protocol does not carry yet.
 *
 * A message's time. The transcript keys every message `YOU 16:31` / `NOCTURN 16:32`, and a
 * persisted `Message` has no time of its own, so a reloaded chat could only guess one from the
 * chat's `created` and `updated`. The daemon should add `at` (RFC3339, when the message was
 * stored) to `view.Message`; the demo already sends it. When the generated type has it, this file
 * goes and `TranscriptMemory` reads the field off `Message` directly.
 */

import type { Message } from '../../core/protocol/nocturn-protocol';

export interface TimedMessage extends Message {
  /** When the message was stored, RFC3339. */
  at?: string;
}
