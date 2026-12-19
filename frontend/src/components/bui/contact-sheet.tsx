import { Check, Maximize2, Star, X, ZoomIn } from "lucide-react";
import { AnimatePresence, motion, useReducedMotion } from "motion/react";
import {
  type CSSProperties,
  type KeyboardEvent,
  type PointerEvent,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { cn } from "@/lib/utils";
import type { Mark } from "@/types/cull";

/** How much the loupe magnifies, and its size in px. */
const ZOOM = 3;
const LOUPE = 136;
const DRAW_EASE = [0.6, 0, 0.3, 1] as const;
const INITIAL_STRIPS = 10;
const STRIPS_BATCH = 10;

export interface ContactSheetItem {
  id: string;
  src: string;
  label: string;
  sublabel?: string;
  mark?: Mark;
  rating?: number;
  burstBadge?: string;
  isActive?: boolean;
}

export interface ContactSheetProps {
  items: ContactSheetItem[];
  /** Frames per film strip. */
  perStrip?: number;
  /** Printed on the film edge before each frame number. */
  firstFrame?: number;
  title?: string;
  subtitle?: string;
  /** Initial loupe toggle state when uncontrolled. */
  defaultLoupe?: boolean;
  onSelect?: (id: string) => void;
  onMark?: (id: string, mark: Mark) => void;
  onOpenPhoto?: (id: string) => void;
  onClearMarks?: () => void;
  onExport?: (pickedIds: string[]) => void;
  className?: string;
}

/** A small seeded random, so every frame keeps its own china-marker wobble. */
const seeded = (seed: number) => {
  let s = seed * 9301 + 49_297;
  return () => {
    s = (s * 9301 + 49_297) % 233_280;
    return s / 233_280;
  };
};

/**
 * A china-marker loop: a lopsided ellipse that runs past where it started,
 * drawn in a 100 x 100 box stretched over the frame.
 */
function loopPath(seed: number) {
  const rand = seeded(seed + 1);
  const start = -2.2 + rand() * 0.6;
  const sweep = Math.PI * 2 + 0.35 + rand() * 0.3;
  const tilt = (rand() - 0.5) * 0.12;
  const steps = 48;
  const points: string[] = [];
  for (let i = 0; i <= steps; i++) {
    const t = i / steps;
    const a = start + sweep * t;
    const grow = 1 + t * 0.06;
    const wobble = 1 + Math.sin(a * 3 + seed) * 0.015;
    const rx = 52 * grow * wobble;
    const ry = 55 * grow * wobble;
    const x = 50 + Math.cos(a) * rx - Math.sin(a) * ry * tilt;
    const y = 50 + Math.sin(a) * ry + Math.cos(a) * rx * tilt;
    points.push(`${i === 0 ? "M" : "L"}${x.toFixed(2)} ${y.toFixed(2)}`);
  }
  return points.join(" ");
}

function MarkStroke({
  mark,
  index,
  reduceMotion,
}: {
  mark: "pick" | "reject";
  index: number;
  reduceMotion: boolean;
}) {
  const draw = (delay: number) => ({
    initial: { pathLength: 0, opacity: 1 },
    animate: { pathLength: 1, opacity: 1 },
    transition: reduceMotion
      ? { duration: 0 }
      : {
          pathLength: { duration: 0.3, ease: DRAW_EASE, delay },
          opacity: { duration: 0 },
        },
  });

  const paths =
    mark === "pick"
      ? [loopPath(index)]
      : ["M14 16 Q 48 46 86 84", "M84 14 Q 54 50 16 86"];

  return (
    <motion.svg
      aria-hidden="true"
      className={cn(
        "pointer-events-none absolute -inset-1.5 z-10 h-[calc(100%+12px)] w-[calc(100%+12px)] overflow-visible",
        mark === "pick"
          ? "text-emerald-500 dark:text-emerald-400"
          : "text-red-600 dark:text-red-500"
      )}
      exit={{ opacity: 0, transition: { duration: reduceMotion ? 0 : 0.15 } }}
      preserveAspectRatio="none"
      viewBox="0 0 100 100"
    >
      {paths.map((d, i) => (
        <motion.path
          d={d}
          fill="none"
          key={d}
          stroke="currentColor"
          strokeLinecap="round"
          strokeLinejoin="round"
          strokeWidth={3}
          vectorEffect="non-scaling-stroke"
          {...draw(i * 0.18)}
        />
      ))}
    </motion.svg>
  );
}

const frameStyle = (src: string): CSSProperties => ({
  backgroundImage: src ? `url("${src}")` : undefined,
  backgroundSize: "cover",
  backgroundPosition: "50% 50%",
});

interface Lens {
  item: ContactSheetItem;
  left: number;
  top: number;
  size: string;
  position: string;
}

function lensFor(
  rect: DOMRect,
  px: number,
  py: number
): Pick<Lens, "size" | "position"> {
  const w = rect.width;
  const h = rect.height;
  return {
    size: `${w * ZOOM}px ${h * ZOOM}px`,
    position: `${LOUPE / 2 - px * ZOOM}px ${LOUPE / 2 - py * ZOOM}px`,
  };
}

const nextMark = (mark: Mark | undefined): Mark => {
  if (!mark) {
    return "pick";
  }
  return mark === "pick" ? "reject" : "";
};

function Frame({
  item,
  index,
  total,
  perStrip,
  number,
  loupe,
  reduceMotion,
  buttonRef,
  onSelect,
  onMark,
  onOpenPhoto,
  onNavigate,
  onLens,
  onLeave,
}: {
  item: ContactSheetItem;
  index: number;
  total: number;
  perStrip: number;
  number: number;
  loupe: boolean;
  reduceMotion: boolean;
  buttonRef: (el: HTMLButtonElement | null) => void;
  onSelect?: (id: string) => void;
  onMark?: (id: string, mark: Mark) => void;
  onOpenPhoto?: (id: string) => void;
  onNavigate: (nextIndex: number) => void;
  onLens: (
    event: PointerEvent<HTMLButtonElement>,
    item: ContactSheetItem
  ) => void;
  onLeave: () => void;
}) {
  const mark = item.mark ?? "";

  const onKeyDown = (event: KeyboardEvent<HTMLButtonElement>) => {
    if (event.ctrlKey || event.metaKey || event.altKey) return;
    const key = event.key.toLowerCase();
    if (key === "e") {
      event.preventDefault();
      onMark?.(item.id, mark === "pick" ? "" : "pick");
      return;
    }
    if (key === "q") {
      event.preventDefault();
      onMark?.(item.id, mark === "reject" ? "" : "reject");
      return;
    }
    if (key === "r" || key === "0" || event.key === "Backspace") {
      event.preventDefault();
      onMark?.(item.id, "");
      return;
    }
    if (event.key === "Enter") {
      event.preventDefault();
      onOpenPhoto?.(item.id);
      return;
    }
    if (event.key === "ArrowRight" || key === "d") {
      event.preventDefault();
      onNavigate(Math.min(total - 1, index + 1));
    } else if (event.key === "ArrowLeft" || key === "a") {
      event.preventDefault();
      onNavigate(Math.max(0, index - 1));
    } else if (event.key === "ArrowDown" || key === "s") {
      event.preventDefault();
      onNavigate(Math.min(total - 1, index + perStrip));
    } else if (event.key === "ArrowUp" || key === "w") {
      event.preventDefault();
      onNavigate(Math.max(0, index - perStrip));
    }
  };

  let state = "";
  if (mark === "pick") {
    state = "，已精选";
  } else if (mark === "reject") {
    state = "，已淘汰";
  }

  return (
    <div className="group/frame relative" data-frame-id={item.id}>
      <button
        aria-current={item.isActive ? "true" : undefined}
        aria-label={`第 ${number} 帧：${item.label}${state}`}
        className={cn(
          "relative block aspect-[3/2] w-full overflow-hidden rounded-[2px] bg-zinc-900 outline-none transition-shadow duration-150",
          "focus-visible:ring-2 focus-visible:ring-sky-400 focus-visible:ring-offset-2 focus-visible:ring-offset-zinc-950",
          item.isActive &&
            "ring-2 ring-amber-400/90 ring-offset-1 ring-offset-zinc-950",
          loupe && item.src && "cursor-none"
        )}
        onClick={() => {
          onLeave();
          if (onSelect) {
            onSelect(item.id);
          } else {
            onMark?.(item.id, nextMark(mark));
          }
        }}
        onDoubleClick={() => {
          onLeave();
          onOpenPhoto?.(item.id);
        }}
        onKeyDown={onKeyDown}
        onPointerLeave={onLeave}
        onPointerMove={(event) => onLens(event, item)}
        ref={buttonRef}
        type="button"
      >
        {item.src ? (
          <span
            className={cn(
              "absolute inset-0 bg-no-repeat transition-opacity duration-200",
              mark === "reject" && "opacity-35 grayscale-[40%]"
            )}
            style={frameStyle(item.src)}
          />
        ) : (
          <span className="absolute inset-0 flex items-center justify-center bg-zinc-900 text-[10px] text-zinc-600">
            加载缩略图…
          </span>
        )}

        {item.burstBadge ? (
          <span className="pointer-events-none absolute top-1.5 left-1.5 rounded bg-black/70 px-1.5 py-0.5 font-mono text-[9px] text-zinc-200 backdrop-blur-xs">
            {item.burstBadge}
          </span>
        ) : null}

        {typeof item.rating === "number" && item.rating > 0 ? (
          <span className="pointer-events-none absolute bottom-1.5 left-1.5 flex items-center gap-0.5 rounded bg-black/65 px-1 py-0.5 text-amber-400 backdrop-blur-xs">
            {Array.from({ length: Math.min(5, item.rating) }, (_, starIdx) => (
              <Star
                aria-hidden="true"
                className="size-2.5 fill-amber-400"
                key={starIdx}
              />
            ))}
          </span>
        ) : null}
      </button>

      {/* Hover quick-mark & open controls */}
      {(onMark || onOpenPhoto) && (
        <div
          className="absolute top-1.5 right-1.5 z-20 flex items-center gap-1 opacity-0 transition-opacity duration-150 group-focus-within/frame:opacity-100 group-hover/frame:opacity-100"
          onPointerEnter={onLeave}
        >
          {onMark ? (
            <>
              <button
                aria-label="标记精选 (E)"
                aria-pressed={mark === "pick"}
                className={cn(
                  "flex size-5 items-center justify-center rounded-full border backdrop-blur-sm transition-colors",
                  mark === "pick"
                    ? "border-emerald-400 bg-emerald-500 text-zinc-950"
                    : "border-white/20 bg-black/70 text-emerald-300 hover:bg-emerald-500/80 hover:text-zinc-950"
                )}
                onClick={(e) => {
                  e.stopPropagation();
                  onMark(item.id, mark === "pick" ? "" : "pick");
                }}
                title="精选 (E)"
                type="button"
              >
                <Check aria-hidden="true" className="size-3" strokeWidth={2.5} />
              </button>
              <button
                aria-label="标记淘汰 (Q)"
                aria-pressed={mark === "reject"}
                className={cn(
                  "flex size-5 items-center justify-center rounded-full border backdrop-blur-sm transition-colors",
                  mark === "reject"
                    ? "border-red-400 bg-red-500 text-white"
                    : "border-white/20 bg-black/70 text-red-300 hover:bg-red-500/80 hover:text-white"
                )}
                onClick={(e) => {
                  e.stopPropagation();
                  onMark(item.id, mark === "reject" ? "" : "reject");
                }}
                title="淘汰 (Q)"
                type="button"
              >
                <X aria-hidden="true" className="size-3" strokeWidth={2.5} />
              </button>
            </>
          ) : null}
          {onOpenPhoto ? (
            <button
              aria-label="查看大图 (Enter)"
              className="flex size-5 items-center justify-center rounded-full border border-white/20 bg-black/70 text-zinc-200 backdrop-blur-sm transition-colors hover:bg-white hover:text-zinc-950"
              onClick={(e) => {
                e.stopPropagation();
                onOpenPhoto(item.id);
              }}
              title="查看大图 (双击 / Enter)"
              type="button"
            >
              <Maximize2 aria-hidden="true" className="size-2.5" />
            </button>
          ) : null}
        </div>
      )}

      <AnimatePresence initial={false}>
        {mark === "pick" || mark === "reject" ? (
          <MarkStroke
            index={index}
            key={mark}
            mark={mark}
            reduceMotion={reduceMotion}
          />
        ) : null}
      </AnimatePresence>
    </div>
  );
}

/** A row of sprocket holes along the film edge. */
function Sprockets() {
  return (
    <div
      aria-hidden="true"
      className="mx-1 h-[5px]"
      style={{
        backgroundImage:
          "repeating-linear-gradient(to right, var(--paper) 0 7px, transparent 7px 14px)",
      }}
    />
  );
}

/**
 * A photographer's contact sheet for culling a shoot on classic film strips.
 * Green grease-pencil loops mark picks, red crosses strike out rejects, and a
 * hover loupe inspects 3x detail on demand.
 */
export function ContactSheet({
  items,
  perStrip = 4,
  firstFrame = 1,
  title = "胶片接触表",
  subtitle = "单击选中，双击查看大图，P 精选 / X 淘汰 / U 清除，悬停放大镜检查对焦",
  defaultLoupe = true,
  onSelect,
  onMark,
  onOpenPhoto,
  onClearMarks,
  onExport,
  className,
}: ContactSheetProps) {
  const [lens, setLens] = useState<Lens | null>(null);
  const [loupe, setLoupe] = useState(defaultLoupe);
  const [exported, setExported] = useState(false);
  const [visibleStrips, setVisibleStrips] = useState(INITIAL_STRIPS);
  const sheetRef = useRef<HTMLDivElement>(null);
  const sentinelRef = useRef<HTMLDivElement>(null);
  const frameRefs = useRef<(HTMLButtonElement | null)[]>([]);
  const reduceMotion = Boolean(useReducedMotion());

  const strips = useMemo(() => {
    const safePerStrip = Math.max(1, perStrip);
    const result: number[][] = [];
    for (let i = 0; i < items.length; i += safePerStrip) {
      result.push(items.slice(i, i + safePerStrip).map((_, k) => i + k));
    }
    return result;
  }, [items, perStrip]);

  // Expand rendered strips if the active photo is further down the roll.
  useEffect(() => {
    const activeIdx = items.findIndex((item) => item.isActive);
    if (activeIdx === -1) {
      return;
    }
    const stripIndex = Math.floor(activeIdx / Math.max(1, perStrip)) + 2;
    setVisibleStrips((prev) => Math.max(prev, stripIndex));
  }, [items, perStrip]);

  // Reset batch count smoothly when the folder/list shrinks drastically.
  useEffect(() => {
    if (strips.length <= INITIAL_STRIPS) {
      setVisibleStrips(INITIAL_STRIPS);
    }
  }, [strips.length]);

  useEffect(() => {
    const sentinel = sentinelRef.current;
    if (!sentinel || visibleStrips >= strips.length) {
      return;
    }
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((entry) => entry.isIntersecting)) {
          setVisibleStrips((prev) =>
            Math.min(strips.length, prev + STRIPS_BATCH)
          );
        }
      },
      { rootMargin: "400px" }
    );
    observer.observe(sentinel);
    return () => observer.disconnect();
  }, [visibleStrips, strips.length]);

  const pickedIds = useMemo(
    () => items.filter((item) => item.mark === "pick").map((item) => item.id),
    [items]
  );
  const rejectedCount = useMemo(
    () => items.filter((item) => item.mark === "reject").length,
    [items]
  );

  useEffect(() => {
    setExported(false);
  }, [pickedIds.length]);

  const onNavigate = useCallback(
    (nextIndex: number) => {
      const target = items[nextIndex];
      if (!target) {
        return;
      }
      const neededStrip = Math.floor(nextIndex / Math.max(1, perStrip)) + 2;
      setVisibleStrips((prev) => Math.max(prev, neededStrip));
      onSelect?.(target.id);
      requestAnimationFrame(() => {
        frameRefs.current[nextIndex]?.focus();
      });
    },
    [items, perStrip, onSelect]
  );

  const onLens = (
    event: PointerEvent<HTMLButtonElement>,
    item: ContactSheetItem
  ) => {
    const sheet = sheetRef.current?.getBoundingClientRect();
    if (!(loupe && sheet && item.src) || event.pointerType !== "mouse") {
      setLens(null);
      return;
    }
    const rect = event.currentTarget.getBoundingClientRect();
    const px = event.clientX - rect.left;
    const py = event.clientY - rect.top;
    setLens({
      item,
      left: event.clientX - sheet.left,
      top: event.clientY - sheet.top,
      ...lensFor(rect, px, py),
    });
  };

  const renderedStrips = strips.slice(0, visibleStrips);

  return (
    <div
      className={cn(
        "relative w-full rounded-2xl border border-zinc-200 bg-white p-4 [--paper:#ffffff] sm:p-5 dark:border-zinc-800 dark:bg-zinc-900 dark:[--paper:#18181b]",
        className
      )}
      onScroll={() => {
        if (lens) {
          setLens(null);
        }
      }}
      ref={sheetRef}
    >
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="leading-tight">
          <p className="font-medium text-sm text-zinc-900 dark:text-zinc-100">
            {title}
          </p>
          <p className="mt-0.5 text-xs text-zinc-500 dark:text-zinc-400">
            {subtitle}
          </p>
        </div>
        <div className="flex items-center gap-2">
          <span className="text-xs text-zinc-500 tabular-nums dark:text-zinc-400">
            共 {items.length} 张 · 精选 {pickedIds.length} · 淘汰{" "}
            {rejectedCount}
          </span>
          <button
            aria-pressed={loupe}
            className={cn(
              "flex h-8 shrink-0 items-center gap-1.5 rounded-full px-3 font-medium text-xs outline-none transition-colors duration-150 focus-visible:ring-2 focus-visible:ring-zinc-400",
              loupe
                ? "bg-zinc-900 text-white dark:bg-zinc-100 dark:text-zinc-900"
                : "bg-zinc-100 text-zinc-600 hover:bg-zinc-200 dark:bg-zinc-800 dark:text-zinc-300 dark:hover:bg-zinc-700"
            )}
            onClick={() => {
              setLoupe((on) => !on);
              setLens(null);
            }}
            type="button"
          >
            <ZoomIn aria-hidden className="size-3.5" />
            放大镜
          </button>
        </div>
      </div>

      {items.length === 0 ? (
        <div className="mt-6 flex h-44 items-center justify-center rounded-xl border border-zinc-200 border-dashed text-sm text-zinc-500 dark:border-zinc-800 dark:text-zinc-400">
          当前筛选下暂无照片
        </div>
      ) : (
        <div className="mt-4 space-y-3 sm:space-y-4">
          {renderedStrips.map((strip, s) => (
            <div
              className="rounded-[3px] bg-zinc-950 py-1 [content-visibility:auto]"
              key={strip[0]}
            >
              <Sprockets />
              <div
                className="mt-1 grid gap-1.5 px-1.5"
                style={{ gridTemplateColumns: `repeat(${perStrip}, minmax(0, 1fr))` }}
              >
                {strip.map((i) => {
                  const item = items[i];
                  return (
                    <Frame
                      buttonRef={(el) => {
                        frameRefs.current[i] = el;
                      }}
                      index={i}
                      item={item}
                      key={item.id}
                      loupe={loupe}
                      number={firstFrame + i}
                      onLeave={() => setLens(null)}
                      onLens={onLens}
                      onMark={onMark}
                      onNavigate={onNavigate}
                      onOpenPhoto={onOpenPhoto}
                      onSelect={onSelect}
                      perStrip={perStrip}
                      reduceMotion={reduceMotion}
                      total={items.length}
                    />
                  );
                })}
              </div>
              <div
                aria-hidden="true"
                className="mt-1 grid gap-1.5 px-1.5 font-mono text-[9px] text-orange-300/75 leading-3"
                style={{ gridTemplateColumns: `repeat(${perStrip}, minmax(0, 1fr))` }}
              >
                {strip.map((i) => {
                  const item = items[i];
                  return (
                    <span
                      className="flex items-center justify-between gap-2 truncate px-1"
                      key={item.id}
                    >
                      <span className="truncate">
                        {firstFrame + i} · {item.label}
                      </span>
                      <span className="shrink-0 opacity-85">
                        {item.sublabel ?? `▸${firstFrame + i}A`}
                      </span>
                    </span>
                  );
                })}
              </div>
              <Sprockets />
              <span className="sr-only">胶卷第 {s + 1} 条</span>
            </div>
          ))}
          {visibleStrips < strips.length ? (
            <div
              className="flex h-10 items-center justify-center text-xs text-zinc-400 dark:text-zinc-500"
              ref={sentinelRef}
            >
              正在加载更多胶片条（{visibleStrips * perStrip} / {items.length}）…
            </div>
          ) : null}
        </div>
      )}

      {(onClearMarks || onExport) && items.length > 0 ? (
        <div className="mt-4 flex items-center justify-between gap-3">
          <p className="text-xs text-zinc-500 tabular-nums dark:text-zinc-400">
            已精选 {pickedIds.length} 张 · 已淘汰 {rejectedCount} 张
          </p>
          <div className="flex items-center gap-1.5">
            {onClearMarks ? (
              <button
                className="h-8 rounded-full px-3 font-medium text-xs text-zinc-600 outline-none transition-colors duration-150 hover:bg-zinc-100 focus-visible:ring-2 focus-visible:ring-zinc-400 disabled:opacity-40 dark:text-zinc-300 dark:hover:bg-zinc-800"
                disabled={pickedIds.length === 0 && rejectedCount === 0}
                onClick={onClearMarks}
                type="button"
              >
                清除标记
              </button>
            ) : null}
            {onExport ? (
              <button
                className={cn(
                  "flex h-8 items-center gap-1.5 rounded-full px-3.5 font-medium text-xs tabular-nums outline-none transition-colors duration-200 focus-visible:ring-2 focus-visible:ring-zinc-400 focus-visible:ring-offset-2 disabled:opacity-40 dark:focus-visible:ring-offset-zinc-900",
                  exported
                    ? "bg-emerald-600 text-white dark:bg-emerald-500 dark:text-emerald-950"
                    : "bg-zinc-900 text-white hover:bg-zinc-800 dark:bg-zinc-100 dark:text-zinc-900 dark:hover:bg-white"
                )}
                disabled={pickedIds.length === 0}
                onClick={() => {
                  onExport(pickedIds);
                  setExported(true);
                }}
                type="button"
              >
                {exported && (
                  <Check aria-hidden className="size-3.5" strokeWidth={2.5} />
                )}
                {exported ? "已发送至结算" : `去结算 ${pickedIds.length} 张`}
              </button>
            ) : null}
          </div>
        </div>
      ) : null}

      <AnimatePresence>
        {lens && lens.item.src ? (
          <motion.div
            animate={{ opacity: 1 }}
            aria-hidden="true"
            className="pointer-events-none absolute z-30 rounded-full bg-zinc-900 bg-no-repeat shadow-[0_8px_24px_rgb(0_0_0/0.35),0_0_0_1px_rgb(255_255_255/0.5),0_0_0_4px_rgb(24_24_27/0.9)]"
            exit={{ opacity: 0 }}
            initial={{ opacity: 0 }}
            style={{
              width: LOUPE,
              height: LOUPE,
              left: lens.left - LOUPE / 2,
              top: lens.top - LOUPE / 2,
              backgroundImage: `url("${lens.item.src}")`,
              backgroundSize: lens.size,
              backgroundPosition: lens.position,
            }}
            transition={{ duration: reduceMotion ? 0 : 0.12 }}
          />
        ) : null}
      </AnimatePresence>
    </div>
  );
}

export default ContactSheet;
