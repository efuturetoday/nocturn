import { MAX_IMAGE_BYTES, sniffBlob, type ImageKind, type KeptMime } from './image-kind';

/** The longest side a re-encoded image keeps. A model looks at far fewer pixels than this; the rest
    is upload time over a phone's connection. */
const MAX_SIDE = 3072;

/** An image ready to upload: bytes the daemon takes, and their type. */
export interface PreparedImage {
  blob: Blob;
  mime: KeptMime;
}

/** Why a picked file cannot be sent, in the owner's words. */
export class PrepError extends Error {}

/**
 * What has to happen to a picked file before upload:
 *
 * - `keep`: a JPEG, PNG or WebP within the size limit goes as it is;
 * - `reencode`: HEIC (which the daemon refuses: ADR-30, "the app converts"), an image over the limit,
 *   or one of another type the browser may still decode, is drawn onto a canvas and sent as JPEG.
 */
export function prepPlan(kind: ImageKind, size: number): 'keep' | 'reencode' {
  if (kind && kind !== 'heic' && size <= MAX_IMAGE_BYTES) return 'keep';
  return 'reencode';
}

/** The size an image is drawn at: its own, or scaled so its longest side is `max`. */
export function fitWithin(width: number, height: number, max = MAX_SIDE): { width: number; height: number } {
  const scale = Math.min(1, max / Math.max(width, height));
  return { width: Math.max(1, Math.round(width * scale)), height: Math.max(1, Math.round(height * scale)) };
}

/**
 * Make a picked file uploadable, on the device. On iOS the camera plugin already hands over JPEG; a
 * photo picked through a file input may still be HEIC, and WebKit can decode it, so the canvas turns
 * it into JPEG. A browser that cannot decode it says so rather than uploading something the daemon
 * refuses.
 */
export async function prepareImage(file: Blob): Promise<PreparedImage> {
  const kind = await sniffBlob(file);
  if (prepPlan(kind, file.size) === 'keep') return { blob: file, mime: kind as KeptMime };
  const image = await decode(file).catch(() => null);
  if (!image) {
    throw new PrepError(
      kind === 'heic'
        ? 'This phone cannot convert this HEIC photo. Choose it again as JPEG.'
        : 'Not a picture the server takes: JPEG, PNG or WebP.',
    );
  }
  try {
    let side = MAX_SIDE;
    for (let attempt = 0; attempt < 4; attempt++) {
      const blob = await draw(image, side);
      if (blob.size <= MAX_IMAGE_BYTES) return { blob, mime: 'image/jpeg' };
      side = Math.round(side * 0.7);
    }
    throw new PrepError('This picture is too large to send, even made smaller.');
  } finally {
    image.release();
  }
}

type Drawable = { source: CanvasImageSource; width: number; height: number; release(): void };

/**
 * Decode a picked file into something a canvas can draw. `createImageBitmap` first (it honours the
 * photo's orientation and keeps the work off the page); WebKit takes HEIC there on iOS 17 and later,
 * while older WebKit or an unknown option throws, and an `<img>` decodes it instead. The `<img>`'s
 * blob URL is kept until the drawing is done: Safari may drop the decoded picture of a revoked URL.
 */
async function decode(file: Blob): Promise<Drawable> {
  if (typeof createImageBitmap === 'function') {
    try {
      const b = await createImageBitmap(file, { imageOrientation: 'from-image' });
      return { source: b, width: b.width, height: b.height, release: () => b.close() };
    } catch {
      // Fall through to the <img>.
    }
  }
  const url = URL.createObjectURL(file);
  try {
    const img = new Image();
    img.src = url;
    await img.decode();
    if (!img.naturalWidth) throw new Error('nothing decoded');
    return { source: img, width: img.naturalWidth, height: img.naturalHeight, release: () => URL.revokeObjectURL(url) };
  } catch (err) {
    URL.revokeObjectURL(url);
    throw err;
  }
}

function draw(image: Drawable, max: number): Promise<Blob> {
  const { width, height } = fitWithin(image.width, image.height, max);
  const canvas = document.createElement('canvas');
  canvas.width = width;
  canvas.height = height;
  const ctx = canvas.getContext('2d');
  if (!ctx) return Promise.reject(new PrepError('This phone could not convert the picture.'));
  ctx.drawImage(image.source, 0, 0, width, height);
  return new Promise((resolve, reject) =>
    canvas.toBlob(
      (b) => (b ? resolve(b) : reject(new PrepError('This phone could not convert the picture.'))),
      'image/jpeg',
      0.88,
    ),
  );
}
