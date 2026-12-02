import { useState } from "react";
import { ApiClientError } from "../api/client";
import {
  useCancelExecution,
  useExecuteWorkflow,
  useExecutionDetail,
  useWorkflowExecutions,
} from "../api/hooks";
import { useEditorStore } from "../store/editorStore";

interface ExecutionPanelProps {
  onEnsureSaved: () => Promise<boolean>;
}

export function ExecutionPanel({ onEnsureSaved }: ExecutionPanelProps) {
  const activeWorkflowId = useEditorStore((s) => s.activeWorkflowId);
  const activeExecutionId = useEditorStore((s) => s.activeExecutionId);
  const liveExecutionStatus = useEditorStore((s) => s.liveExecutionStatus);
  const liveEvents = useEditorStore((s) => s.liveEvents);
  const sseConnected = useEditorStore((s) => s.sseConnected);
  const setActiveExecutionId = useEditorStore((s) => s.setActiveExecutionId);
  const setValidationIssues = useEditorStore((s) => s.setValidationIssues);

  const [payloadText, setPayloadText] = useState('{ "user": "an" }');
  const [execError, setExecError] = useState<string | null>(null);

  const executionsQuery = useWorkflowExecutions(activeWorkflowId);
  const detailQuery = useExecutionDetail(activeExecutionId);
  const executeMut = useExecuteWorkflow();
  const cancelMut = useCancelExecution();

  if (!activeWorkflowId) {
    return (
      <div className="muted">Chọn hoặc tạo workflow để chạy và xem lịch sử.</div>
    );
  }

  const handleExecute = async () => {
    setExecError(null);

    let parsedPayload: unknown = undefined;
    if (payloadText.trim()) {
      try {
        parsedPayload = JSON.parse(payloadText);
      } catch {
        setExecError("Trigger Payload không phải JSON hợp lệ.");
        return;
      }
    }

    const saved = await onEnsureSaved();
    if (!saved) return;

    try {
      const res = await executeMut.mutateAsync({
        id: activeWorkflowId,
        payload: parsedPayload,
      });
      setValidationIssues([]);
      setActiveExecutionId(res.execution_id);
    } catch (err) {
      if (err instanceof ApiClientError && err.details.length > 0) {
        setValidationIssues(err.details);
      }
      setExecError(
        err instanceof Error ? err.message : "Không thể thực thi workflow",
      );
    }
  };

  const detail = detailQuery.data;
  const effectiveStatus = liveExecutionStatus ?? detail?.status ?? null;
  const isRunning =
    effectiveStatus === "pending" || effectiveStatus === "running";

  return (
    <div className="execution-panel">
      <div className="exec-trigger-box">
        <label className="field">
          <span>Trigger Payload (JSON tùy chọn)</span>
          <textarea
            rows={3}
            value={payloadText}
            onChange={(e) => setPayloadText(e.target.value)}
          />
        </label>

        <div className="exec-actions">
          <button
            type="button"
            className="btn btn-primary"
            onClick={handleExecute}
            disabled={executeMut.isPending}
          >
            {executeMut.isPending ? "Đang gửi..." : "▶ Execute"}
          </button>

          {activeExecutionId && isRunning && (
            <button
              type="button"
              className="btn btn-danger"
              onClick={() => cancelMut.mutate(activeExecutionId)}
              disabled={cancelMut.isPending}
            >
              ■ Cancel
            </button>
          )}

          {sseConnected && <span className="live-dot">SSE Live</span>}
        </div>

        {execError && <div className="alert alert-error">{execError}</div>}
      </div>

      {liveEvents.length > 0 && (
        <div className="exec-section">
          <div className="section-header">
            <h3>Live Event Timeline</h3>
            <span className="muted-xs">{liveEvents.length} events</span>
          </div>
          <ul className="event-timeline">
            {liveEvents.map((ev) => (
              <li key={ev.event_seq} className="event-item">
                <span className="event-seq">#{ev.event_seq}</span>
                <span className="event-name">{ev.event_type}</span>
                {ev.node_id && (
                  <span className="muted-xs">({ev.node_id})</span>
                )}
              </li>
            ))}
          </ul>
        </div>
      )}

      <div className="exec-section">
        <div className="section-header">
          <h3>Lịch sử chạy</h3>
          <button
            type="button"
            className="btn btn-sm"
            onClick={() => executionsQuery.refetch()}
          >
            Làm mới
          </button>
        </div>

        <ul className="exec-history-list">
          {executionsQuery.data?.map((ex) => (
            <li key={ex.id}>
              <button
                type="button"
                className={`exec-history-item ${
                  ex.id === activeExecutionId ? "active" : ""
                }`}
                onClick={() => setActiveExecutionId(ex.id)}
              >
                <span className={`status-pill status-${ex.status}`}>
                  {ex.status}
                </span>
                <span className="exec-time">
                  {new Date(ex.created_at).toLocaleTimeString()}
                </span>
              </button>
            </li>
          ))}
          {executionsQuery.data?.length === 0 && (
            <li className="muted">Chưa có lần chạy nào.</li>
          )}
        </ul>
      </div>

      {detail && (
        <div className="exec-section">
          <div className="section-header">
            <h3>Chi tiết Execution</h3>
            <span className={`status-pill status-${detail.status}`}>
              {detail.status}
            </span>
          </div>

          {detail.error_message && (
            <div className="alert alert-error">{detail.error_message}</div>
          )}

          <div className="node-exec-list">
            {detail.node_executions.map((ne) => (
              <div key={ne.id} className="node-exec-card">
                <div className="node-exec-top">
                  <strong>{ne.node_label}</strong>
                  <span className={`status-pill status-${ne.status}`}>
                    {ne.status}
                  </span>
                </div>
                <div className="muted-xs">
                  {ne.node_id} ({ne.node_type})
                </div>

                {ne.error_message && (
                  <div className="field-error">{ne.error_message}</div>
                )}

                {ne.output !== null && ne.output !== undefined && (
                  <details>
                    <summary>Output JSON</summary>
                    <pre className="json-pre">
                      {JSON.stringify(ne.output, null, 2)}
                    </pre>
                  </details>
                )}

                {ne.input !== null && ne.input !== undefined && (
                  <details>
                    <summary>Input JSON</summary>
                    <pre className="json-pre">
                      {JSON.stringify(ne.input, null, 2)}
                    </pre>
                  </details>
                )}
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}
