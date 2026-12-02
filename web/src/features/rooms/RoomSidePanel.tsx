import { useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { Brain, FileDiff, X } from "lucide-react";
import type { QClient } from "@/client/api";
import { Button } from "@/components/ui/button";
import { ScrollArea } from "@/components/ui/scroll-area";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { cn } from "@/lib/utils";
import { RoomFileChanges } from "./RoomFileChanges";

const minWidth = 280;
const defaultWidth = 360;
const maxWidth = 800;
const minimumChatSpace = 600; // Room list and conversation together.
const widthPreference = "q.room-panel-width";

function getPreferredWidth() {
  try {
    const raw = window.localStorage.getItem(widthPreference);
    const stored = Number(raw);
    if (raw && Number.isFinite(stored)) return Math.min(maxWidth, Math.max(minWidth, stored));
  } catch {
    // Storage can be unavailable in a browser or desktop webview.
  }
  return defaultWidth;
}

export function RoomSidePanel({ client, roomId, workDir, revision, onClose, children }: {
  client: QClient;
  roomId: string;
  workDir?: string;
  revision: number;
  onClose: () => void;
  children: ReactNode;
}) {
  const panelRef = useRef<HTMLElement>(null);
  const drag = useRef<{ pointer: number; x: number; width: number } | null>(null);
  const [availableWidth, setAvailableWidth] = useState(minimumChatSpace + defaultWidth);
  const [preferredWidth, setPreferredWidth] = useState(getPreferredWidth);

  useLayoutEffect(() => {
    const layout = panelRef.current?.parentElement;
    if (!layout) return;
    const measure = () => {
      if (layout.clientWidth > 0) setAvailableWidth(layout.clientWidth);
    };
    const observer = new ResizeObserver(measure);
    measure();
    observer.observe(layout);
    return () => observer.disconnect();
  }, []);

  const overlay = availableWidth < minimumChatSpace + minWidth;
  const upperWidth = Math.min(maxWidth, overlay ? availableWidth : availableWidth - minimumChatSpace);
  const lowerWidth = Math.min(minWidth, upperWidth);
  const clamp = (value: number) => Math.round(Math.min(upperWidth, Math.max(lowerWidth, value)));
  const width = clamp(preferredWidth);

  const saveWidth = (value: number) => {
    setPreferredWidth(value);
    try {
      window.localStorage.setItem(widthPreference, String(value));
    } catch {
      // Resizing still works for the current session.
    }
  };

  return (
    <aside
      id="room-side-panel"
      ref={panelRef}
      aria-label="Room details"
      style={{ width }}
      className={cn(
        "relative h-full min-h-0 min-w-0 shrink-0 border-l bg-card",
        overlay && "absolute inset-y-0 right-0 z-20 shadow-xl",
      )}
    >
      <div
        role="separator"
        aria-label="Resize room panel"
        aria-orientation="vertical"
        aria-controls="room-side-panel"
        aria-valuemin={lowerWidth}
        aria-valuemax={upperWidth}
        aria-valuenow={width}
        aria-valuetext={width + " pixels"}
        tabIndex={0}
        title="Drag to resize · double-click to reset"
        className="absolute inset-y-0 -left-1 z-10 w-2 cursor-col-resize touch-none select-none outline-none hover:bg-primary/30 focus-visible:bg-primary/45"
        onPointerDown={(event) => {
          if (event.button !== 0) return;
          event.preventDefault();
          event.currentTarget.focus();
          event.currentTarget.setPointerCapture(event.pointerId);
          drag.current = { pointer: event.pointerId, x: event.clientX, width };
        }}
        onPointerMove={(event) => {
          const start = drag.current;
          if (start?.pointer === event.pointerId) setPreferredWidth(clamp(start.width + start.x - event.clientX));
        }}
        onPointerUp={(event) => {
          const start = drag.current;
          if (start?.pointer !== event.pointerId) return;
          drag.current = null;
          saveWidth(clamp(start.width + start.x - event.clientX));
        }}
        onLostPointerCapture={() => { drag.current = null; }}
        onDoubleClick={() => saveWidth(defaultWidth)}
        onKeyDown={(event) => {
          let next: number;
          switch (event.key) {
            case "ArrowLeft": next = width + 24; break;
            case "ArrowRight": next = width - 24; break;
            case "Home": next = lowerWidth; break;
            case "End": next = upperWidth; break;
            default: return;
          }
          event.preventDefault();
          saveWidth(clamp(next));
        }}
      />

      <Tabs defaultValue="state" activationMode="manual" className="flex h-full min-h-0 min-w-0 flex-col">
        <div className="flex shrink-0 items-center gap-2 border-b px-2.5 py-2">
          <TabsList aria-label="Room details" className="h-8 min-w-0 flex-1 justify-start">
            <TabsTrigger value="state" className="h-6 flex-1 gap-1.5 px-2 text-xs">
              <Brain className="h-3.5 w-3.5" aria-hidden="true" />
              State
            </TabsTrigger>
            <TabsTrigger value="changes" className="h-6 flex-1 gap-1.5 px-2 text-xs">
              <FileDiff className="h-3.5 w-3.5" aria-hidden="true" />
              File Changes
            </TabsTrigger>
          </TabsList>
          <Button type="button" size="icon" variant="ghost" className="h-8 w-8 shrink-0" aria-label="Close room panel" onClick={onClose}>
            <X className="h-4 w-4" />
          </Button>
        </div>
        <TabsContent value="state" className="mt-0 min-h-0 flex-1 overflow-hidden">
          <ScrollArea className="h-full p-4">{children}</ScrollArea>
        </TabsContent>
        <TabsContent value="changes" className="mt-0 min-h-0 min-w-0 flex-1 overflow-hidden">
          <RoomFileChanges key={roomId + "\0" + (workDir ?? "")} client={client} roomId={roomId} workDir={workDir} revision={revision} />
        </TabsContent>
      </Tabs>
    </aside>
  );
}
