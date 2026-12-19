import * as DialogPrimitive from "@radix-ui/react-dialog";
import { Keyboard, Search, X } from "lucide-react";
import { AnimatePresence, MotionConfig, motion } from "motion/react";
import {
  type ReactNode,
  type RefObject,
  useEffect,
  useId,
  useRef,
  useState,
} from "react";
import { cn } from "@/lib/utils";

export interface ShortcutItem {
  label: string;
  keys: string[];
  sequence?: boolean;
}

export interface ShortcutGroup {
  name: string;
  shortcuts: ShortcutItem[];
}

export interface ShortcutsDialogProps {
  groups?: ShortcutGroup[];
  /** Single key that toggles the dialog open, e.g. "?". Set `null` to disable. */
  hotkey?: string | null;
  open?: boolean;
  defaultOpen?: boolean;
  onOpenChange?: (open: boolean) => void;
  trigger?: ReactNode;
  modal?: boolean;
  container?: HTMLElement | null;
}

export const DEFAULT_SHORTCUT_GROUPS: ShortcutGroup[] = [
  {
    name: "导航浏览 (WASD / 方向键)",
    shortcuts: [
      { label: "上一张 / 下一张", keys: ["a", "d"] },
      { label: "方向键切张", keys: ["←", "→"] },
      { label: "上一组 / 下一组连拍", keys: ["w", "s"] },
      { label: "方向键切组", keys: ["↑", "↓"] },
      { label: "跳至首张 / 末张", keys: ["Home", "End"] },
    ],
  },
  {
    name: "选片与清栈 (Q / E / R / Space)",
    shortcuts: [
      { label: "标记入选 (Pick)", keys: ["e"] },
      { label: "标记淘汰 (Reject)", keys: ["q"] },
      { label: "清除标记 (Reset)", keys: ["r"] },
      { label: "留精弃废并跳下组", keys: ["Space"] },
      { label: "整组全部淘汰", keys: ["shift", "q"] },
      { label: "整组全部入选", keys: ["shift", "e"] },
    ],
  },
  {
    name: "视图与检查 (Z / X / C / V)",
    shortcuts: [
      { label: "1:1 锁定放大镜", keys: ["z"] },
      { label: "多图同步对比视图", keys: ["x"] },
      { label: "胶片接触表视图", keys: ["c"] },
      { label: "切换连拍栈 / 平铺", keys: ["v"] },
      { label: "仅看入选筛选 / 还原", keys: ["f"] },
      { label: "隐藏 / 展开左右侧栏", keys: ["Tab"] },
    ],
  },
  {
    name: "评分与系统",
    shortcuts: [
      { label: "星级评分 1–5", keys: ["1", "5"], sequence: true },
      { label: "清除评分", keys: ["0"] },
      { label: "撤销操作", keys: ["mod", "z"] },
      { label: "重做操作", keys: ["mod", "shift", "z"] },
      { label: "打开安全结算导出", keys: ["mod", "s"] },
      { label: "快捷键速查面板", keys: ["?"] },
    ],
  },
];

const EASE_OUT = [0.23, 1, 0.32, 1] as const;
const ENTER_TRANSITION = { duration: 0.24, ease: EASE_OUT };
const EXIT_TRANSITION = { duration: 0.16, ease: EASE_OUT };
const INSTANT_TRANSITION = { duration: 0 };

const FOCUS_RING =
  "outline-none focus-visible:ring-2 focus-visible:ring-neutral-950 focus-visible:ring-offset-2 focus-visible:ring-offset-white dark:focus-visible:ring-white dark:focus-visible:ring-offset-neutral-900";

const TRIGGER_BUTTON_CLASS = cn(
  "inline-flex h-9 items-center justify-center gap-2 rounded-lg border border-neutral-950/[0.1] bg-white px-3.5 font-medium text-[13px] text-neutral-700 transition-colors duration-150 hover:bg-neutral-50 dark:border-white/[0.1] dark:bg-white/[0.04] dark:text-neutral-200 dark:hover:bg-white/[0.08]",
  FOCUS_RING
);

