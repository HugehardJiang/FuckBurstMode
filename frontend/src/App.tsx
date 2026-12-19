import { Trash2 } from "lucide-react";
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
  BurstGroup,
  FolderSnapshot,
  LogicalPhoto,
  Mark,
  MutationResult,
  PhotoState,
  RecentFolder,
  ScanProgressPayload,
  SettleProgressPayload,
  SettleResult,
} from "@/types/cull";

const EMPTY_STATE: PhotoState = { mark: "", rating: 0 };

function isEditableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  if (target.isContentEditable) return true;
  return ["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName);
}

export default function App() {
  const [snapshot, setSnapshot] = useState<FolderSnapshot | null>(null);
  const [recentFolders, setRecentFolders] = useState<RecentFolder[]>([]);
  const [isOpening, setIsOpening] = useState(false);

  const [activePhotoId, setActivePhotoId] = useState("");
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

  const startSandboxTutorial = useCallback(async () => {
    setWelcomeOpen(false);
    try {
      localStorage.setItem("fbm_onboarding_v1", "1");
    } catch {}
    setIsOpening(true);
    imagePool.clear();
    try {
      const snap = await bridge.openTutorialSample();
      setSnapshot(snap);
      setZoomed(false);
      setFilterMode("all");
      setViewMode("single");
      setBurstGrouping(true);
      setShowLeftRail(true);
      setShowRightPanel(true);
      setLastSavedAt(Date.now());
      setSaveStatus("saved");
      setActivePhotoId(snap.photos[0]?.id ?? "");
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
  }, [upsertTask]);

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

  // Load recent folders on mount
  useEffect(() => {
    bridge
      .getRecentFolders()
      .then((list) => setRecentFolders(list ?? []))
      .catch(() => {});
  }, []);

  const openDirectory = useCallback(
    async (dir: string) => {
      if (!dir) return;
      setIsOpening(true);
      imagePool.clear();
      try {
        const snap = await bridge.openFolder(dir);
        setSnapshot(snap);
        setZoomed(false);
        setFilterMode("all");
        setViewMode("single");
        setLastSavedAt(Date.now());
        setSaveStatus("saved");

        const initialId =
          snap.lastPhotoId && snap.photos.some((p) => p.id === snap.lastPhotoId)
            ? snap.lastPhotoId
            : snap.photos[0]?.id ?? "";
        setActivePhotoId(initialId);

        if (!snap.metaComplete && snap.photos.length > 0) {
          upsertTask({
            id: `scan-${snap.sessionGen}`,
            label: "正在解析 EXIF 与连拍栈",
            detail: `0 / ${snap.photos.length}`,
            status: "running",
            progress: 0,
          });
        } else if (snap.photos.length > 0) {
          upsertTask({
            id: `scan-${snap.sessionGen}`,
            label: `已打开 ${snap.photos.length} 组照片`,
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
    [upsertTask]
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

  // Subscribe to Wails backend events (scan progress, completion, file drops, settle progress)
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
        detail: `${p.done} / ${p.total}`,
        status: "running",
        progress: p.total > 0 ? p.done / p.total : 0,
      });
    });

    const offComplete = bridge.onEvent<FolderSnapshot>("scan:complete", (completed) => {
      if (!completed) return;
      setSnapshot((prev) => {
        if (prev && prev.sessionGen !== completed.sessionGen) {
          return prev;
        }
        return completed;
      });
      setActivePhotoId((prevId) => {
        if (prevId && completed.photos.some((p) => p.id === prevId)) {
          return prevId;
        }
        return completed.photos[0]?.id ?? "";
      });
      upsertTask({
        id: `scan-${completed.sessionGen}`,
        label: `连拍分组就绪 · ${completed.bursts.length} 组`,
        detail: `${completed.photos.length} 张`,
        status: "done",
      });
    });

    const offSettle = bridge.onEvent<SettleProgressPayload>("settle:progress", (p) => {
      if (!p) return;
      upsertTask({
        id: "settle-op",
        label: "正在安全结算文件",
        detail: `${p.done} / ${p.total}`,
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

  // Derived indexes & maps
  const photos = snapshot?.photos ?? [];
  const bursts = snapshot?.bursts ?? [];
  const states = snapshot?.states ?? {};
  const sessionGen = snapshot?.sessionGen ?? 1;

  const photosById = useMemo(() => {
    const map = new Map<string, LogicalPhoto>();
    for (const p of photos) {
      map.set(p.id, p);
    }
    return map;
  }, [photos]);

  const burstByPhotoId = useMemo(() => {
    const map = new Map<string, BurstGroup>();
    for (const b of bursts) {
      for (const pid of b.photoIds) {
        map.set(pid, b);
      }
    }
    return map;
  }, [bursts]);

  const filteredPhotos = useMemo(() => {
    if (filterMode === "all") return photos;
    return photos.filter((p) => {
      const m = states[p.id]?.mark ?? "";
      if (filterMode === "pick") return m === "pick";
      if (filterMode === "reject") return m === "reject";
      return m === "";
    });
  }, [filterMode, photos, states]);

  const { pickedCount, rejectedCount } = useMemo(() => {
    let picks = 0;
    let rejects = 0;
    for (const p of photos) {
      const m = states[p.id]?.mark;
      if (m === "pick") picks++;
      else if (m === "reject") rejects++;
    }
    return { pickedCount: picks, rejectedCount: rejects };
  }, [photos, states]);

  // Ensure activePhotoId stays valid inside filteredPhotos when filter changes
  useEffect(() => {
    if (filteredPhotos.length === 0) return;
    if (!filteredPhotos.some((p) => p.id === activePhotoId)) {
      setActivePhotoId(filteredPhotos[0].id);
    }
  }, [activePhotoId, filteredPhotos]);

  const activePhoto = photosById.get(activePhotoId) ?? filteredPhotos[0];
  const activeBurst = activePhoto ? burstByPhotoId.get(activePhoto.id) : undefined;

  const activePhotoGlobalIndex = useMemo(() => {
    if (!activePhoto) return -1;
    return photos.findIndex((p) => p.id === activePhoto.id);
  }, [activePhoto, photos]);

  // Trigger dual backend + frontend prefetch window on active photo change
  useEffect(() => {
    if (!snapshot || activePhotoGlobalIndex < 0) return;
    const ids = photos.map((p) => p.id);
    imagePool.preloadWindow(ids, activePhotoGlobalIndex, directionRef.current, sessionGen);
    void bridge.notifyActivePhoto(activePhotoGlobalIndex, directionRef.current);
  }, [activePhotoGlobalIndex, photos, sessionGen, snapshot]);

  // Filmstrip photos for bottom timeline
  const timelinePhotos = useMemo(() => {
    if (burstGrouping && activeBurst && filterMode === "all") {
      return activeBurst.photoIds
        .map((id) => photosById.get(id))
        .filter((p): p is LogicalPhoto => Boolean(p));
    }
    return filteredPhotos;
  }, [activeBurst, burstGrouping, filterMode, filteredPhotos, photosById]);

  // Compare view photos (2-4 frames from current burst, or adjacent visible photos)
  const comparePhotos = useMemo(() => {
    if (!activePhoto) return [];
    if (activeBurst && activeBurst.photoIds.length > 1) {
      const burstPhotos = activeBurst.photoIds
        .map((id) => photosById.get(id))
        .filter((p): p is LogicalPhoto => Boolean(p));
      const picks = burstPhotos.filter((p) => states[p.id]?.mark === "pick");
      const chosen: LogicalPhoto[] = [];
      const addUnique = (p: LogicalPhoto) => {
        if (chosen.length < 4 && !chosen.some((c) => c.id === p.id)) {
          chosen.push(p);
        }
      };
      addUnique(activePhoto);
      for (const p of picks) addUnique(p);
      const idxInBurst = burstPhotos.findIndex((p) => p.id === activePhoto.id);
      for (let offset = 1; offset < burstPhotos.length && chosen.length < 4; offset++) {
        if (idxInBurst + offset < burstPhotos.length) addUnique(burstPhotos[idxInBurst + offset]);
        if (idxInBurst - offset >= 0) addUnique(burstPhotos[idxInBurst - offset]);
      }
      return chosen;
    }

    const idx = filteredPhotos.findIndex((p) => p.id === activePhoto.id);
    if (idx === -1) return [activePhoto];
    const start = Math.max(0, Math.min(idx, filteredPhotos.length - 2));
    return filteredPhotos.slice(start, start + 2);
  }, [activeBurst, activePhoto, filteredPhotos, photosById, states]);

  const applyMutation = useCallback((res: MutationResult) => {
    setSnapshot((prev) =>
      prev
        ? {
            ...prev,
            states: res.states,
            canUndo: res.canUndo,
            canRedo: res.canRedo,
          }
        : prev
    );
    if (res.nextPhotoId) {
      setActivePhotoId(res.nextPhotoId);
    }
    pulseSaved();
  }, [pulseSaved]);

  const handleStepPhoto = useCallback(
    (delta: number) => {
      if (filteredPhotos.length === 0) return;
      directionRef.current = delta >= 0 ? 1 : -1;
      const curIdx = filteredPhotos.findIndex((p) => p.id === activePhoto?.id);
      const nextIdx =
        curIdx === -1
          ? 0
          : Math.min(filteredPhotos.length - 1, Math.max(0, curIdx + delta));
      setActivePhotoId(filteredPhotos[nextIdx].id);
      setTourFlags((f) => {
        if (f.steppedFrame && (!zoomed || f.zoomStepped)) return f;
        return {
          ...f,
          steppedFrame: true,
          zoomStepped: f.zoomStepped || zoomed,
        };
      });
    },
    [activePhoto?.id, filteredPhotos, zoomed]
  );

  const handleStepBurst = useCallback(
    (delta: number) => {
      if (bursts.length === 0) return;
      directionRef.current = delta >= 0 ? 1 : -1;
      const curBurstIdx = activeBurst
        ? bursts.findIndex((b) => b.id === activeBurst.id)
        : 0;
      const nextBurstIdx = Math.min(bursts.length - 1, Math.max(0, curBurstIdx + delta));
      const target = bursts[nextBurstIdx];
      if (target && target.photoIds.length > 0) {
        setActivePhotoId(target.photoIds[0]);
      }
    },
    [activeBurst, bursts]
  );

  const handleSetMark = useCallback(
    async (photoId: string, mark: Mark) => {
      const res = await bridge.setMark(photoId, mark);
      applyMutation(res);
      if (mark === "pick") {
        setTourFlags((f) => (f.markedPick ? f : { ...f, markedPick: true }));
      } else if (mark === "reject") {
        setTourFlags((f) => (f.markedReject ? f : { ...f, markedReject: true }));
      }
    },
    [applyMutation]
  );

  const handleSetRating = useCallback(
    async (photoId: string, rating: number) => {
      const res = await bridge.setRating(photoId, rating);
      applyMutation(res);
    },
    [applyMutation]
  );

  const handleUndo = useCallback(async () => {
    const res = await bridge.undo();
    applyMutation(res);
  }, [applyMutation]);

  const handleRedo = useCallback(async () => {
    const res = await bridge.redo();
    applyMutation(res);
  }, [applyMutation]);

  const handleKeepPicksRejectRest = useCallback(
    async (burstId: string) => {
      const res = await bridge.keepPicksRejectRest(burstId);
      applyMutation(res);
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
      applyMutation(res);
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
      setSnapshot((prev) => (prev ? { ...prev, burstThresholdMs: ms } : prev));
      window.clearTimeout(clusterTimerRef.current);
      clusterTimerRef.current = window.setTimeout(async () => {
        const updated = await bridge.reclusterBursts(ms);
        setSnapshot((prev) => (prev ? { ...prev, bursts: updated } : prev));
        pulseSaved();
      }, 60);
    },
    [pulseSaved]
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

  // Global left-hand keyboard culling engine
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

      if (mod && key === "s") {
        e.preventDefault();
        if (snapshot) handleOpenSettle();
        return;
      }
      if (mod && key === "e") {
        e.preventDefault();
        if (snapshot) handleOpenSettle();
        return;
      }

      if (!snapshot) return;

      if (e.key === "?" || (e.shiftKey && key === "/")) {
        e.preventDefault();
        setShortcutsOpen((v) => !v);
        return;
      }

      if (viewMode === "grid") {
        // Let ContactSheet handle grid navigation/marking when focused, except global view/mode toggles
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
          handleStepPhoto(1);
          break;
        case "ArrowLeft":
        case "a":
        case "A":
          e.preventDefault();
          handleStepPhoto(-1);
          break;
        case "ArrowDown":
        case "s":
        case "S":
          e.preventDefault();
          handleStepBurst(1);
          break;
        case "ArrowUp":
        case "w":
        case "W":
          e.preventDefault();
          handleStepBurst(-1);
          break;
        case "Home":
          e.preventDefault();
          if (filteredPhotos[0]) setActivePhotoId(filteredPhotos[0].id);
          break;
        case "End":
          e.preventDefault();
          if (filteredPhotos.length > 0) {
            setActivePhotoId(filteredPhotos[filteredPhotos.length - 1].id);
          }
          break;
        case "e":
        case "E":
          if (!activePhoto) break;
          e.preventDefault();
          if (e.shiftKey && activeBurst) {
            void (async () => {
              for (const pid of activeBurst.photoIds) {
                const res = await bridge.setMark(pid, "pick");
                applyMutation(res);
              }
            })();
          } else {
            const cur = states[activePhoto.id]?.mark ?? "";
            void handleSetMark(activePhoto.id, cur === "pick" ? "" : "pick");
          }
          break;
        case "q":
        case "Q":
          if (!activePhoto) break;
          e.preventDefault();
          if (e.shiftKey && activeBurst) {
            void handleRejectBurst(activeBurst.id);
          } else {
            const cur = states[activePhoto.id]?.mark ?? "";
            void handleSetMark(activePhoto.id, cur === "reject" ? "" : "reject");
          }
          break;
        case "r":
        case "R":
          if (!activePhoto) break;
          e.preventDefault();
          void handleSetMark(activePhoto.id, "");
          break;
        case " ":
          if (!activeBurst) break;
          e.preventDefault();
          void handleKeepPicksRejectRest(activeBurst.id);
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
            setFilterMode((prev) => (prev === "pick" ? "all" : "pick"));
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
          void handleSetRating(activePhoto.id, Number(e.key));
          break;
      }
    };

    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [
    activeBurst,
    activePhoto,
    applyMutation,
    filteredPhotos,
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
    snapshot,
    states,
    viewMode,
    zoomed,
  ]);

  const contactItems: ContactSheetItem[] = useMemo(() => {
    return filteredPhotos.map((p) => {
      const st = states[p.id] ?? EMPTY_STATE;
      const b = burstByPhotoId.get(p.id);
      return {
        id: p.id,
        src: imagePool.getUrl(p.id, sessionGen, "thumb"),
        label: p.baseName,
        sublabel: `${getBundleLabel(p)} · ${formatTimestampMs(p.meta.timestampMs || p.modTimeMs)}`,
        mark: st.mark,
        rating: st.rating,
        burstBadge: b && b.photoIds.length > 1 ? `×${b.photoIds.length}` : undefined,
        isActive: p.id === activePhoto?.id,
      };
    });
  }, [activePhoto?.id, burstByPhotoId, filteredPhotos, sessionGen, states]);

  const burstPicksCount = useMemo(() => {
    if (!activeBurst) return 0;
    return activeBurst.photoIds.filter((id) => states[id]?.mark === "pick").length;
  }, [activeBurst, states]);

  return (
    <div className="relative flex h-screen w-screen flex-col overflow-hidden bg-black text-neutral-100">
      {/* Custom frameless dark title bar (always visible on welcome screen & workspace) */}
      <TitleBar
        hasFolder={Boolean(snapshot)}
        folderPath={snapshot?.folderPath ?? ""}
        isTutorialSample={snapshot?.isTutorialSample}
        saveStatus={saveStatus}
        lastSavedAt={lastSavedAt}
        totalCount={photos.length}
        pickedCount={pickedCount}
        rejectedCount={rejectedCount}
        onOpenFolder={handleOpenFolderDialog}
        onOpenShortcuts={() => setShortcutsOpen(true)}
        onStartTutorial={startCurrentFolderTutorial}
        onStartSandboxTutorial={() => void startSandboxTutorial()}
      />

      {/* Global BUI StatusIsland */}
      <div className="pointer-events-none fixed bottom-32 left-1/2 z-40 -translate-x-1/2">
        <div className="pointer-events-auto">
          <StatusIsland tasks={tasks} onDismiss={dismissTask} dismissAfter={3200} />
        </div>
      </div>

      {!snapshot ? (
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
            totalCount={photos.length}
            pickedCount={pickedCount}
            rejectedCount={rejectedCount}
            burstCount={bursts.length}
            viewMode={viewMode}
            filterMode={filterMode}
            burstGrouping={burstGrouping}
            burstThresholdMs={snapshot.burstThresholdMs}
            canUndo={snapshot.canUndo}
            canRedo={snapshot.canRedo}
            onViewModeChange={handleViewModeChange}
            onFilterModeChange={setFilterMode}
            onToggleBurstGrouping={() => setBurstGrouping((v) => !v)}
            onBurstThresholdChange={handleBurstThresholdChange}
            onUndo={() => void handleUndo()}
            onRedo={() => void handleRedo()}
            onOpenSettle={handleOpenSettle}
          />

          <div className="flex min-h-0 flex-1 overflow-hidden">
            {showLeftRail && viewMode !== "grid" && (
              <BurstRail
                bursts={bursts}
                photosById={photosById}
                states={states}
                activeBurstId={activeBurst?.id ?? ""}
                sessionGen={sessionGen}
                onSelectBurst={(b) => {
                  if (b.photoIds[0]) setActivePhotoId(b.photoIds[0]);
                }}
              />
            )}

            <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
              <div className="relative min-h-0 flex-1 overflow-hidden">
                {viewMode === "single" && (
                  <PhotoCanvas
                    photo={activePhoto}
                    state={activePhoto ? states[activePhoto.id] ?? EMPTY_STATE : EMPTY_STATE}
                    sessionGen={sessionGen}
                    zoomed={zoomed}
                    focusPoint={focusPoint}
                    showLeftRail={showLeftRail}
                    showRightPanel={showRightPanel}
                    onToggleZoom={handleToggleZoom}
                    onFocusPointChange={(nx, ny) => setFocusPoint({ nx, ny })}
                    onOpenCompare={() => handleViewModeChange("compare")}
                    onOpenContactSheet={() => handleViewModeChange("grid")}
                    onToggleLeftRail={() => setShowLeftRail((v) => !v)}
                    onToggleRightPanel={() => setShowRightPanel((v) => !v)}
                    onStepPhoto={handleStepPhoto}
                    onSetMark={(pid, m) => void handleSetMark(pid, m)}
                  />
                )}

                {viewMode === "compare" && (
                  <CompareView
                    photos={comparePhotos}
                    states={states}
                    sessionGen={sessionGen}
                    activePhotoId={activePhoto?.id ?? ""}
                    onSelectPhoto={setActivePhotoId}
                    onSetMark={(pid, m) => void handleSetMark(pid, m)}
                    onExitCompare={() => setViewMode("single")}
                  />
                )}

                {viewMode === "grid" && (
                  <div className="relative h-full w-full overflow-y-auto bg-[#080808] p-4">
                    <div className="mb-3 flex items-center justify-between">
                      <div className="text-xs text-neutral-400">
                        接触印相网格 · WASD/方向键移动 · E 入选 · Q 淘汰 · R 清除 · Enter 进大图
                      </div>
                      <UndoButton
                        label="清空全部标记"
                        doneLabel="已清空"
                        undoLabel="撤销清空"
                        icon={Trash2}
                        duration={4500}
                        onAction={() => {
                          void (async () => {
                            const res = await bridge.clearAllMarks();
                            applyMutation(res);
                          })();
                        }}
                        onUndo={() => void handleUndo()}
                        className="h-8 text-xs"
                      />
                    </div>
                    <ContactSheet
                      items={contactItems}
                      perStrip={6}
                      title={snapshot.folderPath.split(/[\\/]/).filter(Boolean).pop() ?? "CONTACT"}
                      subtitle={`${filteredPhotos.length} 张 · 入选 ${pickedCount}`}
                      onSelect={setActivePhotoId}
                      onMark={(id, mark) => void handleSetMark(id, mark)}
                      onOpenPhoto={(id) => {
                        setActivePhotoId(id);
                        setViewMode("single");
                      }}
                      onClearMarks={() => {
                        void (async () => {
                          const res = await bridge.clearAllMarks();
                          applyMutation(res);
                        })();
                      }}
                      onExport={handleOpenSettle}
                    />
                  </div>
                )}
              </div>

              {viewMode !== "grid" && (
                <BurstTimeline
                  photos={timelinePhotos}
                  states={states}
                  activePhotoId={activePhoto?.id ?? ""}
                  activeBurst={activeBurst}
                  burstMode={burstGrouping && filterMode === "all"}
                  sessionGen={sessionGen}
                  onSelectPhoto={setActivePhotoId}
                  onStepPhoto={handleStepPhoto}
                />
              )}
            </div>

            {showRightPanel && viewMode !== "grid" && (
              <ExifInspector
                photo={activePhoto}
                state={activePhoto ? states[activePhoto.id] ?? EMPTY_STATE : EMPTY_STATE}
                activeBurst={activeBurst}
                burstPicksCount={burstPicksCount}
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

      {snapshot && (
        <OnboardingTour
          open={tourOpen}
          stepIndex={tourStep}
          flags={tourFlags}
          isTutorialSample={snapshot.isTutorialSample}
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
            if (snapshot.isTutorialSample) {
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

      {snapshot && (
        <SettlementModal
          open={settleOpen}
          onOpenChange={setSettleOpen}
          folderPath={snapshot.folderPath}
          onSettled={(res: SettleResult) => {
            upsertTask({
              id: "settle-op",
              label: `结算完成 · 写入 ${res.filesWritten} 个文件`,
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
