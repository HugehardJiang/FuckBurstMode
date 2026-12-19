// Scaled virtual scrolling helper that sidesteps Chromium's ~16.77M px element dimension limit.
// Supports up to 10,000,000+ rows/frames seamlessly in a capped 8,000,000 px scroll track.

export const MAX_SCROLL_PX = 8_000_000;

export interface VirtualMetrics {
  trackSize: number;
  startIndex: number;
  endIndex: number;
  offsetForIndex: (index: number) => number;
}

export function getVirtualMetrics(
  totalCount: number,
  itemSize: number,
  viewportSize: number,
  scrollPos: number,
  overscan: number
): VirtualMetrics {
  if (totalCount <= 0 || itemSize <= 0) {
    return {
      trackSize: 0,
      startIndex: 0,
      endIndex: 0,
      offsetForIndex: () => 0,
    };
  }

  const naturalSize = totalCount * itemSize;
  const trackSize = Math.min(naturalSize, MAX_SCROLL_PX);
  const vp = Math.max(1, viewportSize);

  const maxScrollNatural = Math.max(0, naturalSize - vp);
  const maxScrollTrack = Math.max(0, trackSize - vp);

  const ratio = maxScrollTrack > 0 ? maxScrollNatural / maxScrollTrack : 1;
  const clampedScroll = Math.max(0, Math.min(maxScrollTrack, scrollPos));
  const virtualScroll = clampedScroll * ratio;

  const startIndex = Math.max(0, Math.floor(virtualScroll / itemSize) - overscan);
  const endIndex = Math.min(totalCount, Math.ceil((virtualScroll + vp) / itemSize) + overscan);

  const offsetForIndex = (index: number) => {
    if (naturalSize <= MAX_SCROLL_PX) {
      return index * itemSize;
    }
    return index * itemSize - virtualScroll + clampedScroll;
  };

  return {
    trackSize,
    startIndex,
    endIndex,
    offsetForIndex,
  };
}

export function indexToScrollPos(
  index: number,
  totalCount: number,
  itemSize: number,
  viewportSize: number,
  align: "nearest" | "center" = "nearest",
  currentScrollPos = 0
): number {
  if (totalCount <= 0 || itemSize <= 0) return 0;

  const naturalSize = totalCount * itemSize;
  const trackSize = Math.min(naturalSize, MAX_SCROLL_PX);
  const vp = Math.max(1, viewportSize);

  const maxScrollNatural = Math.max(0, naturalSize - vp);
  const maxScrollTrack = Math.max(0, trackSize - vp);
  if (maxScrollNatural === 0 || maxScrollTrack === 0) return 0;

  const ratio = maxScrollNatural / maxScrollTrack;
  const currentNatural = currentScrollPos * ratio;
  const itemStart = index * itemSize;
  const itemEnd = itemStart + itemSize;

  let targetNatural = currentNatural;
  if (align === "center") {
    targetNatural = itemStart - (vp - itemSize) * 0.5;
  } else {
    if (itemStart < currentNatural) {
      targetNatural = itemStart;
    } else if (itemEnd > currentNatural + vp) {
      targetNatural = itemEnd - vp;
    } else {
      return currentScrollPos;
    }
  }

  targetNatural = Math.max(0, Math.min(maxScrollNatural, targetNatural));
  return targetNatural / ratio;
}
