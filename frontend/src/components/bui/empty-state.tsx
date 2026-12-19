import {
  Camera,
  FolderOpen,
  FolderPlus,
  GraduationCap,
  Images,
  Trash2,
} from "lucide-react";
import {
  AnimatePresence,
  LayoutGroup,
  MotionConfig,
  motion,
} from "motion/react";
import { type DragEvent, useEffect, useId, useRef, useState } from "react";
import { cn } from "@/lib/utils";
import type { RecentFolder } from "@/types/cull";

export interface EmptyStateProps {
  title?: string;
  description?: string;
  recentFolders?: RecentFolder[];
  isOpening?: boolean;
  onPickFolder?: () => void;
  onOpenRecent?: (path: string) => void;
  onRemoveRecent?: (path: string) => void;
  onDropPath?: (path: string) => void;
  onStartTutorial?: () => void;
  className?: string;
}

const EASE_OUT = [0.23, 1, 0.32, 1] as const;
const MORPH = { type: "spring", stiffness: 380, damping: 34 } as const;

const REVEAL = {
  hidden: { opacity: 0, y: 6, filter: "blur(2px)" },
  shown: {
    opacity: 1,
    y: 0,
    filter: "blur(0px)",
    transition: { duration: 0.3, ease: EASE_OUT },
  },
};

function formatRelativeTime(timestampMs: number) {
  if (!timestampMs) {
    return "最近";
  }
  const diffSec = Math.max(0, Math.floor((Date.now() - timestampMs) / 1000));
  if (diffSec < 60) {
    return "刚刚打开";
  }
  if (diffSec < 3600) {
    return `${Math.floor(diffSec / 60)} 分钟前`;
  }
  if (diffSec < 86400) {
    return `${Math.floor(diffSec / 3600)} 小时前`;
  }
  return `${Math.floor(diffSec / 86400)} 天前`;
}

