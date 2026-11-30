/** A file name for what a block saves as: its name, or its kind, made safe for any file system. */
export function fileName(name: string, fallback: string, ext: string): string {
  const base = name
    .normalize('NFKD')
    .replace(/[\u0300-\u036f]/g, '')
    .replace(/[^A-Za-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 60)
    .toLowerCase();
  return `${base || fallback}.${ext}`;
}

/** Hand `data` to the browser as a download. A data URL (a PNG) is fetched into a blob first. */
export async function download(name: string, mime: string, data: string): Promise<void> {
  const blob = data.startsWith('data:') ? await (await fetch(data)).blob() : new Blob([data], { type: mime });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = name;
  a.rel = 'noopener';
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

/** Put text on the clipboard; a refused clipboard says nothing, the missing paste does. */
export async function copyText(text: string): Promise<void> {
  try {
    await navigator.clipboard.writeText(text);
  } catch {
    // An insecure context or a refused permission.
  }
}

/** A block's source as a person reads it: JSON indented when its kind's body is JSON. */
export function sourceText(body: string, json: boolean): string {
  if (!json) return body;
  try {
    return JSON.stringify(JSON.parse(body), null, 2);
  } catch {
    return body;
  }
}
