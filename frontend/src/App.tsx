import { ChevronLeft, ChevronRight, Trash2 } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ContactSheet, type ContactSheetItem } from "@/components/bui/contact-sheet";
import { EmptyState } from "@/components/bui/empty-state";
import type { SaveStatusState } from "@/components/bui/save-status";
import {
  DEFAULT_SHORTCUT_GROUPS,
  ShortcutsDialog,
} from "@/components/bui/shortcuts-dialog";
import { type IslandTask, StatusIsland } from "@/components/bui/status-island";
import { UndoButton } from "@/components/bui/undo-button";
import { BurstRail } from "@/components/burst/BurstRail";
import { BurstTimeline } from "@/components/burst/BurstTimeline";
import { ExifInspector } from "@/components/hud/ExifInspector";
import { TitleBar } from "@/components/hud/TitleBar";
import { type FilterMode, TopBar, type ViewMode } from "@/components/hud/TopBar";
import {
  INITIAL_TOUR_FLAGS,
  OnboardingTour,
  TOUR_LESSONS,
  type TourActionFlags,
  WelcomeOnboardingModal,
} from "@/components/onboarding/OnboardingTour";
import { SettlementModal } from "@/components/settlement/SettlementModal";
import { CompareView } from "@/components/viewport/CompareView";
import { PhotoCanvas } from "@/components/viewport/PhotoCanvas";
import { bridge } from "@/lib/bridge";
import { formatTimestampMs, getBundleLabel } from "@/lib/format";
import { imagePool } from "@/lib/imagePool";
import type {
  FolderSummary,
  Mark,
  MutationResult,
  PhotoState,
  PhotoView,
  PhotoWindowResult,
  RecentFolder,
  ScanProgressPayload,
  SettleProgressPayload,
  SettleResult,
} from "@/types/cull";

const EMPTY_STATE: PhotoState = { mark: "", rating: 0 };
const GRID_PAGE_SIZE = 120;

function isEditableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  if (target.isContentEditable) return true;
  return ["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName);
}

