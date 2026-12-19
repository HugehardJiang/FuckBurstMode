import * as DialogPrimitive from "@radix-ui/react-dialog";
import {
  ArrowRight,
  CheckCircle2,
  ChevronLeft,
  Compass,
  FolderOpen,
  GraduationCap,
  Layers,
  RotateCcw,
  ShieldCheck,
  SkipForward,
  Sparkles,
  X,
  Zap,
} from "lucide-react";
import { AnimatePresence, MotionConfig, motion } from "motion/react";
import { useEffect, useLayoutEffect, useMemo, useState } from "react";
import { BrandLogo } from "@/components/brand/BrandLogo";
import { Button } from "@/components/bui/button";
import { cn } from "@/lib/utils";

const EASE_OUT = [0.23, 1, 0.32, 1] as const;

export interface TourActionFlags {
  steppedFrame: boolean;
  markedPick: boolean;
  markedReject: boolean;
  zoomed: boolean;
  zoomStepped: boolean;
  burstCleared: boolean;
  switchedView: boolean;
  openedSettle: boolean;
}

export const INITIAL_TOUR_FLAGS: TourActionFlags = {
  steppedFrame: false,
  markedPick: false,
  markedReject: false,
  zoomed: false,
  zoomStepped: false,
  burstCleared: false,
  switchedView: false,
  openedSettle: false,
};

interface WelcomeOnboardingModalProps {
  open: boolean;
  onStartTutorial: () => void;
  onSkip: () => void;
}