const CLOSE_BUTTON_CLASS = cn(
  "relative inline-flex size-7 items-center justify-center rounded-md text-neutral-500 transition-colors duration-150 after:absolute after:-inset-2 hover:bg-neutral-950/[0.05] hover:text-neutral-700 dark:text-neutral-500 dark:hover:bg-white/[0.07] dark:hover:text-neutral-200",
  FOCUS_RING
);

const APPLE_PLATFORM = /Mac|iPhone|iPad/;

function normalizeKey(e: globalThis.KeyboardEvent, isMac: boolean): string {
  if ((e.key === "Meta" && isMac) || (e.key === "Control" && !isMac)) {
    return "mod";
  }
  if (e.key === "Shift") {
    return "shift";
  }
  if (e.key === "Alt") {
    return "alt";
  }
  if (e.key === "Escape") {
    return "escape";
  }
  if (e.code.startsWith("Digit")) {
    return e.code.slice(5);
  }
  if (e.code.startsWith("Key")) {
    return e.code.slice(3).toLowerCase();
  }
  return e.key.toLowerCase();
}

function isEditable(target: EventTarget | null) {
  return (
    target instanceof HTMLElement &&
    (target.isContentEditable ||
      target.tagName === "INPUT" ||
      target.tagName === "TEXTAREA" ||
      target.tagName === "SELECT")
  );
}

function formatKeyLabel(key: string, isMac: boolean) {
  switch (key) {
    case "mod":
      return isMac ? "⌘" : "Ctrl";
    case "shift":
      return "⇧";
    case "alt":
      return isMac ? "⌥" : "Alt";
    case "escape":
      return "Esc";
    default:
      return key.length === 1 ? key.toUpperCase() : key;
  }
}

function formatKeyAria(key: string, isMac: boolean) {
  switch (key) {
    case "mod":
      return isMac ? "Command" : "Control";
    case "shift":
      return "Shift";
    case "alt":
      return isMac ? "Option" : "Alt";
    case "escape":
      return "Escape";
    default:
      return key.toUpperCase();
  }
}

function KeyCap({ children, lit }: { children: ReactNode; lit: boolean }) {
  return (
    <kbd
      className={cn(
        "inline-flex h-5 min-w-5 items-center justify-center rounded-[5px] px-1.5 font-medium font-sans text-[11px]",
        lit
          ? "bg-neutral-950 text-white dark:bg-white dark:text-neutral-950"
          : "bg-white text-neutral-600 shadow-[inset_0_0_0_1px_rgb(0_0_0/0.1),inset_0_-1px_0_rgb(0_0_0/0.08)] dark:bg-white/[0.06] dark:text-neutral-300 dark:shadow-[inset_0_0_0_1px_rgb(255_255_255/0.1),inset_0_-1px_0_rgb(0_0_0/0.4)]"
      )}
    >
      {children}
    </kbd>
  );
}

interface DialogFrameProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  trigger: ReactNode;
  modal: boolean;
  instant: boolean;
  container?: HTMLElement | null;
  className?: string;
  initialFocus?: RefObject<HTMLElement | null>;
  children: ReactNode;
}

