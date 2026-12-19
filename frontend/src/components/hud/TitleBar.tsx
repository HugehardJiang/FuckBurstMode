import NumberFlow from "@number-flow/react";
import {
  Compass,
  Copy,
  FolderOpen,
  GraduationCap,
  Keyboard,
  Minus,
  Square,
  X,
} from "lucide-react";
import { memo, useEffect, useRef, useState } from "react";
import { BrandLogo } from "@/components/brand/BrandLogo";
import { SaveStatus, type SaveStatusState } from "@/components/bui/save-status";
import { bridge } from "@/lib/bridge";
import { cn } from "@/lib/utils";

interface TitleBarProps {
  hasFolder: boolean;
  folderPath?: string;
  isTutorialSample?: boolean;
  saveStatus?: SaveStatusState;
  lastSavedAt?: number | null;
  totalCount?: number;
  pickedCount?: number;
  rejectedCount?: number;
  onOpenFolder?: () => void;
  onOpenShortcuts: () => void;
  onStartTutorial?: () => void;
  onStartSandboxTutorial: () => void;
}

export const TitleBar = memo(function TitleBar({
  hasFolder,
  folderPath = "",
  isTutorialSample = false,
  saveStatus = "saved",
  lastSavedAt = null,
  totalCount = 0,
  pickedCount = 0,
  rejectedCount = 0,
  onOpenFolder,
  onOpenShortcuts,
  onStartTutorial,
  onStartSandboxTutorial,
}: TitleBarProps) {
  const [maximised, setMaximised] = useState(false);
  const [tourMenuOpen, setTourMenuOpen] = useState(false);
  const tourMenuRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    let mounted = true;
    const sync = () => {
      bridge
        .windowIsMaximised()
        .then((v) => {
          if (mounted) setMaximised(Boolean(v));
        })
        .catch(() => {});
    };
    sync();
    window.addEventListener("resize", sync);
    return () => {
      mounted = false;
      window.removeEventListener("resize", sync);
    };
  }, []);

  useEffect(() => {
    if (!tourMenuOpen) return;
    const onDown = (e: MouseEvent) => {
      if (tourMenuRef.current && !tourMenuRef.current.contains(e.target as Node)) {
        setTourMenuOpen(false);
      }
    };
    window.addEventListener("mousedown", onDown);
    return () => window.removeEventListener("mousedown", onDown);
  }, [tourMenuOpen]);

  const handleToggleMax = () => {
    bridge
      .windowToggleMaximise()
      .then((v) => setMaximised(Boolean(v)))
      .catch(() => {});
  };

  const folderName = folderPath.split(/[\\/]/).filter(Boolean).pop() || folderPath;

  return (
    <div
      onDoubleClick={handleToggleMax}
      className="wails-drag relative z-40 flex h-9 shrink-0 items-center justify-between gap-2 border-b border-white/[0.08] bg-[#050505] pl-3 pr-0 text-neutral-200 select-none"
    >
      {/* Left: Brand logo + Folder switcher + Safe read-only pill */}
      <div className="flex min-w-0 items-center gap-2">
        <div className="flex shrink-0 items-center gap-1.5 whitespace-nowrap">
          <BrandLogo size={18} />
          <span className="text-[12px] font-semibold tracking-tight text-neutral-100">
            FuckBurstMode
          </span>
        </div>

        {hasFolder && (
          <>
            <span className="h-3.5 w-px shrink-0 bg-white/[0.12]" />
            <button
              type="button"
              onClick={onOpenFolder}
              title={folderPath}
              className="wails-no-drag inline-flex h-6 min-w-0 max-w-[190px] items-center gap-1.5 rounded-md border border-white/[0.1] bg-white/[0.04] px-2 text-[11px] font-medium text-neutral-200 transition-colors hover:bg-white/[0.09] whitespace-nowrap"
            >
              <FolderOpen className="size-3 shrink-0 text-neutral-400" />
              <span className="truncate">{folderName || "打开目录"}</span>
            </button>

            {isTutorialSample && (
              <span className="hidden shrink-0 items-center rounded-md border border-emerald-500/35 bg-emerald-500/15 px-1.5 py-0.5 text-[10px] font-medium text-emerald-300 whitespace-nowrap sm:inline-flex">
                练习沙盒
              </span>
            )}

            <SaveStatus
              status={saveStatus}
              lastSavedAt={lastSavedAt}
              readOnly
              className="hidden h-6 shrink-0 whitespace-nowrap px-2 text-[11px] lg:inline-flex"
            />
          </>
        )}
      </div>

      {/* Center: Compact single-line live counter pill (never wraps vertically) */}
      {hasFolder && (
        <div className="hidden shrink-0 items-center gap-2.5 rounded-full border border-white/[0.09] bg-white/[0.03] px-3 py-0.5 text-[11px] tabular-nums whitespace-nowrap md:flex">
          <span className="inline-flex items-center gap-1 text-neutral-400 whitespace-nowrap">
            <span>总</span>
            <NumberFlow value={totalCount} className="home-mono font-medium text-neutral-100" />
          </span>
          <span className="h-2.5 w-px bg-white/[0.12]" />
          <span className="inline-flex items-center gap-1 text-emerald-400 whitespace-nowrap">
            <span>入选</span>
            <NumberFlow value={pickedCount} className="home-mono font-semibold" />
          </span>
          <span className="h-2.5 w-px bg-white/[0.12]" />
          <span className="inline-flex items-center gap-1 text-red-400 whitespace-nowrap">
            <span>淘汰</span>
            <NumberFlow value={rejectedCount} className="home-mono font-semibold" />
          </span>
        </div>
      )}

      {/* Right: Utility icons + Native-style window controls */}
      <div className="wails-no-drag flex h-full shrink-0 items-center">
        <div className="flex items-center gap-1 pr-2">
          <div ref={tourMenuRef} className="relative">
            <button
              type="button"
              onClick={() => setTourMenuOpen((v) => !v)}
              title="新手互动教程（随时重开）"
              className={cn(
                "inline-flex h-6 w-6 items-center justify-center rounded-md border transition-colors",
                tourMenuOpen
                  ? "border-emerald-400/50 bg-emerald-500/15 text-emerald-300"
                  : "border-transparent text-neutral-400 hover:bg-white/[0.08] hover:text-neutral-100"
              )}
            >
              <GraduationCap className="size-3.5" />
            </button>

            {tourMenuOpen && (
              <div className="absolute top-8 right-0 z-50 w-52 overflow-hidden rounded-xl border border-white/[0.16] bg-[#0d0d0d] p-1.5 shadow-2xl">
                {hasFolder && onStartTutorial && (
                  <button
                    type="button"
                    onClick={() => {
                      setTourMenuOpen(false);
                      onStartTutorial();
                    }}
                    className="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-xs text-neutral-200 transition-colors hover:bg-white/[0.08] whitespace-nowrap"
                  >
                    <Compass className="size-3.5 shrink-0 text-emerald-400" />
                    <span>重新开始当前目录引导</span>
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => {
                    setTourMenuOpen(false);
                    onStartSandboxTutorial();
                  }}
                  className="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-xs text-neutral-200 transition-colors hover:bg-white/[0.08] whitespace-nowrap"
                >
                  <GraduationCap className="size-3.5 shrink-0 text-sky-400" />
                  <span>载入模拟连拍沙盒练习</span>
                </button>
              </div>
            )}
          </div>

          <button
            type="button"
            onClick={onOpenShortcuts}
            title="快捷键速查 (?)"
            className="inline-flex h-6 w-6 items-center justify-center rounded-md text-neutral-400 transition-colors hover:bg-white/[0.08] hover:text-neutral-100"
          >
            <Keyboard className="size-3.5" />
          </button>
        </div>

        <span className="h-4 w-px bg-white/[0.1]" />

        {/* Windows window controls */}
        <button
          type="button"
          onClick={() => void bridge.windowMinimise()}
          aria-label="最小化"
          title="最小化"
          className="inline-flex h-full w-11 items-center justify-center text-neutral-400 transition-colors hover:bg-white/[0.09] hover:text-white"
        >
          <Minus className="size-3.5" />
        </button>
        <button
          type="button"
          onClick={handleToggleMax}
          aria-label={maximised ? "还原窗口" : "最大化窗口"}
          title={maximised ? "还原" : "最大化"}
          className="inline-flex h-full w-11 items-center justify-center text-neutral-400 transition-colors hover:bg-white/[0.09] hover:text-white"
        >
          {maximised ? (
            <Copy className="size-3 rotate-90" />
          ) : (
            <Square className="size-3" />
          )}
        </button>
        <button
          type="button"
          onClick={() => void bridge.windowClose()}
          aria-label="关闭"
          title="关闭"
          className="inline-flex h-full w-11 items-center justify-center text-neutral-400 transition-colors hover:bg-red-600 hover:text-white"
        >
          <X className="size-3.5" />
        </button>
      </div>
    </div>
  );
});
