export type PhotoFormat =
  | "UNKNOWN"
  | "JPG"
  | "ARW"
  | "CR2"
  | "CR3"
  | "NEF"
  | "NRW"
  | "DNG"
  | "RAF"
  | "RW2"
  | "RWL"
  | "ORF"
  | "PEF"
  | "3FR"
  | "IIQ";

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

export interface PhotoView {
  photo: LogicalPhoto;
  state: PhotoState;
  index: number;
  filteredIndex: number;
  filteredTotal: number;
  burstId: string;
  burstIndex: number;
  burstCount: number;
  burstPicksCount: number;
  burstDurationMs: number;
  neighborIds?: string[];
}

export interface FolderSummary {
  folderPath: string;
  sessionGen: number;
  dataVersion: number;
  totalCount: number;
  burstCount: number;
  pickedCount: number;
  rejectedCount: number;
  burstThresholdMs: number;
  activePhoto?: PhotoView;
  canUndo: boolean;
  canRedo: boolean;
  metaComplete: boolean;
  isTutorialSample?: boolean;
}

export interface BurstSummary {
  id: string;
  index: number;
  photoCount: number;
  coverPhotoId: string;
  coverBaseName: string;
  firstPhotoId: string;
  startTimeMs: number;
  durationMs: number;
  pickCount: number;
  rejectCount: number;
}

export interface BurstWindowResult {
  offset: number;
  total: number;
  dataVersion: number;
  items: BurstSummary[];
}

export interface PhotoWindowResult {
  offset: number;
  total: number;
  dataVersion: number;
  items: PhotoView[];
}

export interface MutationResult {
  changed?: Record<string, PhotoState>;
  fullReset?: boolean;
  pickedCount: number;
  rejectedCount: number;
  dataVersion: number;
  canUndo: boolean;
  canRedo: boolean;
  nextPhoto?: PhotoView;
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
