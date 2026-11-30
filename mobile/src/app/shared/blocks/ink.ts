import type { ThemeColours } from '../tokens';

/**
 * The series colours of a chart or a diagram, strongest first: ink, then the quieter steps. Colour
 * means state in this app, so several series are told apart by the steps from `text` to
 * `rule-strong`, never by hue.
 */
export function inkRamp(t: ThemeColours): string[] {
  return [t.text, t.muted, t.faint, t.ruleStrong];
}
