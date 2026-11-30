/**
 * Panning and zooming a picture inside a frame, for a diagram in full screen: one finger (or the
 * mouse) drags it, two fingers pinch it, the wheel zooms where the pointer is, a double tap puts it
 * back. The picture is moved by a CSS transform, so nothing is drawn again. The maths is pure
 * (`zoomAt`, `clampView`) and tested; `attachPanZoom` only wires it to pointer events.
 */

/** Where the picture is: shifted by (x, y), then scaled by s, from the frame's top left. */
export interface PanZoomView {
  x: number;
  y: number;
  s: number;
}

export const IDENTITY: PanZoomView = { x: 0, y: 0, s: 1 };

/** The most a picture is magnified. Never below its fitted size, where nothing would be gained. */
export const MAX_SCALE = 8;

/** Zoom by `factor` about the point (px, py) of the frame: that point stays under the fingers. */
export function zoomAt(v: PanZoomView, factor: number, px: number, py: number): PanZoomView {
  const s = Math.min(MAX_SCALE, Math.max(1, v.s * factor));
  const k = s / v.s;
  return { s, x: px - (px - v.x) * k, y: py - (py - v.y) * k };
}

/** Keep the picture over the frame: it cannot be dragged so far that the frame shows empty. */
export function clampView(v: PanZoomView, frame: { width: number; height: number }): PanZoomView {
  const minX = frame.width - frame.width * v.s;
  const minY = frame.height - frame.height * v.s;
  return { s: v.s, x: Math.min(0, Math.max(minX, v.x)), y: Math.min(0, Math.max(minY, v.y)) };
}

/** Wire a frame to pan and zoom `target` inside it, reporting each new view. Returns the detach. */
export function attachPanZoom(frame: HTMLElement, onView: (v: PanZoomView) => void): () => void {
  let view = IDENTITY;
  const pointers = new Map<number, { x: number; y: number }>();
  let lastTap = 0;
  const set = (next: PanZoomView): void => {
    view = clampView(next, frame.getBoundingClientRect());
    onView(view);
  };
  const local = (x: number, y: number): { x: number; y: number } => {
    const r = frame.getBoundingClientRect();
    return { x: x - r.left, y: y - r.top };
  };
  const pair = (): { d: number; x: number; y: number } => {
    const [a, b] = [...pointers.values()];
    return { d: Math.hypot(a.x - b.x, a.y - b.y), x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 };
  };

  const down = (e: PointerEvent): void => {
    frame.setPointerCapture?.(e.pointerId);
    pointers.set(e.pointerId, local(e.clientX, e.clientY));
    if (pointers.size === 1) {
      const now = Date.now();
      if (now - lastTap < 300) set(IDENTITY);
      lastTap = now;
    }
  };
  const move = (e: PointerEvent): void => {
    const was = pointers.get(e.pointerId);
    if (!was) return;
    const before = pointers.size === 2 ? pair() : null;
    const at = local(e.clientX, e.clientY);
    pointers.set(e.pointerId, at);
    if (before) {
      const after = pair();
      const zoomed = before.d > 0 ? zoomAt(view, after.d / before.d, after.x, after.y) : view;
      set({ ...zoomed, x: zoomed.x + (after.x - before.x) / 2, y: zoomed.y + (after.y - before.y) / 2 });
    } else if (pointers.size === 1) {
      set({ ...view, x: view.x + at.x - was.x, y: view.y + at.y - was.y });
    }
  };
  const up = (e: PointerEvent): void => {
    pointers.delete(e.pointerId);
  };
  const wheel = (e: WheelEvent): void => {
    e.preventDefault();
    const at = local(e.clientX, e.clientY);
    set(zoomAt(view, Math.pow(1.002, -e.deltaY), at.x, at.y));
  };

  frame.addEventListener('pointerdown', down);
  frame.addEventListener('pointermove', move);
  frame.addEventListener('pointerup', up);
  frame.addEventListener('pointercancel', up);
  frame.addEventListener('wheel', wheel, { passive: false });
  return () => {
    frame.removeEventListener('pointerdown', down);
    frame.removeEventListener('pointermove', move);
    frame.removeEventListener('pointerup', up);
    frame.removeEventListener('pointercancel', up);
    frame.removeEventListener('wheel', wheel);
  };
}
