import { useCallback, useEffect, useState } from "react";
import type { QClient } from "@/client/api";
import type { RoomSummary } from "@/client/types";

export function useRoomsList(client: QClient) {
  const [rooms, setRooms] = useState<RoomSummary[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    let active = true;
    void client
      .listRooms()
      .then((res) => {
        if (!active) return;
        setRooms(res.items);
        setLoaded(true);
        setError("");
      })
      .catch((err) => {
        if (!active) return;
        setLoaded(true);
        setError(err instanceof Error ? err.message : "Failed to load rooms");
      });
    return () => {
      active = false;
    };
  }, [client]);

  const refreshRooms = useCallback(async (): Promise<RoomSummary[]> => {
    try {
      const res = await client.listRooms();
      setRooms(res.items);
      setLoaded(true);
      setError("");
      return res.items;
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load rooms");
      return [];
    }
  }, [client]);

  return {
    rooms,
    loaded,
    error,
    refreshRooms,
    clearError: () => setError(""),
  };
}
