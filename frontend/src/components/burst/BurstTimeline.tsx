import { Check, X } from "lucide-react";
import { memo, useCallback, useEffect, useRef, useState } from "react";
import { bridge } from "@/lib/bridge";
import { imagePool } from "@/lib/imagePool";
import { cn } from "@/lib/utils";
import { getVirtualMetrics, indexToScrollPos } from "@/lib/virtualScale";
import type { PhotoView } from "@/types/cull";

interface BurstTimelineProps {
  totalCount: number;
  activePhotoId: string;
  activeIndex: number;
  activeBurstId: string;
  activeBurstIndex: number;
  activeBurstDurationMs: number;
  burstMode: boolean;
  filterMode: string;
  sessionGen: number;
  dataVersion: number;
  onSelectPhotoId: (photoId: string) => void;
  onStepPhoto: (delta: number) => void;
}

const ITEM_WIDTH = 96;
const ITEM_GAP = 6;
const ITEM_STRIDE = ITEM_WIDTH + ITEM_GAP;
const OVERSCAN = 10;
const PAGE_SIZE = 48;
const MAX_CACHED_PAGES = 12;

export const BurstTimeline = memo(function BurstTimeline({
  totalCount,
  activePhotoId,
  activeIndex,
  activeBurstId,
  activeBurstIndex,
  activeBurstDurationMs,
  burstMode,
  filterMode,
  sessionGen,
  dataVersion,
  onSelectPhotoId,
  onStepPhoto,
}: BurstTimelineProps) {
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const [scrollLeft, setScrollLeft] = useState(0);
  const [viewWidth, setViewWidth] = useState(960);
  const [windowTotal, setWindowTotal] = useState(totalCount);
  const [tick, setTick] = useState(0);

  const scopeKey = burstMode && activeBurstId ? `b:${activeBurstId}` : `f:${filterMode}`;
  const pagesRef = useRef(new Map<number, PhotoView[]>());
  const inflightRef = useRef(new Set<number>());
  const cacheKeyRef = useRef("");
  const cacheVersionRef = useRef(-1);

  useEffect(() => {
    const fullKey = `${sessionGen}|${scopeKey}`;
    if (cacheKeyRef.current !== fullKey) {
      cacheKeyRef.current = fullKey;
      pagesRef.current.clear();
      inflightRef.current.clear();
      setWindowTotal(totalCount);
      setScrollLeft(0);
      if (scrollRef.current) scrollRef.current.scrollLeft = 0;
      setTick((t) => t + 1);
    }
    if (cacheVersionRef.current !== dataVersion) {
      cacheVersionRef.current = dataVersion;
      pagesRef.current.clear();
      inflightRef.current.clear();
      setTick((t) => t + 1);
    }
  }, [sessionGen, scopeKey, dataVersion, totalCount]);

  useEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    setViewWidth(el.clientWidth || 960);
    if (typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(() => setViewWidth(el.clientWidth || 960));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  // Scaled auto-center inside flat mode (handles up to 10M frames without hitting Chromium CSS limits).
  useEffect(() => {
    if (burstMode) return;
    const el = scrollRef.current;
    if (!el || activeIndex < 0 || windowTotal <= 0) return;
    const nextPos = indexToScrollPos(
      activeIndex,
      windowTotal,
      ITEM_STRIDE,
      el.clientWidth || viewWidth,
      "center",
      el.scrollLeft
    );
    if (Math.abs(nextPos - el.scrollLeft) > 8) {
      el.scrollLeft = nextPos;
      setScrollLeft(nextPos);
    }
  }, [activeIndex, burstMode, viewWidth, windowTotal]);

  const effectiveTotal = Math.max(windowTotal, 0);
  const metrics = getVirtualMetrics(effectiveTotal, ITEM_STRIDE, viewWidth, scrollLeft, OVERSCAN);

  const ensurePage = useCallback(
    (page: number) => {
      if (pagesRef.current.has(page) || inflightRef.current.has(page)) return;
      const curKey = cacheKeyRef.current;
      const curVer = cacheVersionRef.current;
      const queryBurst = burstMode ? activeBurstId : "";
      inflightRef.current.add(page);
      bridge
        .getPhotoWindow(filterMode, queryBurst, page * PAGE_SIZE, PAGE_SIZE)
        .then((res) => {
          if (cacheKeyRef.current !== curKey || cacheVersionRef.current !== curVer) return;
          if (res.total !== windowTotal) {
            setWindowTotal(res.total);
          }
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
    [activeBurstId, burstMode, filterMode, windowTotal]
  );

  useEffect(() => {
    if (effectiveTotal <= 0 || metrics.endIndex <= metrics.startIndex) {
      ensurePage(0);
      return;
    }
    const pStart = Math.floor(metrics.startIndex / PAGE_SIZE);
    const pEnd = Math.floor((metrics.endIndex - 1) / PAGE_SIZE);
    for (let p = pStart; p <= pEnd; p++) {
      ensurePage(p);
    }
  }, [effectiveTotal, ensurePage, metrics.endIndex, metrics.startIndex, tick]);

  const handleWheel = (e: React.WheelEvent<HTMLDivElement>) => {
    if (Math.abs(e.deltaY) > Math.abs(e.deltaX)) {
      e.preventDefault();
      onStepPhoto(e.deltaY > 0 ? 1 : -1);
    }
  };

  const visibleIndices: number[] = [];
  for (let i = metrics.startIndex; i < metrics.endIndex; i++) {
    visibleIndices.push(i);
  }

  return (
    <div
      data-tour="burst-timeline"
      className="flex h-28 shrink-0 flex-col border-t border-white/[0.12] bg-[#050505] select-none"
    >
      <div className="flex h-6 shrink-0 items-center justify-between border-b border-white/[0.06] px-3 text-[11px] text-neutral-400">
        <div className="flex items-center gap-2 whitespace-nowrap">
          <span className="font-medium text-neutral-200">
            {burstMode
              ? `连拍栈 #${activeBurstIndex + 1} · 共 ${effectiveTotal.toLocaleString()} 帧`
              : `胶片带 · ${effectiveTotal.toLocaleString()} 张`}
          </span>
          {burstMode && effectiveTotal > 1 && (
            <span className="home-mono text-[10px] text-neutral-500">
              跨度 {(activeBurstDurationMs / 1000).toFixed(2)}s
            </span>
          )}
        </div>
        <span className="hidden truncate text-[10px] text-neutral-500 sm:inline">
          A/D 或 ←/→ 切帧 · W/S 切组 · E 入选 · Q 淘汰 · R 清除 · Space 留精弃废跳下组
        </span>
      </div>

      <div
        ref={scrollRef}
        onScroll={(e) => setScrollLeft(e.currentTarget.scrollLeft)}
        onWheel={handleWheel}
        className="no-scrollbar relative flex-1 overflow-x-auto overflow-y-hidden px-3 py-1.5"
      >
        <div style={{ width: metrics.trackSize, height: 72, position: "relative" }}>
          {visibleIndices.map((idx) => {
            const page = Math.floor(idx / PAGE_SIZE);
            const item = pagesRef.current.get(page)?.[idx % PAGE_SIZE];
            const left = metrics.offsetForIndex(idx);

            if (!item) {
              return (
                <div
                  key={`skel-${idx}`}
                  style={{ position: "absolute", left, top: 0, width: ITEM_WIDTH, height: 72 }}
                  className="rounded-md border border-white/[0.06] bg-neutral-900/70"
                />
              );
            }

            const isActive = item.photo.id === activePhotoId;
            const st = item.state ?? { mark: "", rating: 0 };
            const thumbUrl = imagePool.getUrl(item.photo.id, sessionGen, "thumb");

            return (
              <button
                key={item.photo.id}
                type="button"
                onClick={() => onSelectPhotoId(item.photo.id)}
                style={{ position: "absolute", left, top: 0, width: ITEM_WIDTH, height: 72 }}
                className={cn(
                  "group flex flex-col overflow-hidden rounded-md border bg-neutral-900 transition-transform",
                  isActive
                    ? "z-10 scale-[1.03] border-white ring-2 ring-white/40"
                    : "border-white/[0.1] opacity-75 hover:border-white/30 hover:opacity-100",
                  st.mark === "reject" && !isActive && "opacity-35"
                )}
              >
                <img
                  src={thumbUrl}
                  alt={item.photo.baseName}
                  loading="lazy"
                  decoding="async"
                  draggable={false}
                  className="h-full w-full object-cover"
                />

                <span className="home-mono absolute top-1 left-1 rounded bg-black/75 px-1 text-[9px] text-neutral-300">
                  {idx + 1}
                </span>

                {st.mark === "pick" && (
                  <span className="absolute top-1 right-1 flex size-4 items-center justify-center rounded-full bg-emerald-500 text-black shadow">
                    <Check className="size-2.5 stroke-[3]" />
                  </span>
                )}
                {st.mark === "reject" && (
                  <span className="absolute top-1 right-1 flex size-4 items-center justify-center rounded-full bg-red-500 text-white shadow">
                    <X className="size-2.5 stroke-[3]" />
                  </span>
                )}

                <div
                  className={cn(
                    "absolute inset-x-0 bottom-0 h-1",
                    st.mark === "pick"
                      ? "bg-emerald-500"
                      : st.mark === "reject"
                      ? "bg-red-500"
                      : "bg-transparent"
                  )}
                />
              </button>
            );
          })}
        </div>
      </div>
    </div>
  );
});
