import * as DialogPrimitive from "@radix-ui/react-dialog";
import NumberFlow from "@number-flow/react";
import {
  CheckCircle2,
  Copy,
  FileCode2,
  FolderInput,
  FolderOpen,
  ShieldCheck,
  X,
} from "lucide-react";
import { AnimatePresence, MotionConfig, motion } from "motion/react";
import { useEffect, useState } from "react";
import { Button } from "@/components/bui/button";
import { SlideToConfirm } from "@/components/bui/slide-to-confirm";
import { SmoothTab, type SmoothTabItem } from "@/components/bui/smooth-tab";
import { bridge } from "@/lib/bridge";
import { formatBytes } from "@/lib/format";
import { cn } from "@/lib/utils";
import type {
  BundleMode,
  MoveScope,
  SettleMode,
  SettlePreview,
  SettleRequest,
  SettleResult,
} from "@/types/cull";

interface SettlementModalProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  folderPath: string;
  onSettled?: (result: SettleResult) => void;
}

const MODE_TABS: SmoothTabItem[] = [
  { id: "copy_picks", title: "仅提取入选 (最安全)", icon: Copy },
  { id: "move_split", title: "原地安全分流", icon: FolderInput },
  { id: "write_xmp", title: "写 XMP 侧车", icon: FileCode2 },
];

const BUNDLE_OPTIONS: { id: BundleMode; label: string; desc: string }[] = [
  { id: "both", label: "RAW+JPG 捆绑", desc: "同目录一起输出" },
  { id: "split_subdirs", label: "分目录输出", desc: "自动拆分 RAW/ 与 JPG/" },
  { id: "raw_only", label: "仅导出 RAW", desc: "只带走原始 RAW 文件" },
  { id: "jpg_only", label: "仅导出 JPG", desc: "活动快传先交 JPG" },
];

const EASE_OUT = [0.23, 1, 0.32, 1] as const;

