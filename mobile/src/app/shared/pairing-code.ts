/** A pairing code as it is shown and read out, everywhere: two groups of three (`204 815`). */
export function groupCode(code: string): string {
  const c = code.replace(/\s+/g, '');
  return c.length === 6 ? `${c.slice(0, 3)} ${c.slice(3)}` : c;
}
