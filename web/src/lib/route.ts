import { useCallback, useMemo, useSyncExternalStore } from "react";

export type NavSection = "rooms" | "characters" | "knowledge" | "settings";
export type CharacterTab = "characters" | "personas";
export type KnowledgeTab = "docs" | "search" | "skills";
export type SettingsTab =
  | "providers"
  | "models"
  | "behavior"
  | "storage"
  | "embeddings"
  | "asr"
  | "tools"
  | "usage"
  | "raw";
export type MobilePrefix = "" | "/m" | "/mobile";

export interface AppRoute {
  section: NavSection;
  mobilePrefix: MobilePrefix;
  roomId?: string;
  characterTab?: CharacterTab;
  entityId?: string;
  knowledgeTab?: KnowledgeTab;
  settingsTab?: SettingsTab;
}

const VALID_KNOWLEDGE_TABS = new Set<KnowledgeTab>(["docs", "search", "skills"]);
const VALID_SETTINGS_TABS = new Set<SettingsTab>([
  "providers",
  "models",
  "behavior",
  "storage",
  "embeddings",
  "asr",
  "tools",
  "usage",
  "raw",
]);

function decodeSegment(segment: string): string {
  try {
    return decodeURIComponent(segment);
  } catch {
    return segment;
  }
}

function splitMobilePrefix(pathname: string): { mobilePrefix: MobilePrefix; restPath: string } {
  const clean = pathname.trim() || "/";
  const lower = clean.toLowerCase();

  if (lower === "/m" || lower === "/m/") {
    return { mobilePrefix: "/m", restPath: "/" };
  }
  if (lower.startsWith("/m/")) {
    return { mobilePrefix: "/m", restPath: clean.slice(2) || "/" };
  }
  if (lower === "/mobile" || lower === "/mobile/") {
    return { mobilePrefix: "/mobile", restPath: "/" };
  }
  if (lower.startsWith("/mobile/")) {
    return { mobilePrefix: "/mobile", restPath: clean.slice(7) || "/" };
  }
  return { mobilePrefix: "", restPath: clean };
}

export function parseAppRoute(pathname: string, search = ""): AppRoute {
  const { mobilePrefix, restPath } = splitMobilePrefix(pathname);
  const segments = restPath
    .split("/")
    .map((s) => s.trim())
    .filter(Boolean)
    .map(decodeSegment);

  const head = segments[0]?.toLowerCase() ?? "";

  if (!head || head === "rooms") {
    const roomId = segments[1] || undefined;
    return {
      section: "rooms",
      mobilePrefix,
      ...(roomId ? { roomId } : {}),
    };
  }

  if (head === "characters") {
    const entityId = segments[1] || undefined;
    return {
      section: "characters",
      mobilePrefix,
      characterTab: "characters",
      ...(entityId ? { entityId } : {}),
    };
  }

  if (head === "personas") {
    const entityId = segments[1] || undefined;
    return {
      section: "characters",
      mobilePrefix,
      characterTab: "personas",
      ...(entityId ? { entityId } : {}),
    };
  }

  if (head === "knowledge") {
    const rawTab = new URLSearchParams(search).get("tab")?.toLowerCase() as KnowledgeTab | undefined;
    const knowledgeTab = rawTab && VALID_KNOWLEDGE_TABS.has(rawTab) ? rawTab : "docs";
    return {
      section: "knowledge",
      mobilePrefix,
      knowledgeTab,
    };
  }

  if (head === "settings") {
    const rawTab = segments[1]?.toLowerCase() as SettingsTab | undefined;
    const settingsTab = rawTab && VALID_SETTINGS_TABS.has(rawTab) ? rawTab : "providers";
    return {
      section: "settings",
      mobilePrefix,
      settingsTab,
    };
  }

  return {
    section: "rooms",
    mobilePrefix,
  };
}

export function formatAppRoute(route: AppRoute): string {
  const prefix = route.mobilePrefix;
  let path = "/rooms";
  let query = "";

  switch (route.section) {
    case "rooms":
      path = route.roomId ? `/rooms/${encodeURIComponent(route.roomId)}` : "/rooms";
      break;
    case "characters": {
      const base = route.characterTab === "personas" ? "/personas" : "/characters";
      path = route.entityId ? `${base}/${encodeURIComponent(route.entityId)}` : base;
      break;
    }
    case "knowledge":
      path = "/knowledge";
      if (route.knowledgeTab && route.knowledgeTab !== "docs" && VALID_KNOWLEDGE_TABS.has(route.knowledgeTab)) {
        query = `?tab=${route.knowledgeTab}`;
      }
      break;
    case "settings":
      path =
        route.settingsTab && VALID_SETTINGS_TABS.has(route.settingsTab)
          ? `/settings/${route.settingsTab}`
          : "/settings/providers";
      break;
  }

  if (prefix && path === "/rooms" && !route.roomId) {
    return prefix;
  }
  return `${prefix}${path}${query}`;
}

export function resolveEffectiveRoute(route: AppRoute, forceMobile: boolean): AppRoute {
  if (!forceMobile) return route;
  return {
    section: "rooms",
    mobilePrefix: route.mobilePrefix,
    ...(route.roomId ? { roomId: route.roomId } : {}),
  };
}

const NAVIGATE_EVENT = "q:navigate";

function subscribeLocation(onStoreChange: () => void): () => void {
  if (typeof window === "undefined") return () => {};
  window.addEventListener("popstate", onStoreChange);
  window.addEventListener(NAVIGATE_EVENT, onStoreChange);
  return () => {
    window.removeEventListener("popstate", onStoreChange);
    window.removeEventListener(NAVIGATE_EVENT, onStoreChange);
  };
}

function getLocationSnapshot(): string {
  if (typeof window === "undefined") return "/";
  return `${window.location.pathname}${window.location.search}`;
}

export function useAppRoute(forceMobile: boolean) {
  const snapshot = useSyncExternalStore(subscribeLocation, getLocationSnapshot, () => "/");

  const rawRoute = useMemo(() => {
    const qIdx = snapshot.indexOf("?");
    const pathname = qIdx === -1 ? snapshot : snapshot.slice(0, qIdx);
    const search = qIdx === -1 ? "" : snapshot.slice(qIdx);
    return parseAppRoute(pathname, search);
  }, [snapshot]);

  const route = useMemo(
    () => resolveEffectiveRoute(rawRoute, forceMobile),
    [rawRoute, forceMobile],
  );

  const navigate = useCallback(
    (next: AppRoute, opts?: { replace?: boolean }) => {
      if (typeof window === "undefined") return;
      const target = formatAppRoute(resolveEffectiveRoute(next, forceMobile));
      const current = `${window.location.pathname}${window.location.search}`;
      if (target === current) return;
      if (opts?.replace) {
        window.history.replaceState(null, "", target);
      } else {
        window.history.pushState(null, "", target);
      }
      window.dispatchEvent(new Event(NAVIGATE_EVENT));
    },
    [forceMobile],
  );

  return { route, rawRoute, navigate };
}