export function EmptyState({
  title = "打开照片文件夹开始选片",
  description = "支持 RAW + JPG 自动配对、毫秒级连拍聚合与只读无损预览。",
  recentFolders = [],
  isOpening = false,
  onPickFolder,
  onOpenRecent,
  onRemoveRecent,
  onDropPath,
  onStartTutorial,
  className,
}: EmptyStateProps) {
  const uid = useId();
  const [primed, setPrimed] = useState(false);
  const [draggingOver, setDraggingOver] = useState(false);
  const hasRecent = recentFolders.length > 0;
  const morphId = `${uid}-card`;

  const handleDragOver = (event: DragEvent<HTMLDivElement>) => {
    event.preventDefault();
    event.stopPropagation();
    if (!draggingOver) {
      setDraggingOver(true);
    }
  };

  const handleDragLeave = (event: DragEvent<HTMLDivElement>) => {
    if (!event.currentTarget.contains(event.relatedTarget as Node | null)) {
      setDraggingOver(false);
    }
  };

  const handleDrop = (event: DragEvent<HTMLDivElement>) => {
    event.preventDefault();
    event.stopPropagation();
    setDraggingOver(false);
    const files = Array.from(event.dataTransfer.files) as Array<
      File & { path?: string }
    >;
    const droppedPath =
      files.find((f) => typeof f.path === "string" && f.path.length > 0)
        ?.path ?? event.dataTransfer.getData("text/plain")?.trim();
    if (droppedPath) {
      onDropPath?.(droppedPath);
    }
  };

  return (
    <MotionConfig reducedMotion="user">
      <LayoutGroup id={uid}>
        <div
          className={cn(
            "flex min-h-[400px] w-full max-w-lg flex-col overflow-hidden rounded-[24px] border bg-white text-zinc-900 transition-colors duration-200 dark:bg-zinc-950 dark:text-zinc-100",
            draggingOver
              ? "border-emerald-500 ring-2 ring-emerald-500/25 dark:border-emerald-400"
              : "border-zinc-200 dark:border-zinc-800",
            className
          )}
          onDragLeave={handleDragLeave}
          onDragOver={handleDragOver}
          onDrop={handleDrop}
        >
          <div className="flex h-14 items-center justify-between border-zinc-200 border-b px-5 dark:border-zinc-800">
            <span className="flex items-center gap-2 font-medium text-[14px]">
              <Camera
                aria-hidden="true"
                className="size-4 text-zinc-500 dark:text-zinc-400"
              />
              {hasRecent ? "最近打开的图库" : "图库工作区"}
              <span className="text-zinc-400 tabular-nums dark:text-zinc-500">
                <Roll value={recentFolders.length} />
              </span>
            </span>
            <AnimatePresence initial={false}>
              {hasRecent && (
                <motion.button
                  animate={{ opacity: 1, filter: "blur(0px)" }}
                  className="flex h-8 items-center gap-1.5 rounded-full bg-zinc-900 px-3 font-medium text-[12.5px] text-white outline-hidden transition-colors duration-150 hover:bg-zinc-800 focus-visible:ring-2 focus-visible:ring-zinc-400/50 active:bg-zinc-700 disabled:opacity-50 dark:bg-white dark:text-zinc-900 dark:active:bg-zinc-300 dark:hover:bg-zinc-200"
                  disabled={isOpening}
                  exit={{
                    opacity: 0,
                    filter: "blur(2px)",
                    transition: { duration: 0.12 },
                  }}
                  initial={{ opacity: 0, filter: "blur(2px)" }}
                  onClick={onPickFolder}
                  transition={{ duration: 0.2, delay: 0.1 }}
                  type="button"
                >
                  <FolderPlus aria-hidden="true" className="size-3.5" />
                  选择文件夹
                </motion.button>
              )}
            </AnimatePresence>
          </div>

          <div className="relative flex flex-1 flex-col">
            {!hasRecent ? (
              <div className="flex flex-1 flex-col items-center justify-center px-8 py-9 text-center">
                <Drawing morphId={morphId} primed={primed || draggingOver} />
                <motion.div
                  animate="shown"
                  initial="hidden"
                  transition={{ staggerChildren: 0.05, delayChildren: 0.08 }}
                >
                  <motion.p
                    className="mt-6 font-semibold text-[17px] tracking-tight"
                    variants={REVEAL}
                  >
                    {draggingOver ? "松开以打开照片文件夹" : title}
                  </motion.p>
                  <motion.p
                    className="mx-auto mt-1.5 max-w-[300px] text-[13px] text-zinc-500 leading-relaxed dark:text-zinc-400"
                    variants={REVEAL}
                  >
                    {description}
                  </motion.p>
                  <motion.div
                    className="mt-5 flex flex-wrap items-center justify-center gap-2"
                    variants={REVEAL}
                  >
                    <button
                      className="flex h-9 items-center gap-2 rounded-full bg-zinc-900 px-4 font-medium text-[13px] text-white outline-hidden transition-colors duration-150 hover:bg-zinc-800 focus-visible:ring-2 focus-visible:ring-zinc-400/50 active:bg-zinc-700 disabled:opacity-50 dark:bg-white dark:text-zinc-900 dark:active:bg-zinc-300 dark:hover:bg-zinc-200"
                      disabled={isOpening}
                      onBlur={() => setPrimed(false)}
                      onClick={onPickFolder}
                      onFocus={() => setPrimed(true)}
                      onPointerEnter={(event) => {
                        if (event.pointerType === "mouse") {
                          setPrimed(true);
                        }
                      }}
                      onPointerLeave={() => setPrimed(false)}
                      type="button"
                    >
                      <FolderOpen aria-hidden="true" className="size-4" />
                      {isOpening ? "正在打开…" : "选择照片文件夹"}
                    </button>
                    {onStartTutorial && (
                      <button
                        className="flex h-9 items-center gap-1.5 rounded-full border border-zinc-200 bg-zinc-50 px-3.5 font-medium text-[13px] text-zinc-700 outline-hidden transition-colors duration-150 hover:bg-zinc-100 dark:border-white/[0.12] dark:bg-white/[0.04] dark:text-zinc-300 dark:hover:bg-white/[0.09] dark:hover:text-white"
                        disabled={isOpening}
                        onClick={onStartTutorial}
                        type="button"
                      >
                        <GraduationCap aria-hidden="true" className="size-4" />
                        60 秒手把手教程
                      </button>
                    )}
                  </motion.div>
                  <motion.p
                    className="mt-3 text-[11.5px] text-zinc-400 dark:text-zinc-500"
                    variants={REVEAL}
                  >
                    或直接将文件夹拖放到此窗口
                  </motion.p>
                </motion.div>
              </div>
            ) : (
              <div className="flex flex-1 flex-col justify-between p-3">
                <ul className="flex flex-col gap-1">
                  <AnimatePresence initial={false} mode="popLayout">
                    {recentFolders.map((folder, index) => (
                      <RecentRow
                        folder={folder}
                        key={folder.path}
                        layoutId={
                          index === recentFolders.length - 1
                            ? morphId
                            : undefined
                        }
                        onOpen={() => onOpenRecent?.(folder.path)}
                        onRemove={
                          onRemoveRecent
                            ? () => onRemoveRecent(folder.path)
                            : undefined
                        }
                      />
                    ))}
                  </AnimatePresence>
                </ul>
                <div className="mt-3 flex items-center justify-between border-zinc-100 border-t px-2 pt-3 text-[12px] text-zinc-400 dark:border-zinc-900 dark:text-zinc-500">
                  {onStartTutorial ? (
                    <button
                      type="button"
                      onClick={onStartTutorial}
                      className="inline-flex items-center gap-1.5 text-zinc-500 transition-colors hover:text-zinc-900 dark:text-zinc-400 dark:hover:text-zinc-100"
                    >
                      <GraduationCap className="size-3.5" />
                      <span>重温 60 秒新手教程（模拟沙盒）</span>
                    </button>
                  ) : (
                    <span>支持拖拽文件夹快速载入</span>
                  )}
                  <span className="inline-flex items-center gap-1.5 text-zinc-500 dark:text-zinc-400">
                    <span className="size-1.5 rounded-full bg-emerald-500/80" />
                    只读模式 · 零原片改动
                  </span>
                </div>
              </div>
            )}
          </div>
        </div>
      </LayoutGroup>
    </MotionConfig>
  );
}