export function SettlementModal({
  open,
  onOpenChange,
  folderPath,
  onSettled,
}: SettlementModalProps) {
  const [mode, setMode] = useState<SettleMode>("copy_picks");
  const [bundleMode, setBundleMode] = useState<BundleMode>("both");
  const [moveScope, setMoveScope] = useState<MoveScope>("picks_and_rejects");
  const [includeUnmarked, setIncludeUnmarked] = useState(false);
  const [targetDir, setTargetDir] = useState("");
  const [preview, setPreview] = useState<SettlePreview | null>(null);
  const [result, setResult] = useState<SettleResult | null>(null);
  const [errorMsg, setErrorMsg] = useState("");

  const req: SettleRequest = {
    mode,
    targetDir,
    bundleMode,
    moveScope,
    includeUnmarked,
  };

  useEffect(() => {
    if (!open) {
      setResult(null);
      setErrorMsg("");
      return;
    }
    let cancelled = false;
    bridge
      .previewSettlement(req)
      .then((res) => {
        if (!cancelled) setPreview(res);
      })
      .catch((err) => {
        if (!cancelled) setErrorMsg(String(err));
      });
    return () => {
      cancelled = true;
    };
  }, [open, mode, bundleMode, moveScope, includeUnmarked, targetDir]);

  const handleChooseTarget = async () => {
    try {
      const dir = await bridge.openTargetFolderDialog();
      if (dir) setTargetDir(dir);
    } catch (err) {
      setErrorMsg(String(err));
    }
  };

  const handleConfirm = async () => {
    setErrorMsg("");
    if (mode === "copy_picks" && !targetDir.trim()) {
      setErrorMsg("请先选择导出目标文件夹");
      throw new Error("missing targetDir");
    }
    const res = await bridge.executeSettlement(req);
    setResult(res);
    onSettled?.(res);
  };

  return (
    <MotionConfig reducedMotion="user">
      <DialogPrimitive.Root open={open} onOpenChange={onOpenChange}>
        <AnimatePresence>
          {open && (
            <DialogPrimitive.Portal forceMount>
              <DialogPrimitive.Overlay asChild forceMount>
                <motion.div
                  initial={{ opacity: 0 }}
                  animate={{ opacity: 1 }}
                  exit={{ opacity: 0 }}
                  transition={{ duration: 0.2, ease: EASE_OUT }}
                  className="fixed inset-0 z-50 bg-black/70 backdrop-blur-xs"
                />
              </DialogPrimitive.Overlay>

              <div className="pointer-events-none fixed inset-0 z-50 flex items-center justify-center p-4">
                <DialogPrimitive.Content asChild forceMount>
                  <motion.div
                    initial={{ opacity: 0, scale: 0.96, y: 8 }}
                    animate={{ opacity: 1, scale: 1, y: 0 }}
                    exit={{ opacity: 0, scale: 0.96, y: 8 }}
                    transition={{ duration: 0.22, ease: EASE_OUT }}
                    className="pointer-events-auto relative flex w-full max-w-[620px] flex-col overflow-hidden rounded-2xl border border-white/[0.14] bg-[#0b0b0b] text-neutral-100 shadow-2xl"
                  >
                    {/* Header */}
                    <div className="flex items-center justify-between border-b border-white/[0.1] px-5 py-4">
                      <div>
                        <DialogPrimitive.Title className="text-base font-semibold text-white">
                          选片安全结算
                        </DialogPrimitive.Title>
                        <DialogPrimitive.Description className="mt-0.5 text-xs text-neutral-400">
                          源目录：{folderPath}
                        </DialogPrimitive.Description>
                      </div>
                      <DialogPrimitive.Close asChild>
                        <button
                          type="button"
                          className="rounded-lg p-1.5 text-neutral-400 hover:bg-white/[0.08] hover:text-white"
                        >
                          <X className="size-4" />
                        </button>
                      </DialogPrimitive.Close>
                    </div>

                    <div className="space-y-4 p-5">
                      {/* Mode Tabs */}
                      <SmoothTab
                        items={MODE_TABS}
                        value={mode}
                        onChange={(id) => {
                          setMode(id as SettleMode);
                          setResult(null);
                          setErrorMsg("");
                        }}
                        label="结算模式"
                        tabListClassName="w-full justify-between border-white/[0.1] bg-white/[0.04]"
                        tabClassName="flex-1 justify-center"
                      />

                      {/* Mode-specific controls */}
                      {mode === "copy_picks" && (
                        <div className="space-y-3 rounded-xl border border-white/[0.08] bg-white/[0.02] p-3.5">
                          <div className="flex items-center justify-between gap-2">
                            <div className="min-w-0 flex-1">
                              <div className="text-xs font-medium text-neutral-200">导出目标目录</div>
                              <div className="mt-0.5 truncate text-[11px] text-neutral-400">
                                {targetDir || "尚未选择（源文件夹完全只读不改动）"}
                              </div>
                            </div>
                            <Button
                              variant="outline"
                              size="sm"
                              onClick={handleChooseTarget}
                              className="shrink-0 border-white/15 bg-white/5 text-neutral-100 hover:bg-white/10"
                            >
                              <FolderOpen className="size-3.5" /> 选择文件夹
                            </Button>
                          </div>

                          <div>
                            <div className="mb-1.5 text-xs font-medium text-neutral-300">RAW + JPG 捆绑策略</div>
                            <div className="grid grid-cols-2 gap-1.5">
                              {BUNDLE_OPTIONS.map((opt) => (
                                <button
                                  key={opt.id}
                                  type="button"
                                  onClick={() => setBundleMode(opt.id)}
                                  className={cn(
                                    "rounded-lg border px-2.5 py-2 text-left transition-colors",
                                    bundleMode === opt.id
                                      ? "border-emerald-500/60 bg-emerald-500/15 text-emerald-200"
                                      : "border-white/[0.08] bg-white/[0.02] text-neutral-300 hover:bg-white/[0.06]"
                                  )}
                                >
                                  <div className="text-xs font-medium">{opt.label}</div>
                                  <div className="text-[10px] text-neutral-400">{opt.desc}</div>
                                </button>
                              ))}
                            </div>
                          </div>

                          <label className="flex items-center gap-2 text-xs text-neutral-300 cursor-pointer">
                            <input
                              type="checkbox"
                              checked={includeUnmarked}
                              onChange={(e) => setIncludeUnmarked(e.target.checked)}
                              className="size-3.5 rounded accent-emerald-500"
                            />
                            <span>同时导出“未标记（待定）”照片（只排除已标淘汰）</span>
                          </label>
                        </div>
                      )}

                      {mode === "move_split" && (
                        <div className="space-y-2.5 rounded-xl border border-white/[0.08] bg-white/[0.02] p-3.5 text-xs">
                          <div className="font-medium text-neutral-200">原地原子分流策略（绝不永久删除）</div>
                          <div className="grid grid-cols-2 gap-2">
                            <button
                              type="button"
                              onClick={() => setMoveScope("picks_and_rejects")}
                              className={cn(
                                "rounded-lg border p-2.5 text-left transition-colors",
                                moveScope === "picks_and_rejects"
                                  ? "border-emerald-500/60 bg-emerald-500/15 text-emerald-200"
                                  : "border-white/[0.08] text-neutral-300 hover:bg-white/[0.05]"
                              )}
                            >
                              <div className="font-medium">双向分流</div>
                              <div className="mt-0.5 text-[10px] text-neutral-400">
                                入选 → _Selected，淘汰 → _Rejected
                              </div>
                            </button>
                            <button
                              type="button"
                              onClick={() => setMoveScope("rejects_only")}
                              className={cn(
                                "rounded-lg border p-2.5 text-left transition-colors",
                                moveScope === "rejects_only"
                                  ? "border-emerald-500/60 bg-emerald-500/15 text-emerald-200"
                                  : "border-white/[0.08] text-neutral-300 hover:bg-white/[0.05]"
                              )}
                            >
                              <div className="font-medium">仅清理废片</div>
                              <div className="mt-0.5 text-[10px] text-neutral-400">
                                好图留原地，仅淘汰 → _Rejected
                              </div>
                            </button>
                          </div>
                        </div>
                      )}

                      {mode === "write_xmp" && (
                        <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-3.5 text-xs text-neutral-300">
                          在源目录生成 Lightroom / Capture One 兼容的标准 <code className="home-mono text-white">.xmp</code> 侧车文件，写入星级与 Pick/Reject 旗标，原照片文件字节零修改。
                        </div>
                      )}

                      {/* Dry-run summary card */}
                      {preview && (
                        <div className="grid grid-cols-3 gap-2 rounded-xl border border-white/[0.1] bg-black/50 p-3">
                          <div>
                            <div className="text-[11px] text-neutral-400">本次操作文件</div>
                            <div className="home-mono mt-0.5 text-base font-semibold text-white">
                              <NumberFlow value={preview.totalFiles} /> 个
                            </div>
                            <div className="text-[10px] text-neutral-500">
                              RAW {preview.rawFiles} · JPG {preview.jpgFiles}
                            </div>
                          </div>
                          <div>
                            <div className="text-[11px] text-neutral-400">预计数据体积</div>
                            <div className="home-mono mt-0.5 text-base font-semibold text-white">
                              {formatBytes(preview.totalBytes)}
                            </div>
                            <div className="text-[10px] text-neutral-500">
                              入选 {preview.pickedPhotos} 组 · 淘汰 {preview.rejectedPhotos} 组
                            </div>
                          </div>
                          <div>
                            <div className="text-[11px] text-neutral-400">相对全量拷贝节省</div>
                            <div className="home-mono mt-0.5 text-base font-semibold text-emerald-400">
                              {preview.savedPercent.toFixed(0)}%
                            </div>
                            <div className="text-[10px] text-neutral-500">
                              省下 {formatBytes(preview.savedBytes)}
                            </div>
                          </div>
                        </div>
                      )}

                      {preview?.warnings && preview.warnings.length > 0 && (
                        <div className="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-[11px] text-amber-200">
                          {preview.warnings[0]}
                        </div>
                      )}

                      {errorMsg && (
                        <div className="rounded-lg border border-red-500/40 bg-red-500/15 px-3 py-2 text-xs text-red-200">
                          {errorMsg}
                        </div>
                      )}

                      {/* Result banner or SlideToConfirm */}
                      {result ? (
                        <div className="flex items-center justify-between rounded-xl border border-emerald-500/40 bg-emerald-500/15 p-3.5">
                          <div className="flex items-center gap-2.5">
                            <CheckCircle2 className="size-5 text-emerald-400" />
                            <div>
                              <div className="text-xs font-semibold text-emerald-200">
                                结算完成：处理 {result.processedPhotos} 组 · 写入 {result.filesWritten} 个文件
                              </div>
                              <div className="mt-0.5 text-[11px] text-emerald-300/80">
                                {result.outputDir}
                              </div>
                            </div>
                          </div>
                          <Button
                            size="sm"
                            variant="outline"
                            onClick={() => bridge.revealInFileManager(result.outputDir)}
                            className="border-emerald-400/40 bg-emerald-500/20 text-emerald-100 hover:bg-emerald-500/30"
                          >
                            在文件夹中查看
                          </Button>
                        </div>
                      ) : (
                        <div className="space-y-2 pt-1">
                          <SlideToConfirm
                            label={
                              mode === "copy_picks"
                                ? "滑动确认 · 安全提取入选照片"
                                : mode === "move_split"
                                ? "滑动确认 · 原地安全分流"
                                : "滑动确认 · 写入 XMP 侧车"
                            }
                            confirmingLabel="正在处理文件"
                            doneLabel="结算已完成"
                            disabled={!preview || preview.totalFiles === 0}
                            resetAfter={2000}
                            onConfirm={handleConfirm}
                            className="w-full"
                          />
                          <div className="flex items-center justify-center gap-1.5 text-[11px] text-neutral-500">
                            <ShieldCheck className="size-3.5 text-emerald-500/80" />
                            <span>全程防覆盖与原子安全保护，绝不执行永久物理删除</span>
                          </div>
                        </div>
                      )}
                    </div>
                  </motion.div>
                </DialogPrimitive.Content>
              </div>
            </DialogPrimitive.Portal>
          )}
        </AnimatePresence>
      </DialogPrimitive.Root>
    </MotionConfig>
  );
}
