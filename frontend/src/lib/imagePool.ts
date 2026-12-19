// High-speed LRU pre-decoded image pool so keyboard/wheel scrubbing hits already-decoded bitmaps.

interface CacheEntry {
  url: string;
  img: HTMLImageElement;
  ready: boolean;
}

const MAX_DECODED_IMAGES = 32;

class ImagePredecodePool {
  private cache = new Map<string, CacheEntry>();
  private inflight = new Map<string, Promise<void>>();

  public getUrl(photoId: string, sessionGen: number, variant: "preview" | "thumb" = "preview"): string {
    return `/media/${variant}/${encodeURIComponent(photoId)}?s=${sessionGen}`;
  }

  public isReady(url: string): boolean {
    const entry = this.cache.get(url);
    return Boolean(entry?.ready);
  }

  public preload(url: string, priority: "high" | "low" = "low"): Promise<void> {
    const existing = this.cache.get(url);
    if (existing) {
      // Touch LRU order
      this.cache.delete(url);
      this.cache.set(url, existing);
      if (existing.ready) {
        return Promise.resolve();
      }
    }

    const active = this.inflight.get(url);
    if (active) {
      return active;
    }

    const promise = new Promise<void>((resolve) => {
      const img = new Image();
      img.decoding = priority === "high" ? "sync" : "async";

      const finish = (ok: boolean) => {
        this.inflight.delete(url);
        if (ok) {
          this.cache.set(url, { url, img, ready: true });
          this.evictIfNeeded();
        }
        resolve();
      };

      img.onload = () => {
        if (typeof img.decode === "function") {
          img
            .decode()
            .then(() => finish(true))
            .catch(() => finish(true));
        } else {
          finish(true);
        }
      };
      img.onerror = () => finish(false);
      img.src = url;
    });

    this.inflight.set(url, promise);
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

    for (let i = 0; i < offsets.length; i++) {
      const idx = activeIndex + offsets[i];
      if (idx < 0 || idx >= photoIds.length) continue;
      const url = this.getUrl(photoIds[idx], sessionGen, "preview");
      void this.preload(url, i < 3 ? "high" : "low");
    }
  }

  public clear(): void {
    this.cache.clear();
    this.inflight.clear();
  }

  private evictIfNeeded(): void {
    while (this.cache.size > MAX_DECODED_IMAGES) {
      const oldestKey = this.cache.keys().next().value;
      if (!oldestKey) break;
      this.cache.delete(oldestKey);
    }
  }
}

export const imagePool = new ImagePredecodePool();