/** Two blank photo frames fanned behind the main folder card. */
function Drawing({ morphId, primed }: { morphId: string; primed: boolean }) {
  const spread = primed ? 1.35 : 1;
  return (
    <div className="relative h-[92px] w-[150px]">
      {[-1, 1].map((side) => (
        <motion.div
          animate={{
            rotate: side * 7.5 * spread,
            x: side * 22 * spread,
            y: 6,
          }}
          className="absolute inset-x-4 top-2 h-[76px] rounded-2xl border border-zinc-200 bg-zinc-50 dark:border-zinc-800 dark:bg-zinc-900"
          initial={{ rotate: 0, x: 0, y: 0 }}
          key={side}
          transition={MORPH}
        />
      ))}
      <motion.div
        animate={{ y: primed ? -5 : 0 }}
        className="absolute inset-x-4 top-0 flex h-[80px] flex-col justify-between border border-zinc-300 border-dashed bg-white p-3 shadow-[0_8px_24px_-12px_rgba(0,0,0,0.25)] dark:border-zinc-700 dark:bg-zinc-950"
        layoutId={morphId}
        style={{ borderRadius: 16 }}
        transition={MORPH}
      >
        <span className="flex size-7 items-center justify-center rounded-lg border border-zinc-200 bg-zinc-100 text-zinc-700 dark:border-white/[0.1] dark:bg-zinc-900 dark:text-zinc-300 dark:shadow-[inset_0_1px_0_rgba(255,255,255,0.06)]">
          <Images aria-hidden="true" className="size-4" />
        </span>
        <span className="flex flex-col gap-1.5">
          <span className="h-1.5 w-14 rounded-full bg-zinc-200 dark:bg-zinc-800" />
          <span className="h-1.5 w-9 rounded-full bg-zinc-100 dark:bg-zinc-900" />
        </span>
      </motion.div>
    </div>
  );
}

