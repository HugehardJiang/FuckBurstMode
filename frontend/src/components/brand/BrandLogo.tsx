import { cn } from "@/lib/utils";

interface BrandLogoProps {
  size?: number;
  className?: string;
}

/**
 * Vector SVG emblem matching build/appicon.png:
 * obsidian squircle + stepped burst frames + emerald precision AF brackets.
 */
export function BrandLogo({ size = 20, className }: BrandLogoProps) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 64 64"
      fill="none"
      aria-hidden="true"
      className={cn("shrink-0", className)}
    >
      <defs>
        <linearGradient id="fbm-bg" x1="0" y1="0" x2="64" y2="64" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#1B212B" />
          <stop offset="100%" stopColor="#0A0D12" />
        </linearGradient>
        <linearGradient id="fbm-af" x1="16" y1="24" x2="36" y2="48" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#4AEAB0" />
          <stop offset="100%" stopColor="#10B981" />
        </linearGradient>
      </defs>

      {/* Outer obsidian squircle */}
      <rect
        x="2.5"
        y="2.5"
        width="59"
        height="59"
        rx="14"
        fill="url(#fbm-bg)"
        stroke="rgba(255,255,255,0.16)"
        strokeWidth="1.2"
      />

      {/* Back burst frame #3 */}
      <rect
        x="24"
        y="12"
        width="30"
        height="23"
        rx="4"
        fill="#141923"
        stroke="rgba(148,163,184,0.32)"
        strokeWidth="1.2"
      />

      {/* Middle burst frame #2 */}
      <rect
        x="18"
        y="18"
        width="31"
        height="24"
        rx="4"
        fill="#121720"
        stroke="rgba(180,194,214,0.48)"
        strokeWidth="1.35"
      />

      {/* Front hero burst frame #1 */}
      <rect
        x="10"
        y="24"
        width="33"
        height="26"
        rx="4.2"
        fill="#0D1117"
        stroke="#F4F7FA"
        strokeWidth="2.1"
      />

      {/* Emerald AF corner brackets */}
      <path
        d="M17.5 34V31.4C17.5 30.8 18 30.3 18.6 30.3H21.2M31.8 30.3H34.4C35 30.3 35.5 30.8 35.5 31.4V34M35.5 40V42.6C35.5 43.2 35 43.7 34.4 43.7H31.8M21.2 43.7H18.6C18 43.7 17.5 43.2 17.5 42.6V40"
        stroke="url(#fbm-af)"
        strokeWidth="2.6"
        strokeLinecap="round"
        strokeLinejoin="round"
      />

      {/* Center AF lock ring & dot */}
      <circle cx="26.5" cy="37" r="4.2" stroke="rgba(52,211,153,0.42)" strokeWidth="1.2" />
      <circle cx="26.5" cy="37" r="2.1" fill="url(#fbm-af)" />
    </svg>
  );
}
