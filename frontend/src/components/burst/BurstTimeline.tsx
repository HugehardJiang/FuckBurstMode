import { Check, X } from "lucide-react";
import { useEffect, useRef } from "react";
import { imagePool } from "@/lib/imagePool";
import { cn } from "@/lib/utils";
import type { BurstGroup, LogicalPhoto, PhotoState } from "@/types/cull";

interface BurstTimelineProps {
  photos: LogicalPhoto[];
  states: Record<string, PhotoState>;
  activePhotoId: string;
  activeBurst?: BurstGroup;
  burstMode: boolean;
  sessionGen: number;
  onSelectPhoto: (photoId: string) => void;
  onStepPhoto: (delta: number) => void;
}

export function BurstTimeline({
  photos,
  states,
  activePhotoId,
  activeBurst,
  burstMode,
  sessionGen,
  onSelectPhoto,
  onStepPhoto,
}: BurstTimelineProps) {
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const activeItemRef = useRef<HTMLButtonElement | null>(null);

  useEffect(() => {
    activeItemRef.current?.scrollIntoView({
      inline: "center",
      block: "nearest",
      behavior: "auto",
    });
  }, [activePhotoId]);

  const handleWheel = (e: React.WheelEvent<HTMLDivElement>) => {
    if (Math.abs(e.deltaY) > Math.abs(e.deltaX)) {
      e.preventDefault();
      onStepPhoto(e.deltaY > 0 ? 1 : -1);
    }
  };

  return (
    <div
      data-tour="burst-timeline"
      className="flex h-28 shrink-0 flex-col border-t border-white/[0.12] bg-[#050505] select-none"
    >
      {/* Mini header bar */}
      <div className="flex h-6 shrink-0 items-center justify-between border-b border-white/[0.06] px-3 text-[11px] text-neutral-400">
        <div className="flex items-center gap-2">
          <span className="font-medium text-neutral-200">
            {burstMode && activeBurst
              ? `连拍栈 #${activeBurst.index + 1} · 共 ${photos.length} 帧`
              : `胶片带 · ${photos.length} 张`}
          </span>
          {activeBurst && activeBurst.photoIds.length > 1 && (
            <span className="home-mono text-[10px] text-neutral-500">
              跨度 {(activeBurst.durationMs / 1000).toFixed(2)}s
            </span>
          )}
        </div>
        <span className="text-[10px] text-neutral-500">
          A/D 或 ←/→ 切帧 · W/S 切组 · E 入选 · Q 淘汰 · R 清除 · Space 留精弃废跳下组
        </span>
      </div>

      {/* Horizontal filmstrip */}
      <div
        ref={scrollRef}
        onWheel={handleWheel}
        className="no-scrollbar flex flex-1 items-center gap-1.5 overflow-x-auto px-3 py-1.5"
      >
        {photos.map((photo, idx) => {
          const isActive = photo.id === activePhotoId;
          const st = states[photo.id] ?? { mark: "", rating: 0 };
          const thumbUrl = imagePool.getUrl(photo.id, sessionGen, "thumb");

          return (
            <button
              key={photo.id}
              ref={isActive ? activeItemRef : undefined}
              type="button"
              onClick={() => onSelectPhoto(photo.id)}
              className={cn(
                "group relative flex h-[72px] w-[96px] shrink-0 flex-col overflow-hidden rounded-md border bg-neutral-900 transition-transform",
                isActive
                  ? "border-white ring-2 ring-white/40 scale-[1.03] z-10"
                  : "border-white/[0.1] opacity-75 hover:opacity-100 hover:border-white/30",
                st.mark === "reject" && !isActive && "opacity-35"
              )}
            >
              <img
                src={thumbUrl}
                alt={photo.baseName}
                loading="lazy"
                draggable={false}
                className="h-full w-full object-cover"
              />

              {/* Frame index */}
              <span className="home-mono absolute top-1 left-1 rounded bg-black/75 px-1 text-[9px] text-neutral-300">
                {idx + 1}
              </span>

              {/* Mark badge */}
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

              {/* Bottom status stripe */}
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
  );
}
