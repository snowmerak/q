import { useEffect, useState, type CSSProperties } from "react";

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

export function computeVisualViewportStyle(
  height: number,
  offsetTop: number,
): CSSProperties | undefined {
  if (!Number.isFinite(height) || height <= 0) return undefined;
  return {
    top: `${Math.max(0, Math.round(Number.isFinite(offsetTop) ? offsetTop : 0))}px`,
    height: `${Math.round(height)}px`,
  };
}

export function useMobileViewportStyle(enabled: boolean): CSSProperties | undefined {
  const readStyle = (): CSSProperties | undefined => {
    if (!enabled || typeof window === "undefined" || !window.visualViewport) return undefined;
    return computeVisualViewportStyle(
      window.visualViewport.height,
      window.visualViewport.offsetTop,
    );
  };

  const [style, setStyle] = useState<CSSProperties | undefined>(readStyle);

  useEffect(() => {
    if (!enabled || typeof window === "undefined" || !window.visualViewport) {
      setStyle(undefined);
      return;
    }
    const vv = window.visualViewport;
    const sync = () => {
      setStyle(computeVisualViewportStyle(vv.height, vv.offsetTop));
    };
    const handleResize = () => {
      const tag = document.activeElement?.tagName;
      if (tag !== "TEXTAREA" && tag !== "INPUT" && vv.offsetTop > 0) {
        window.scrollTo(0, 0);
      }
      sync();
    };
    sync();
    vv.addEventListener("resize", handleResize);
    vv.addEventListener("scroll", sync);
    window.addEventListener("orientationchange", handleResize);
    return () => {
      vv.removeEventListener("resize", handleResize);
      vv.removeEventListener("scroll", sync);
      window.removeEventListener("orientationchange", handleResize);
    };
  }, [enabled]);

  return style;
}
