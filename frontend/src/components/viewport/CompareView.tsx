import { Check, Columns2, Lock, RotateCcw, X } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { imagePool } from "@/lib/imagePool";
import { formatTimestampMs, getBundleLabel, getRotationStyle } from "@/lib/format";
import { cn } from "@/lib/utils";
import type { LogicalPhoto, Mark, PhotoState } from "@/types/cull";

interface CompareViewProps {
  photos: LogicalPhoto[];
  states: Record<string, PhotoState>;
  sessionGen: number;
  activePhotoId: string;
  onSelectPhoto: (photoId: string) => void;
  onSetMark: (photoId: string, mark: Mark) => void;
  onExitCompare: () => void;
}

export function CompareView({
  photos,
  states,
  sessionGen,
  activePhotoId,
  onSelectPhoto,
  onSetMark,
  onExitCompare,
}: CompareViewProps) {
  const [zoom, setZoom] = useState(1);
  const [pan, setPan] = useState({ x: 0.5, y: 0.5 });
  const dragRef = useRef<{
    active: boolean;
    startX: number;
    startY: number;
    startPanX: number;
    startPanY: number;
  }>({ active: false, startX: 0, startY: 0, startPanX: 0.5, startPanY: 0.5 });

  const handleWheel = useCallback((e: React.WheelEvent<HTMLDivElement>) => {
    e.preventDefault();
    const factor = e.deltaY < 0 ? 1.18 : 1 / 1.18;
    setZoom((prev) => {
      const next = Math.min(6, Math.max(1, prev * factor));
      return next < 1.04 ? 1 : next;
    });
  }, []);

  const handlePointerDown = useCallback(
    (e: React.PointerEvent<HTMLDivElement>) => {
      if (e.button !== 0 || zoom <= 1) return;
      e.currentTarget.setPointerCapture(e.pointerId);
      dragRef.current = {
        active: true,
        startX: e.clientX,
        startY: e.clientY,
        startPanX: pan.x,
        startPanY: pan.y,
      };
    },
    [pan, zoom]
  );

  const handlePointerMove = useCallback(
    (e: React.PointerEvent<HTMLDivElement>) => {
      if (!dragRef.current.active) return;
      const rect = e.currentTarget.getBoundingClientRect();
      if (rect.width <= 0 || rect.height <= 0) return;
      const dx = (e.clientX - dragRef.current.startX) / (rect.width * zoom);
      const dy = (e.clientY - dragRef.current.startY) / (rect.height * zoom);
      setPan({
        x: Math.min(1, Math.max(0, dragRef.current.startPanX - dx)),
        y: Math.min(1, Math.max(0, dragRef.current.startPanY - dy)),
      });
    },
    [zoom]
  );

  const handlePointerUp = useCallback(() => {
    dragRef.current.active = false;
  }, []);

  const toggleZoom100 = useCallback(() => {
    setZoom((prev) => (prev > 1.05 ? 1 : 2.5));
  }, []);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.ctrlKey || e.metaKey || e.altKey) return;
      if (e.key === "z" || e.key === "Z") {
        e.preventDefault();
        toggleZoom100();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [toggleZoom100]);

  if (photos.length === 0) {
    return (
      <div className="flex h-full items-center justify-center text-sm text-neutral-500">
        当前没有可对比的照片
      </div>
    );
  }

  const gridCols =
    photos.length <= 2 ? "grid-cols-2" : photos.length === 3 ? "grid-cols-3" : "grid-cols-2 grid-rows-2";

  return (
    <div className="relative flex h-full w-full flex-col bg-neutral-950 select-none">
      {/* Sync toolbar */}
      <div className="flex h-10 shrink-0 items-center justify-between border-b border-white/[0.1] bg-black/70 px-4 text-xs text-neutral-300 backdrop-blur-md">
        <div className="flex items-center gap-2">
          <Columns2 className="size-3.5 text-neutral-400" />
          <span className="font-medium text-white">并排同步对比 ({photos.length} 张)</span>
          <span className="hidden items-center gap-1 rounded-full border border-white/10 bg-white/5 px-2 py-0.5 text-[11px] text-neutral-400 sm:inline-flex">
            <Lock className="size-3" /> 缩放与平移已锁定同步
          </span>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={toggleZoom100}
            className={cn(
              "rounded-md border px-2.5 py-1 text-[11px] font-medium transition-colors",
              zoom > 1.05
                ? "border-white bg-white text-black"
                : "border-white/15 bg-white/5 text-neutral-300 hover:bg-white/10"
            )}
          >
            {zoom > 1.05 ? `${zoom.toFixed(1)}× 放大中` : "1:1 同步放大 (Z)"}
          </button>
          {zoom > 1 && (
            <button
              type="button"
              onClick={() => {
                setZoom(1);
                setPan({ x: 0.5, y: 0.5 });
              }}
              className="inline-flex items-center gap-1 rounded-md border border-white/15 bg-white/5 px-2 py-1 text-[11px] text-neutral-300 hover:bg-white/10"
            >
              <RotateCcw className="size-3" /> 重置
            </button>
          )}
          <button
            type="button"
            onClick={onExitCompare}
            className="rounded-md border border-white/15 bg-white/5 px-2.5 py-1 text-[11px] text-neutral-200 hover:bg-white/15"
          >
            返回单图 (X)
          </button>
        </div>
      </div>

      {/* Synchronized panes */}
      <div className={cn("grid flex-1 gap-px bg-white/[0.08] p-1 min-h-0", gridCols)}>
        {photos.map((photo, idx) => {
          const st = states[photo.id] ?? { mark: "", rating: 0 };
          const isActive = photo.id === activePhotoId;
          const url = imagePool.getUrl(photo.id, sessionGen, "preview");
          const rotStyle = getRotationStyle(photo.meta.orientation, photo.meta.needsCssRotation);

          return (
            <div
              key={photo.id}
              onClick={() => onSelectPhoto(photo.id)}
              onDoubleClick={toggleZoom100}
              onWheel={handleWheel}
              onPointerDown={handlePointerDown}
              onPointerMove={handlePointerMove}
              onPointerUp={handlePointerUp}
              onPointerCancel={handlePointerUp}
              className={cn(
                "relative flex items-center justify-center overflow-hidden bg-black transition-colors",
                zoom > 1 ? "cursor-grab active:cursor-grabbing" : "cursor-pointer",
                isActive ? "ring-2 ring-inset ring-white/80" : "ring-1 ring-inset ring-white/[0.06]"
              )}
            >
              <img
                src={url}
                alt={photo.baseName}
                draggable={false}
                className="max-h-full max-w-full object-contain will-change-transform"
                style={{
                  ...rotStyle,
                  transformOrigin: `${pan.x * 100}% ${pan.y * 100}%`,
                  transform: `${rotStyle.transform ?? ""} scale(${zoom})`.trim(),
                }}
              />

              {/* Top-left info badge */}
              <div className="pointer-events-none absolute top-2.5 left-2.5 flex items-center gap-1.5 rounded-md border border-white/10 bg-black/75 px-2 py-1 text-[11px] backdrop-blur-md">
                <span className="home-mono font-semibold text-white">#{idx + 1}</span>
                <span className="max-w-[140px] truncate text-neutral-300">{photo.baseName}</span>
                <span className="rounded bg-white/10 px-1 py-0.5 text-[10px] text-neutral-300">
                  {getBundleLabel(photo)}
                </span>
              </div>

              {/* Bottom quick mark buttons */}
              <div
                className="absolute bottom-2.5 left-2.5 right-2.5 flex items-center justify-between"
                onClick={(e) => e.stopPropagation()}
              >
                <span className="home-mono rounded-md border border-white/10 bg-black/70 px-2 py-0.5 text-[11px] text-neutral-300 backdrop-blur-md">
                  {formatTimestampMs(photo.meta.timestampMs || photo.modTimeMs)}
                  {photo.meta.exposureTime ? ` · ${photo.meta.exposureTime}` : ""}
                  {photo.meta.iso ? ` · ISO ${photo.meta.iso}` : ""}
                </span>

                <div className="flex items-center gap-1">
                  <button
                    type="button"
                    onClick={() => onSetMark(photo.id, st.mark === "pick" ? "" : "pick")}
                    className={cn(
                      "inline-flex items-center gap-1 rounded-md border px-2 py-1 text-[11px] font-medium backdrop-blur-md transition-colors",
                      st.mark === "pick"
                        ? "border-emerald-400/60 bg-emerald-500 text-black"
                        : "border-white/15 bg-black/70 text-neutral-200 hover:bg-emerald-500/20 hover:text-emerald-300"
                    )}
                  >
                    <Check className="size-3" /> 入选
                  </button>
                  <button
                    type="button"
                    onClick={() => onSetMark(photo.id, st.mark === "reject" ? "" : "reject")}
                    className={cn(
                      "inline-flex items-center gap-1 rounded-md border px-2 py-1 text-[11px] font-medium backdrop-blur-md transition-colors",
                      st.mark === "reject"
                        ? "border-red-400/60 bg-red-500 text-white"
                        : "border-white/15 bg-black/70 text-neutral-200 hover:bg-red-500/20 hover:text-red-300"
                    )}
                  >
                    <X className="size-3" /> 淘汰
                  </button>
                </div>
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
}
