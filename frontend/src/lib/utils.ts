import { type ClassValue, clsx } from "clsx";
import { twMerge } from "tailwind-merge";

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}

export const fmtDate = (d: Date) => {
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, "0");
  const day = String(d.getDate()).padStart(2, "0");
  return `${y}-${m}-${day}`;
};

export const dayStartMs = (dateStr: string) => new Date(`${dateStr}T00:00:00`).getTime();

export function fmtCompact(n: number): string {
  const abs = Math.abs(n);
  const scaled = (div: number, suffix: string) => (n / div).toFixed(1).replace(/\.0$/, "") + suffix;
  if (abs >= 1_000_000_000) return scaled(1_000_000_000, "B");
  if (abs >= 1_000_000) return scaled(1_000_000, "M");
  if (abs >= 1_000) return scaled(1_000, "k");
  return String(Math.round(n));
}

const DECIMAL_RE = /^\d+(\.\d*)?$/;

export function shiftDecimalRight(value: string, places: number): string | null {
  const s = value.trim();
  if (!DECIMAL_RE.test(s)) return null;
  const [intPart, fracPart = ""] = s.split(".");
  let digits: string;
  let rest: string;
  if (fracPart.length <= places) {
    digits = intPart + fracPart.padEnd(places, "0");
    rest = "";
  } else {
    digits = intPart + fracPart.slice(0, places);
    rest = fracPart.slice(places);
  }
  digits = digits.replace(/^0+(?=\d)/, "");
  rest = rest.replace(/0+$/, "");
  return rest ? `${digits}.${rest}` : digits;
}

export function fmtPricePerMillion(perToken: string): string {
  if (!perToken.trim()) return "—";
  const shifted = shiftDecimalRight(perToken, 6);
  if (shifted === null) return "—";
  const [whole, frac = ""] = shifted.split(".");
  return `$${whole}.${frac.padEnd(2, "0")}`;
}

export function fmtNanoUSD(nano: number): string {
  if (!Number.isFinite(nano)) return "—";
  const abs = Math.round(Math.abs(nano));
  if (abs === 0) return "$0.00";
  const digits = String(abs).padStart(10, "0");
  const whole = digits.slice(0, -9).replace(/^0+(?=\d)/, "");
  let frac = digits.slice(-9).replace(/0+$/, "");
  if (frac.length < 2) frac = frac.padEnd(2, "0");
  return `${nano < 0 ? "-" : ""}$${whole}.${frac}`;
}