export default function App() {
  // Constant O(1) memory state: frontend NEVER holds full million-photo arrays or maps.
  const [summary, setSummary] = useState<FolderSummary | null>(null);
  const [activePhoto, setActivePhoto] = useState<PhotoView | null>(null);
  const [compareViews, setCompareViews] = useState<PhotoView[]>([]);
  const [gridPage, setGridPage] = useState(0);
  const [gridWindow, setGridWindow] = useState<PhotoWindowResult>({
    offset: 0,
    total: 0,
    dataVersion: 0,
    items: [],
  });

  const [recentFolders, setRecentFolders] = useState<RecentFolder[]>([]);
  const [isOpening, setIsOpening] = useState(false);

  const [viewMode, setViewMode] = useState<ViewMode>("single");
  const [filterMode, setFilterMode] = useState<FilterMode>("all");
  const [burstGrouping, setBurstGrouping] = useState(true);
  const [zoomed, setZoomed] = useState(false);
  const [focusPoint, setFocusPoint] = useState({ nx: 0.5, ny: 0.5 });

  const [showLeftRail, setShowLeftRail] = useState(true);
  const [showRightPanel, setShowRightPanel] = useState(true);
  const [shortcutsOpen, setShortcutsOpen] = useState(false);
  const [settleOpen, setSettleOpen] = useState(false);
  const [welcomeOpen, setWelcomeOpen] = useState(() => {
    try {
      return localStorage.getItem("fbm_onboarding_v1") !== "1";
    } catch {
      return false;
    }
  });
  const [tourOpen, setTourOpen] = useState(false);
  const [tourStep, setTourStep] = useState(0);
  const [tourFlags, setTourFlags] = useState<TourActionFlags>(INITIAL_TOUR_FLAGS);

  const [saveStatus, setSaveStatus] = useState<SaveStatusState>("saved");
  const [lastSavedAt, setLastSavedAt] = useState<number | null>(null);
  const [tasks, setTasks] = useState<IslandTask[]>([]);

  const directionRef = useRef<number>(1);
  const clusterTimerRef = useRef<number | undefined>(undefined);
  const savePulseRef = useRef<number | undefined>(undefined);
  const notifyRafRef = useRef<number>(0);

  const sessionGen = summary?.sessionGen ?? 1;
  const dataVersion = summary?.dataVersion ?? 0;

  const upsertTask = useCallback((task: IslandTask) => {
    setTasks((prev) => {
      const idx = prev.findIndex((t) => t.id === task.id);
      if (idx === -1) return [...prev, task];
      const next = [...prev];
      next[idx] = task;
      return next;
    });
  }, []);

  const dismissTask = useCallback((id: string) => {
    setTasks((prev) => prev.filter((t) => t.id !== id));
  }, []);

  const pulseSaved = useCallback(() => {
    setSaveStatus("saving");
    window.clearTimeout(savePulseRef.current);
    savePulseRef.current = window.setTimeout(() => {
      setSaveStatus("saved");
      setLastSavedAt(Date.now());
    }, 240);
  }, []);

  const applySummary = useCallback((sum: FolderSummary, resetView = false) => {
    setSummary(sum);
    setActivePhoto(sum.activePhoto ?? null);
    if (resetView) {
      setZoomed(false);
      setFilterMode("all");
      setViewMode("single");
      setGridPage(0);
    }
  }, []);

  // Load recent folders on mount
  useEffect(() => {
    bridge
      .getRecentFolders()
      .then((list) => setRecentFolders(list ?? []))
      .catch(() => {});
  }, []);

  // Trigger GPU ImageBitmap pre-decoding + rAF-coalesced backend prefetch when active photo changes.
  useEffect(() => {
    if (!summary || !activePhoto) return;
    const neighbors = activePhoto.neighborIds;
    if (neighbors && neighbors.length > 0) {
      const localIdx = neighbors.indexOf(activePhoto.photo.id);
      imagePool.preloadWindow(
        neighbors,
        localIdx >= 0 ? localIdx : 0,
        directionRef.current,
        summary.sessionGen
      );
    }

    const idx = activePhoto.index;
    const dir = directionRef.current;
    if (notifyRafRef.current) {
      window.cancelAnimationFrame(notifyRafRef.current);
    }
    notifyRafRef.current = window.requestAnimationFrame(() => {
      notifyRafRef.current = 0;
      void bridge.notifyActivePhoto(idx, dir);
    });
  }, [activePhoto?.photo.id, activePhoto?.index, activePhoto?.neighborIds, summary?.sessionGen]);

  // Fetch compare views only while in compare mode.
  useEffect(() => {
    if (!summary || viewMode !== "compare" || !activePhoto) return;
    let cancelled = false;
    bridge
      .getCompareViews(activePhoto.photo.id, filterMode)
      .then((views) => {
        if (!cancelled) setCompareViews(views ?? []);
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [activePhoto?.photo.id, dataVersion, filterMode, summary?.sessionGen, viewMode]);

  // Fetch current 120-photo contact sheet page only while in grid mode.
  useEffect(() => {
    if (!summary || viewMode !== "grid") return;
    let cancelled = false;
    bridge
      .getPhotoWindow(filterMode, "", gridPage * GRID_PAGE_SIZE, GRID_PAGE_SIZE)
      .then((res) => {
        if (!cancelled) setGridWindow(res);
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [dataVersion, filterMode, gridPage, summary?.sessionGen, viewMode]);

  const openDirectory = useCallback(
    async (dir: string) => {
      if (!dir) return;
      setIsOpening(true);
      imagePool.clear();
      try {
        const sum = await bridge.openFolder(dir);
        applySummary(sum, true);
        setLastSavedAt(Date.now());
        setSaveStatus("saved");

        if (!sum.metaComplete && sum.totalCount > 0) {
          upsertTask({
            id: `scan-${sum.sessionGen}`,
            label: "正在解析 EXIF 与连拍栈",
            detail: `0 / ${sum.totalCount.toLocaleString()}`,
            status: "running",
            progress: 0,
          });
        } else if (sum.totalCount > 0) {
          upsertTask({
            id: `scan-${sum.sessionGen}`,
            label: `已打开 ${sum.totalCount.toLocaleString()} 组照片`,
            status: "done",
          });
        }

        const list = await bridge.getRecentFolders();
        setRecentFolders(list ?? []);
      } catch (err) {
        upsertTask({
          id: `open-err-${Date.now()}`,
          label: "打开目录失败",
          detail: String(err),
          status: "error",
        });
      } finally {
        setIsOpening(false);
      }
    },
    [applySummary, upsertTask]
  );

  const handleOpenFolderDialog = useCallback(async () => {
    try {
      const dir = await bridge.openFolderDialog();
      if (dir) {
        await openDirectory(dir);
      }
    } catch (err) {
      upsertTask({
        id: `dialog-err-${Date.now()}`,
        label: "无法打开目录选择器",
        detail: String(err),
        status: "error",
      });
    }
  }, [openDirectory, upsertTask]);

  const startSandboxTutorial = useCallback(async () => {
    setWelcomeOpen(false);
    try {
      localStorage.setItem("fbm_onboarding_v1", "1");
    } catch {}
    setIsOpening(true);
    imagePool.clear();
    try {
      const sum = await bridge.openTutorialSample();
      applySummary(sum, true);
      setBurstGrouping(true);
      setShowLeftRail(true);
      setShowRightPanel(true);
      setLastSavedAt(Date.now());
      setSaveStatus("saved");
      setTourFlags(INITIAL_TOUR_FLAGS);
      setTourStep(0);
      setTourOpen(true);
    } catch (err) {
      upsertTask({
        id: `tut-err-${Date.now()}`,
        label: "载入模拟教程失败",
        detail: String(err),
        status: "error",
      });
    } finally {
      setIsOpening(false);
    }
  }, [applySummary, upsertTask]);

  const startCurrentFolderTutorial = useCallback(() => {
    setWelcomeOpen(false);
    setViewMode("single");
    setFilterMode("all");
    setZoomed(false);
    setShowLeftRail(true);
    setShowRightPanel(true);
    setTourFlags(INITIAL_TOUR_FLAGS);
    setTourStep(0);
    setTourOpen(true);
  }, []);

  const skipWelcome = useCallback(() => {
    setWelcomeOpen(false);
    try {
      localStorage.setItem("fbm_onboarding_v1", "1");
    } catch {}
  }, []);

  const handleOpenSettle = useCallback(() => {
    setSettleOpen(true);
    setTourFlags((f) => (f.openedSettle ? f : { ...f, openedSettle: true }));
  }, []);

  const handleViewModeChange = useCallback((mode: ViewMode) => {
    setViewMode(mode);
    if (mode === "compare" || mode === "grid") {
      setTourFlags((f) => (f.switchedView ? f : { ...f, switchedView: true }));
    }
  }, []);

  // Subscribe to lightweight Wails events
  useEffect(() => {
    const offDrop = bridge.onEvent<string[]>("files:dropped", (paths) => {
      if (Array.isArray(paths) && paths.length > 0) {
        void openDirectory(paths[0]);
      }
    });

    const offProgress = bridge.onEvent<ScanProgressPayload>("scan:progress", (p) => {
      if (!p) return;
      upsertTask({
        id: `scan-${p.sessionGen}`,
        label: "正在解析 EXIF 与连拍栈",
        detail: `${p.done.toLocaleString()} / ${p.total.toLocaleString()}`,
        status: "running",
        progress: p.total > 0 ? p.done / p.total : 0,
      });
    });

    const offComplete = bridge.onEvent<FolderSummary>("scan:complete", (completed) => {
      if (!completed) return;
      setSummary((prev) => {
        if (prev && prev.sessionGen !== completed.sessionGen) return prev;
        return completed;
      });
      if (completed.activePhoto) {
        setActivePhoto(completed.activePhoto);
      }
      upsertTask({
        id: `scan-${completed.sessionGen}`,
        label: `连拍分组就绪 · ${completed.burstCount.toLocaleString()} 组`,
        detail: `${completed.totalCount.toLocaleString()} 张`,
        status: "done",
      });
    });

    const offSettle = bridge.onEvent<SettleProgressPayload>("settle:progress", (p) => {
      if (!p) return;
      upsertTask({
        id: "settle-op",
        label: "正在处理照片",
        detail: `${p.done.toLocaleString()} / ${p.total.toLocaleString()}`,
        status: "running",
        progress: p.total > 0 ? p.done / p.total : 0,
      });
    });

    return () => {
      offDrop();
      offProgress();
      offComplete();
      offSettle();
    };
  }, [openDirectory, upsertTask]);

  const applyMutation = useCallback(
    (res: MutationResult, refreshActive = false) => {
      setSummary((prev) =>
        prev
          ? {
              ...prev,
              pickedCount: res.pickedCount,
              rejectedCount: res.rejectedCount,
              dataVersion: res.dataVersion,
              canUndo: res.canUndo,
              canRedo: res.canRedo,
            }
          : prev
      );
      if (res.nextPhoto) {
        setActivePhoto(res.nextPhoto);
      } else if (refreshActive && activePhoto) {
        void bridge
          .getPhotoView(activePhoto.photo.id, filterMode)
          .then((v) => setActivePhoto(v))
          .catch(() => {});
      }
      pulseSaved();
    },
    [activePhoto, filterMode, pulseSaved]
  );

  const handleSelectPhotoId = useCallback(
    async (photoId: string) => {
      if (!photoId) return;
      try {
        const view = await bridge.getPhotoView(photoId, filterMode);
        setActivePhoto(view);
      } catch {}
    },
    [filterMode]
  );

  const handleSelectBurstIndex = useCallback(
    async (burstIndex: number) => {
      try {
        const view = await bridge.stepBurst(burstIndex, 0, filterMode);
        setActivePhoto(view);
      } catch {}
    },
    [filterMode]
  );

  const handleStepPhoto = useCallback(
    async (delta: number) => {
      if (!summary || !activePhoto) return;
      directionRef.current = delta >= 0 ? 1 : -1;
      try {
        const view = await bridge.stepPhoto(activePhoto.photo.id, delta, filterMode);
        setActivePhoto(view);
        setTourFlags((f) => {
          if (f.steppedFrame && (!zoomed || f.zoomStepped)) return f;
          return {
            ...f,
            steppedFrame: true,
            zoomStepped: f.zoomStepped || zoomed,
          };
        });
      } catch {}
    },
    [activePhoto, filterMode, summary, zoomed]
  );

  const handleStepBurst = useCallback(
    async (delta: number) => {
      if (!summary || !activePhoto) return;
      directionRef.current = delta >= 0 ? 1 : -1;
      try {
        const view = await bridge.stepBurst(activePhoto.burstIndex, delta, filterMode);
        setActivePhoto(view);
      } catch {}
    },
    [activePhoto, filterMode, summary]
  );

  const handleJumpEdge = useCallback(
    async (end: boolean) => {
      try {
        const view = await bridge.jumpToEdge(end, filterMode);
        setActivePhoto(view);
      } catch {}
    },
    [filterMode]
  );

  const handleFilterChange = useCallback(
    (nextFilter: FilterMode) => {
      setFilterMode(nextFilter);
      setGridPage(0);
      if (summary) {
        void bridge
          .jumpToEdge(false, nextFilter)
          .then((v) => setActivePhoto(v))
          .catch(() => setActivePhoto(null));
      }
    },
    [summary]
  );

  const handleSetMark = useCallback(
    async (photoId: string, mark: Mark) => {
      // Optimistic 0ms UI update on active photo & summary counts
      if (activePhoto && activePhoto.photo.id === photoId) {
        const prevMark = activePhoto.state.mark;
        if (prevMark !== mark) {
          setActivePhoto((cur) =>
            cur && cur.photo.id === photoId
              ? {
                  ...cur,
                  state: { ...cur.state, mark },
                  burstPicksCount:
                    cur.burstPicksCount +
                    (mark === "pick" ? 1 : 0) -
                    (prevMark === "pick" ? 1 : 0),
                }
              : cur
          );
          setSummary((prev) =>
            prev
              ? {
                  ...prev,
                  pickedCount:
                    prev.pickedCount +
                    (mark === "pick" ? 1 : 0) -
                    (prevMark === "pick" ? 1 : 0),
                  rejectedCount:
                    prev.rejectedCount +
                    (mark === "reject" ? 1 : 0) -
                    (prevMark === "reject" ? 1 : 0),
                  canUndo: true,
                }
              : prev
          );
        }
      }
      if (mark === "pick") {
        setTourFlags((f) => (f.markedPick ? f : { ...f, markedPick: true }));
      } else if (mark === "reject") {
        setTourFlags((f) => (f.markedReject ? f : { ...f, markedReject: true }));
      }

      const res = await bridge.setMark(photoId, mark);
      applyMutation(res, false);
    },
    [activePhoto, applyMutation]
  );

  const handleSetRating = useCallback(
    async (photoId: string, rating: number) => {
      if (activePhoto && activePhoto.photo.id === photoId) {
        setActivePhoto((cur) =>
          cur && cur.photo.id === photoId
            ? { ...cur, state: { ...cur.state, rating } }
            : cur
        );
      }
      const res = await bridge.setRating(photoId, rating);
      applyMutation(res, false);
    },
    [activePhoto, applyMutation]
  );

  const handleUndo = useCallback(async () => {
    const res = await bridge.undo();
    applyMutation(res, true);
  }, [applyMutation]);

  const handleRedo = useCallback(async () => {
    const res = await bridge.redo();
    applyMutation(res, true);
  }, [applyMutation]);

  const handleKeepPicksRejectRest = useCallback(
    async (burstId: string) => {
      const res = await bridge.keepPicksRejectRest(burstId);
      applyMutation(res, false);
      if (res.message) {
        upsertTask({
          id: `msg-${Date.now()}`,
          label: res.message,
          status: "error",
        });
        return;
      }
      setTourFlags((f) => (f.burstCleared ? f : { ...f, burstCleared: true }));
      upsertTask({
        id: `batch-${Date.now()}`,
        label: `留精弃废 · 淘汰其余 ${res.affectedCount} 张`,
        status: "done",
        action: { label: "撤销", onClick: () => void handleUndo() },
      });
    },
    [applyMutation, handleUndo, upsertTask]
  );

  const handleRejectBurst = useCallback(
    async (burstId: string) => {
      const res = await bridge.rejectBurst(burstId);
      applyMutation(res, false);
      setTourFlags((f) => (f.burstCleared ? f : { ...f, burstCleared: true }));
      upsertTask({
        id: `batch-${Date.now()}`,
        label: `已整组淘汰 ${res.affectedCount} 张`,
        status: "done",
        action: { label: "撤销", onClick: () => void handleUndo() },
      });
    },
    [applyMutation, handleUndo, upsertTask]
  );

  const handleBurstThresholdChange = useCallback(
    (ms: number) => {
      setSummary((prev) => (prev ? { ...prev, burstThresholdMs: ms } : prev));
      window.clearTimeout(clusterTimerRef.current);
      clusterTimerRef.current = window.setTimeout(async () => {
        const nextSum = await bridge.reclusterBursts(ms);
        applySummary(nextSum, false);
        pulseSaved();
      }, 90);
    },
    [applySummary, pulseSaved]
  );

  const handleToggleZoom = useCallback((nx?: number, ny?: number) => {
    setZoomed((prev) => {
      const next = !prev;
      if (next && nx !== undefined && ny !== undefined) {
        setFocusPoint({ nx, ny });
      }
      if (next) {
        setTourFlags((f) => (f.zoomed ? f : { ...f, zoomed: true }));
      }
      return next;
    });
  }, []);

  const handleFocusPointChange = useCallback((nx: number, ny: number) => {
    setFocusPoint({ nx, ny });
  }, []);
  const handleOpenCompare = useCallback(() => handleViewModeChange("compare"), [handleViewModeChange]);
  const handleOpenContactSheet = useCallback(() => handleViewModeChange("grid"), [handleViewModeChange]);
  const handleToggleLeftRail = useCallback(() => setShowLeftRail((v) => !v), []);
  const handleToggleRightPanel = useCallback(() => setShowRightPanel((v) => !v), []);
  const handleToggleBurstGrouping = useCallback(() => setBurstGrouping((v) => !v), []);
  const handleOpenShortcuts = useCallback(() => setShortcutsOpen(true), []);

  // Global left-hand spatial keyboard engine (WASD / QER / ZXCV)
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (isEditableTarget(e.target)) return;

      const key = e.key.toLowerCase();
      const mod = e.ctrlKey || e.metaKey;

      if (key === "escape") {
        if (shortcutsOpen) {
          setShortcutsOpen(false);
          return;
        }
        if (settleOpen) {
          setSettleOpen(false);
          return;
        }
        if (zoomed) {
          setZoomed(false);
          return;
        }
        if (viewMode !== "single") {
          setViewMode("single");
          return;
        }
      }

      if (settleOpen || shortcutsOpen) return;

      if (mod && key === "z") {
        e.preventDefault();
        if (e.shiftKey) void handleRedo();
        else void handleUndo();
        return;
      }
      if (mod && key === "y") {
        e.preventDefault();
        void handleRedo();
        return;
      }
      if (mod && (key === "s" || key === "e")) {
        e.preventDefault();
        if (summary) handleOpenSettle();
        return;
      }

      if (!summary) return;

      if (e.key === "?" || (e.shiftKey && key === "/")) {
        e.preventDefault();
        setShortcutsOpen((v) => !v);
        return;
      }

      if (viewMode === "grid") {
        if (key === "c" || key === "x" || key === "v") {
          e.preventDefault();
          if (key === "c") handleViewModeChange("single");
          if (key === "x") handleViewModeChange("compare");
          if (key === "v") setBurstGrouping((v) => !v);
        }
        return;
      }

      switch (e.key) {
        case "ArrowRight":
        case "d":
        case "D":
          e.preventDefault();
          void handleStepPhoto(1);
          break;
        case "ArrowLeft":
        case "a":
        case "A":
          e.preventDefault();
          void handleStepPhoto(-1);
          break;
        case "ArrowDown":
        case "s":
        case "S":
          e.preventDefault();
          void handleStepBurst(1);
          break;
        case "ArrowUp":
        case "w":
        case "W":
          e.preventDefault();
          void handleStepBurst(-1);
          break;
        case "Home":
          e.preventDefault();
          void handleJumpEdge(false);
          break;
        case "End":
          e.preventDefault();
          void handleJumpEdge(true);
          break;
        case "e":
        case "E":
          if (!activePhoto) break;
          e.preventDefault();
          if (e.shiftKey && activePhoto.burstId) {
            void bridge
              .pickBurst(activePhoto.burstId)
              .then((res) => applyMutation(res, true));
          } else {
            const cur = activePhoto.state.mark;
            void handleSetMark(activePhoto.photo.id, cur === "pick" ? "" : "pick");
          }
          break;
        case "q":
        case "Q":
          if (!activePhoto) break;
          e.preventDefault();
          if (e.shiftKey && activePhoto.burstId) {
            void handleRejectBurst(activePhoto.burstId);
          } else {
            const cur = activePhoto.state.mark;
            void handleSetMark(activePhoto.photo.id, cur === "reject" ? "" : "reject");
          }
          break;
        case "r":
        case "R":
          if (!activePhoto) break;
          e.preventDefault();
          void handleSetMark(activePhoto.photo.id, "");
          break;
        case " ":
          if (!activePhoto?.burstId) break;
          e.preventDefault();
          void handleKeepPicksRejectRest(activePhoto.burstId);
          break;
        case "z":
        case "Z":
          if (viewMode === "single") {
            e.preventDefault();
            handleToggleZoom();
          }
          break;
        case "f":
        case "F":
          e.preventDefault();
          if (zoomed) {
            setZoomed(false);
          } else {
            handleFilterChange(filterMode === "pick" ? "all" : "pick");
          }
          break;
        case "x":
        case "X":
          e.preventDefault();
          handleViewModeChange(viewMode === "compare" ? "single" : "compare");
          break;
        case "c":
        case "C":
          e.preventDefault();
          handleViewModeChange("grid");
          break;
        case "v":
        case "V":
          e.preventDefault();
          setBurstGrouping((v) => !v);
          break;
        case "Tab":
          e.preventDefault();
          setShowLeftRail((v) => !v);
          setShowRightPanel((v) => !v);
          break;
        case "0":
        case "1":
        case "2":
        case "3":
        case "4":
        case "5":
          if (!activePhoto) break;
          e.preventDefault();
          void handleSetRating(activePhoto.photo.id, Number(e.key));
          break;
      }
    };

    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [
    activePhoto,
    applyMutation,
    filterMode,
    handleFilterChange,
    handleJumpEdge,
    handleKeepPicksRejectRest,
    handleOpenSettle,
    handleRedo,
    handleRejectBurst,
    handleSetMark,
    handleSetRating,
    handleStepBurst,
    handleStepPhoto,
    handleToggleZoom,
    handleUndo,
    handleViewModeChange,
    settleOpen,
    shortcutsOpen,
    summary,
    viewMode,
    zoomed,
  ]);

  const comparePhotos = useMemo(() => compareViews.map((v) => v.photo), [compareViews]);
  const compareStates = useMemo(() => {
    const map: Record<string, PhotoState> = {};
    for (const v of compareViews) {
      map[v.photo.id] = v.state;
    }
    return map;
  }, [compareViews]);

  const contactItems: ContactSheetItem[] = useMemo(() => {
    if (viewMode !== "grid") return [];
    return gridWindow.items.map((v) => ({
      id: v.photo.id,
      src: imagePool.getUrl(v.photo.id, sessionGen, "thumb"),
      label: v.photo.baseName,
      sublabel: `${getBundleLabel(v.photo)} · ${formatTimestampMs(v.photo.meta.timestampMs || v.photo.modTimeMs)}`,
      mark: v.state.mark,
      rating: v.state.rating,
      burstBadge: v.burstCount > 1 ? `×${v.burstCount}` : undefined,
      isActive: v.photo.id === activePhoto?.photo.id,
    }));
  }, [activePhoto?.photo.id, gridWindow.items, sessionGen, viewMode]);

  const totalGridPages = Math.max(1, Math.ceil(gridWindow.total / GRID_PAGE_SIZE));

  return (
    <div className="relative flex h-screen w-screen flex-col overflow-hidden bg-black text-neutral-100">
      <TitleBar
        hasFolder={Boolean(summary)}
        folderPath={summary?.folderPath ?? ""}
        isTutorialSample={summary?.isTutorialSample}
        saveStatus={saveStatus}
        lastSavedAt={lastSavedAt}
        totalCount={summary?.totalCount ?? 0}
        pickedCount={summary?.pickedCount ?? 0}
        rejectedCount={summary?.rejectedCount ?? 0}
        onOpenFolder={handleOpenFolderDialog}
        onOpenShortcuts={handleOpenShortcuts}
        onStartTutorial={startCurrentFolderTutorial}
        onStartSandboxTutorial={() => void startSandboxTutorial()}
      />

      <div className="pointer-events-none fixed bottom-32 left-1/2 z-40 -translate-x-1/2">
        <div className="pointer-events-auto">
          <StatusIsland tasks={tasks} onDismiss={dismissTask} dismissAfter={3200} />
        </div>
      </div>

      {!summary ? (
        <div className="flex min-h-0 flex-1 items-center justify-center bg-black p-6">
          <EmptyState
            recentFolders={recentFolders}
            isOpening={isOpening}
            onPickFolder={handleOpenFolderDialog}
            onOpenRecent={(path) => void openDirectory(path)}
            onDropPath={(path) => void openDirectory(path)}
            onStartTutorial={() => void startSandboxTutorial()}
            className="w-full max-w-xl"
          />
        </div>
      ) : (
        <>
          <TopBar
            totalCount={summary.totalCount}
            pickedCount={summary.pickedCount}
            rejectedCount={summary.rejectedCount}
            burstCount={summary.burstCount}
            viewMode={viewMode}
            filterMode={filterMode}
            burstGrouping={burstGrouping}
            burstThresholdMs={summary.burstThresholdMs}
            canUndo={summary.canUndo}
            canRedo={summary.canRedo}
            onViewModeChange={handleViewModeChange}
            onFilterModeChange={handleFilterChange}
            onToggleBurstGrouping={handleToggleBurstGrouping}
            onBurstThresholdChange={handleBurstThresholdChange}
            onUndo={() => void handleUndo()}
            onRedo={() => void handleRedo()}
            onOpenSettle={handleOpenSettle}
          />

          <div className="flex min-h-0 flex-1 overflow-hidden">
            {showLeftRail && viewMode !== "grid" && (
              <BurstRail
                totalBursts={summary.burstCount}
                activeBurstIndex={activePhoto?.burstIndex ?? 0}
                sessionGen={sessionGen}
                dataVersion={dataVersion}
                onSelectBurstIndex={(bi) => void handleSelectBurstIndex(bi)}
              />
            )}

            <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
              <div className="relative min-h-0 flex-1 overflow-hidden">
                {viewMode === "single" && (
                  <PhotoCanvas
                    photo={activePhoto?.photo}
                    state={activePhoto?.state ?? EMPTY_STATE}
                    sessionGen={sessionGen}
                    zoomed={zoomed}
                    focusPoint={focusPoint}
                    showLeftRail={showLeftRail}
                    showRightPanel={showRightPanel}
                    onToggleZoom={handleToggleZoom}
                    onFocusPointChange={handleFocusPointChange}
                    onOpenCompare={handleOpenCompare}
                    onOpenContactSheet={handleOpenContactSheet}
                    onToggleLeftRail={handleToggleLeftRail}
                    onToggleRightPanel={handleToggleRightPanel}
                    onStepPhoto={(d) => void handleStepPhoto(d)}
                    onSetMark={(pid, m) => void handleSetMark(pid, m)}
                  />
                )}

                {viewMode === "compare" && (
                  <CompareView
                    photos={comparePhotos}
                    states={compareStates}
                    sessionGen={sessionGen}
                    activePhotoId={activePhoto?.photo.id ?? ""}
                    onSelectPhoto={(pid) => void handleSelectPhotoId(pid)}
                    onSetMark={(pid, m) => void handleSetMark(pid, m)}
                    onExitCompare={() => setViewMode("single")}
                  />
                )}

                {viewMode === "grid" && (
                  <div className="relative h-full w-full overflow-y-auto bg-[#080808] p-4">
                    <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
                      <div className="text-xs text-neutral-400">
                        接触印相网格 · 第 {gridPage + 1} / {totalGridPages} 页（共 {gridWindow.total.toLocaleString()} 张） · WASD/方向键移动 · E 入选 · Q 淘汰 · Enter 进大图
                      </div>
                      <div className="flex items-center gap-2">
                        {totalGridPages > 1 && (
                          <div className="flex items-center gap-1 rounded-lg border border-white/[0.12] bg-white/[0.04] px-1 py-0.5 text-xs">
                            <button
                              type="button"
                              disabled={gridPage === 0}
                              onClick={() => setGridPage((p) => Math.max(0, p - 1))}
                              className="rounded p-1 text-neutral-300 hover:bg-white/[0.08] disabled:opacity-30"
                            >
                              <ChevronLeft className="size-3.5" />
                            </button>
                            <span className="home-mono px-1.5 text-[11px] text-neutral-200">
                              {gridPage + 1}/{totalGridPages}
                            </span>
                            <button
                              type="button"
                              disabled={gridPage + 1 >= totalGridPages}
                              onClick={() => setGridPage((p) => Math.min(totalGridPages - 1, p + 1))}
                              className="rounded p-1 text-neutral-300 hover:bg-white/[0.08] disabled:opacity-30"
                            >
                              <ChevronRight className="size-3.5" />
                            </button>
                          </div>
                        )}
                        <UndoButton
                          label="清空全部标记"
                          doneLabel="已清空"
                          undoLabel="撤销清空"
                          icon={Trash2}
                          duration={4500}
                          onAction={() => {
                            void (async () => {
                              const res = await bridge.clearAllMarks();
                              applyMutation(res, true);
                            })();
                          }}
                          onUndo={() => void handleUndo()}
                          className="h-8 text-xs"
                        />
                      </div>
                    </div>
                    <ContactSheet
                      items={contactItems}
                      perStrip={6}
                      firstFrame={gridPage * GRID_PAGE_SIZE + 1}
                      title={summary.folderPath.split(/[\\/]/).filter(Boolean).pop() ?? "CONTACT"}
                      subtitle={`本页 ${contactItems.length} 张 · 入选 ${summary.pickedCount.toLocaleString()}`}
                      onSelect={(id) => void handleSelectPhotoId(id)}
                      onMark={(id, mark) => void handleSetMark(id, mark)}
                      onOpenPhoto={(id) => {
                        void handleSelectPhotoId(id);
                        setViewMode("single");
                      }}
                      onClearMarks={() => {
                        void (async () => {
                          const res = await bridge.clearAllMarks();
                          applyMutation(res, true);
                        })();
                      }}
                      onExport={handleOpenSettle}
                    />
                  </div>
                )}
              </div>

              {viewMode !== "grid" && (
                <BurstTimeline
                  totalCount={
                    burstGrouping && filterMode === "all" && activePhoto
                      ? activePhoto.burstCount
                      : activePhoto?.filteredTotal ?? summary.totalCount
                  }
                  activePhotoId={activePhoto?.photo.id ?? ""}
                  activeIndex={
                    burstGrouping && filterMode === "all"
                      ? activePhoto?.index ?? 0
                      : activePhoto?.filteredIndex ?? 0
                  }
                  activeBurstId={activePhoto?.burstId ?? ""}
                  activeBurstIndex={activePhoto?.burstIndex ?? 0}
                  activeBurstDurationMs={activePhoto?.burstDurationMs ?? 0}
                  burstMode={burstGrouping && filterMode === "all"}
                  filterMode={filterMode}
                  sessionGen={sessionGen}
                  dataVersion={dataVersion}
                  onSelectPhotoId={(id) => void handleSelectPhotoId(id)}
                  onStepPhoto={(d) => void handleStepPhoto(d)}
                />
              )}
            </div>

            {showRightPanel && viewMode !== "grid" && (
              <ExifInspector
                photo={activePhoto?.photo}
                state={activePhoto?.state ?? EMPTY_STATE}
                burstId={activePhoto?.burstId ?? ""}
                burstCount={activePhoto?.burstCount ?? 0}
                burstPicksCount={activePhoto?.burstPicksCount ?? 0}
                onSetMark={(pid, m) => void handleSetMark(pid, m)}
                onSetRating={(pid, r) => void handleSetRating(pid, r)}
                onKeepPicksRejectRest={(bid) => void handleKeepPicksRejectRest(bid)}
                onRejectBurst={(bid) => void handleRejectBurst(bid)}
              />
            )}
          </div>
        </>
      )}

      <WelcomeOnboardingModal
        open={welcomeOpen}
        onStartTutorial={() => void startSandboxTutorial()}
        onSkip={skipWelcome}
      />

      {summary && (
        <OnboardingTour
          open={tourOpen}
          stepIndex={tourStep}
          flags={tourFlags}
          isTutorialSample={summary.isTutorialSample}
          onStepChange={(idx) => {
            const clamped = Math.max(0, Math.min(TOUR_LESSONS.length - 1, idx));
            if (clamped === 0) {
              setShowLeftRail(true);
              setViewMode("single");
            } else if (clamped === 3) {
              setViewMode("single");
            }
            setTourStep(clamped);
          }}
          onSkipStep={() => {
            if (tourStep + 1 < TOUR_LESSONS.length) {
              setTourStep((s) => s + 1);
            } else {
              setTourOpen(false);
            }
          }}
          onExit={() => setTourOpen(false)}
          onRestart={() => {
            if (summary.isTutorialSample) {
              void startSandboxTutorial();
            } else {
              startCurrentFolderTutorial();
            }
          }}
          onOpenRealFolder={() => {
            setTourOpen(false);
            void handleOpenFolderDialog();
          }}
        />
      )}

      <ShortcutsDialog
        groups={DEFAULT_SHORTCUT_GROUPS}
        hotkey={null}
        open={shortcutsOpen}
        onOpenChange={setShortcutsOpen}
        trigger={null}
      />

      {summary && (
        <SettlementModal
          open={settleOpen}
          onOpenChange={setSettleOpen}
          folderPath={summary.folderPath}
          onSettled={(res: SettleResult) => {
            upsertTask({
              id: "settle-op",
              label: `导出完成 · 写入 ${res.filesWritten} 个文件`,
              detail: res.outputDir,
              status: "done",
              action: {
                label: "打开目录",
                onClick: () => void bridge.revealInFileManager(res.outputDir),
              },
            });
          }}
        />
      )}
    </div>
  );
}
