/**
 * A JSON kind's body read as its model, or why it is not one. A body is model output or a mapping of
 * a tool's answer, so it is read as if nothing had checked it: what is not a JSON object is a problem
 * box, never a crash.
 */
export function readModel<T extends object>(body: string): { model: T | null; problem: string } {
  try {
    const v: unknown = JSON.parse(body);
    if (!v || typeof v !== 'object' || Array.isArray(v)) return { model: null, problem: 'not an object' };
    return { model: v as T, problem: '' };
  } catch (e) {
    return { model: null, problem: e instanceof Error ? e.message : String(e) };
  }
}
