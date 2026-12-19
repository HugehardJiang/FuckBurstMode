// GPU-ready ImageBitmap LRU pool with AbortController window cancellation.
// Decodes JPEGs off the main thread via createImageBitmap(blob) so frame switches
// draw directly to <canvas> in <1ms with zero DOM remount flicker.

interface BitmapEntry {
  url: string;
  bitmap: ImageBitmap;
  variant: "preview" | "thumb";
}

interface InflightEntry {
  promise: Promise<ImageBitmap | null>;
  controller: AbortController;
  variant: "preview" | "thumb";
}

const MAX_PREVIEW_BITMAPS = 24;
const MAX_THUMB_BITMAPS = 48;

class ImageBitmapPool {
  private previews = new Map<string, BitmapEntry>();
  private thumbs = new Map<string, BitmapEntry>();
  private inflight = new Map<string, InflightEntry>();
  private pinned = new Set<string>();
  private activeWindowUrls = new Set<string>();

  public getUrl(
    photoId: string,
    sessionGen: number,
    variant: "preview" | "thumb" = "preview"
  ): string {
    return `/media/${variant}/${encodeURIComponent(photoId)}?s=${sessionGen}`;
  }

  public setPinned(urls: string[]): void {
    this.pinned.clear();
    for (const u of urls) {
      if (u) this.pinned.add(u);
    }
  }

  public getBitmap(url: string): ImageBitmap | undefined {
    const p = this.previews.get(url);
    if (p) {
      this.previews.delete(url);
      this.previews.set(url, p);
      return p.bitmap;
    }
    const t = this.thumbs.get(url);
    if (t) {
      this.thumbs.delete(url);
      this.thumbs.set(url, t);
      return t.bitmap;
    }
    return undefined;
  }

  public isReady(url: string): boolean {
    return this.previews.has(url) || this.thumbs.has(url);
  }

  public acquire(
    url: string,
    variant: "preview" | "thumb" = "preview",
    priority: "high" | "low" = "low"
  ): Promise<ImageBitmap | null> {
    const cached = this.getBitmap(url);
    if (cached) {
      return Promise.resolve(cached);
    }

    const existing = this.inflight.get(url);
    if (existing) {
      return existing.promise;
    }

    const controller = new AbortController();
    const promise = (async (): Promise<ImageBitmap | null> => {
      try {
        const res = await fetch(url, {
          signal: controller.signal,
          priority: priority === "high" ? "high" : "low",
        } as RequestInit);
        if (!res.ok) return null;
        const blob = await res.blob();
        if (controller.signal.aborted) return null;

        const bitmap = await createImageBitmap(blob);
        if (controller.signal.aborted) {
          bitmap.close();
          return null;
        }

        const targetMap = variant === "preview" ? this.previews : this.thumbs;
        const maxSize = variant === "preview" ? MAX_PREVIEW_BITMAPS : MAX_THUMB_BITMAPS;
        targetMap.set(url, { url, bitmap, variant });
        this.evictMap(targetMap, maxSize);
        return bitmap;
      } catch {
        return null;
      } finally {
        this.inflight.delete(url);
      }
    })();

    this.inflight.set(url, { promise, controller, variant });
    return promise;
  }

  public preloadWindow(
    photoIds: string[],
    activeIndex: number,
    direction: number,
    sessionGen: number
  ): void {
    if (photoIds.length === 0 || activeIndex < 0) return;

    const dir = direction < 0 ? -1 : 1;
    // Directional bias: prefetch more frames ahead in the user's scrub direction.
    const offsets = [
      0,
      dir,
      2 * dir,
      -dir,
      3 * dir,
      4 * dir,
      5 * dir,
      -2 * dir,
      6 * dir,
      7 * dir,
      8 * dir,
      -3 * dir,
      9 * dir,
      10 * dir,
      11 * dir,
      12 * dir,
    ];

    const nextWindow = new Set<string>();
    const plan: Array<{ url: string; priority: "high" | "low" }> = [];
    for (let i = 0; i < offsets.length; i++) {
      const idx = activeIndex + offsets[i];
      if (idx < 0 || idx >= photoIds.length) continue;
      const url = this.getUrl(photoIds[idx], sessionGen, "preview");
      nextWindow.add(url);
      plan.push({ url, priority: i < 3 ? "high" : "low" });
    }

    // Abort stale preview fetches outside the new window to free HTTP/1.1 connection slots immediately.
    for (const [url, entry] of this.inflight.entries()) {
      if (entry.variant === "preview" && !nextWindow.has(url) && !this.pinned.has(url)) {
        entry.controller.abort();
        this.inflight.delete(url);
      }
    }
    this.activeWindowUrls = nextWindow;

    for (const item of plan) {
      if (!this.previews.has(item.url)) {
        void this.acquire(item.url, "preview", item.priority);
      }
    }
  }

  public clear(): void {
    for (const entry of this.inflight.values()) {
      entry.controller.abort();
    }
    this.inflight.clear();
    this.activeWindowUrls.clear();
    this.pinned.clear();
    for (const e of this.previews.values()) {
      try {
        e.bitmap.close();
      } catch {}
    }
    for (const e of this.thumbs.values()) {
      try {
        e.bitmap.close();
      } catch {}
    }
    this.previews.clear();
    this.thumbs.clear();
  }

  private evictMap(map: Map<string, BitmapEntry>, maxSize: number): void {
    if (map.size <= maxSize) return;
    for (const [key, entry] of map) {
      if (map.size <= maxSize) break;
      if (this.pinned.has(key) || (entry.variant === "preview" && this.activeWindowUrls.has(key) && map.size <= maxSize + 2)) {
        continue;
      }
      map.delete(key);
      try {
        entry.bitmap.close();
      } catch {}
    }
  }
}

export const imagePool = new ImageBitmapPool();
