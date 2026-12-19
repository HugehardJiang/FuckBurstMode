import type {
  BurstGroup,
  FolderSnapshot,
  MutationResult,
  RecentFolder,
  SettlePreview,
  SettleRequest,
  SettleResult,
} from "@/types/cull";

declare global {
  interface Window {
    go?: {
      main?: {
        App?: {
          OpenFolderDialog: () => Promise<string>;
          OpenTargetFolderDialog: () => Promise<string>;
          GetRecentFolders: () => Promise<RecentFolder[]>;
          OpenFolder: (dir: string) => Promise<FolderSnapshot>;
          OpenTutorialSample: () => Promise<FolderSnapshot>;
          ReclusterBursts: (thresholdMs: number) => Promise<BurstGroup[]>;
          SetMark: (photoID: string, mark: string) => Promise<MutationResult>;
          SetRating: (photoID: string, rating: number) => Promise<MutationResult>;
          KeepPicksRejectRest: (burstID: string) => Promise<MutationResult>;
          RejectBurst: (burstID: string) => Promise<MutationResult>;
          ClearAllMarks: () => Promise<MutationResult>;
          Undo: () => Promise<MutationResult>;
          Redo: () => Promise<MutationResult>;
          NotifyActivePhoto: (index: number, direction: number) => Promise<void>;
          PreviewSettlement: (req: SettleRequest) => Promise<SettlePreview>;
          ExecuteSettlement: (req: SettleRequest) => Promise<SettleResult>;
          RevealInFileManager: (path: string) => Promise<void>;
          WindowMinimise: () => Promise<void>;
          WindowToggleMaximise: () => Promise<boolean>;
          WindowIsMaximised: () => Promise<boolean>;
          WindowClose: () => Promise<void>;
        };
      };
    };
    runtime?: {
      EventsOn: (eventName: string, callback: (...data: any[]) => void) => () => void;
    };
  }
}

function getApp() {
  const app = window.go?.main?.App;
  if (!app) {
    throw new Error("Wails 后端通道未就绪，请在桌面应用中运行");
  }
  return app;
}

export const bridge = {
  openFolderDialog: () => getApp().OpenFolderDialog(),
  openTargetFolderDialog: () => getApp().OpenTargetFolderDialog(),
  getRecentFolders: () =>
    window.go?.main?.App ? window.go.main.App.GetRecentFolders() : Promise.resolve([]),
  openFolder: (dir: string) => getApp().OpenFolder(dir),
  openTutorialSample: () => getApp().OpenTutorialSample(),
  reclusterBursts: (thresholdMs: number) => getApp().ReclusterBursts(thresholdMs),
  setMark: (photoID: string, mark: string) => getApp().SetMark(photoID, mark),
  setRating: (photoID: string, rating: number) => getApp().SetRating(photoID, rating),
  keepPicksRejectRest: (burstID: string) => getApp().KeepPicksRejectRest(burstID),
  rejectBurst: (burstID: string) => getApp().RejectBurst(burstID),
  clearAllMarks: () => getApp().ClearAllMarks(),
  undo: () => getApp().Undo(),
  redo: () => getApp().Redo(),
  notifyActivePhoto: (index: number, direction: number) => {
    if (!window.go?.main?.App) return Promise.resolve();
    return window.go.main.App.NotifyActivePhoto(index, direction);
  },
  previewSettlement: (req: SettleRequest) => getApp().PreviewSettlement(req),
  executeSettlement: (req: SettleRequest) => getApp().ExecuteSettlement(req),
  revealInFileManager: (path: string) => getApp().RevealInFileManager(path),
  windowMinimise: () =>
    window.go?.main?.App ? window.go.main.App.WindowMinimise() : Promise.resolve(),
  windowToggleMaximise: () =>
    window.go?.main?.App ? window.go.main.App.WindowToggleMaximise() : Promise.resolve(false),
  windowIsMaximised: () =>
    window.go?.main?.App ? window.go.main.App.WindowIsMaximised() : Promise.resolve(false),
  windowClose: () =>
    window.go?.main?.App ? window.go.main.App.WindowClose() : Promise.resolve(),
  onEvent: <T = unknown>(eventName: string, callback: (payload: T) => void): (() => void) => {
    if (!window.runtime?.EventsOn) {
      return () => {};
    }
    return window.runtime.EventsOn(eventName, (data: T) => callback(data));
  },
};
