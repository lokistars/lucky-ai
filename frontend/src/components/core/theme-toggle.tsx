import { Moon, Sun } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Tooltip } from "@/components/ui/tooltip";
import { type ThemePreference, useTheme } from "@/hooks/useTheme";

const ICONS: Record<ThemePreference, typeof Sun> = {
  light: Sun,
  dark: Moon,
};

const LABELS: Record<ThemePreference, string> = {
  light: "亮色",
  dark: "暗色",
};

export function ThemeToggle() {
  const { preference, toggleTheme } = useTheme();
  const Icon = ICONS[preference];

  return (
    <Tooltip content={`主题：${LABELS[preference]}（点击切换）`}>
      <Button variant="ghost" size="icon-sm" aria-label={`主题：${LABELS[preference]}`} onClick={() => toggleTheme()}>
        <Icon />
      </Button>
    </Tooltip>
  );
}
