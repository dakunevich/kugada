import { useEffect, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { apiUrl } from "@/lib/runtime-config";

export type StreamStatus = "connected" | "reconnecting" | "disconnected";

/**
 * Subscribes to /api/v1/stream (SSE) and invalidates cached React Query views
 * whenever the backend broadcasts topology_updated or after an HA pod reconnect.
 */
export function useLiveStream(): StreamStatus {
  const queryClient = useQueryClient();
  const [status, setStatus] = useState<StreamStatus>("reconnecting");

  useEffect(() => {
    if (typeof EventSource === "undefined") {
      setStatus("disconnected");
      return;
    }

    const es = new EventSource(apiUrl("/stream"));
    let hadConnectedOnce = false;

    const invalidateAll = () => {
      void queryClient.invalidateQueries({ queryKey: ["topology"] });
      void queryClient.invalidateQueries({ queryKey: ["discovery"] });
      void queryClient.invalidateQueries({ queryKey: ["resources"] });
      void queryClient.invalidateQueries({ queryKey: ["overview"] });
      void queryClient.invalidateQueries({ queryKey: ["diagnostics"] });
    };

    const onConnected = () => {
      setStatus("connected");
      if (hadConnectedOnce) {
        // Reconnected after pod restart/failover: immediately resync state.
        invalidateAll();
      }
      hadConnectedOnce = true;
    };

    const onTopologyUpdated = () => {
      invalidateAll();
    };

    es.addEventListener("connected", onConnected);
    es.addEventListener("topology_updated", onTopologyUpdated);
    es.onerror = () => {
      setStatus("reconnecting");
    };

    return () => {
      es.removeEventListener("connected", onConnected);
      es.removeEventListener("topology_updated", onTopologyUpdated);
      es.close();
    };
  }, [queryClient]);

  return status;
}
