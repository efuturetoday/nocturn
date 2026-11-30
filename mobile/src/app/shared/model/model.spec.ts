import { describe, expect, it } from 'vitest';
import type { ModelPreset } from '../../core/protocol/nocturn-protocol';
import { choiceLabel, effectiveEffort, presetOf, voiceNoteRoute } from './model.service';
import { presetLine } from './model-sheet';

const PRESETS: ModelPreset[] = [
  { name: 'quick', label: 'Quick', model: 'mini', images: false, audio: false, effort: false },
  { name: 'standard', label: 'Standard', model: 'big', images: true, audio: false, effort: true },
];

describe('a chat’s model in words', () => {
  it('runs on the preset it names, else the default', () => {
    expect(presetOf(PRESETS, 'standard', { model: 'quick', effort: '' })?.name).toBe('quick');
    expect(presetOf(PRESETS, 'standard', { model: '', effort: '' })?.name).toBe('standard');
    expect(presetOf(PRESETS, 'standard', { model: 'gone', effort: '' })?.name).toBe('standard');
    expect(presetOf([], '', { model: '', effort: '' })).toBeNull();
  });

  it('shows the effort only where the preset takes one', () => {
    const standard = PRESETS[1];
    const quick = PRESETS[0];
    expect(choiceLabel(standard, { model: '', effort: 'medium' }, ' · ')).toBe('Standard · medium');
    expect(choiceLabel(standard, { model: '', effort: 'high' }, ' / ')).toBe('Standard / high');
    expect(choiceLabel(quick, { model: 'quick', effort: 'high' }, ' · ')).toBe('Quick');
    expect(effectiveEffort(quick, { model: 'quick', effort: 'high' })).toBe('');
    expect(choiceLabel(null, { model: '', effort: 'low' }, ' · ')).toBe('Default · low');
  });

  it('gives each preset one line of what it is and what it does not take', () => {
    expect(presetLine(PRESETS[0], false)).toBe('mini · no pictures · no effort');
    expect(presetLine(PRESETS[1], true)).toBe('big · the default');
  });
});

describe('a voice note for a model', () => {
  const omni = { name: 'omni', label: 'Omni', model: 'o', images: true, audio: true, effort: true };
  const text = { name: 'text', label: 'Text', model: 't', images: false, audio: false, effort: false };
  const gemini = { by: 'Google Gemini (g)' };

  it('goes as its recording to a model that hears audio, transcriber or not', () => {
    expect(voiceNoteRoute(omni, null)).toBe('direct');
    expect(voiceNoteRoute(omni, gemini)).toBe('direct');
  });

  it('is written down for any other, and not offered without a transcriber', () => {
    expect(voiceNoteRoute(text, gemini)).toBe('transcribe');
    expect(voiceNoteRoute(text, null)).toBeNull();
    expect(voiceNoteRoute(null, null)).toBeNull();
  });
});
