import koiIcon from "@/assets/koi-icon.png";
import { cn } from "@/lib/utils";

export function KoiLogo({ className }: { className?: string }) {
  return (
    <img
      src={koiIcon}
      alt=""
      aria-hidden="true"
      draggable={false}
      className={cn("shrink-0 rounded-[22%] select-none", className)}
    />
  );
}
