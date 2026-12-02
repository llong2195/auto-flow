import type { Edge, Node } from "@xyflow/react";
import type {
  NodeMetadata,
  WorkflowEdge,
  WorkflowNode,
} from "../types/autoflow";

export interface FlowNodeData extends Record<string, unknown> {
  nodeType: string;
  label: string;
  config: Record<string, unknown>;
}

/**
 * Provides clean starter configs so newly dropped nodes have sensible defaults.
 */
export function defaultConfigForNode(
  nodeType: string,
): Record<string, unknown> {
  switch (nodeType) {
    case "manual_trigger":
      return {};
    case "http_request":
      return {
        method: "GET",
        url: "https://httpbin.org/get",
        timeout_ms: 10000,
      };
    case "condition":
      return {
        field: "status",
        operator: "equals",
        value: 200,
      };
    case "delay":
      return {
        duration_ms: 1000,
      };
    case "log":
      return {
        level: "info",
        message: "Workflow step completed: {{input}}",
      };
    default:
      return {};
  }
}

export function toReactFlowNodes(
  nodes: WorkflowNode[],
): Node<FlowNodeData>[] {
  return nodes.map((n) => ({
    id: n.id,
    type: "autoflowNode",
    position: { x: n.position_x, y: n.position_y },
    data: {
      nodeType: n.node_type,
      label: n.label,
      config: n.config ?? {},
    },
  }));
}

export function toReactFlowEdges(edges: WorkflowEdge[]): Edge[] {
  return edges.map((e) => ({
    id: e.id,
    source: e.source_node_id,
    sourceHandle: e.source_handle || "default",
    target: e.target_node_id,
    targetHandle: e.target_handle || "default",
    label:
      e.source_handle && e.source_handle !== "default"
        ? e.source_handle
        : undefined,
  }));
}

export function fromReactFlowNodes(
  nodes: Node<FlowNodeData>[],
): WorkflowNode[] {
  return nodes.map((n) => ({
    id: n.id,
    node_type: n.data.nodeType,
    label: n.data.label,
    position_x: n.position.x,
    position_y: n.position.y,
    config: n.data.config ?? {},
  }));
}

export function fromReactFlowEdges(edges: Edge[]): WorkflowEdge[] {
  return edges.map((e) => ({
    id: e.id,
    source_node_id: e.source,
    source_handle: e.sourceHandle ?? "default",
    target_node_id: e.target,
    target_handle: e.targetHandle ?? "default",
  }));
}

export function buildCatalogLookup(
  catalog: NodeMetadata[],
): Record<string, NodeMetadata> {
  const map: Record<string, NodeMetadata> = {};
  for (const item of catalog) {
    map[item.node_type] = item;
  }
  return map;
}
