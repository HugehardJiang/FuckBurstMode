import { Check, Layers, X } from "lucide-react";
import { useEffect, useRef } from "react";
import { imagePool } from "@/lib/imagePool";
import { formatTimestampMs } from "@/lib/format";
import { cn } from "@/lib/utils";
import type { BurstGroup, LogicalPhoto, PhotoState } from "@/types/cull";

interface BurstRailProps {
  bursts: BurstGroup[];
  photosById: Map<string, LogicalPhoto>;
  states: Record<string, PhotoState>;
  activeBurstId: string;
  sessionGen: number;
  onSelectBurst: (burst: BurstGroup) => void;
}

export function BurstRail({
  bursts,
  photosById,
  states,
  activeBurstId,
  sessionGen,
  onSelectBurst,
}: BurstRailProps) {
  const activeRef = useRef<HTMLButtonElement | null>(null);

  useEffect(() => {
    activeRef.current?.scrollIntoView({ block: "nearest", behavior: "smooth" });
  }, [activeBurstId]);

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
        <span className="home-mono text-[11px] text-neutral-500">{bursts.length} 组</span>
      </div>

      <div className="flex-1 overflow-y-auto p-1.5 space-y-1">
        {bursts.map((burst) => {
          const isActive = burst.id === activeBurstId;
          let picks = 0;
          let rejects = 0;
          let firstPickId = "";
          for (const pid of burst.photoIds) {
            const m = states[pid]?.mark;
            if (m === "pick") {
              picks++;
              if (!firstPickId) firstPickId = pid;
            } else if (m === "reject") {
              rejects++;
            }
          }
          const total = burst.photoIds.length;
          const allRejected = total > 0 && rejects === total;
          const coverId = firstPickId || burst.coverPhotoId || burst.photoIds[0];
          const coverPhoto = coverId ? photosById.get(coverId) : undefined;
          const thumbUrl = coverId ? imagePool.getUrl(coverId, sessionGen, "thumb") : "";

          return (
            <button
              key={burst.id}
              ref={isActive ? activeRef : undefined}
              type="button"
              onClick={() => onSelectBurst(burst)}
              className={cn(
                "group relative flex w-full items-center gap-2.5 rounded-lg border p-1.5 text-left transition-colors",
                isActive
                  ? "border-white/40 bg-white/[0.09]"
                  : "border-transparent hover:border-white/[0.1] hover:bg-white/[0.04]",
                allRejected && "opacity-45"
              )}
            >
              {/* Stacked frame preview */}
              <div className="relative h-12 w-16 shrink-0 overflow-hidden rounded-md border border-white/10 bg-neutral-900">
                {thumbUrl && (
                  <img
                    src={thumbUrl}
                    alt={coverPhoto?.baseName ?? burst.id}
                    loading="lazy"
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
                    #{burst.index + 1}
                  </span>
                  <div className="flex items-center gap-1">
                    {picks > 0 && (
                      <span className="inline-flex items-center gap-0.5 rounded-full bg-emerald-500/20 px-1.5 py-0.2 text-[10px] font-medium text-emerald-300">
                        <Check className="size-2.5" />
                        {picks}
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
                  {formatTimestampMs(burst.startTimeMs)}
                </div>
                <div className="mt-0.5 truncate text-[10px] text-neutral-500">
                  {total > 1 ? `${(burst.durationMs / 1000).toFixed(2)}s 连拍` : coverPhoto?.baseName ?? "单拍"}
                </div>
              </div>
            </button>
          );
        })}
      </div>
    </aside>
  );
}
