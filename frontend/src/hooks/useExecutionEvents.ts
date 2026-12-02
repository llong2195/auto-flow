import { useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";
import { queryKeys } from "../api/hooks";
import { useEditorStore } from "../store/editorStore";
import type { ExecutionEvent, ExecutionEventType } from "../types/autoflow";

const SSE_EVENT_TYPES: ExecutionEventType[] = [
  "execution_started",
  "node_started",
  "node_completed",
  "node_skipped",
  "node_failed",
  "node_cancelled",
  "execution_completed",
  "execution_failed",
  "execution_cancelled",
];

const TERMINAL_EVENTS = new Set<ExecutionEventType>([
  "execution_completed",
  "execution_failed",
  "execution_cancelled",
]);

/**
 * Subscribes to `/api/executions/{id}/events` via browser `EventSource`,
 * updating Zustand live node/execution state and refreshing TanStack Query caches on completion.
 */
export function useExecutionEvents(
  executionId: string | null,
  workflowId: string | null,
) {
  const queryClient = useQueryClient();
  const clearLiveExecution = useEditorStore((s) => s.clearLiveExecution);
  const setSseConnected = useEditorStore((s) => s.setSseConnected);
  const applyExecutionEvent = useEditorStore((s) => s.applyExecutionEvent);

  useEffect(() => {
    if (!executionId) {
      clearLiveExecution();
      return;
    }

    clearLiveExecution();
    const source = new EventSource(`/api/executions/${executionId}/events`);

    source.onopen = () => {
      setSseConnected(true);
    };

    const handleEvent = (rawEvent: MessageEvent<string>) => {
      try {
        const parsed = JSON.parse(rawEvent.data) as ExecutionEvent;
        applyExecutionEvent(parsed);

        if (TERMINAL_EVENTS.has(parsed.event_type)) {
          setSseConnected(false);
          source.close();
          queryClient.invalidateQueries({
            queryKey: queryKeys.executionDetail(executionId),
          });
          if (workflowId) {
            queryClient.invalidateQueries({
              queryKey: queryKeys.executions(workflowId),
            });
          }
        }
      } catch {
        // Ignore malformed event payload
      }
    };

    for (const eventType of SSE_EVENT_TYPES) {
      source.addEventListener(eventType, handleEvent as EventListener);
    }

    source.onerror = () => {
      // Browser EventSource fires onerror when stream closes or fails.
      setSseConnected(false);
      source.close();
      queryClient.invalidateQueries({
        queryKey: queryKeys.executionDetail(executionId),
      });
    };

    return () => {
      setSseConnected(false);
      source.close();
    };
  }, [
    executionId,
    workflowId,
    queryClient,
    clearLiveExecution,
    setSseConnected,
    applyExecutionEvent,
  ]);
}
