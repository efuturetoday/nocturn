/** Why the microphone could not be opened, in words for the person holding the phone. */
export type MicFailure = 'denied' | 'missing' | 'busy' | 'unsupported' | 'unknown';

export interface MicProblem {
  kind: MicFailure;
  message: string;
}

const MESSAGES: Record<MicFailure, string> = {
  denied:
    'Nocturn does not have access to the microphone. Turn it on in the system Settings under Nocturn, then try again.',
  missing: 'No microphone was found on this device.',
  busy: 'The microphone is in use by another app. Close it and try again.',
  unsupported: 'This device cannot record audio in the app.',
  unknown: 'The microphone could not be started.',
};

/** Classifies what `getUserMedia` and the audio setup throw. A name, not an instance check: the
    DOMException of one WebView is not the DOMException of another. */
export function describeMicError(err: unknown): MicProblem {
  const name = typeof err === 'object' && err !== null && 'name' in err ? String((err as { name: unknown }).name) : '';
  let kind: MicFailure;
  switch (name) {
    case 'NotAllowedError':
    case 'SecurityError':
    case 'PermissionDeniedError':
      kind = 'denied';
      break;
    case 'NotFoundError':
    case 'DevicesNotFoundError':
    case 'OverconstrainedError':
      kind = 'missing';
      break;
    case 'NotReadableError':
    case 'TrackStartError':
    case 'AbortError':
      kind = 'busy';
      break;
    case 'UnsupportedError':
      kind = 'unsupported';
      break;
    default:
      kind = 'unknown';
  }
  return { kind, message: MESSAGES[kind] };
}

export function unsupported(): MicProblem {
  return { kind: 'unsupported', message: MESSAGES.unsupported };
}
