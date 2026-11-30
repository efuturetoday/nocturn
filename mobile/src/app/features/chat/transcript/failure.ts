import type { ChatMessageView } from '../../../core/services/chat-view';
import type { Audio, Image } from '../../../core/protocol/nocturn-protocol';
import { isStop } from '../../../shared/conversation/steps';

/**
 * How a failed last turn is told in the transcript: a FAILED line at its end with the reason in
 * words, and what the owner can do next. Pure: the view model in, the failure out.
 *
 * The reason comes from the first place that has one: the turn's own error while it streamed (the
 * assistant bubble's), the text of an `error` event that refused the message or its retry before any
 * turn began (`local`), or the chat's `err` on its list row (`stored`), which is what survives a
 * reload and a reconnect: the snapshot carries no error.
 *
 * RETRY runs the failed turn again on the daemon (`chat.retry`), which keeps the owner's message and
 * drops what the turn left after it, so the message is not sent twice. Only a message refused before
 * it reached the chat is sent again as it was (`resend`): the daemon holds nothing of it to retry.
 */

/** An `error` event that refused what this device sent before any turn began. */
export interface Refusal {
  text: string;
  /** What was refused was a RETRY: the failed turn it asked for still stands on the daemon. */
  retry: boolean;
}

/** A failed turn as the page shows it. */
export interface Failure {
  /** The reason as a sentence. */
  reason: string;
  /** The failure is the model's or its endpoint's: the MODEL key is of help. */
  model: boolean;
  /** What RETRY runs again: the owner's last message, as typed with its pictures or recording. `resend`:
      the message never reached the chat (refused before any turn), so it is sent again as a message;
      otherwise the daemon retries the turn it failed. */
  retry: { text: string; images: Image[]; audio?: Audio; resend: boolean } | null;
}

/** What a failed turn's raw error says, as one short sentence for the owner. */
export function explainFailure(err: string): { reason: string; model: boolean } {
  const text = err.trim();
  const code = /\b(401|402|403|404|429|5\d\d)\b/.exec(text)?.[1];
  switch (code) {
    case '404':
      return { reason: 'The model endpoint said Not Found (404). Check the server’s model settings.', model: true };
    case '401':
    case '403':
      return {
        reason: `The model endpoint refused the credentials (${code}). Check the key in the server’s model settings.`,
        model: true,
      };
    case '402':
      return { reason: 'The model provider wants payment (402). Check the account’s credit.', model: true };
    case '429':
      return { reason: 'Rate limited by the model provider (429). Try again in a moment.', model: false };
  }
  if (code) return { reason: `The model provider had a problem (${code}). Try again in a moment.`, model: false };
  if (/timed? ?out|deadline exceeded/i.test(text)) {
    return { reason: 'The model took too long to answer. Try again.', model: false };
  }
  if (/connection (refused|reset)|no such host|dial tcp|network|unreachable|\bEOF\b/i.test(text)) {
    return {
      reason: 'The model endpoint could not be reached. Check the server’s model settings and its network.',
      model: true,
    };
  }
  const first = text.split('\n')[0].trim();
  return { reason: first.length > 140 ? first.slice(0, 139) + '…' : first || 'The answer failed.', model: false };
}

/**
 * The failure at the end of a transcript, or null: nothing failed, the owner stopped it, a turn runs
 * now, or a later turn went well (its assistant message ends the transcript without an error).
 */
export function failedTurn(
  messages: readonly ChatMessageView[],
  running: boolean,
  local: Refusal | undefined,
  stored: string | undefined,
): Failure | null {
  if (running) return null;
  const last = messages.at(-1);
  if (!last) return null;
  const err = last.role === 'assistant' ? last.error || (isBlank(last) ? stored : undefined) : local?.text || stored;
  if (!err || isStop(err)) return null;
  const resend = last.role === 'user' && !!local && !local.retry;
  return { ...explainFailure(err), retry: retryOf(messages, resend) };
}

function isBlank(m: ChatMessageView): boolean {
  return !m.content.trim() && !m.tools.length;
}

function retryOf(messages: readonly ChatMessageView[], resend: boolean): Failure['retry'] {
  const own = [...messages].reverse().find((m) => m.role === 'user');
  if (!own || !(own.content || own.images?.length || own.audio)) return null;
  return { text: own.content, images: own.images ?? [], ...(own.audio ? { audio: own.audio } : {}), resend };
}