function DialogFrame({
  open,
  onOpenChange,
  trigger,
  modal,
  instant,
  container,
  className,
  initialFocus,
  children,
}: DialogFrameProps) {
  const backdropRef = useRef<HTMLDivElement>(null);

  const backdrop = (
    <motion.div
      animate={{ opacity: 1 }}
      className="fixed inset-0 z-50 bg-neutral-950/25 backdrop-blur-[2px] dark:bg-black/60"
      exit={{
        opacity: 0,
        transition: instant ? INSTANT_TRANSITION : EXIT_TRANSITION,
      }}
      initial={{ opacity: 0 }}
      ref={backdropRef}
      transition={instant ? INSTANT_TRANSITION : ENTER_TRANSITION}
    />
  );

  return (
    <MotionConfig reducedMotion="user">
      <DialogPrimitive.Root modal={modal} onOpenChange={onOpenChange} open={open}>
        {trigger ? (
          <DialogPrimitive.Trigger asChild>{trigger}</DialogPrimitive.Trigger>
        ) : null}
        <AnimatePresence>
          {open ? (
            <DialogPrimitive.Portal container={container} forceMount>
              {modal ? (
                <DialogPrimitive.Overlay asChild forceMount>
                  {backdrop}
                </DialogPrimitive.Overlay>
              ) : (
                backdrop
              )}
              <div className="pointer-events-none fixed inset-0 z-50 flex items-end justify-center p-3 sm:items-center sm:p-6">
                <DialogPrimitive.Content
                  asChild
                  forceMount
                  onInteractOutside={(e) => {
                    if (
                      !modal &&
                      !backdropRef.current?.contains(e.target as Node)
                    ) {
                      e.preventDefault();
                    }
                  }}
                  onKeyDown={(e) => {
                    if (!modal && e.key === "Escape") {
                      onOpenChange(false);
                    }
                  }}
                  onOpenAutoFocus={(e) => {
                    if (modal) {
                      e.preventDefault();
                      const fallback =
                        e.currentTarget instanceof HTMLElement
                          ? e.currentTarget
                          : null;
                      (initialFocus?.current ?? fallback)?.focus();
                    }
                  }}
                >
                  <motion.div
                    animate={{ opacity: 1, y: 0, scale: 1 }}
                    className={cn(
                      "pointer-events-auto relative flex max-h-full w-full flex-col overflow-hidden rounded-2xl bg-white outline-none shadow-[0_0_0_1px_rgb(0_0_0/0.08),0_24px_64px_-24px_rgb(0_0_0/0.35)] dark:bg-neutral-900 dark:shadow-[0_0_0_1px_rgb(255_255_255/0.08),0_24px_64px_-24px_rgb(0_0_0/0.8)]",
                      className
                    )}
                    exit={{
                      opacity: 0,
                      y: 8,
                      scale: 0.98,
                      transition: instant ? INSTANT_TRANSITION : EXIT_TRANSITION,
                    }}
                    initial={{ opacity: 0, y: 12, scale: 0.98 }}
                    transition={instant ? INSTANT_TRANSITION : ENTER_TRANSITION}
                  >
                    {children}
                  </motion.div>
                </DialogPrimitive.Content>
              </div>
            </DialogPrimitive.Portal>
          ) : null}
        </AnimatePresence>
      </DialogPrimitive.Root>
    </MotionConfig>
  );
}

