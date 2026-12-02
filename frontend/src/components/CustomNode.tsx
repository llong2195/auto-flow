import { Handle, Position, type Node, type NodeProps } from "@xyflow/react";
import { useNodeCatalog } from "../api/hooks";
import { useEditorStore } from "../store/editorStore";
import { buildCatalogLookup, type FlowNodeData } from "../utils/flowAdapter";

export function CustomNode({
  id,
  data,
  selected,
}: NodeProps<Node<FlowNodeData>>) {
  const { data: catalog } = useNodeCatalog();
  const validationIssues = useEditorStore((s) => s.validationIssues);
  const liveStatus = useEditorStore((s) => s.liveNodeStatuses[id]);

  const meta = catalog ? buildCatalogLookup(catalog)[data.nodeType] : undefined;
  const category = meta?.category ?? "utility";
  const outputPorts = meta?.output_ports ?? ["default"];
  const nodeIssues = validationIssues.filter((i) => i.node_id === id);

  return (
    <div
      className={`af-node category-${category} ${selected ? "selected" : ""} ${
        nodeIssues.length > 0 ? "has-error" : ""
      } ${liveStatus ? `exec-${liveStatus}` : ""}`}
    >
      {category !== "trigger" && (
        <Handle
          type="target"
          position={Position.Left}
          id="default"
          className="af-handle af-handle-target"
        />
      )}

      <div className="af-node-header">
        <span className="af-node-type">{data.nodeType}</span>
        <div className="af-node-badges">
          {liveStatus && (
            <span className={`status-pill status-${liveStatus}`}>
              {liveStatus === "running" ? "⟳ running" : liveStatus}
            </span>
          )}
          {nodeIssues.length > 0 && (
            <span
              className="af-node-err-dot"
              title={nodeIssues.map((i) => i.message).join("; ")}
            >
              !
            </span>
          )}
        </div>
      </div>

      <div className="af-node-label">{data.label}</div>

      {outputPorts.length === 1 ? (
        <Handle
          type="source"
          position={Position.Right}
          id={outputPorts[0]}
          className="af-handle af-handle-source"
        />
      ) : (
        <div className="af-node-ports">
          {outputPorts.map((port, idx) => {
            const topPct = outputPorts.length === 2 ? (idx === 0 ? 36 : 70) : 50;
            return (
              <div
                key={port}
                className={`af-port-row port-${port}`}
                style={{ top: `${topPct}%` }}
              >
                <span className="af-port-label">{port}</span>
                <Handle
                  type="source"
                  position={Position.Right}
                  id={port}
                  className={`af-handle af-handle-source port-${port}`}
                />
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}