function RecentRow({
  folder,
  layoutId,
  onOpen,
  onRemove,
}: {
  folder: RecentFolder;
  layoutId?: string;
  onOpen: () => void;
  onRemove?: () => void;
}) {
  return (
    <motion.li
      animate={{ opacity: 1, scale: 1 }}
      className="group relative flex h-14 items-center gap-3 overflow-hidden px-2 transition-colors hover:bg-zinc-50 active:bg-zinc-100 dark:hover:bg-zinc-900/60"
      exit={{ opacity: 0, scale: 0.97, transition: { duration: 0.15 } }}
      initial={layoutId ? false : { opacity: 0, scale: 0.97 }}
      layout
      layoutId={layoutId}
      style={{ borderRadius: 14 }}
      transition={MORPH}
    >
      <button
        className="flex min-w-0 flex-1 items-center gap-3 text-left outline-hidden focus-visible:ring-2 focus-visible:ring-zinc-400/50 rounded-xl"
        onClick={onOpen}
        type="button"
      >
        <span className="flex size-9 shrink-0 items-center justify-center rounded-xl border border-zinc-200 bg-zinc-100 text-zinc-700 transition-colors group-hover:dark:border-white/[0.2] group-hover:dark:bg-zinc-800 group-hover:dark:text-white dark:border-white/[0.1] dark:bg-zinc-900 dark:text-zinc-300 dark:shadow-[inset_0_1px_0_rgba(255,255,255,0.06)]">
          <FolderOpen aria-hidden="true" className="size-4" />
        </span>
        <span className="min-w-0 flex-1">
          <span className="block truncate font-medium text-[14px]">
            {folder.name}
          </span>
          <span className="block truncate text-[12px] text-zinc-500 dark:text-zinc-400">
            {folder.photoCount > 0 ? `${folder.photoCount} 组照片 · ` : ""}
            {formatRelativeTime(folder.lastOpened)} · {folder.path}
          </span>
        </span>
      </button>

      {onRemove ? (
        <button
          aria-label={`从最近列表中移除 ${folder.name}`}
          className="flex size-8 shrink-0 items-center justify-center rounded-full text-zinc-400 outline-hidden transition-[opacity,color] duration-150 hover:text-rose-500 focus-visible:opacity-100 focus-visible:ring-2 focus-visible:ring-zinc-400/50 [@media(hover:hover)]:opacity-0 [@media(hover:hover)]:group-hover:opacity-100"
          onClick={onRemove}
          type="button"
        >
          <Trash2 aria-hidden="true" className="size-4" />
        </button>
      ) : null}
    </motion.li>
  );
}

/** A count that rolls up when it grows and down when it shrinks. */
function Roll({ value }: { value: number }) {
  const previous = useRef(value);
  const up = value >= previous.current;
  useEffect(() => {
    previous.current = value;
  }, [value]);
  return (
    <span className="relative inline-flex overflow-hidden">
      <AnimatePresence initial={false} mode="popLayout">
        <motion.span
          animate={{ y: "0%", opacity: 1 }}
          exit={{ y: up ? "-70%" : "70%", opacity: 0 }}
          initial={{ y: up ? "70%" : "-70%", opacity: 0 }}
          key={value}
          transition={{ duration: 0.2, ease: EASE_OUT }}
        >
          {value}
        </motion.span>
      </AnimatePresence>
    </span>
  );
}

export default EmptyState;
