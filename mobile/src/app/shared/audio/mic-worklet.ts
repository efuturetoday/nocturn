/**
 * The microphone's AudioWorklet, as source text. A worklet is loaded from a URL; building one from a
 * Blob keeps it inside the bundle with no asset to configure for the web build, the iOS app and the
 * Android app alike.
 *
 * It runs on the audio thread and does the least it can: it gathers the 128-sample quanta into
 * blocks of about 20 ms at the context's rate and posts each as a transferred Float32Array. The
 * resampling, framing and sending happen on the main thread, where they cannot glitch the capture.
 */
export const MIC_WORKLET_NAME = 'nocturn-mic';

const SOURCE = `
class NocturnMic extends AudioWorkletProcessor {
  constructor() {
    super();
    this.block = new Float32Array(Math.round(sampleRate * 0.02));
    this.fill = 0;
  }
  process(inputs) {
    const channel = inputs[0] && inputs[0][0];
    if (!channel) return true;
    let at = 0;
    while (at < channel.length) {
      const n = Math.min(channel.length - at, this.block.length - this.fill);
      this.block.set(channel.subarray(at, at + n), this.fill);
      this.fill += n;
      at += n;
      if (this.fill === this.block.length) {
        const out = this.block;
        this.block = new Float32Array(out.length);
        this.fill = 0;
        this.port.postMessage(out, [out.buffer]);
      }
    }
    return true;
  }
}
registerProcessor('${MIC_WORKLET_NAME}', NocturnMic);
`;

/** A URL the worklet can be added from. The caller revokes it once `addModule` has resolved. */
export function micWorkletUrl(): string {
  return URL.createObjectURL(new Blob([SOURCE], { type: 'application/javascript' }));
}
