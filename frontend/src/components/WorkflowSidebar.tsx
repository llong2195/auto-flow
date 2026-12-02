import { useState } from "react";
import {
  useCreateWorkflow,
  useDeleteWorkflow,
  useWorkflows,
} from "../api/hooks";
import { useEditorStore } from "../store/editorStore";

export function WorkflowSidebar() {
  const { data: workflows, isLoading, error } = useWorkflows();
  const createMut = useCreateWorkflow();
  const deleteMut = useDeleteWorkflow();

  const activeWorkflowId = useEditorStore((s) => s.activeWorkflowId);
  const loadWorkflow = useEditorStore((s) => s.loadWorkflow);
  const resetEditor = useEditorStore((s) => s.resetEditor);

  const [newName, setNewName] = useState("");
  const [creating, setCreating] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = newName.trim();
    if (!trimmed) return;
    setActionError(null);

    try {
      const created = await createMut.mutateAsync({
        name: trimmed,
        description: "",
        nodes: [
          {
            id: "node_1",
            node_type: "manual_trigger",
            label: "Manual Trigger",
            position_x: 120,
            position_y: 160,
            config: {},
          },
        ],
        edges: [],
      });
      setNewName("");
      setCreating(false);
      loadWorkflow(created);
    } catch (err) {
      setActionError(
        err instanceof Error ? err.message : "Không thể tạo workflow",
      );
    }
  };

  const handleDelete = async (id: string, name: string) => {
    setActionError(null);
    try {
      await deleteMut.mutateAsync(id);
      if (activeWorkflowId === id) {
        resetEditor();
      }
    } catch (err) {
      setActionError(
        err instanceof Error
          ? `Không thể xóa "${name}": ${err.message}`
          : "Lỗi khi xóa workflow",
      );
    }
  };

  return (
    <section className="sidebar-section">
      <div className="section-header">
        <h2>Workflows</h2>
        <button
          type="button"
          className="btn btn-sm btn-primary"
          onClick={() => setCreating((v) => !v)}
        >
          {creating ? "Đóng" : "+ Mới"}
        </button>
      </div>

      {creating && (
        <form onSubmit={handleCreate} className="new-workflow-form">
          <input
            type="text"
            placeholder="Tên workflow..."
            value={newName}
            onChange={(e) => setNewName(e.target.value)}
            autoFocus
          />
          <button
            type="submit"
            className="btn btn-sm btn-primary"
            disabled={createMut.isPending || !newName.trim()}
          >
            Tạo
          </button>
        </form>
      )}

      {actionError && <div className="alert alert-error">{actionError}</div>}
      {isLoading && <div className="muted">Đang tải danh sách...</div>}
      {error && (
        <div className="alert alert-error">
          Lỗi tải workflows: {(error as Error).message}
        </div>
      )}

      <ul className="workflow-list">
        {workflows?.map((wf) => (
          <li
            key={wf.id}
            className={`workflow-item ${wf.id === activeWorkflowId ? "active" : ""}`}
          >
            <button
              type="button"
              className="workflow-select-btn"
              onClick={() =>
                useEditorStore.setState({
                  activeWorkflowId: wf.id,
                  activeExecutionId: null,
                })
              }
            >
              <span className="workflow-title">{wf.name}</span>
              <span className="workflow-meta">{wf.node_count} nodes</span>
            </button>
            <button
              type="button"
              className="btn-icon-danger"
              title="Xóa workflow"
              onClick={() => handleDelete(wf.id, wf.name)}
              disabled={deleteMut.isPending}
            >
              ×
            </button>
          </li>
        ))}
        {workflows && workflows.length === 0 && (
          <li className="muted">Chưa có workflow nào. Bấm "+ Mới" để tạo.</li>
        )}
      </ul>
    </section>
  );
}
