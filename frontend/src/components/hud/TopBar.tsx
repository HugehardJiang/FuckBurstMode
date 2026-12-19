import {
  Check,
  CheckCircle2,
  ChevronDown,
  Columns2,
  Filter,
  LayoutGrid,
  Layers,
  Redo2,
  SlidersHorizontal,
  Sparkles,
  Undo2,
} from "lucide-react";
import { memo, useEffect, useRef, useState } from "react";
import { Button } from "@/components/bui/button";
import { DetentDial } from "@/components/bui/detent-dial";
import { SmoothTab, type SmoothTabItem } from "@/components/bui/smooth-tab";
import { cn } from "@/lib/utils";

export type ViewMode = "single" | "compare" | "grid";
export type FilterMode = "all" | "pick" | "unmarked" | "reject";

interface TopBarProps {
  totalCount: number;
  pickedCount: number;
  rejectedCount: number;
  burstCount: number;
  viewMode: ViewMode;
  filterMode: FilterMode;
  burstGrouping: boolean;
  burstThresholdMs: number;
  canUndo: boolean;
  canRedo: boolean;
  onViewModeChange: (mode: ViewMode) => void;
  onFilterModeChange: (mode: FilterMode) => void;
  onToggleBurstGrouping: () => void;
  onBurstThresholdChange: (ms: number) => void;
  onUndo: () => void;
  onRedo: () => void;
  onOpenSettle: () => void;
}

const VIEW_TABS: SmoothTabItem[] = [
  { id: "single", title: "单图", icon: Sparkles },
  { id: "compare", title: "对比", icon: Columns2 },
  { id: "grid", title: "接触表", icon: LayoutGrid },
];

const FILTER_TABS: SmoothTabItem[] = [
  { id: "all", title: "全部" },
  { id: "pick", title: "入选" },
  { id: "unmarked", title: "待定" },
  { id: "reject", title: "淘汰" },
];

const FILTER_LABEL: Record<FilterMode, string> = {
  all: "全部",
  pick: "入选",
  unmarked: "待定",
  reject: "淘汰",
};

