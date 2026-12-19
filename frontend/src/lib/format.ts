import type { LogicalPhoto } from "@/types/cull";

export function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let idx = 0;
  let value = bytes;
  while (value >= 1024 && idx < units.length - 1) {
    value /= 1024;
    idx++;
  }
  return `${value >= 100 || idx === 0 ? value.toFixed(0) : value.toFixed(1)} ${units[idx]}`;
}

export function formatTimestampMs(ms: number): string {
  if (!ms || ms <= 0) return "—";
  const d = new Date(ms);
  const hh = String(d.getHours()).padStart(2, "0");
  const mm = String(d.getMinutes()).padStart(2, "0");
  const ss = String(d.getSeconds()).padStart(2, "0");
  const sub = String(d.getMilliseconds()).padStart(3, "0");
  return `${hh}:${mm}:${ss}.${sub}`;
}

export function formatDateTimeFull(ms: number): string {
  if (!ms || ms <= 0) return "—";
  const d = new Date(ms);
  const yyyy = d.getFullYear();
  const mo = String(d.getMonth() + 1).padStart(2, "0");
  const dd = String(d.getDate()).padStart(2, "0");
  return `${yyyy}-${mo}-${dd} ${formatTimestampMs(ms)}`;
}

export function getBundleLabel(photo: LogicalPhoto): string {
  if (photo.hasRaw && photo.hasJpg) {
    return `${photo.rawFormat || "RAW"}+JPG`;
  }
  if (photo.hasRaw) {
    return photo.rawFormat || "RAW";
  }
  return "JPG";
}

export function getRotationStyle(orientation: number, needsCssRotation: boolean): React.CSSProperties {
  if (!needsCssRotation) return {};
  switch (orientation) {
    case 3:
      return { transform: "rotate(180deg)" };
    case 6:
      return { transform: "rotate(90deg)" };
    case 8:
      return { transform: "rotate(-90deg)" };
    default:
      return {};
  }
}

export function orientationSwapsDimensions(orientation: number, needsCssRotation: boolean): boolean {
  if (!needsCssRotation) return false;
  return orientation === 6 || orientation === 8;
}
