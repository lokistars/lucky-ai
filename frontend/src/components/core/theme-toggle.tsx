import { Monitor, Moon, Sun } from "lucide-react";
import { Button } from "@/components/ui/button";
import { type ThemePreference, useTheme } from "@/hooks/useTheme";

const ICONS: Record<ThemePreference, typeof Sun> = {
  light: Sun,
  dark: Moon,
  auto: Monitor,
};

const LABELS: Record<ThemePreference, string> = {
  light: "亮色",
  dark: "暗色",
  auto: "跟随系统",
};

export function ThemeToggle() {
  const { preference, toggleTheme } = useTheme();
  const Icon = ICONS[preference];

  return (
    <Button
      variant="ghost"
      size="icon-sm"
      aria-label={`主题：${LABELS[preference]}`}
      title={`主题：${LABELS[preference]}（点击切换）`}
      onClick={() => toggleTheme()}
    >
      <Icon />
    </Button>
  );
}
