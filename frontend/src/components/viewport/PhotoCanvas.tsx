import {
  Check,
  Columns2,
  LayoutGrid,
  Lock,
  Maximize2,
  PanelLeft,
  PanelRight,
  X,
  ZoomIn,
} from "lucide-react";
import { useCallback, useMemo, useRef, useState } from "react";
import { type DockTool, Toolbar } from "@/components/bui/toolbar";
import { formatTimestampMs, getBundleLabel, getRotationStyle } from "@/lib/format";
import { imagePool } from "@/lib/imagePool";
import { cn } from "@/lib/utils";
import type { LogicalPhoto, Mark, PhotoState } from "@/types/cull";

interface PhotoCanvasProps {
  photo: LogicalPhoto | undefined;
  state: PhotoState;
  sessionGen: number;
  zoomed: boolean;
  focusPoint: { nx: number; ny: number };
  showLeftRail: boolean;
  showRightPanel: boolean;
  onToggleZoom: (nx?: number, ny?: number) => void;
  onFocusPointChange: (nx: number, ny: number) => void;
  onOpenCompare: () => void;
  onOpenContactSheet: () => void;
  onToggleLeftRail: () => void;
  onToggleRightPanel: () => void;
  onStepPhoto: (delta: number) => void;
  onSetMark: (photoId: string, mark: Mark) => void;
}

