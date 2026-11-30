import { Capacitor, registerPlugin } from '@capacitor/core';

/** Where a picture comes from: the attach sheet's three choices. */
export type PickSource = 'camera' | 'photos' | 'files';

/**
 * The part of `@capacitor/camera` (8.1+) this app uses. The plugin is reached by its registered name
 * rather than through its JS package: the native half is what does the work, and the web half would
 * only open a file input, which `fromInput` below does without pulling in PWA Elements.
 */
interface CameraPlugin {
  takePhoto(options: {
    quality?: number;
    correctOrientation?: boolean;
    encodingType?: number;
    targetWidth?: number;
    targetHeight?: number;
  }): Promise<{ webPath?: string }>;
  chooseFromGallery(options: {
    mediaType?: number;
    allowMultipleSelection?: boolean;
    limit?: number;
    quality?: number;
    correctOrientation?: boolean;
  }): Promise<{ results: { webPath?: string }[] }>;
}

const Camera = registerPlugin<CameraPlugin>('Camera');

/** JPEG, the plugin's `EncodingType.JPEG`: on iOS the camera then hands over JPEG, never HEIC. */
const JPEG = 0;
/** The plugin's `MediaTypeSelection.Photo`. */
const PHOTO = 0;

/**
 * Pick up to `max` pictures. Empty when the owner cancels.
 *
 * On a phone with the camera plugin, Camera and Photos are the system's own screens (and come back as
 * JPEG); Files, and everything in a browser, is a file input — `capture` for the camera, which a
 * desktop browser ignores and offers its file dialog instead.
 */
export async function pickImages(source: PickSource, max: number): Promise<Blob[]> {
  if (max <= 0) return [];
  if (source !== 'files' && Capacitor.isNativePlatform() && Capacitor.isPluginAvailable('Camera')) {
    if (source === 'camera') {
      const photo = await Camera.takePhoto({ quality: 85, correctOrientation: true, encodingType: JPEG });
      return photo.webPath ? [await read(photo.webPath)] : [];
    }
    const picked = await Camera.chooseFromGallery({
      mediaType: PHOTO,
      allowMultipleSelection: max > 1,
      limit: max,
      quality: 85,
      correctOrientation: true,
    });
    const paths = picked.results.flatMap((r) => (r.webPath ? [r.webPath] : [])).slice(0, max);
    return Promise.all(paths.map(read));
  }
  return (await fromInput(source, max > 1)).slice(0, max);
}

/** A cancelled native picker rejects; that is not a failure worth a word. */
export function cancelled(err: unknown): boolean {
  const text = err instanceof Error ? err.message : String(err);
  return /cancel/i.test(text);
}

async function read(webPath: string): Promise<Blob> {
  const res = await fetch(webPath);
  return res.blob();
}

/** A one-off file input, resolved with what was chosen, or nothing when the dialog was closed. */
function fromInput(source: PickSource, multiple: boolean): Promise<File[]> {
  return new Promise((resolve) => {
    const input = document.createElement('input');
    input.type = 'file';
    // `image/*` and nothing else. iOS hands a photo over as JPEG when the input does not ask for HEIC
    // by name; listing .heic made it send the original HEIC, which a browser outside WebKit cannot
    // draw. Whatever still arrives as HEIC is converted (image-prep.ts).
    input.accept = 'image/*';
    input.multiple = multiple && source !== 'camera';
    if (source === 'camera') input.setAttribute('capture', 'environment');
    input.style.display = 'none';
    const done = (files: File[]): void => {
      input.remove();
      resolve(files);
    };
    input.addEventListener('change', () => done(Array.from(input.files ?? [])), { once: true });
    input.addEventListener('cancel', () => done([]), { once: true });
    document.body.append(input);
    input.click();
  });
}
