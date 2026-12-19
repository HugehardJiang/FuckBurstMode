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
  { id: "copy_picks", title: "复制精选出来", icon: Copy },
  { id: "move_split", title: "原文件夹分类", icon: FolderInput },
  { id: "write_xmp", title: "同步到 Lightroom", icon: FileCode2 },
];

const BUNDLE_OPTIONS: { id: BundleMode; label: string; desc: string }[] = [
  { id: "both", label: "RAW + JPG 一起带走", desc: "同名原图和直出图一起复制" },
  { id: "split_subdirs", label: "RAW 和 JPG 分开放", desc: "自动建 RAW/ 与 JPG/ 两个文件夹" },
  { id: "raw_only", label: "只要 RAW 原图", desc: "只复制原始 RAW，用于精修" },
  { id: "jpg_only", label: "只要 JPG 直出图", desc: "只复制 JPG，适合活动快传交片" },
];

const EASE_OUT = [0.23, 1, 0.32, 1] as const;

const WARNING_MAP: Record<string, string> = {
  "Target directory is not specified.": "尚未选择导出目标文件夹，请先在上方点击「选择文件夹」。",
  "No photos are marked as picked.": "当前尚未标记任何「入选」照片。",
  "Target directory matches source directory; colliding filenames will be suffixed.":
    "目标文件夹与源目录相同，重名文件将自动添加后缀防覆盖。",
  "No matching photos to move under current scope.": "当前分流策略下没有需要移动的照片。",
  "No marked or rated photos to write XMP sidecars for.": "当前没有已标记或已评分的照片需要写入 XMP。",
};

function localizeWarning(msg: string): string {
  if (WARNING_MAP[msg]) return WARNING_MAP[msg];
  const m = msg.match(/^(\d+) selected photo\(s\) lack files matching bundle mode/);
  if (m) return `有 ${m[1]} 张入选照片缺少当前捆绑策略对应的文件格式，导出时将自动跳过。`;
  return msg;
}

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
                          完成选片 · 导出结果
                        </DialogPrimitive.Title>
                        <DialogPrimitive.Description className="mt-0.5 text-xs text-neutral-400">
                          当前文件夹：{folderPath}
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
                        label="导出方式"
                        tabListClassName="w-full justify-between border-white/[0.1] bg-white/[0.04]"
                        tabClassName="flex-1 justify-center"
                      />

                      {/* Mode-specific controls */}
                      {mode === "copy_picks" && (
                        <div className="space-y-3 rounded-xl border border-white/[0.08] bg-white/[0.02] p-3.5">
                          <p className="text-[11px] leading-relaxed text-neutral-400">
                            只把挑好的照片复制到新文件夹，原文件夹与存储卡完全不动，最安全省心。
                          </p>
                          <div className="flex items-center justify-between gap-2">
                            <div className="min-w-0 flex-1">
                              <div className="text-xs font-medium text-neutral-200">保存到哪个文件夹</div>
                              <div className="mt-0.5 truncate text-[11px] text-neutral-400">
                                {targetDir || "尚未选择（点击右侧按钮指定）"}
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
                            <div className="mb-1.5 text-xs font-medium text-neutral-300">怎么带走 RAW 和 JPG</div>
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
                            <span>把还没标过的“待定”照片也一起带上（只排除已淘汰）</span>
                          </label>
                        </div>
                      )}

                      {mode === "move_split" && (
                        <div className="space-y-2.5 rounded-xl border border-white/[0.08] bg-white/[0.02] p-3.5 text-xs">
                          <div className="font-medium text-neutral-200">不额外占空间 · 自动分类整理</div>
                          <p className="text-[11px] leading-relaxed text-neutral-400">
                            直接把当前文件夹里的照片分门别类挪进子文件夹，绝不真删，随时都能拖回来。
                          </p>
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
                              <div className="font-medium">精选和废片分开</div>
                              <div className="mt-0.5 text-[10px] text-neutral-400">
                                精选挪进 _Selected，淘汰挪进 _Rejected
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
                              <div className="font-medium">只收走淘汰废片</div>
                              <div className="mt-0.5 text-[10px] text-neutral-400">
                                好照片留在原处，只把淘汰挪进 _Rejected
                              </div>
                            </button>
                          </div>
                        </div>
                      )}

                      {mode === "write_xmp" && (
                        <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-3.5 text-xs leading-relaxed text-neutral-300">
                          不挪动也不复制照片，直接生成 Lightroom / Capture One 能识别的标记文件（<code className="home-mono text-white">.xmp</code>）。之后拖进后期软件，会自动带上你的星级和精选/淘汰标记。
                        </div>
                      )}

                      {/* Dry-run summary card */}
                      {preview && (
                        <div className="grid grid-cols-3 gap-2 rounded-xl border border-white/[0.1] bg-black/50 p-3">
                          <div>
                            <div className="text-[11px] text-neutral-400">将处理文件</div>
                            <div className="home-mono mt-0.5 text-base font-semibold text-white">
                              <NumberFlow value={preview.totalFiles} /> 个
                            </div>
                            <div className="text-[10px] text-neutral-500">
                              RAW {preview.rawFiles} · JPG {preview.jpgFiles}
                            </div>
                          </div>
                          <div>
                            <div className="text-[11px] text-neutral-400">占用空间</div>
                            <div className="home-mono mt-0.5 text-base font-semibold text-white">
                              {formatBytes(preview.totalBytes)}
                            </div>
                            <div className="text-[10px] text-neutral-500">
                              精选 {preview.pickedPhotos} 张 · 淘汰 {preview.rejectedPhotos} 张
                            </div>
                          </div>
                          <div>
                            <div className="text-[11px] text-neutral-400">少拷体积</div>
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
                          {localizeWarning(preview.warnings[0])}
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
                                ? "向右滑动 · 复制精选照片"
                                : mode === "move_split"
                                ? "向右滑动 · 分类整理原文件夹"
                                : "向右滑动 · 生成 Lightroom 标记"
                            }
                            confirmingLabel="正在处理照片"
                            doneLabel="已经完成"
                            disabled={!preview || preview.totalFiles === 0}
                            resetAfter={2000}
                            onConfirm={handleConfirm}
                            className="w-full max-w-none"
                          />
                          <div className="flex items-center justify-center gap-1.5 text-[11px] text-neutral-500">
                            <ShieldCheck className="size-3.5 text-emerald-500/80" />
                            <span>全程防重名覆盖，绝不会永久删除任何原片</span>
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