export function PhotoCanvas({
  photo,
  state,
  sessionGen,
  zoomed,
  focusPoint,
  showLeftRail,
  showRightPanel,
  onToggleZoom,
  onFocusPointChange,
  onOpenCompare,
  onOpenContactSheet,
  onToggleLeftRail,
  onToggleRightPanel,
  onStepPhoto,
  onSetMark,
}: PhotoCanvasProps) {
  const stageRef = useRef<HTMLDivElement | null>(null);
  const imgRef = useRef<HTMLImageElement | null>(null);
  const [naturalSize, setNaturalSize] = useState<{ w: number; h: number }>({ w: 0, h: 0 });
  const dragRef = useRef<{
    active: boolean;
    moved: boolean;
    startX: number;
    startY: number;
    startNx: number;
    startNy: number;
  }>({ active: false, moved: false, startX: 0, startY: 0, startNx: 0.5, startNy: 0.5 });

  const url = photo ? imagePool.getUrl(photo.id, sessionGen, "preview") : "";

  // Compute true 1:1 scale relative to rendered image box when zoomed.
  const zoomScale = useMemo(() => {
    if (!zoomed) return 1;
    const imgEl = imgRef.current;
    if (imgEl && imgEl.clientWidth > 0 && naturalSize.w > 0) {
      return Math.min(6, Math.max(2.2, naturalSize.w / imgEl.clientWidth));
    }
    return 2.6;
  }, [zoomed, naturalSize.w, photo?.id]);

  const handlePointerDown = useCallback(
    (e: React.PointerEvent<HTMLDivElement>) => {
      if (e.button !== 0 || !zoomed) return;
      e.currentTarget.setPointerCapture(e.pointerId);
      dragRef.current = {
        active: true,
        moved: false,
        startX: e.clientX,
        startY: e.clientY,
        startNx: focusPoint.nx,
        startNy: focusPoint.ny,
      };
    },
    [focusPoint.nx, focusPoint.ny, zoomed]
  );

  const handlePointerMove = useCallback(
    (e: React.PointerEvent<HTMLDivElement>) => {
      if (!dragRef.current.active || !stageRef.current) return;
      const dxPx = e.clientX - dragRef.current.startX;
      const dyPx = e.clientY - dragRef.current.startY;
      if (Math.hypot(dxPx, dyPx) > 3) {
        dragRef.current.moved = true;
      }
      const rect = stageRef.current.getBoundingClientRect();
      if (rect.width <= 0 || rect.height <= 0) return;
      const dx = dxPx / (rect.width * zoomScale);
      const dy = dyPx / (rect.height * zoomScale);
      onFocusPointChange(
        Math.min(1, Math.max(0, dragRef.current.startNx - dx)),
        Math.min(1, Math.max(0, dragRef.current.startNy - dy))
      );
    },
    [onFocusPointChange, zoomScale]
  );

  const handlePointerUp = useCallback(() => {
    dragRef.current.active = false;
  }, []);

  const handleStageClick = useCallback(
    (e: React.MouseEvent<HTMLDivElement>) => {
      if (dragRef.current.moved) {
        dragRef.current.moved = false;
        return;
      }
      if (zoomed) {
        onToggleZoom();
        return;
      }
      const imgEl = imgRef.current;
      if (imgEl) {
        const rect = imgEl.getBoundingClientRect();
        if (
          e.clientX >= rect.left &&
          e.clientX <= rect.right &&
          e.clientY >= rect.top &&
          e.clientY <= rect.bottom
        ) {
          const nx = Math.min(1, Math.max(0, (e.clientX - rect.left) / rect.width));
          const ny = Math.min(1, Math.max(0, (e.clientY - rect.top) / rect.height));
          onToggleZoom(nx, ny);
          return;
        }
      }
      onToggleZoom(0.5, 0.5);
    },
    [onToggleZoom, zoomed]
  );

  const handleWheel = useCallback(
    (e: React.WheelEvent<HTMLDivElement>) => {
      if (Math.abs(e.deltaY) < 4 && Math.abs(e.deltaX) < 4) return;
      e.preventDefault();
      const delta = Math.abs(e.deltaY) >= Math.abs(e.deltaX) ? e.deltaY : e.deltaX;
      onStepPhoto(delta > 0 ? 1 : -1);
    },
    [onStepPhoto]
  );

  const tools: DockTool[] = useMemo(
    () => [
      {
        id: "fit",
        label: "适应窗口",
        icon: Maximize2,
        shortcut: "F",
        cursor: "zoom-in",
        onClick: () => {
          if (zoomed) onToggleZoom();
        },
      },
      {
        id: "loupe",
        label: "1:1 锁定放大",
        icon: ZoomIn,
        shortcut: "Z",
        cursor: "grab",
        onClick: () => {
          if (!zoomed) onToggleZoom();
        },
      },
      {
        id: "compare",
        label: "多图同步对比",
        icon: Columns2,
        shortcut: "X",
        onClick: onOpenCompare,
      },
      {
        id: "contact",
        label: "接触印相网格",
        icon: LayoutGrid,
        shortcut: "C",
        onClick: onOpenContactSheet,
      },
      {
        id: "rail",
        label: showLeftRail ? "隐藏连拍栏" : "显示连拍栏",
        icon: PanelLeft,
        active: showLeftRail,
        separatorBefore: true,
        onClick: onToggleLeftRail,
      },
      {
        id: "inspector",
        label: showRightPanel ? "隐藏参数栏" : "显示参数栏",
        icon: PanelRight,
        active: showRightPanel,
        onClick: onToggleRightPanel,
      },
    ],
    [
      onOpenCompare,
      onOpenContactSheet,
      onToggleLeftRail,
      onToggleRightPanel,
      onToggleZoom,
      showLeftRail,
      showRightPanel,
      zoomed,
    ]
  );

  if (!photo) {
    return (
      <div className="flex h-full w-full items-center justify-center bg-black text-sm text-neutral-500">
        当前筛选条件下没有照片
      </div>
    );
  }

  const rotStyle = getRotationStyle(photo.meta.orientation, photo.meta.needsCssRotation);
  const transformValue = zoomed
    ? `${rotStyle.transform ?? ""} scale(${zoomScale})`.trim()
    : rotStyle.transform;

  return (
    <Toolbar
      ariaLabel="看图工具坞"
      className="rounded-none border-0 bg-black"
      defaultEdge="bottom"
      dockClassName="border-white/[0.14] bg-neutral-950/90 text-neutral-100"
      shortcuts="off"
      tools={tools}
      value={zoomed ? "loupe" : "fit"}
    >
      <div
        ref={stageRef}
        data-tour="photo-stage"
        onClick={handleStageClick}
        onPointerDown={handlePointerDown}
        onPointerMove={handlePointerMove}
        onPointerUp={handlePointerUp}
        onPointerCancel={handlePointerUp}
        onWheel={handleWheel}
        className={cn(
          "relative flex h-full w-full items-center justify-center overflow-hidden bg-black select-none",
          zoomed ? "cursor-grab active:cursor-grabbing" : "cursor-zoom-in"
        )}
      >
        <img
          ref={imgRef}
          key={photo.id}
          src={url}
          alt={photo.baseName}
          draggable={false}
          onLoad={(e) => {
            const el = e.currentTarget;
            if (el.naturalWidth > 0) {
              setNaturalSize({ w: el.naturalWidth, h: el.naturalHeight });
            }
          }}
          className={cn(
            "max-h-full max-w-full object-contain will-change-transform",
            state.mark === "reject" && "opacity-60"
          )}
          style={{
            transformOrigin: `${focusPoint.nx * 100}% ${focusPoint.ny * 100}%`,
            transform: transformValue,
          }}
        />

        {/* Top-left file & bundle HUD */}
        <div className="pointer-events-none absolute top-3 left-3 flex flex-wrap items-center gap-1.5">
          <span className="home-mono rounded-md border border-white/15 bg-black/75 px-2 py-1 text-[11px] font-medium text-neutral-100 backdrop-blur-md">
            {photo.baseName}
          </span>
          <span className="home-mono rounded-md border border-white/15 bg-black/75 px-2 py-1 text-[11px] font-semibold text-sky-300 backdrop-blur-md">
            {getBundleLabel(photo)}
          </span>
          <span className="home-mono rounded-md border border-white/10 bg-black/70 px-2 py-1 text-[11px] text-neutral-400 backdrop-blur-md">
            {formatTimestampMs(photo.meta.timestampMs || photo.modTimeMs)}
          </span>
          {zoomed && (
            <span className="inline-flex items-center gap-1 rounded-md border border-amber-400/40 bg-amber-500/20 px-2 py-1 text-[11px] font-medium text-amber-200 backdrop-blur-md">
              <Lock className="size-3" /> 1:1 焦点已锁定 ({zoomScale.toFixed(1)}×)
            </span>
          )}
        </div>

        {/* Top-right pick/reject stamp */}
        <div
          className="absolute top-3 right-3 flex items-center gap-1.5"
          onClick={(e) => e.stopPropagation()}
        >
          <button
            type="button"
            onClick={() => onSetMark(photo.id, state.mark === "pick" ? "" : "pick")}
            className={cn(
              "inline-flex items-center gap-1 rounded-lg border px-2.5 py-1 text-xs font-medium backdrop-blur-md transition-colors",
              state.mark === "pick"
                ? "border-emerald-400/60 bg-emerald-500 text-black shadow-lg"
                : "border-white/15 bg-black/70 text-neutral-200 hover:bg-emerald-500/20 hover:text-emerald-300"
            )}
          >
            <Check className="size-3.5" />
            {state.mark === "pick" ? "已入选 (E)" : "入选 (E)"}
          </button>
          <button
            type="button"
            onClick={() => onSetMark(photo.id, state.mark === "reject" ? "" : "reject")}
            className={cn(
              "inline-flex items-center gap-1 rounded-lg border px-2.5 py-1 text-xs font-medium backdrop-blur-md transition-colors",
              state.mark === "reject"
                ? "border-red-400/60 bg-red-500 text-white shadow-lg"
                : "border-white/15 bg-black/70 text-neutral-200 hover:bg-red-500/20 hover:text-red-300"
            )}
          >
            <X className="size-3.5" />
            {state.mark === "reject" ? "已淘汰 (Q)" : "淘汰 (Q)"}
          </button>
        </div>
      </div>
    </Toolbar>
  );
}