export function ShortcutsDialog({
  groups = DEFAULT_SHORTCUT_GROUPS,
  hotkey = "?",
  open: openProp,
  defaultOpen = false,
  onOpenChange,
  trigger,
  modal = true,
  container,
}: ShortcutsDialogProps) {
  const searchId = useId();
  const [innerOpen, setInnerOpen] = useState(defaultOpen);
  const open = openProp ?? innerOpen;
  const [isMac, setIsMac] = useState(false);
  const [query, setQuery] = useState("");
  const [pressedKeys, setPressedKeys] = useState<string[]>([]);
  const [instant, setInstant] = useState(false);
  const [liveCount, setLiveCount] = useState("");
  const contentRef = useRef<HTMLDivElement>(null);

  const setOpen = (next: boolean, openedViaKey = false) => {
    setInstant(openedViaKey);
    setInnerOpen(next);
    onOpenChange?.(next);
    if (!next) {
      setQuery("");
      setPressedKeys([]);
    }
  };

  useEffect(() => {
    setIsMac(APPLE_PLATFORM.test(navigator.userAgent));
  }, []);

  const openRef = useRef(open);
  openRef.current = open;
  const setOpenRef = useRef(setOpen);
  setOpenRef.current = setOpen;

  useEffect(() => {
    if (!hotkey) {
      return;
    }
    const onKeyDown = (e: globalThis.KeyboardEvent) => {
      if (
        e.key !== hotkey ||
        openRef.current ||
        e.metaKey ||
        e.ctrlKey ||
        isEditable(e.target)
      ) {
        return;
      }
      e.preventDefault();
      setOpenRef.current(true, true);
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [hotkey]);

  useEffect(() => {
    if (!open) {
      return;
    }
    const onKeyDown = (e: globalThis.KeyboardEvent) => {
      if (
        (!modal && !contentRef.current?.contains(e.target as Node)) ||
        isEditable(e.target)
      ) {
        return;
      }
      const normalized = normalizeKey(e, isMac);
      if (normalized !== "escape") {
        if (e.metaKey || e.ctrlKey || e.altKey) {
          e.preventDefault();
        }
        setPressedKeys((prev) =>
          prev.includes(normalized) ? prev : [...prev, normalized]
        );
      }
    };
    const onKeyUp = (e: globalThis.KeyboardEvent) => {
      const normalized = normalizeKey(e, isMac);
      setPressedKeys((prev) =>
        normalized === "mod" ? [] : prev.filter((k) => k !== normalized)
      );
    };
    const onBlur = () => setPressedKeys([]);
    window.addEventListener("keydown", onKeyDown);
    window.addEventListener("keyup", onKeyUp);
    window.addEventListener("blur", onBlur);
    return () => {
      window.removeEventListener("keydown", onKeyDown);
      window.removeEventListener("keyup", onKeyUp);
      window.removeEventListener("blur", onBlur);
    };
  }, [open, isMac, modal]);

  const trimmed = query.trim().toLowerCase();
  const filteredGroups = groups
    .map((group) => ({
      ...group,
      shortcuts: group.shortcuts.filter(
        (item) =>
          !trimmed ||
          item.label.toLowerCase().includes(trimmed) ||
          group.name.toLowerCase().includes(trimmed) ||
          item.keys.some((k) => k.toLowerCase().includes(trimmed))
      ),
    }))
    .filter((group) => group.shortcuts.length > 0);

  const matchCount = filteredGroups.reduce(
    (sum, group) => sum + group.shortcuts.length,
    0
  );

  useEffect(() => {
    if (!trimmed) {
      setLiveCount("");
      return;
    }
    const timer = window.setTimeout(
      () => setLiveCount(`共找到 ${matchCount} 项快捷键`),
      500
    );
    return () => window.clearTimeout(timer);
  }, [matchCount, trimmed]);

  return (
    <DialogFrame
      className="max-w-[640px]"
      container={container}
      instant={instant}
      modal={modal}
      onOpenChange={(next) => setOpen(next)}
      open={open}
      trigger={
        trigger === undefined ? (
          <button className={TRIGGER_BUTTON_CLASS} type="button">
            <Keyboard aria-hidden="true" className="size-4" />
            快捷键
            <KeyCap lit={false}>?</KeyCap>
          </button>
        ) : (
          trigger
        )
      }
    >
      <div className="contents" ref={contentRef}>
        <div className="flex flex-col gap-3 border-neutral-950/[0.07] border-b px-5 pt-5 pb-3 dark:border-white/[0.07]">
          <div className="flex items-start justify-between gap-4">
            <div className="flex flex-col gap-0.5">
              <DialogPrimitive.Title className="font-medium text-[15px] text-neutral-950 dark:text-white">
                键盘快捷键速查
              </DialogPrimitive.Title>
              <DialogPrimitive.Description className="text-[12.5px] text-neutral-500 dark:text-neutral-400">
                按下任意按键组合可在下方实时高亮对应操作。
              </DialogPrimitive.Description>
            </div>
            <DialogPrimitive.Close asChild>
              <button
                aria-label="关闭快捷键面板"
                className={CLOSE_BUTTON_CLASS}
                type="button"
              >
                <X aria-hidden="true" className="size-4" />
              </button>
            </DialogPrimitive.Close>
          </div>
          <div className="relative">
            <Search
              aria-hidden="true"
              className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-neutral-400 dark:text-neutral-500"
            />
            <label className="sr-only" htmlFor={`${searchId}-search`}>
              搜索快捷键
            </label>
            <input
              autoComplete="off"
              className="h-10 w-full rounded-lg bg-neutral-950/[0.04] pr-14 pl-8 text-base text-neutral-950 outline-none transition-shadow duration-150 placeholder:text-neutral-400 focus:shadow-[0_0_0_1.5px_rgb(10_10_10)] sm:h-8 sm:text-[13px] dark:bg-white/[0.05] dark:text-white dark:focus:shadow-[0_0_0_1.5px_rgb(255_255_255)] dark:placeholder:text-neutral-500"
              id={`${searchId}-search`}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="搜索操作或按键，例如：精选、连拍、Z"
              type="search"
              value={query}
            />
            <span
              aria-hidden="true"
              className="absolute top-1/2 right-2.5 -translate-y-1/2 text-[11.5px] text-neutral-500 tabular-nums dark:text-neutral-400"
            >
              {matchCount}
            </span>
            <span aria-live="polite" className="sr-only">
              {liveCount}
            </span>
          </div>
        </div>

        <div className="min-h-0 overflow-y-auto px-5 py-3.5 sm:h-[400px]">
          {filteredGroups.length === 0 ? (
            <p className="m-0 flex h-full min-h-[120px] items-center justify-center text-[13px] text-neutral-500 dark:text-neutral-400">
              未找到匹配“{query.trim()}”的快捷键
            </p>
          ) : (
            <div className="grid gap-x-8 gap-y-5 sm:grid-cols-2">
              {filteredGroups.map((group) => (
                <section className="flex flex-col" key={group.name}>
                  <h3 className="m-0 mb-1.5 font-medium text-[12px] text-neutral-500 dark:text-neutral-400">
                    {group.name}
                  </h3>
                  <ul className="m-0 flex list-none flex-col p-0">
                    {group.shortcuts.map((item) => {
                      const isPressed =
                        pressedKeys.length > 0 &&
                        (item.sequence
                          ? pressedKeys.length === 1 &&
                            item.keys.includes(pressedKeys[0])
                          : item.keys.length === pressedKeys.length &&
                            item.keys.every((k) =>
                              pressedKeys.includes(k.toLowerCase())
                            ));
                      const ariaKeys = item.keys.map((k) =>
                        formatKeyAria(k, isMac)
                      );
                      return (
                        <li
                          className={cn(
                            "-mx-2 flex h-8 items-center justify-between gap-3 rounded-md px-2 transition-colors",
                            isPressed &&
                              "bg-neutral-950/[0.05] dark:bg-white/[0.07]"
                          )}
                          key={item.label}
                        >
                          <span className="truncate text-[13px] text-neutral-700 dark:text-neutral-300">
                            {item.label}
                          </span>
                          <span
                            aria-label={ariaKeys.join(
                              item.sequence ? " 到 " : " 加 "
                            )}
                            className="flex shrink-0 items-center gap-1"
                            role="img"
                          >
                            {item.keys.map((key, idx) => (
                              <span
                                className="flex items-center gap-1"
                                key={`${key}-${idx}`}
                              >
                                {item.sequence && idx > 0 ? (
                                  <span className="text-[11px] text-neutral-500 dark:text-neutral-400">
                                    –
                                  </span>
                                ) : null}
                                <KeyCap
                                  lit={pressedKeys.includes(key.toLowerCase())}
                                >
                                  {formatKeyLabel(key, isMac)}
                                </KeyCap>
                              </span>
                            ))}
                          </span>
                        </li>
                      );
                    })}
                  </ul>
                </section>
              ))}
            </div>
          )}
        </div>
      </div>
    </DialogFrame>
  );
}

export default ShortcutsDialog;
