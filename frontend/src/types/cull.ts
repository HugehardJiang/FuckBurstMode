export type PhotoFormat = "UNKNOWN" | "JPG" | "ARW" | "CR2" | "CR3" | "NEF" | "DNG";

export interface PreviewLoc {
  offset: number;
  length: number;
  width: number;
  height: number;
  hasOwnOrientation: boolean;
}

export interface PhotoMeta {
  format: PhotoFormat;
  dateTime: string;
  timestampMs: number;
  subSecMs: number;
  make: string;
  model: string;
  lens: string;
  focalLength: number;
  fNumber: number;
  exposureTime: string;
  iso: number;
  orientation: number;
  width: number;
  height: number;
  preview: PreviewLoc;
  thumb: PreviewLoc;
  needsCssRotation: boolean;
}

export interface LogicalPhoto {
  id: string;
  baseName: string;
  dir: string;
  rawPath?: string;
  rawFormat?: PhotoFormat;
  rawSize?: number;
  jpgPath?: string;
  jpgSize?: number;
  hasRaw: boolean;
  hasJpg: boolean;
  meta: PhotoMeta;
  modTimeMs: number;
  metaLoaded: boolean;
}

export interface BurstGroup {
  id: string;
  index: number;
  photoIds: string[];
  coverPhotoId: string;
  startTimeMs: number;
  endTimeMs: number;
  durationMs: number;
  cameraKey: string;
}

export type Mark = "" | "pick" | "reject";

export interface PhotoState {
  mark: Mark;
  rating: number;
}

export interface RecentFolder {
  path: string;
  name: string;
  lastOpened: number;
  photoCount: number;
}

export interface FolderSnapshot {
  folderPath: string;
  sessionGen: number;
  photos: LogicalPhoto[];
  bursts: BurstGroup[];
  states: Record<string, PhotoState>;
  burstThresholdMs: number;
  lastPhotoId: string;
  canUndo: boolean;
  canRedo: boolean;
  metaComplete: boolean;
  isTutorialSample?: boolean;
}

export interface MutationResult {
  states: Record<string, PhotoState>;
  canUndo: boolean;
  canRedo: boolean;
  nextPhotoId?: string;
  affectedCount: number;
  message?: string;
}

export type SettleMode = "copy_picks" | "move_split" | "write_xmp";
export type BundleMode = "both" | "raw_only" | "jpg_only" | "split_subdirs";
export type MoveScope = "picks_and_rejects" | "rejects_only";

export interface SettleRequest {
  mode: SettleMode;
  targetDir: string;
  bundleMode: BundleMode;
  moveScope: MoveScope;
  includeUnmarked: boolean;
}

export interface SettlePreview {
  pickedPhotos: number;
  rejectedPhotos: number;
  totalFiles: number;
  rawFiles: number;
  jpgFiles: number;
  totalBytes: number;
  sourceTotalBytes: number;
  savedBytes: number;
  savedPercent: number;
  warnings: string[];
}

export interface SettleResult {
  mode: SettleMode;
  processedPhotos: number;
  filesWritten: number;
  bytesCopied: number;
  outputDir: string;
  errors: string[];
}

export interface ScanProgressPayload {
  sessionGen: number;
  done: number;
  total: number;
}

export interface SettleProgressPayload {
  done: number;
  total: number;
}
