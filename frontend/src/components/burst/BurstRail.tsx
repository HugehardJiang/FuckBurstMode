import { Check, Layers, X } from "lucide-react";
import { memo, useCallback, useEffect, useRef, useState } from "react";
import { bridge } from "@/lib/bridge";
import { formatTimestampMs } from "@/lib/format";
import { imagePool } from "@/lib/imagePool";
import { cn } from "@/lib/utils";
import { getVirtualMetrics, indexToScrollPos } from "@/lib/virtualScale";
import type { BurstSummary } from "@/types/cull";

interface BurstRailProps {
  totalBursts: number;
  activeBurstIndex: number;
  sessionGen: number;
  dataVersion: number;
  onSelectBurstIndex: (burstIndex: number) => void;
}

const ROW_HEIGHT = 68;
const OVERSCAN = 8;
const PAGE_SIZE = 48;
const MAX_CACHED_PAGES = 12;

export const BurstRail = memo(function BurstRail({
  totalBursts,
  activeBurstIndex,
  sessionGen,
  dataVersion,
  onSelectBurstIndex,
}: BurstRailProps) {
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const [scrollTop, setScrollTop] = useState(0);
  const [viewHeight, setViewHeight] = useState(720);
  const [tick, setTick] = useState(0);

  const pagesRef = useRef(new Map<number, BurstSummary[]>());
  const inflightRef = useRef(new Set<number>());
  const cacheVersionRef = useRef(-1);
  const cacheSessionRef = useRef(-1);

  // Reset cache when folder/session changes; refetch visible pages cleanly on dataVersion updates.
  useEffect(() => {
    if (cacheSessionRef.current !== sessionGen) {
      pagesRef.current.clear();
      inflightRef.current.clear();
      cacheSessionRef.current = sessionGen;
    }
    if (cacheVersionRef.current !== dataVersion) {
      cacheVersionRef.current = dataVersion;
      // Clear cached pages so active window gets fresh pick/reject counts without leaking memory.
      pagesRef.current.clear();
      inflightRef.current.clear();
      setTick((t) => t + 1);
    }
  }, [sessionGen, dataVersion]);

  useEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    setViewHeight(el.clientHeight || 720);
    if (typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(() => setViewHeight(el.clientHeight || 720));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  // Scaled auto-scroll so jumping to burst #500,000 works smoothly inside Chromium's element limit.
  useEffect(() => {
    const el = scrollRef.current;
    if (!el || activeBurstIndex < 0 || totalBursts <= 0) return;
    const nextPos = indexToScrollPos(
      activeBurstIndex,
      totalBursts,
      ROW_HEIGHT,
      el.clientHeight || viewHeight,
      "nearest",
      el.scrollTop
    );
    if (Math.abs(nextPos - el.scrollTop) > 1) {
      el.scrollTop = nextPos;
      setScrollTop(nextPos);
    }
  }, [activeBurstIndex, totalBursts, viewHeight]);

  const metrics = getVirtualMetrics(totalBursts, ROW_HEIGHT, viewHeight, scrollTop, OVERSCAN);

  const ensurePage = useCallback(
    (page: number) => {
      if (pagesRef.current.has(page) || inflightRef.current.has(page)) return;
      const ver = cacheVersionRef.current;
      const sess = cacheSessionRef.current;
      inflightRef.current.add(page);
      bridge
        .getBurstWindow(page * PAGE_SIZE, PAGE_SIZE)
        .then((res) => {
          if (cacheSessionRef.current !== sess || cacheVersionRef.current !== ver) return;
          pagesRef.current.set(page, res.items);
          while (pagesRef.current.size > MAX_CACHED_PAGES) {
            const oldest = pagesRef.current.keys().next().value;
            if (oldest === undefined) break;
            pagesRef.current.delete(oldest);
          }
          setTick((t) => t + 1);
        })
        .catch(() => {})
        .finally(() => {
          inflightRef.current.delete(page);
        });
    },
    []
  );

  // Fetch only the pages covering the currently visible window.
  useEffect(() => {
    if (totalBursts <= 0 || metrics.endIndex <= metrics.startIndex) return;
    const pStart = Math.floor(metrics.startIndex / PAGE_SIZE);
    const pEnd = Math.floor((metrics.endIndex - 1) / PAGE_SIZE);
    for (let p = pStart; p <= pEnd; p++) {
      ensurePage(p);
    }
  }, [ensurePage, metrics.endIndex, metrics.startIndex, totalBursts, tick]);

  const visibleIndices: number[] = [];
  for (let i = metrics.startIndex; i < metrics.endIndex; i++) {
    visibleIndices.push(i);
  }

  return (
    <aside
      data-tour="burst-rail"
      className="flex h-full w-56 shrink-0 flex-col border-r border-white/[0.12] bg-[#060606] select-none"
    >
      <div className="flex h-9 shrink-0 items-center justify-between border-b border-white/[0.08] px-3">
        <div className="flex items-center gap-1.5 text-xs font-medium text-neutral-200">
          <Layers className="size-3.5 text-neutral-400" />
          <span>连拍栈</span>
        </div>
        <span className="home-mono text-[11px] text-neutral-500">
          {totalBursts.toLocaleString()} 组
        </span>
      </div>

      <div
        ref={scrollRef}
        onScroll={(e) => setScrollTop(e.currentTarget.scrollTop)}
        className="relative flex-1 overflow-y-auto px-1.5 py-1"
      >
        <div style={{ height: metrics.trackSize, position: "relative" }}>
          {visibleIndices.map((idx) => {
            const page = Math.floor(idx / PAGE_SIZE);
            const item = pagesRef.current.get(page)?.[idx % PAGE_SIZE];
            const top = metrics.offsetForIndex(idx);
            const isActive = idx === activeBurstIndex;

            if (!item) {
              return (
                <div
                  key={`skel-${idx}`}
                  style={{ position: "absolute", top, left: 0, right: 0, height: ROW_HEIGHT - 4 }}
                  className="flex items-center gap-2.5 rounded-lg border border-white/[0.05] bg-white/[0.02] p-1.5"
                >
                  <div className="h-12 w-16 shrink-0 rounded-md bg-neutral-900" />
                  <div className="flex-1 space-y-1.5">
                    <div className="h-2.5 w-10 rounded bg-white/[0.06]" />
                    <div className="h-2 w-16 rounded bg-white/[0.04]" />
                  </div>
                </div>
              );
            }

            const total = item.photoCount;
            const allRejected = total > 0 && item.rejectCount === total;
            const thumbUrl = item.coverPhotoId
              ? imagePool.getUrl(item.coverPhotoId, sessionGen, "thumb")
              : "";

            return (
              <button
                key={item.id}
                type="button"
                onClick={() => onSelectBurstIndex(idx)}
                style={{ position: "absolute", top, left: 0, right: 0, height: ROW_HEIGHT - 4 }}
                className={cn(
                  "group flex w-full items-center gap-2.5 rounded-lg border p-1.5 text-left transition-colors",
                  isActive
                    ? "border-white/40 bg-white/[0.09]"
                    : "border-transparent hover:border-white/[0.1] hover:bg-white/[0.04]",
                  allRejected && "opacity-45"
                )}
              >
                <div className="relative h-12 w-16 shrink-0 overflow-hidden rounded-md border border-white/10 bg-neutral-900">
                  {thumbUrl && (
                    <img
                      src={thumbUrl}
                      alt={item.coverBaseName || item.id}
                      loading="lazy"
                      decoding="async"
                      className="h-full w-full object-cover"
                    />
                  )}
                  {total > 1 && (
                    <span className="home-mono absolute right-1 bottom-1 rounded bg-black/80 px-1 py-0.2 text-[10px] font-semibold text-white">
                      ×{total}
                    </span>
                  )}
                </div>

                <div className="min-w-0 flex-1">
                  <div className="flex items-center justify-between gap-1">
                    <span className="home-mono text-[11px] font-medium text-neutral-200">
                      #{item.index + 1}
                    </span>
                    <div className="flex items-center gap-1">
                      {item.pickCount > 0 && (
                        <span className="inline-flex items-center gap-0.5 rounded-full bg-emerald-500/20 px-1.5 py-0.2 text-[10px] font-medium text-emerald-300">
                          <Check className="size-2.5" />
                          {item.pickCount}
                        </span>
                      )}
                      {allRejected && (
                        <span className="inline-flex items-center rounded-full bg-red-500/20 px-1 py-0.2 text-[10px] text-red-300">
                          <X className="size-2.5" />
                        </span>
                      )}
                    </div>
                  </div>
                  <div className="home-mono mt-0.5 truncate text-[10px] text-neutral-400">
                    {formatTimestampMs(item.startTimeMs)}
                  </div>
                  <div className="mt-0.5 truncate text-[10px] text-neutral-500">
                    {total > 1
                      ? `${(item.durationMs / 1000).toFixed(2)}s 连拍`
                      : item.coverBaseName || "单拍"}
                  </div>
                </div>
              </button>
            );
          })}
        </div>
      </div>
    </aside>
  );
});
