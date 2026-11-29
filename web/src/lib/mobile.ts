import { useEffect, useState } from "react";

export const MOBILE_MEDIA_QUERY = "(max-width: 767px)";

export function isMobileUIModeValue(value: string | null | undefined): boolean {
  return (value ?? "").trim().toLowerCase() === "mobile";
}

export function isMobileDocumentMeta(): boolean {
  if (typeof document === "undefined") return false;
  const meta = document.querySelector('meta[name="q-ui-mode"]');
  return isMobileUIModeValue(meta?.getAttribute("content"));
}

export function isMobileRoutePath(pathname: string): boolean {
  const clean = pathname.trim().toLowerCase();
  return (
    clean === "/m" ||
    clean.startsWith("/m/") ||
    clean === "/mobile" ||
    clean.startsWith("/mobile/")
  );
}

export function useIsMobileWeb(): boolean {
  const getIsMobile = () => {
    if (typeof window === "undefined") return false;
    if (isMobileDocumentMeta()) return true;
    const byPath = isMobileRoutePath(window.location.pathname);
    const byViewport =
      typeof window.matchMedia === "function"
        ? window.matchMedia(MOBILE_MEDIA_QUERY).matches
        : false;
    return byPath || byViewport;
  };

  const [isMobile, setIsMobile] = useState<boolean>(getIsMobile);

  useEffect(() => {
    if (typeof window === "undefined") return;
    const mq =
      typeof window.matchMedia === "function" ? window.matchMedia(MOBILE_MEDIA_QUERY) : null;
    const update = () => {
      setIsMobile(getIsMobile());
    };
    update();
    mq?.addEventListener("change", update);
    window.addEventListener("popstate", update);
    return () => {
      mq?.removeEventListener("change", update);
      window.removeEventListener("popstate", update);
    };
  }, []);

  return isMobile;
}
