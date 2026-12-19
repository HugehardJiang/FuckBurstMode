import { Aperture, Camera, CheckCheck, Clock, FileImage, HardDrive, Star, Trash2 } from "lucide-react";
import { memo } from "react";
import { HoldButton } from "@/components/bui/hold-button";
import { formatBytes, formatDateTimeFull, getBundleLabel } from "@/lib/format";
import { cn } from "@/lib/utils";
import type { LogicalPhoto, Mark, PhotoState } from "@/types/cull";

interface ExifInspectorProps {
  photo: LogicalPhoto | undefined;
  state: PhotoState;
  burstId: string;
  burstCount: number;
  burstPicksCount: number;
  onSetMark: (photoId: string, mark: Mark) => void;
  onSetRating: (photoId: string, rating: number) => void;
  onKeepPicksRejectRest: (burstId: string) => void;
  onRejectBurst: (burstId: string) => void;
}

export const ExifInspector = memo(function ExifInspector({
  photo,
  state,
  burstId,
  burstCount,
  burstPicksCount,
  onSetMark,
  onSetRating,
  onKeepPicksRejectRest,
  onRejectBurst,
}: ExifInspectorProps) {
  if (!photo) {
    return (
      <aside className="flex h-full w-72 shrink-0 items-center justify-center border-l border-white/[0.12] bg-[#060606] text-xs text-neutral-500">
        未选中照片
      </aside>
    );
  }

  const m = photo.meta;
  const totalBytes = (photo.rawSize ?? 0) + (photo.jpgSize ?? 0);

  return (
    <aside className="flex h-full w-72 shrink-0 flex-col overflow-y-auto border-l border-white/[0.12] bg-[#060606] p-3.5 text-xs select-none">
      {/* Header */}
      <div className="border-b border-white/[0.08] pb-3">
        <div className="flex items-center justify-between gap-2">
          <span className="truncate font-semibold text-neutral-100">{photo.baseName}</span>
          <span className="home-mono shrink-0 rounded bg-sky-500/15 px-1.5 py-0.5 text-[10px] font-semibold text-sky-300">
            {getBundleLabel(photo)}
          </span>
        </div>
        <div className="mt-1 flex items-center gap-1.5 text-[11px] text-neutral-500">
          <Clock className="size-3" />
          <span className="home-mono">{formatDateTimeFull(m.timestampMs || photo.modTimeMs)}</span>
        </div>
      </div>

      {/* Star Rating & Triage */}
      <div className="space-y-2.5 border-b border-white/[0.08] py-3">
        <div className="flex items-center justify-between">
          <span className="text-[11px] text-neutral-400">星级评分 (1-5 / 0)</span>
          <div className="flex items-center gap-1">
            {[1, 2, 3, 4, 5].map((star) => {
              const filled = state.rating >= star;
              return (
                <button
                  key={star}
                  type="button"
                  onClick={() => onSetRating(photo.id, state.rating === star ? 0 : star)}
                  className="p-0.5 transition-transform hover:scale-110"
                >
                  <Star
                    className={cn(
                      "size-4",
                      filled ? "fill-amber-400 text-amber-400" : "text-neutral-600 hover:text-neutral-400"
                    )}
                  />
                </button>
              );
            })}
          </div>
        </div>

        <div className="grid grid-cols-3 gap-1.5">
          <button
            type="button"
            onClick={() => onSetMark(photo.id, "pick")}
            className={cn(
              "rounded-md border py-1.5 text-[11px] font-medium transition-colors",
              state.mark === "pick"
                ? "border-emerald-500 bg-emerald-500/20 text-emerald-300"
                : "border-white/10 bg-white/[0.03] text-neutral-300 hover:bg-white/[0.08]"
            )}
          >
            入选 (E)
          </button>
          <button
            type="button"
            onClick={() => onSetMark(photo.id, "")}
            className={cn(
              "rounded-md border py-1.5 text-[11px] font-medium transition-colors",
              state.mark === ""
                ? "border-white/30 bg-white/10 text-white"
                : "border-white/10 bg-white/[0.03] text-neutral-400 hover:bg-white/[0.08]"
            )}
          >
            待定 (R)
          </button>
          <button
            type="button"
            onClick={() => onSetMark(photo.id, "reject")}
            className={cn(
              "rounded-md border py-1.5 text-[11px] font-medium transition-colors",
              state.mark === "reject"
                ? "border-red-500 bg-red-500/20 text-red-300"
                : "border-white/10 bg-white/[0.03] text-neutral-300 hover:bg-white/[0.08]"
            )}
          >
            淘汰 (Q)
          </button>
        </div>
      </div>

      {/* Shooting Specs */}
      <div className="space-y-2 border-b border-white/[0.08] py-3">
        <div className="flex items-center gap-1.5 text-[11px] font-medium text-neutral-400">
          <Aperture className="size-3.5" />
          <span>拍摄参数</span>
        </div>

        <div className="grid grid-cols-2 gap-1.5">
          <div className="rounded-lg border border-white/[0.08] bg-white/[0.02] p-2">
            <div className="text-[10px] text-neutral-500">快门</div>
            <div className="home-mono mt-0.5 text-xs font-medium text-neutral-100">
              {m.exposureTime || "—"}
            </div>
          </div>
          <div className="rounded-lg border border-white/[0.08] bg-white/[0.02] p-2">
            <div className="text-[10px] text-neutral-500">光圈</div>
            <div className="home-mono mt-0.5 text-xs font-medium text-neutral-100">
              {m.fNumber > 0 ? `f/${m.fNumber.toFixed(1)}` : "—"}
            </div>
          </div>
          <div className="rounded-lg border border-white/[0.08] bg-white/[0.02] p-2">
            <div className="text-[10px] text-neutral-500">ISO</div>
            <div className="home-mono mt-0.5 text-xs font-medium text-neutral-100">
              {m.iso > 0 ? m.iso : "—"}
            </div>
          </div>
          <div className="rounded-lg border border-white/[0.08] bg-white/[0.02] p-2">
            <div className="text-[10px] text-neutral-500">焦距</div>
            <div className="home-mono mt-0.5 text-xs font-medium text-neutral-100">
              {m.focalLength > 0 ? `${Math.round(m.focalLength)}mm` : "—"}
            </div>
          </div>
        </div>

        <div className="space-y-1 pt-1 text-[11px]">
          <div className="flex items-center justify-between gap-2 text-neutral-400">
            <span className="inline-flex items-center gap-1">
              <Camera className="size-3" /> 机身
            </span>
            <span className="truncate text-neutral-200">{[m.make, m.model].filter(Boolean).join(" ") || "—"}</span>
          </div>
          <div className="flex items-center justify-between gap-2 text-neutral-400">
            <span className="inline-flex items-center gap-1">
              <FileImage className="size-3" /> 镜头
            </span>
            <span className="truncate text-neutral-200">{m.lens || "—"}</span>
          </div>
        </div>
      </div>

      {/* Bundled Files */}
      <div className="space-y-1.5 border-b border-white/[0.08] py-3">
        <div className="flex items-center gap-1.5 text-[11px] font-medium text-neutral-400">
          <HardDrive className="size-3.5" />
          <span>捆绑文件 ({formatBytes(totalBytes)})</span>
        </div>
        {photo.hasRaw && (
          <div className="flex items-center justify-between rounded-md border border-white/[0.07] bg-white/[0.02] px-2 py-1.5">
            <span className="home-mono text-[11px] text-amber-300">{photo.rawFormat}</span>
            <span className="home-mono text-[11px] text-neutral-400">{formatBytes(photo.rawSize ?? 0)}</span>
          </div>
        )}
        {photo.hasJpg && (
          <div className="flex items-center justify-between rounded-md border border-white/[0.07] bg-white/[0.02] px-2 py-1.5">
            <span className="home-mono text-[11px] text-emerald-300">JPG</span>
            <span className="home-mono text-[11px] text-neutral-400">{formatBytes(photo.jpgSize ?? 0)}</span>
          </div>
        )}
      </div>

      {/* Burst Actions */}
      {burstId && (
        <div className="space-y-2 pt-3">
          <div className="text-[11px] font-medium text-neutral-400">
            连拍组批处理 ({burstCount} 帧 · 已选 {burstPicksCount})
          </div>
          <button
            type="button"
            onClick={() => onKeepPicksRejectRest(burstId)}
            className="flex w-full items-center justify-center gap-1.5 rounded-lg border border-emerald-500/35 bg-emerald-500/15 py-2 text-xs font-medium text-emerald-300 transition-colors hover:bg-emerald-500/25"
          >
            <CheckCheck className="size-3.5" />
            <span>留精弃废并跳下组 (Space)</span>
          </button>

          <HoldButton
            variant="red"
            icon={Trash2IconProxy}
            holdDuration={650}
            completeLabel="已淘汰整组"
            onHoldComplete={() => onRejectBurst(burstId)}
            className="h-9 w-full text-xs"
          >
            长按整组淘汰 (Shift+Q)
          </HoldButton>
        </div>
      )}
    </aside>
  );
});

const Trash2IconProxy = Trash2;
