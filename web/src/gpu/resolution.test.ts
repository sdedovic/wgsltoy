import { describe, expect, it } from "vitest";
import { AdaptiveScale, budgetScale } from "./resolution.ts";

/** Feeds `count` frames `gapMs` apart, starting at `startMs`. Returns the time of the last one. */
function feed(scale: AdaptiveScale, gapMs: number, count: number, startMs = 0): number {
  let now = startMs;
  for (let i = 0; i < count; i++) {
    now += gapMs;
    scale.frame(now);
  }
  return now;
}

describe("budgetScale", () => {
  it("leaves canvases within the budget at full scale", () => {
    expect(budgetScale(800, 800)).toBe(1);
  });

  it("scales larger canvases down to the budget", () => {
    expect(budgetScale(2000, 2000)).toBe(0.5);
  });
});

describe("AdaptiveScale", () => {
  it("stays put while frames are on target", () => {
    const scale = new AdaptiveScale();
    feed(scale, 16, 500);
    expect(scale.value).toBe(1);
  });

  it("scales straight to the size expected to hit the target", () => {
    const scale = new AdaptiveScale();
    feed(scale, 64, 20);
    // a quarter of the pixels renders 4x faster
    expect(scale.value).toBe(0.5);
  });

  it("doesn't scale below the minimum", () => {
    const scale = new AdaptiveScale();
    feed(scale, 900, 50);
    expect(scale.value).toBe(0.25);
  });

  it("ignores the gap from a background tab", () => {
    const scale = new AdaptiveScale();
    const now = feed(scale, 16, 10);
    scale.frame(now + 10_000);
    feed(scale, 16, 10, now + 10_000);
    expect(scale.value).toBe(1);
  });

  it("scales back up after sustained fast frames, but not to a scale it saw too slow", () => {
    const scale = new AdaptiveScale();
    scale.restart(0.5);
    let now = feed(scale, 8, 2000);
    expect(scale.value).toBe(1);

    now = feed(scale, 64, 20, now);
    expect(scale.value).toBe(0.5);
    feed(scale, 8, 5000, now);
    expect(scale.value).toBeGreaterThan(0.5);
    expect(scale.value).toBeLessThan(1);
  });

  it("forgets the too-slow scale when cleared", () => {
    const scale = new AdaptiveScale();
    feed(scale, 64, 20);
    scale.clear();
    feed(scale, 8, 5000);
    expect(scale.value).toBe(1);
  });
});
