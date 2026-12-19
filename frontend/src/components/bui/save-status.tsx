import { AlertCircle, ShieldCheck } from "lucide-react";
import { AnimatePresence, MotionConfig, motion } from "motion/react";
import { useEffect, useState } from "react";
import { cn } from "@/lib/utils";

export type SaveStatusState = "idle" | "saving" | "saved" | "error";

export interface SaveStatusProps {
  status?: SaveStatusState;
  /** Epoch ms when the local session state was last persisted. */
  lastSavedAt?: number | null;
  /** Show the read-only safety badge in the pill. */
  readOnly?: boolean;
  /** Optional custom label override. */
  label?: string;
  className?: string;
}

const EASE_OUT = [0.23, 1, 0.32, 1] as const;
const FRESH_MS = 1600;

function formatAgo(at: number, now: number) {
  const s = Math.max(0, Math.round((now - at) / 1000));
  if (s < 10) {
    return "刚刚";
  }
  if (s < 60) {
    return `${Math.floor(s / 5) * 5}秒前`;
  }
  if (s < 3600) {
    return `${Math.floor(s / 60)}分钟前`;
  }
  return `${Math.floor(s / 3600)}小时前`;
}

/**
 * Compact read-only session auto-save status pill for the workspace top bar.
 */
export function SaveStatus({
  status = "saved",
  lastSavedAt = null,
  readOnly = true,
  label,
  className,
}: SaveStatusProps) {
  const [now, setNow] = useState(() => Date.now());
  const [fresh, setFresh] = useState(false);

  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), 5000);
    return () => window.clearInterval(id);
  }, []);

  useEffect(() => {
    if (status !== "saved" || !lastSavedAt) {
      setFresh(false);
      return;
    }
    setNow(Date.now());
    setFresh(true);
    const timer = window.setTimeout(() => setFresh(false), FRESH_MS);
    return () => window.clearTimeout(timer);
  }, [status, lastSavedAt]);

  const look = (() => {
    if (status === "saving") {
      return {
        key: "saving",
        tone: "bg-sky-500/10 text-sky-700 dark:bg-sky-500/15 dark:text-sky-300",
        icon: <Spinner />,
        text: label ?? "正在保存状态",
      };
    }
    if (status === "error") {
      return {
        key: "error",
        tone: "bg-red-500/10 text-red-700 dark:bg-red-500/15 dark:text-red-300",
        icon: <AlertCircle aria-hidden="true" className="size-3.5 shrink-0" />,
        text: label ?? "状态保存失败",
      };
    }
    const prefix = readOnly ? "只读 · 已保存" : "已保存";
    const fullTip =
      lastSavedAt && !fresh
        ? `${readOnly ? "原目录完全只读 · " : ""}本地缓存已保存（${formatAgo(lastSavedAt, now)}）`
        : readOnly
        ? "原目录完全只读 · 状态实时缓存在本地"
        : "状态已本地缓存";

    return {
      key: fresh ? "fresh" : "saved",
      tone: fresh
        ? "bg-emerald-500/10 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300"
        : "bg-zinc-100 text-zinc-600 dark:bg-zinc-900 dark:text-zinc-400",
      icon: fresh ? (
        <DrawnCheck />
      ) : (
        <ShieldCheck
          aria-hidden="true"
          className="size-3.5 shrink-0 text-emerald-500"
        />
      ),
      text: label ?? prefix,
      title: fullTip,
    };
  })();

  return (
    <MotionConfig reducedMotion="user">
      <motion.div
        aria-live="polite"
        className={cn(
          "inline-flex h-7 shrink-0 items-center overflow-hidden border border-zinc-200/80 px-2.5 font-medium text-[12px] transition-colors duration-300 whitespace-nowrap dark:border-zinc-800/80",
          look.tone,
          className
        )}
        layout
        role="status"
        style={{ borderRadius: 999 }}
        title={"title" in look ? look.title : undefined}
        transition={{ type: "spring", stiffness: 500, damping: 40 }}
      >
        <AnimatePresence initial={false} mode="popLayout">
          <motion.span
            animate={{ opacity: 1, y: 0, filter: "blur(0px)" }}
            className="flex items-center gap-1.5 whitespace-nowrap tabular-nums"
            exit={{ opacity: 0, y: -6, filter: "blur(2px)" }}
            initial={{ opacity: 0, y: 6, filter: "blur(2px)" }}
            key={look.key}
            layout="position"
            transition={{ duration: 0.2, ease: EASE_OUT }}
          >
            {look.icon}
            {look.text}
          </motion.span>
        </AnimatePresence>
      </motion.div>
    </MotionConfig>
  );
}

function Spinner() {
  return (
    <svg
      aria-hidden="true"
      className="size-3.5 shrink-0 animate-spin"
      fill="none"
      viewBox="0 0 14 14"
    >
      <circle
        cx={7}
        cy={7}
        opacity={0.25}
        r={5.5}
        stroke="currentColor"
        strokeWidth={2}
      />
      <path
        d="M7 1.5a5.5 5.5 0 0 1 5.5 5.5"
        stroke="currentColor"
        strokeLinecap="round"
        strokeWidth={2}
      />
    </svg>
  );
}

function DrawnCheck() {
  return (
    <svg
      aria-hidden="true"
      className="size-3.5 shrink-0 text-emerald-500"
      fill="none"
      viewBox="0 0 14 14"
    >
      <motion.path
        animate={{ pathLength: 1 }}
        d="M2.8 7.3l2.7 2.6 5.7-5.8"
        initial={{ pathLength: 0 }}
        stroke="currentColor"
        strokeLinecap="round"
        strokeLinejoin="round"
        strokeWidth={2}
        transition={{ duration: 0.25, delay: 0.1, ease: EASE_OUT }}
      />
    </svg>
  );
}

export default SaveStatus;
