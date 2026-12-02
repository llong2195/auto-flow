import {
  Background,
  Controls,
  MiniMap,
  ReactFlow,
  ReactFlowProvider,
  useReactFlow,
} from "@xyflow/react";
import "@xyflow/react/dist/style.css";
import { useCallback } from "react";
import { useEditorStore } from "../store/editorStore";
import { CustomNode } from "./CustomNode";

const nodeTypes = {
  autoflowNode: CustomNode,
};

function CanvasInner() {
  const { screenToFlowPosition } = useReactFlow();

  const activeWorkflowId = useEditorStore((s) => s.activeWorkflowId);
  const nodes = useEditorStore((s) => s.nodes);
  const edges = useEditorStore((s) => s.edges);
  const onNodesChange = useEditorStore((s) => s.onNodesChange);
  const onEdgesChange = useEditorStore((s) => s.onEdgesChange);
  const onConnect = useEditorStore((s) => s.onConnect);
  const addNode = useEditorStore((s) => s.addNode);
  const selectNode = useEditorStore((s) => s.selectNode);

  const onDragOver = useCallback((e: React.DragEvent<HTMLDivElement>) => {
    e.preventDefault();
    e.dataTransfer.dropEffect = "move";
  }, []);

  const onDrop = useCallback(
    (e: React.DragEvent<HTMLDivElement>) => {
      e.preventDefault();
      if (!activeWorkflowId) return;

      const raw = e.dataTransfer.getData("application/autoflow-node");
      if (!raw) return;

      try {
        const parsed = JSON.parse(raw) as { nodeType: string; label: string };
        const position = screenToFlowPosition({
          x: e.clientX,
          y: e.clientY,
        });
        addNode(parsed.nodeType, parsed.label, position);
      } catch {
        // Ignore invalid drag payload
      }
    },
    [activeWorkflowId, addNode, screenToFlowPosition],
  );

  if (!activeWorkflowId) {
    return (
      <div className="empty-canvas">
        <h3>Chào mừng đến với AutoFlow</h3>
        <p>
          Chọn một workflow ở thanh bên trái hoặc bấm <strong>+ Mới</strong>{" "}
          để bắt đầu thiết kế DAG.
        </p>
      </div>
    );
  }

  return (
    <div className="canvas-wrapper" onDragOver={onDragOver} onDrop={onDrop}>
      <ReactFlow
        nodes={nodes}
        edges={edges}
        nodeTypes={nodeTypes}
        onNodesChange={onNodesChange}
        onEdgesChange={onEdgesChange}
        onConnect={onConnect}
        onNodeClick={(_evt, node) => selectNode(node.id)}
        onPaneClick={() => selectNode(null)}
        fitView
        deleteKeyCode={["Backspace", "Delete"]}
      >
        <Background gap={18} size={1} color="#2c3446" />
        <Controls />
        <MiniMap
          nodeColor="#3b82f6"
          maskColor="rgba(15, 23, 42, 0.7)"
          style={{ background: "#111827" }}
        />
      </ReactFlow>
    </div>
  );
}

export function WorkflowCanvas() {
  return (
    <ReactFlowProvider>
      <CanvasInner />
    </ReactFlowProvider>
  );
}
