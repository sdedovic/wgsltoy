/** Render scale, relative to the canvas's size in device pixels. "auto" adapts it to keep frames fast. */
export type ResolutionSetting = "auto" | 1 | 0.5 | 0.25;

export const RESOLUTION_SETTINGS: readonly ResolutionSetting[] = ["auto", 1, 0.5, 0.25];

/** auto starts with at most this many pixels, before it has measured anything */
const PIXEL_BUDGET = 1_000_000;
const MIN_SCALE = 0.25;

// gaps between frames, in ms. Slower than SLOW scales down, aiming for TARGET. Faster than FAST for
// UPSCALE_AFTER scales up a step.
const TARGET_MS = 16;
const SLOW_MS = 25;
const FAST_MS = 20;
const UPSCALE_AFTER_MS = 2000;
const UPSCALE_STEP = 1.15;

// gaps are averaged over at least this long, and this many frames, before deciding
const WINDOW_MS = 500;
const WINDOW_FRAMES = 3;
// the first frames after a compile or a resize are slow while the GPU warms up
const WARMUP_FRAMES = 2;
// longer gaps are the tab in the background or a hitch, not the shader
const MAX_GAP_MS = 1000;

/** The scale that fits a `width` by `height` canvas, in device pixels, into the pixel budget. */
export function budgetScale(width: number, height: number): number {
  return Math.min(1, Math.sqrt(PIXEL_BUDGET / Math.max(1, width * height)));
}

/**
 * Picks a render scale from how long frames take. Rendering time grows with the pixel count, so a slow
 * frame scales straight to the size expected to hit the target, and it settles in a step or two. It
 * scales back up slowly, and never to a scale it has seen too slow, so it doesn't flip between two.
 */
export class AdaptiveScale {
  #scale = 1;
  #ceiling = Infinity;
  #lastMs: number | undefined;
  #warmup = WARMUP_FRAMES;
  #windowMs = 0;
  #windowFrames = 0;
  #fastMs = 0;

  get value(): number {
    return this.#scale;
  }

  /** Starts over from `scale`, forgetting everything measured. */
  restart(scale: number): void {
    this.#scale = Math.max(MIN_SCALE, Math.min(1, scale));
    this.#ceiling = Infinity;
    this.#settle();
  }

  /** Forgets what was measured but keeps the scale, e.g. for a new shader with a different cost. */
  clear(): void {
    this.restart(this.#scale);
  }

  /** Records a frame at `nowMs`, e.g. a requestAnimationFrame timestamp. True if the scale changed. */
  frame(nowMs: number): boolean {
    const gapMs = this.#lastMs === undefined ? undefined : nowMs - this.#lastMs;
    this.#lastMs = nowMs;
    if (gapMs === undefined || gapMs > MAX_GAP_MS) {
      return false;
    }
    if (this.#warmup > 0) {
      this.#warmup -= 1;
      return false;
    }
    this.#windowMs += gapMs;
    this.#windowFrames += 1;
    if (this.#windowMs < WINDOW_MS || this.#windowFrames < WINDOW_FRAMES) {
      return false;
    }
    const windowMs = this.#windowMs;
    const averageMs = windowMs / this.#windowFrames;
    this.#windowMs = 0;
    this.#windowFrames = 0;

    if (averageMs > SLOW_MS) {
      this.#fastMs = 0;
      const scale = Math.max(MIN_SCALE, this.#scale * Math.sqrt(TARGET_MS / averageMs));
      this.#ceiling = this.#scale;
      return this.#change(scale);
    }
    if (averageMs >= FAST_MS) {
      this.#fastMs = 0;
      return false;
    }
    this.#fastMs += windowMs;
    const scale = Math.min(1, this.#scale * UPSCALE_STEP);
    if (this.#fastMs < UPSCALE_AFTER_MS || scale >= this.#ceiling) {
      return false;
    }
    this.#fastMs = 0;
    return this.#change(scale);
  }

  #change(scale: number): boolean {
    if (scale === this.#scale) {
      return false;
    }
    this.#scale = scale;
    this.#settle();
    return true;
  }

  #settle(): void {
    this.#lastMs = undefined;
    this.#warmup = WARMUP_FRAMES;
    this.#windowMs = 0;
    this.#windowFrames = 0;
    this.#fastMs = 0;
  }
}
