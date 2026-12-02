import { useEffect, useState } from "react";
import { ApiClientError } from "./api/client";
import {
  useUpdateWorkflow,
  useValidateWorkflow,
  useWorkflow,
} from "./api/hooks";
import { ExecutionPanel } from "./components/ExecutionPanel";
import { NodeInspector } from "./components/NodeInspector";
import { NodePalette } from "./components/NodePalette";
import { WorkflowCanvas } from "./components/WorkflowCanvas";
import { WorkflowSidebar } from "./components/WorkflowSidebar";
import { useExecutionEvents } from "./hooks/useExecutionEvents";
import { useEditorStore } from "./store/editorStore";
import {
  fromReactFlowEdges,
  fromReactFlowNodes,
} from "./utils/flowAdapter";

type RightTab = "inspector" | "execution";

export function App() {
  const activeWorkflowId = useEditorStore((s) => s.activeWorkflowId);
  const activeExecutionId = useEditorStore((s) => s.activeExecutionId);
  const workflowName = useEditorStore((s) => s.workflowName);
  const workflowDescription = useEditorStore((s) => s.workflowDescription);
  const nodes = useEditorStore((s) => s.nodes);
  const edges = useEditorStore((s) => s.edges);
  const dirty = useEditorStore((s) => s.dirty);
  const validationIssues = useEditorStore((s) => s.validationIssues);
  const selectedNodeId = useEditorStore((s) => s.selectedNodeId);

  const loadWorkflow = useEditorStore((s) => s.loadWorkflow);
  const setWorkflowMeta = useEditorStore((s) => s.setWorkflowMeta);
  const setValidationIssues = useEditorStore((s) => s.setValidationIssues);
  const markClean = useEditorStore((s) => s.markClean);

  const workflowQuery = useWorkflow(activeWorkflowId);
  const updateMut = useUpdateWorkflow();
  const validateMut = useValidateWorkflow();

  useExecutionEvents(activeExecutionId, activeWorkflowId);

  const [rightTab, setRightTab] = useState<RightTab>("inspector");
  const [banner, setBanner] = useState<{
    kind: "ok" | "error";
    text: string;
  } | null>(null);

  useEffect(() => {
    if (workflowQuery.data) {
      loadWorkflow(workflowQuery.data);
      setBanner(null);
    }
  }, [workflowQuery.data, loadWorkflow]);

  useEffect(() => {
    if (selectedNodeId) {
      setRightTab("inspector");
    }
  }, [selectedNodeId]);

  const saveCurrentWorkflow = async (): Promise<boolean> => {
    if (!activeWorkflowId) return false;
    setBanner(null);
    try {
      await updateMut.mutateAsync({
        id: activeWorkflowId,
        body: {
          name: workflowName,
          description: workflowDescription,
          nodes: fromReactFlowNodes(nodes),
          edges: fromReactFlowEdges(edges),
        },
      });
      markClean();
      setBanner({ kind: "ok", text: "Đã lưu workflow xuống SQLite." });
      return true;
    } catch (err) {
      if (err instanceof ApiClientError && err.details.length > 0) {
        setValidationIssues(err.details);
      }
      setBanner({
        kind: "error",
        text: err instanceof Error ? err.message : "Lỗi khi lưu workflow",
      });
      return false;
    }
  };

  const handleValidate = async () => {
    if (!activeWorkflowId) return;
    if (dirty) {
      const saved = await saveCurrentWorkflow();
      if (!saved) return;
    }

    try {
      const res = await validateMut.mutateAsync(activeWorkflowId);
      setValidationIssues(res.errors);
      if (res.valid) {
        setBanner({ kind: "ok", text: "Workflow hợp lệ (DAG & config OK)." });
      } else {
        setBanner({
          kind: "error",
          text: `Phát hiện ${res.errors.length} lỗi validation.`,
        });
      }
    } catch (err) {
      setBanner({
        kind: "error",
        text: err instanceof Error ? err.message : "Lỗi validate workflow",
      });
    }
  };

  return (
    <div className="app-shell">
      <header className="topbar">
        <div className="brand">
          <span className="brand-dot" />
          <strong>AutoFlow</strong>
        </div>

        {activeWorkflowId ? (
          <div className="toolbar-controls">
            <input
              type="text"
              className="wf-name-input"
              value={workflowName}
              onChange={(e) =>
                setWorkflowMeta(e.target.value, workflowDescription)
              }
              placeholder="Tên workflow"
            />
            {dirty && <span className="dirty-pill">Chưa lưu</span>}

            <button
              type="button"
              className="btn"
              onClick={saveCurrentWorkflow}
              disabled={updateMut.isPending}
            >
              {updateMut.isPending ? "Đang lưu..." : "Save"}
            </button>

            <button
              type="button"
              className="btn"
              onClick={handleValidate}
              disabled={validateMut.isPending}
            >
              Validate
            </button>

            <button
              type="button"
              className="btn btn-primary"
              onClick={() => setRightTab("execution")}
            >
              Run & History
            </button>
          </div>
        ) : (
          <div className="muted-xs">Chọn hoặc tạo Workflow để bắt đầu</div>
        )}
      </header>

      {banner && (
        <div className={`top-banner banner-${banner.kind}`}>
          <span>{banner.text}</span>
          {validationIssues.length > 0 && (
            <span className="banner-details">
              {validationIssues
                .map((i) => `${i.code}${i.node_id ? ` (${i.node_id})` : ""}: ${i.message}`)
                .join(" | ")}
            </span>
          )}
          <button
            type="button"
            className="btn-icon-danger"
            onClick={() => setBanner(null)}
          >
            ×
          </button>
        </div>
      )}

      <div className="workspace-grid">
        <aside className="left-sidebar">
          <WorkflowSidebar />
          <NodePalette />
        </aside>

        <main className="center-canvas">
          <WorkflowCanvas />
        </main>

        <aside className="right-panel">
          <div className="tabs">
            <button
              type="button"
              className={`tab-btn ${rightTab === "inspector" ? "active" : ""}`}
              onClick={() => setRightTab("inspector")}
            >
              Inspector
            </button>
            <button
              type="button"
              className={`tab-btn ${rightTab === "execution" ? "active" : ""}`}
              onClick={() => setRightTab("execution")}
            >
              Executions
            </button>
          </div>

          <div className="right-panel-content">
            {rightTab === "inspector" ? (
              <NodeInspector />
            ) : (
              <ExecutionPanel onEnsureSaved={saveCurrentWorkflow} />
            )}
          </div>
        </aside>
      </div>
    </div>
  );
}
