import { useEffect, useMemo, useState } from "react";
import { QClient } from "@/client/api";
import type { HealthStatus } from "@/client/types";
import { AppShell } from "@/components/app/AppShell";
import { GlassStyles } from "@/components/liquid-glass";
import { ThemeProvider } from "@/components/theme-provider";
import { CharactersWorkspace } from "@/features/characters/CharactersWorkspace";
import { KnowledgeWorkspace } from "@/features/knowledge/KnowledgeWorkspace";
import { RoomsWorkspace } from "@/features/rooms/RoomsWorkspace";
import { SettingsWorkspace } from "@/features/settings/SettingsWorkspace";
import { useIsMobileWeb, useMobileViewportStyle } from "@/lib/mobile";
import { useAppRoute, type NavSection } from "@/lib/route";

function WorkspaceShell() {
  const client = useMemo(() => new QClient(), []);
  const isMobileWeb = useIsMobileWeb();
  const mobileViewportStyle = useMobileViewportStyle(isMobileWeb);
  const { route, navigate } = useAppRoute(isMobileWeb);
  const [healthy, setHealthy] = useState<boolean | null>(null);
  const [asrHealth, setAsrHealth] = useState<HealthStatus["asr"]>(undefined);

  useEffect(() => {
    let active = true;
    const check = async () => {
      try {
        const h = await client.health();
        if (active) {
          setHealthy(h.status === "ready");
          setAsrHealth(h.asr);
        }
      } catch {
        if (active) setHealthy(false);
      }
    };
    void check();
    const timer = setInterval(() => void check(), 15000);
    return () => {
      active = false;
      clearInterval(timer);
    };
  }, [client, route.section]);

  const handleSelectSection = (nextSection: NavSection) => {
    navigate({
      section: nextSection,
      mobilePrefix: route.mobilePrefix,
    });
  };

  return (
    <AppShell
      section={route.section}
      onSelectSection={handleSelectSection}
      isMobileWeb={isMobileWeb}
      mobileViewportStyle={mobileViewportStyle}
      healthy={healthy}
    >
      {route.section === "rooms" && (
        <RoomsWorkspace
          client={client}
          mobile={isMobileWeb}
          healthy={healthy}
          asr={asrHealth}
          routeRoomId={route.roomId}
          onSelectRoom={(roomId, opts) =>
            navigate(
              {
                section: "rooms",
                mobilePrefix: route.mobilePrefix,
                ...(roomId ? { roomId } : {}),
              },
              opts,
            )
          }
        />
      )}
      {route.section === "characters" && (
        <CharactersWorkspace
          client={client}
          routeTab={route.characterTab}
          routeEntityId={route.entityId}
          onNavigate={(tab, entityId, opts) =>
            navigate(
              {
                section: "characters",
                mobilePrefix: route.mobilePrefix,
                characterTab: tab,
                ...(entityId ? { entityId } : {}),
              },
              opts,
            )
          }
        />
      )}
      {route.section === "knowledge" && (
        <KnowledgeWorkspace
          client={client}
          routeTab={route.knowledgeTab}
          onSelectTab={(knowledgeTab) =>
            navigate({
              section: "knowledge",
              mobilePrefix: route.mobilePrefix,
              knowledgeTab,
            })
          }
        />
      )}
      {route.section === "settings" && (
        <SettingsWorkspace
          client={client}
          routeTab={route.settingsTab}
          onSelectTab={(settingsTab) =>
            navigate({
              section: "settings",
              mobilePrefix: route.mobilePrefix,
              settingsTab,
            })
          }
        />
      )}
    </AppShell>
  );
}

export function App() {
  return (
    <ThemeProvider>
      <GlassStyles />
      <WorkspaceShell />
    </ThemeProvider>
  );
}

export default App;
