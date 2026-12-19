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
import { memo, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { type DockTool, Toolbar } from "@/components/bui/toolbar";
import { formatTimestampMs, getBundleLabel } from "@/lib/format";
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

interface DrawRect {
  x: number;
  y: number;
  w: number;
  h: number;
}

function getRotationRadians(orientation: number, needsCssRotation: boolean): {
  rad: number;
  swaps: boolean;
} {
  if (!needsCssRotation) return { rad: 0, swaps: false };
  switch (orientation) {
    case 3:
      return { rad: Math.PI, swaps: false };
    case 6:
      return { rad: Math.PI / 2, swaps: true };
    case 8:
      return { rad: -Math.PI / 2, swaps: true };
    default:
      return { rad: 0, swaps: false };
  }
}

export const PhotoCanvas = memo(function PhotoCanvas({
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
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const drawRectRef = useRef<DrawRect>({ x: 0, y: 0, w: 0, h: 0 });
  const activeBitmapRef = useRef<ImageBitmap | null>(null);
  const rafRef = useRef<number>(0);
  const focusRef = useRef(focusPoint);
  focusRef.current = focusPoint;

  const [zoomReadout, setZoomReadout] = useState(1);

  const previewUrl = photo ? imagePool.getUrl(photo.id, sessionGen, "preview") : "";
  const thumbUrl = photo ? imagePool.getUrl(photo.id, sessionGen, "thumb") : "";

  const dragRef = useRef<{
    active: boolean;
    moved: boolean;
    startX: number;
    startY: number;
    startNx: number;
    startNy: number;
  }>({ active: false, moved: false, startX: 0, startY: 0, startNx: 0.5, startNy: 0.5 });

  const renderFrame = useCallback(() => {
    const canvas = canvasRef.current;
    const stage = stageRef.current;
    if (!canvas || !stage || !photo) return;

    const bmp = activeBitmapRef.current;
    const cssW = stage.clientWidth;
    const cssH = stage.clientHeight;
    if (cssW <= 0 || cssH <= 0) return;

    const dpr = Math.min(2, window.devicePixelRatio || 1);
    const targetW = Math.round(cssW * dpr);
    const targetH = Math.round(cssH * dpr);
    if (canvas.width !== targetW || canvas.height !== targetH) {
      canvas.width = targetW;
      canvas.height = targetH;
    }

    const ctx = canvas.getContext("2d", { alpha: false });
    if (!ctx) return;

    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.fillStyle = "#000000";
    ctx.fillRect(0, 0, cssW, cssH);

    if (!bmp) return;

    const { rad, swaps } = getRotationRadians(photo.meta.orientation, photo.meta.needsCssRotation);
    const dispW = swaps ? bmp.height : bmp.width;
    const dispH = swaps ? bmp.width : bmp.height;
    const fitScale = Math.min(cssW / dispW, cssH / dispH);
    const fitW = dispW * fitScale;
    const fitH = dispH * fitScale;
    const fitX = (cssW - fitW) * 0.5;
    const fitY = (cssH - fitH) * 0.5;
    drawRectRef.current = { x: fitX, y: fitY, w: fitW, h: fitH };

    const effScale = zoomed ? Math.max(fitScale * 2.2, Math.min(6 * fitScale, 1)) : fitScale;
    if (zoomed) {
      const ratio = effScale / Math.max(fitScale, 0.0001);
      setZoomReadout((prev) => (Math.abs(prev - ratio) > 0.05 ? ratio : prev));
    }

    const drawW = dispW * effScale;
    const drawH = dispH * effScale;

    let originX = cssW * 0.5;
    let originY = cssH * 0.5;
    if (zoomed) {
      const fp = focusRef.current;
      originX = cssW * 0.5 + (0.5 - fp.nx) * drawW;
      originY = cssH * 0.5 + (0.5 - fp.ny) * drawH;
      // Clamp slightly so image stays inside view when panning to edges
      const maxShiftX = Math.max(0, (drawW - cssW) * 0.5);
      const maxShiftY = Math.max(0, (drawH - cssH) * 0.5);
      originX = Math.min(cssW * 0.5 + maxShiftX, Math.max(cssW * 0.5 - maxShiftX, originX));
      originY = Math.min(cssH * 0.5 + maxShiftY, Math.max(cssH * 0.5 - maxShiftY, originY));
    }

    ctx.save();
    ctx.imageSmoothingEnabled = true;
    ctx.imageSmoothingQuality = zoomed ? "medium" : "high";
    ctx.globalAlpha = state.mark === "reject" ? 0.58 : 1.0;
    ctx.translate(originX, originY);
    if (rad !== 0) ctx.rotate(rad);
    ctx.drawImage(
      bmp,
      -(bmp.width * effScale) * 0.5,
      -(bmp.height * effScale) * 0.5,
      bmp.width * effScale,
      bmp.height * effScale
    );
    ctx.restore();
  }, [photo, state.mark, zoomed]);

  const scheduleRender = useCallback(() => {
    if (rafRef.current) return;
    rafRef.current = window.requestAnimationFrame(() => {
      rafRef.current = 0;
      renderFrame();
    });
  }, [renderFrame]);

  // Synchronous hit-path + zero-flicker thumbnail fallback + high-priority async upgrade
  useEffect(() => {
    if (!photo) {
      activeBitmapRef.current = null;
      return;
    }

    imagePool.setPinned([previewUrl, thumbUrl]);
    let cancelled = false;

    const cachedPreview = imagePool.getBitmap(previewUrl);
    if (cachedPreview) {
      activeBitmapRef.current = cachedPreview;
      renderFrame();
      return () => {
        cancelled = true;
      };
    }

    // Immediate thumbnail fallback while high-res preview loads (zero black flash)
    const cachedThumb = imagePool.getBitmap(thumbUrl);
    if (cachedThumb) {
      activeBitmapRef.current = cachedThumb;
      renderFrame();
    } else {
      void imagePool.acquire(thumbUrl, "thumb", "high").then((tb) => {
        if (cancelled || !tb || imagePool.getBitmap(previewUrl)) return;
        activeBitmapRef.current = tb;
        scheduleRender();
      });
    }

    void imagePool.acquire(previewUrl, "preview", "high").then((pb) => {
      if (cancelled || !pb) return;
      activeBitmapRef.current = pb;
      scheduleRender();
    });

    return () => {
      cancelled = true;
    };
  }, [photo, previewUrl, thumbUrl, renderFrame, scheduleRender]);

  // Re-render when mark opacity, zoom, or focus point changes
  useEffect(() => {
    scheduleRender();
  }, [focusPoint, state.mark, zoomed, scheduleRender]);

  // Observe stage resize for crisp HiDPI redraw
  useEffect(() => {
    const stage = stageRef.current;
    if (!stage || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(() => scheduleRender());
    ro.observe(stage);
    return () => {
      ro.disconnect();
      if (rafRef.current) {
        window.cancelAnimationFrame(rafRef.current);
        rafRef.current = 0;
      }
    };
  }, [scheduleRender]);

  const handlePointerDown = useCallback(
    (e: React.PointerEvent<HTMLDivElement>) => {
      if (e.button !== 0 || !zoomed) return;
      e.currentTarget.setPointerCapture(e.pointerId);
      dragRef.current = {
        active: true,
        moved: false,
        startX: e.clientX,
        startY: e.clientY,
        startNx: focusRef.current.nx,
        startNy: focusRef.current.ny,
      };
    },
    [zoomed]
  );

  const handlePointerMove = useCallback(
    (e: React.PointerEvent<HTMLDivElement>) => {
      if (!dragRef.current.active || !stageRef.current) return;
      const dxPx = e.clientX - dragRef.current.startX;
      const dyPx = e.clientY - dragRef.current.startY;
      if (Math.hypot(dxPx, dyPx) > 3) {
        dragRef.current.moved = true;
      }
      const rect = drawRectRef.current;
      const scale = Math.max(2, zoomReadout);
      const denomW = Math.max(1, (rect.w || stageRef.current.clientWidth) * scale);
      const denomH = Math.max(1, (rect.h || stageRef.current.clientHeight) * scale);
      const nextNx = Math.min(1, Math.max(0, dragRef.current.startNx - dxPx / denomW));
      const nextNy = Math.min(1, Math.max(0, dragRef.current.startNy - dyPx / denomH));
      focusRef.current = { nx: nextNx, ny: nextNy };
      scheduleRender();
    },
    [scheduleRender, zoomReadout]
  );

  const handlePointerUp = useCallback(() => {
    if (!dragRef.current.active) return;
    dragRef.current.active = false;
    onFocusPointChange(focusRef.current.nx, focusRef.current.ny);
  }, [onFocusPointChange]);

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
      const stage = stageRef.current;
      if (stage) {
        const sr = stage.getBoundingClientRect();
        const dr = drawRectRef.current;
        const lx = e.clientX - sr.left;
        const ly = e.clientY - sr.top;
        if (dr.w > 0 && dr.h > 0 && lx >= dr.x && lx <= dr.x + dr.w && ly >= dr.y && ly <= dr.y + dr.h) {
          const nx = Math.min(1, Math.max(0, (lx - dr.x) / dr.w));
          const ny = Math.min(1, Math.max(0, (ly - dr.y) / dr.h));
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
        <canvas ref={canvasRef} className="block h-full w-full" />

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
              <Lock className="size-3" /> 1:1 焦点已锁定 ({zoomReadout.toFixed(1)}×)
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
});
