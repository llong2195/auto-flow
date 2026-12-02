import { useNodeCatalog } from "../api/hooks";
import { useEditorStore } from "../store/editorStore";

const CATEGORY_BADGES: Record<string, string> = {
  trigger: "TRIGGER",
  action: "ACTION",
  logic: "LOGIC",
  utility: "UTILITY",
};

export function NodePalette() {
  const { data: catalog, isLoading, error } = useNodeCatalog();
  const activeWorkflowId = useEditorStore((s) => s.activeWorkflowId);
  const nodes = useEditorStore((s) => s.nodes);
  const addNode = useEditorStore((s) => s.addNode);

  const handleDragStart = (
    e: React.DragEvent<HTMLDivElement>,
    nodeType: string,
    label: string,
  ) => {
    e.dataTransfer.setData(
      "application/autoflow-node",
      JSON.stringify({ nodeType, label }),
    );
    e.dataTransfer.effectAllowed = "move";
  };

  const handleQuickAdd = (nodeType: string, label: string) => {
    if (!activeWorkflowId) return;
    const offset = (nodes.length % 6) * 40;
    addNode(nodeType, label, { x: 220 + offset, y: 140 + offset });
  };

  return (
    <section className="sidebar-section">
      <div className="section-header">
        <h2>Node Palette</h2>
        <span className="muted-xs">Kéo hoặc nhấn +</span>
      </div>

      {isLoading && <div className="muted">Đang tải node catalog...</div>}
      {error && (
        <div className="alert alert-error">Không tải được /api/nodes</div>
      )}

      <div className="palette-list">
        {catalog?.map((meta) => (
          <div
            key={meta.node_type}
            className={`palette-item category-${meta.category}`}
            draggable={Boolean(activeWorkflowId)}
            onDragStart={(e) =>
              handleDragStart(e, meta.node_type, meta.display_name)
            }
          >
            <div className="palette-item-info">
              <div className="palette-item-top">
                <span className="badge">
                  {CATEGORY_BADGES[meta.category] ?? meta.category}
                </span>
                <strong>{meta.display_name}</strong>
              </div>
              <p className="palette-desc">{meta.description}</p>
            </div>
            <button
              type="button"
              className="btn btn-sm"
              disabled={!activeWorkflowId}
              onClick={() => handleQuickAdd(meta.node_type, meta.display_name)}
              title="Thêm nhanh vào canvas"
            >
              +
            </button>
          </div>
        ))}
      </div>
    </section>
  );
}
