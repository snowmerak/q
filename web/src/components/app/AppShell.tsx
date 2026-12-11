import type { CSSProperties, ReactNode } from "react";
import { BookOpen, MessagesSquare, Settings, Users } from "lucide-react";
import { GlassTabs, type GlassTabOption } from "@/components/liquid-glass";
import { GlassToaster } from "@/components/liquid-glass/glass-toast";
import type { NavSection } from "@/lib/route";
import { cn } from "@/lib/utils";
import { ThemeSwitcher } from "./ThemeSwitcher";

const NAV_OPTIONS: readonly GlassTabOption<NavSection>[] = [
  {
    value: "rooms",
    label: "",
    "aria-label": "Rooms",
    icon: <MessagesSquare className="h-4 w-4" aria-hidden="true" />,
  },
  {
    value: "characters",
    label: "",
    "aria-label": "Characters",
    icon: <Users className="h-4 w-4" aria-hidden="true" />,
  },
  {
    value: "knowledge",
    label: "",
    "aria-label": "Knowledge & Skills",
    icon: <BookOpen className="h-4 w-4" aria-hidden="true" />,
  },
  {
    value: "settings",
    label: "",
    "aria-label": "Settings",
    icon: <Settings className="h-4 w-4" aria-hidden="true" />,
  },
];

export function AppShell({
  section,
  onSelectSection,
  isMobileWeb,
  mobileViewportStyle,
  healthy,
  children,
}: {
  section: NavSection;
  onSelectSection: (section: NavSection) => void;
  isMobileWeb: boolean;
  mobileViewportStyle?: CSSProperties;
  healthy: boolean | null;
  children: ReactNode;
}) {
  const healthLabel =
    healthy === null ? "Checking system status" : healthy ? "System Ready" : "System Degraded";

  return (
    <div
      className={cn(
        "app-shell-canvas fixed inset-x-0 flex overflow-hidden text-foreground",
        mobileViewportStyle ? "" : "inset-y-0",
      )}
      style={mobileViewportStyle}
    >
      <GlassToaster side="top" align="end" />

      {!isMobileWeb && (
        <nav
          aria-label="Workspace navigation"
          className="flex w-16 shrink-0 flex-col items-center justify-between border-r border-border/80 bg-card/75 py-4 backdrop-blur-sm"
        >
          <div className="flex flex-col items-center gap-4">
            <div
              className="flex h-10 w-10 items-center justify-center rounded-xl bg-primary text-base font-bold text-primary-foreground shadow-xs"
              aria-hidden="true"
            >
              Q
            </div>
            <GlassTabs<NavSection>
              aria-label="Primary sections"
              orientation="vertical"
              size="lg"
              value={section}
              onValueChange={onSelectSection}
              options={NAV_OPTIONS}
              className="w-12"
            />
          </div>

          <div className="flex flex-col items-center gap-3">
            <div
              role="status"
              aria-label={healthLabel}
              title={healthLabel}
              className={cn(
                "h-2.5 w-2.5 rounded-full ring-2 ring-background",
                healthy === null
                  ? "bg-muted-foreground"
                  : healthy
                    ? "bg-emerald-500"
                    : "bg-amber-500",
              )}
            />
            <ThemeSwitcher />
          </div>
        </nav>
      )}

      <main className="flex min-w-0 flex-1 overflow-hidden">{children}</main>
    </div>
  );
}
