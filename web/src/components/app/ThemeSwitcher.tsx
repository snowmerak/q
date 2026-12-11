import { Monitor, Moon, Sun } from "lucide-react";
import { GlassButton } from "@/components/liquid-glass";
import { useTheme, type Theme } from "@/components/theme-provider";
import { cn } from "@/lib/utils";

const NEXT_THEME: Record<Theme, Theme> = {
  system: "light",
  light: "dark",
  dark: "system",
};

export function ThemeSwitcher({ className }: { className?: string }) {
  const { theme, setTheme } = useTheme();
  const Icon = theme === "dark" ? Moon : theme === "light" ? Sun : Monitor;

  return (
    <GlassButton
      type="button"
      size="sm"
      title={`Theme: ${theme} (click to switch)`}
      aria-label={`Theme: ${theme}`}
      onClick={() => setTheme(NEXT_THEME[theme])}
      className={cn("h-9 w-9 px-0", className)}
    >
      <Icon className="h-4 w-4" aria-hidden="true" />
    </GlassButton>
  );
}
