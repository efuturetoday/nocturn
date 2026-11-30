import { describe, expect, it } from 'vitest';
import { appendWords, enterAction, goKey } from './composer';
import { DEFAULT_MAX_LENGTH_MS, parseMaxLength } from './voice-note';
import { trayCaption } from './tray';

describe('Enter in the composer', () => {
  it('sends on a hardware keyboard and breaks the line with Shift', () => {
    expect(enterAction({ key: 'Enter', shiftKey: false }, 0)).toBe('send');
    expect(enterAction({ key: 'Enter', shiftKey: true }, 0)).toBe('break');
  });

  it('breaks the line on a soft keyboard, whose send key is beside the field', () => {
    expect(enterAction({ key: 'Enter', shiftKey: false }, 336)).toBe('break');
    // An iPad's shortcut bar over a hardware keyboard is not a soft keyboard.
    expect(enterAction({ key: 'Enter', shiftKey: false }, 55)).toBe('send');
  });

  it('leaves other keys and a composition alone', () => {
    expect(enterAction({ key: 'a', shiftKey: false }, 0)).toBeNull();
    expect(enterAction({ key: 'Enter', shiftKey: false, isComposing: true }, 0)).toBeNull();
  });
});

describe('the composer’s words', () => {
  it('puts words after the draft with one space', () => {
    expect(appendWords('Check', 'the logs')).toBe('Check the logs');
    expect(appendWords('Check ', 'the logs')).toBe('Check the logs');
    expect(appendWords('', ' the logs ')).toBe('the logs');
    expect(appendWords('Check', '  ')).toBe('Check');
  });

  it('captions a thumbnail by where its upload is', () => {
    const item = { id: 'p1', url: '', progress: 0.45 };
    expect(trayCaption({ ...item, state: 'preparing' })).toBe('converting');
    expect(trayCaption({ ...item, state: 'uploading' })).toBe('45 %');
    expect(trayCaption({ ...item, state: 'ready' })).toBe('ready');
    expect(trayCaption({ ...item, state: 'failed' })).toBe('retry');
  });
});

describe('the composer’s key', () => {
  const at = { running: false, written: false, locked: false, voiceNotes: true };

  it('is the microphone while nothing is written, and send once something is', () => {
    expect(goKey(at)).toBe('mic');
    expect(goKey({ ...at, written: true })).toBe('send');
  });

  it('is send, drawn off, where the server takes no voice notes', () => {
    expect(goKey({ ...at, voiceNotes: false })).toBe('send');
  });

  it('stops a running turn, and sends a locked recording above all', () => {
    expect(goKey({ ...at, running: true })).toBe('stop');
    expect(goKey({ ...at, running: true, locked: true })).toBe('send-recording');
  });
});

describe('recording a voice note', () => {
  it('keeps a max length only from its choices', () => {
    expect(parseMaxLength('60000')).toBe(60_000);
    expect(parseMaxLength('61000')).toBe(DEFAULT_MAX_LENGTH_MS);
    expect(parseMaxLength(null)).toBe(DEFAULT_MAX_LENGTH_MS);
  });
});