export const TopBar = memo(function TopBar({
  totalCount,
  pickedCount,
  rejectedCount,
  burstCount,
  viewMode,
  filterMode,
  burstGrouping,
  burstThresholdMs,
  canUndo,
  canRedo,
  onViewModeChange,
  onFilterModeChange,
  onToggleBurstGrouping,
  onBurstThresholdChange,
  onUndo,
  onRedo,
  onOpenSettle,
}: TopBarProps) {
  const [dialOpen, setDialOpen] = useState(false);
  const [filterMenuOpen, setFilterMenuOpen] = useState(false);
  const dialWrapRef = useRef<HTMLDivElement | null>(null);
  const filterMenuRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (!dialOpen && !filterMenuOpen) return;
    const onDown = (e: MouseEvent) => {
      if (dialOpen && dialWrapRef.current && !dialWrapRef.current.contains(e.target as Node)) {
        setDialOpen(false);
      }
      if (
        filterMenuOpen &&
        filterMenuRef.current &&
        !filterMenuRef.current.contains(e.target as Node)
      ) {
        setFilterMenuOpen(false);
      }
    };
    window.addEventListener("mousedown", onDown);
    return () => window.removeEventListener("mousedown", onDown);
  }, [dialOpen, filterMenuOpen]);

  const filterCount: Record<FilterMode, number> = {
    all: totalCount,
    pick: pickedCount,
    unmarked: Math.max(0, totalCount - pickedCount - rejectedCount),
    reject: rejectedCount,
  };

  return (
    <header className="relative z-30 flex h-11 shrink-0 items-center justify-between gap-2 border-b border-white/[0.1] bg-[#080808] px-3 select-none">
      {/* Left: Burst grouping toggle + live threshold dial + undo/redo */}
      <div className="flex shrink-0 items-center gap-1.5 whitespace-nowrap">
        <button
          type="button"
          onClick={onToggleBurstGrouping}
          className={cn(
            "inline-flex h-8 shrink-0 items-center gap-1.5 rounded-lg border px-2.5 text-xs font-medium transition-colors whitespace-nowrap",
            burstGrouping
              ? "border-white/25 bg-white/10 text-white"
              : "border-white/[0.1] bg-transparent text-neutral-400 hover:bg-white/[0.05] hover:text-neutral-200"
          )}
          title="切换连拍堆叠 / 平铺浏览 (V)"
        >
          <Layers className="size-3.5 shrink-0" />
          <span>{burstGrouping ? `连拍栈 (${burstCount})` : "平铺"}</span>
        </button>

        {/* DetentDial popover for live burst sensitivity */}
        <div ref={dialWrapRef} className="relative shrink-0">
          <button
            type="button"
            onClick={() => setDialOpen((v) => !v)}
            className={cn(
              "inline-flex h-8 shrink-0 items-center gap-1.5 rounded-lg border px-2.5 text-xs transition-colors whitespace-nowrap",
              dialOpen
                ? "border-white/35 bg-white/15 text-white"
                : "border-white/[0.12] bg-white/[0.03] text-neutral-300 hover:bg-white/[0.08]"
            )}
            title="实时调整连拍聚合时间阈值"
          >
            <SlidersHorizontal className="size-3.5 shrink-0 text-neutral-400" />
            <span className="home-mono">{(burstThresholdMs / 1000).toFixed(2)}s</span>
          </button>

          {dialOpen && (
            <div className="absolute top-10 left-0 z-50 flex w-60 flex-col items-center rounded-2xl border border-white/[0.16] bg-[#0d0d0d] p-4 shadow-2xl whitespace-normal">
              <div className="mb-1 text-xs font-medium text-neutral-100">连拍分组时间阈值</div>
              <div className="mb-3 text-center text-[11px] text-neutral-500">
                相邻快门间隔 ≤ 此值归为同一连拍栈
              </div>
              <DetentDial
                label="连拍间隔"
                min={200}
                max={3000}
                step={50}
                value={burstThresholdMs}
                defaultValue={650}
                formatValue={(v) => `${(v / 1000).toFixed(2)}s`}
                onValueChange={onBurstThresholdChange}
                size={156}
              />
            </div>
          )}
        </div>

        <div className="flex shrink-0 items-center rounded-lg border border-white/[0.12] bg-white/[0.03]">
          <button
            type="button"
            disabled={!canUndo}
            onClick={onUndo}
            title="撤销 (Ctrl+Z)"
            className="inline-flex h-8 w-8 items-center justify-center text-neutral-300 transition-colors hover:bg-white/[0.08] disabled:opacity-30"
          >
            <Undo2 className="size-3.5" />
          </button>
          <div className="h-4 w-px bg-white/[0.1]" />
          <button
            type="button"
            disabled={!canRedo}
            onClick={onRedo}
            title="重做 (Ctrl+Shift+Z)"
            className="inline-flex h-8 w-8 items-center justify-center text-neutral-300 transition-colors hover:bg-white/[0.08] disabled:opacity-30"
          >
            <Redo2 className="size-3.5" />
          </button>
        </div>
      </div>

      {/* Center: View switcher + Responsive filter control */}
      <div data-tour="view-controls" className="flex shrink-0 items-center gap-2 whitespace-nowrap">
        <SmoothTab
          items={VIEW_TABS}
          value={viewMode}
          onChange={(id) => onViewModeChange(id as ViewMode)}
          label="视图模式"
          tabListClassName="border-white/[0.12] bg-white/[0.04] whitespace-nowrap"
          tabClassName="h-7 px-2.5 text-xs whitespace-nowrap"
        />

        {/* Wide screens (xl+): expanded SmoothTab */}
        <div className="hidden shrink-0 xl:block">
          <SmoothTab
            items={FILTER_TABS}
            value={filterMode}
            onChange={(id) => onFilterModeChange(id as FilterMode)}
            label="状态筛选"
            tabListClassName="border-white/[0.12] bg-white/[0.04] whitespace-nowrap"
            tabClassName="h-7 px-2.5 text-xs whitespace-nowrap"
          />
        </div>

        {/* Narrow/medium screens (< xl): compact dropdown filter pill */}
        <div ref={filterMenuRef} className="relative shrink-0 xl:hidden">
          <button
            type="button"
            onClick={() => setFilterMenuOpen((v) => !v)}
            className={cn(
              "inline-flex h-8 shrink-0 items-center gap-1.5 rounded-lg border px-2.5 text-xs font-medium transition-colors whitespace-nowrap",
              filterMode !== "all"
                ? "border-emerald-500/45 bg-emerald-500/15 text-emerald-200"
                : "border-white/[0.12] bg-white/[0.04] text-neutral-200 hover:bg-white/[0.09]"
            )}
            title="按标记状态筛选"
          >
            <Filter className="size-3 shrink-0 opacity-75" />
            <span>{FILTER_LABEL[filterMode]}</span>
            <ChevronDown className="size-3 shrink-0 opacity-65" />
          </button>

          {filterMenuOpen && (
            <div className="absolute top-10 right-0 z-50 w-36 overflow-hidden rounded-xl border border-white/[0.16] bg-[#0d0d0d] p-1 shadow-2xl">
              {FILTER_TABS.map((item) => {
                const mode = item.id as FilterMode;
                const active = filterMode === mode;
                return (
                  <button
                    key={mode}
                    type="button"
                    onClick={() => {
                      onFilterModeChange(mode);
                      setFilterMenuOpen(false);
                    }}
                    className={cn(
                      "flex w-full items-center justify-between rounded-lg px-2.5 py-1.5 text-xs transition-colors whitespace-nowrap",
                      active
                        ? "bg-white/[0.12] text-white font-medium"
                        : "text-neutral-300 hover:bg-white/[0.07]"
                    )}
                  >
                    <span className="inline-flex items-center gap-1.5">
                      {active ? (
                        <Check className="size-3 text-emerald-400" />
                      ) : (
                        <span className="size-3" />
                      )}
                      {item.title}
                    </span>
                    <span className="home-mono text-[10px] text-neutral-500">
                      {filterCount[mode]}
                    </span>
                  </button>
                );
              })}
            </div>
          )}
        </div>
      </div>

      {/* Right: Primary settlement CTA */}
      <div className="flex shrink-0 items-center gap-2 whitespace-nowrap">
        <Button
          size="sm"
          data-tour="settle-btn"
          onClick={onOpenSettle}
          title="导出选片 (Ctrl+S)"
          className="h-8 shrink-0 gap-1.5 bg-emerald-500 px-3 text-xs font-semibold text-black hover:bg-emerald-400 whitespace-nowrap"
        >
          <CheckCircle2 className="size-3.5 shrink-0" />
          <span>导出选片</span>
        </Button>
      </div>
    </header>
  );
});