export function WelcomeOnboardingModal({
  open,
  onStartTutorial,
  onSkip,
}: WelcomeOnboardingModalProps) {
  return (
    <MotionConfig reducedMotion="user">
      <DialogPrimitive.Root open={open} onOpenChange={(v) => !v && onSkip()}>
        <AnimatePresence>
          {open && (
            <DialogPrimitive.Portal forceMount>
              <DialogPrimitive.Overlay asChild forceMount>
                <motion.div
                  initial={{ opacity: 0 }}
                  animate={{ opacity: 1 }}
                  exit={{ opacity: 0 }}
                  transition={{ duration: 0.2, ease: EASE_OUT }}
                  className="fixed inset-0 z-50 bg-black/75 backdrop-blur-xs"
                />
              </DialogPrimitive.Overlay>

              <div className="pointer-events-none fixed inset-0 z-50 flex items-center justify-center p-4">
                <DialogPrimitive.Content asChild forceMount>
                  <motion.div
                    initial={{ opacity: 0, scale: 0.96, y: 10 }}
                    animate={{ opacity: 1, scale: 1, y: 0 }}
                    exit={{ opacity: 0, scale: 0.96, y: 10 }}
                    transition={{ duration: 0.24, ease: EASE_OUT }}
                    className="pointer-events-auto relative w-full max-w-[540px] overflow-hidden rounded-2xl border border-white/[0.15] bg-[#0a0a0a] text-neutral-100 shadow-2xl"
                  >
                    <div className="border-b border-white/[0.09] px-6 py-5">
                      <div className="flex items-start justify-between gap-4">
                        <div>
                          <div className="flex items-center gap-2">
                            <BrandLogo size={26} />
                            <div className="inline-flex items-center gap-1.5 rounded-full border border-emerald-500/35 bg-emerald-500/15 px-2.5 py-0.5 text-[11px] font-medium text-emerald-300">
                              <Sparkles className="size-3" /> 欢迎使用 FuckBurstMode
                            </div>
                          </div>
                          <DialogPrimitive.Title className="mt-2.5 text-lg font-semibold text-white">
                            60 秒掌握极速连拍选片工作流
                          </DialogPrimitive.Title>
                          <DialogPrimitive.Description className="mt-1 text-xs leading-relaxed text-neutral-400">
                            内置 3 组体育连拍模拟练习图（含 RAW+JPG 捆绑与对焦测试），手把手带练核心操作。随时可跳节、退出或从顶栏重开。
                          </DialogPrimitive.Description>
                        </div>
                        <button
                          type="button"
                          onClick={onSkip}
                          aria-label="跳过引导"
                          className="rounded-lg p-1.5 text-neutral-400 hover:bg-white/[0.08] hover:text-white"
                        >
                          <X className="size-4" />
                        </button>
                      </div>
                    </div>

                    <div className="space-y-2.5 p-6">
                      <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
                        <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-3">
                          <Layers className="size-4 text-sky-400" />
                          <div className="mt-2 text-xs font-semibold text-neutral-100">连拍自动成组</div>
                          <div className="mt-1 text-[11px] leading-relaxed text-neutral-400">
                            几千张连拍秒折成几十组动作栈，按组挑、一键清废。
                          </div>
                        </div>
                        <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-3">
                          <Zap className="size-4 text-amber-400" />
                          <div className="mt-2 text-xs font-semibold text-neutral-100">左手盲操区位</div>
                          <div className="mt-1 text-[11px] leading-relaxed text-neutral-400">
                            WASD 浏览、QER 打标、ZXCV 切视图，不碰鼠标刷完整场。
                          </div>
                        </div>
                        <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-3">
                          <ShieldCheck className="size-4 text-emerald-400" />
                          <div className="mt-2 text-xs font-semibold text-neutral-100">全程只读防误删</div>
                          <div className="mt-1 text-[11px] leading-relaxed text-neutral-400">
                            选片绝不动原文件，最后一步按需安全提取入选 RAW+JPG。
                          </div>
                        </div>
                      </div>

                      <div className="flex flex-col-reverse gap-2 pt-3 sm:flex-row sm:items-center sm:justify-between">
                        <button
                          type="button"
                          onClick={onSkip}
                          className="inline-flex h-9 items-center justify-center rounded-lg border border-white/[0.12] bg-white/[0.03] px-3.5 text-xs font-medium text-neutral-300 transition-colors hover:bg-white/[0.08] hover:text-white"
                        >
                          跳过，直接打开我的照片
                        </button>
                        <Button
                          onClick={onStartTutorial}
                          className="h-9 gap-1.5 bg-emerald-500 px-4 text-xs font-semibold text-black hover:bg-emerald-400"
                        >
                          <GraduationCap className="size-4" />
                          <span>开始手把手互动教程</span>
                          <ArrowRight className="size-3.5" />
                        </Button>
                      </div>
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

interface TourTaskItem {
  label: string;
  done: boolean;
}

interface TourLesson {
  id: string;
  target: string;
  badge: string;
  title: string;
  description: string;
  keys: string[];
  tasks: (flags: TourActionFlags) => TourTaskItem[];
}

export const TOUR_LESSONS: TourLesson[] = [
  {
    id: "burst-rail",
    target: '[data-tour="burst-rail"]',
    badge: "第 1 节 · 连拍栈",
    title: "把几千张连拍折成几十个瞬间",
    description:
      "左侧按拍摄毫秒间隔自动把连续快门折叠成“连拍栈”。选片全程只读，你可以放心按 A / D（或方向键 ← / →）在当前组内快速翻帧。",
    keys: ["A", "D", "W", "S"],
    tasks: (f) => [{ label: "按 A / D（或 ← / →）切换至少 1 张照片", done: f.steppedFrame }],
  },
  {
    id: "triage-qer",
    target: '[data-tour="photo-stage"]',
    badge: "第 2 节 · 左手打标",
    title: "紧贴 WASD 上排的 Q / E / R 盲操区",
    description:
      "挑到动作峰值的瞬间按 E 标入选（绿色），拍糊或闭眼按 Q 标淘汰（红色），犹豫按 R 清除恢复待定。RAW+JPG 同名文件会自动同步标记。",
    keys: ["E", "Q", "R"],
    tasks: (f) => [
      { label: "按 E 标记 1 张「入选」", done: f.markedPick },
      { label: "按 Q 标记 1 张「淘汰」", done: f.markedReject },
    ],
  },
  {
    id: "loupe-z",
    target: '[data-tour="photo-stage"]',
    badge: "第 3 节 · 1:1 查实焦",
    title: "按 Z 锁定放大位置，连切对比谁真正合焦",
    description:
      "体育选片最怕放大后切图又缩回去。先按 Z（或点击画面主体）开启 1:1 放大，再直接按 A / D 切帧——放大焦点纹丝不动，一眼分出实焦与虚焦。",
    keys: ["Z", "A", "D"],
    tasks: (f) => [
      { label: "按 Z（或点击图片）进入 1:1 放大", done: f.zoomed },
      { label: "在放大状态下按 A / D 切下一帧对比", done: f.zoomStepped },
    ],
  },
  {
    id: "burst-clear",
    target: '[data-tour="burst-timeline"]',
    badge: "第 4 节 · 一键清栈",
    title: "核心提速技：Space 留精弃废跳下一组",
    description:
      "一组 20 张连拍里只要标好了 1～2 张入选，直接按 Space：同组其余未选照片一键标淘汰并自动跳进下一组连拍！整组废片则按 Shift+Q 整组淘汰。",
    keys: ["Space", "Shift+Q"],
    tasks: (f) => [
      { label: "按下 Space 完成「留精弃废并跳下一组」（确保组内已有 E 入选）", done: f.burstCleared },
    ],
  },
  {
    id: "view-modes",
    target: '[data-tour="view-controls"]',
    badge: "第 5 节 · 视图集群",
    title: "左下角 Z / X / C / V 四连键无缝切视图",
    description:
      "纠结同组两张谁更好？按 X 进入多图同步对比，按 C 打开胶片接触表全览，按 V 切换连拍栈/平铺。顶部旋钮还能实时调整连拍聚合间隔。",
    keys: ["X", "C", "V", "F", "Tab"],
    tasks: (f) => [{ label: "按 X（对比）或 C（接触表）切换一次视图", done: f.switchedView }],
  },
  {
    id: "settle-export",
    target: '[data-tour="settle-btn"]',
    badge: "第 6 节 · 安全结算",
    title: "选完即走：只拷入选或安全分流",
    description:
      "全部刷完后点右上角「结算导出」（或按 Ctrl+S），可只把入选的 RAW+JPG 提取到新目录，原文件夹与 SD 卡一动不动，彻底告别提前拷全套。",
    keys: ["Ctrl+S"],
    tasks: (f) => [{ label: "点击右上角「结算导出」或按 Ctrl+S 预览结算面板", done: f.openedSettle }],
  },
];

interface OnboardingTourProps {
  open: boolean;
  stepIndex: number;
  flags: TourActionFlags;
  isTutorialSample?: boolean;
  onStepChange: (nextIndex: number) => void;
  onSkipStep: () => void;
  onExit: () => void;
  onRestart: () => void;
  onOpenRealFolder: () => void;
}

interface HighlightRect {
  top: number;
  left: number;
  width: number;
  height: number;
}

export function OnboardingTour({
  open,
  stepIndex,
  flags,
  isTutorialSample = false,
  onStepChange,
  onSkipStep,
  onExit,
  onRestart,
  onOpenRealFolder,
}: OnboardingTourProps) {
  const safeIndex = Math.max(0, Math.min(TOUR_LESSONS.length - 1, stepIndex));
  const lesson = TOUR_LESSONS[safeIndex];
  const [rect, setRect] = useState<HighlightRect | null>(null);
  const [viewport, setViewport] = useState({ w: window.innerWidth, h: window.innerHeight });

  useLayoutEffect(() => {
    if (!open) return;

    const measure = () => {
      setViewport({ w: window.innerWidth, h: window.innerHeight });
      const el = document.querySelector(lesson.target) as HTMLElement | null;
      if (!el) {
        setRect(null);
        return;
      }
      const r = el.getBoundingClientRect();
      if (r.width <= 0 || r.height <= 0) {
        setRect(null);
        return;
      }
      setRect({
        top: r.top,
        left: r.left,
        width: r.width,
        height: r.height,
      });
    };

    measure();
    const raf = window.requestAnimationFrame(measure);
    window.addEventListener("resize", measure);
    window.addEventListener("scroll", measure, true);

    const el = document.querySelector(lesson.target) as HTMLElement | null;
    const ro = el && typeof ResizeObserver !== "undefined" ? new ResizeObserver(measure) : null;
    if (ro && el) ro.observe(el);

    return () => {
      window.cancelAnimationFrame(raf);
      window.removeEventListener("resize", measure);
      window.removeEventListener("scroll", measure, true);
      ro?.disconnect();
    };
  }, [open, lesson.target, safeIndex]);

  // Keep user keyboard focus unobstructed; only Esc inside tour? No, let App Esc exit zoom/views first.
  useEffect(() => {
    if (!open) return;
    localStorage.setItem("fbm_onboarding_v1", "1");
  }, [open]);

  const tasks = useMemo(() => lesson.tasks(flags), [lesson, flags]);
  const lessonComplete = tasks.every((t) => t.done);
  const isLast = safeIndex === TOUR_LESSONS.length - 1;

  // Smart placement avoiding target highlight and keeping inside viewport bounds (min 1024x680)
  const cardPosition = useMemo(() => {
    const cardW = 368;
    const cardH = 305;
    const pad = 16;

    if (!rect) {
      return {
        top: Math.max(pad, viewport.h - cardH - 28),
        left: Math.max(pad, viewport.w - cardW - 24),
      };
    }

    // Special smart positions per anchor so the user can always interact with the stage/toolbar freely
    if (lesson.id === "burst-rail") {
      return {
        top: Math.max(88, Math.min(viewport.h - cardH - pad, rect.top + 12)),
        left: Math.min(viewport.w - cardW - pad, rect.left + rect.width + 16),
      };
    }
    if (lesson.id === "burst-timeline") {
      return {
        top: Math.max(88, rect.top - cardH - 16),
        left: Math.max(pad, Math.min(viewport.w - cardW - pad, rect.left + 24)),
      };
    }
    if (lesson.id === "view-modes" || lesson.id === "settle-export") {
      return {
        top: Math.max(88, rect.top + rect.height + 14),
        left: Math.max(pad, Math.min(viewport.w - cardW - pad, rect.left + rect.width - cardW)),
      };
    }
    // Photo stage lessons: anchor cleanly in bottom-right of viewport above timeline without covering center focus
    return {
      top: Math.max(88, Math.min(viewport.h - cardH - 132, rect.top + rect.height - cardH - 14)),
      left: Math.max(pad, Math.min(viewport.w - cardW - pad, rect.left + rect.width - cardW - 18)),
    };
  }, [lesson.id, rect, viewport.h, viewport.w]);

  if (!open) return null;

  return (
    <MotionConfig reducedMotion="user">
      {/* Non-blocking spotlight outline */}
      <AnimatePresence>
        {rect && (
          <motion.div
            key={`spot-${lesson.id}`}
            initial={{ opacity: 0 }}
            animate={{
              opacity: 1,
              top: rect.top - 3,
              left: rect.left - 3,
              width: rect.width + 6,
              height: rect.height + 6,
            }}
            exit={{ opacity: 0 }}
            transition={{ duration: 0.25, ease: EASE_OUT }}
            className="pointer-events-none fixed z-45 rounded-xl border-2 border-emerald-400/90 shadow-[0_0_0_4px_rgba(16,185,129,0.16),0_0_24px_rgba(16,185,129,0.28)]"
          />
        )}
      </AnimatePresence>

      {/* Interactive floating guide card */}
      <motion.aside
        initial={{ opacity: 0, y: 12, scale: 0.97 }}
        animate={{ opacity: 1, y: 0, scale: 1, top: cardPosition.top, left: cardPosition.left }}
        exit={{ opacity: 0, y: 12, scale: 0.97 }}
        transition={{ duration: 0.24, ease: EASE_OUT }}
        className="fixed z-50 w-[368px] overflow-hidden rounded-2xl border border-white/[0.16] bg-[#0b0b0b]/95 text-neutral-100 shadow-[0_24px_60px_rgba(0,0,0,0.75)] backdrop-blur-xl select-none"
      >
        {/* Top clickable 6-step progress strip */}
        <div className="flex items-center gap-1 border-b border-white/[0.08] px-4 pt-3 pb-2.5">
          {TOUR_LESSONS.map((item, idx) => {
            const done = item.tasks(flags).every((t) => t.done);
            const current = idx === safeIndex;
            return (
              <button
                key={item.id}
                type="button"
                onClick={() => onStepChange(idx)}
                title={`跳至第 ${idx + 1} 节：${item.title}`}
                className="group flex-1 py-1"
              >
                <div
                  className={cn(
                    "h-1.5 w-full rounded-full transition-colors",
                    current
                      ? "bg-white"
                      : done
                      ? "bg-emerald-400"
                      : "bg-white/15 group-hover:bg-white/35"
                  )}
                />
              </button>
            );
          })}
          <span className="home-mono ml-2 text-[10px] text-neutral-400">
            {safeIndex + 1}/{TOUR_LESSONS.length}
          </span>
        </div>

        <div className="p-4">
          {/* Header row */}
          <div className="flex items-center justify-between gap-2">
            <span className="inline-flex items-center gap-1 rounded-md border border-emerald-500/30 bg-emerald-500/15 px-2 py-0.5 text-[10px] font-medium text-emerald-300">
              <Compass className="size-3" /> {lesson.badge}
            </span>
            <div className="flex items-center gap-1">
              <button
                type="button"
                onClick={onRestart}
                title="从第 1 节重新开始"
                className="inline-flex items-center gap-1 rounded-md px-1.5 py-1 text-[11px] text-neutral-400 hover:bg-white/[0.08] hover:text-white"
              >
                <RotateCcw className="size-3" />
                <span>重来</span>
              </button>
              <button
                type="button"
                onClick={onExit}
                title="随时退出新手教程"
                className="inline-flex items-center gap-1 rounded-md px-1.5 py-1 text-[11px] text-neutral-400 hover:bg-white/[0.08] hover:text-white"
              >
                <X className="size-3" />
                <span>退出</span>
              </button>
            </div>
          </div>

          <h3 className="mt-2.5 text-sm font-semibold text-white">{lesson.title}</h3>
          <p className="mt-1 text-xs leading-relaxed text-neutral-300">{lesson.description}</p>

          {/* Keycaps */}
          <div className="mt-2.5 flex flex-wrap items-center gap-1.5">
            {lesson.keys.map((k) => (
              <kbd
                key={k}
                className="home-mono inline-flex h-6 min-w-6 items-center justify-center rounded-md border border-white/[0.16] bg-white/[0.07] px-2 text-[11px] font-semibold text-white shadow-[0_1px_0_rgba(255,255,255,0.12)]"
              >
                {k}
              </kbd>
            ))}
          </div>

          {/* Live interactive checklist */}
          <div className="mt-3 space-y-1.5 rounded-xl border border-white/[0.08] bg-black/55 p-2.5">
            {tasks.map((task) => (
              <div key={task.label} className="flex items-start gap-2 text-[11px]">
                <CheckCircle2
                  className={cn(
                    "mt-0.5 size-3.5 shrink-0 transition-colors",
                    task.done ? "text-emerald-400" : "text-neutral-600"
                  )}
                />
                <span className={cn(task.done ? "text-emerald-300 line-through decoration-emerald-500/50" : "text-neutral-200")}>
                  {task.label}
                </span>
              </div>
            ))}
          </div>

          {/* Footer navigation */}
          <div className="mt-3.5 flex items-center justify-between gap-2">
            <div className="flex items-center gap-1.5">
              <button
                type="button"
                disabled={safeIndex === 0}
                onClick={() => onStepChange(safeIndex - 1)}
                className="inline-flex h-8 items-center gap-1 rounded-lg border border-white/[0.12] bg-white/[0.03] px-2.5 text-xs text-neutral-300 transition-colors hover:bg-white/[0.08] disabled:opacity-30"
              >
                <ChevronLeft className="size-3.5" /> 上一节
              </button>
              {!isLast && (
                <button
                  type="button"
                  onClick={onSkipStep}
                  className="inline-flex h-8 items-center gap-1 rounded-lg border border-white/[0.1] bg-transparent px-2.5 text-xs text-neutral-400 transition-colors hover:bg-white/[0.06] hover:text-neutral-200"
                >
                  <SkipForward className="size-3" /> 跳过本节
                </button>
              )}
            </div>

            {isLast ? (
              isTutorialSample ? (
                <Button
                  size="sm"
                  onClick={onOpenRealFolder}
                  className="h-8 gap-1.5 bg-emerald-500 px-3 text-xs font-semibold text-black hover:bg-emerald-400"
                >
                  <FolderOpen className="size-3.5" />
                  <span>打开真实照片</span>
                </Button>
              ) : (
                <Button
                  size="sm"
                  onClick={onExit}
                  className="h-8 gap-1.5 bg-emerald-500 px-3 text-xs font-semibold text-black hover:bg-emerald-400"
                >
                  <span>完成教程</span>
                </Button>
              )
            ) : (
              <Button
                size="sm"
                onClick={() => onStepChange(safeIndex + 1)}
                className={cn(
                  "h-8 gap-1 px-3 text-xs font-semibold",
                  lessonComplete
                    ? "bg-emerald-500 text-black hover:bg-emerald-400"
                    : "bg-white text-black hover:bg-neutral-200"
                )}
              >
                <span>{lessonComplete ? "下一节" : "继续"}</span>
                <ArrowRight className="size-3.5" />
              </Button>
            )}
          </div>
        </div>
      </motion.aside>
    </MotionConfig>
  );
}
