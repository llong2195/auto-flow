import {
  addEdge,
  applyEdgeChanges,
  applyNodeChanges,
  type Connection,
  type Edge,
  type EdgeChange,
  type Node,
  type NodeChange,
} from "@xyflow/react";
import { create } from "zustand";
import type { ValidationIssue, Workflow } from "../types/autoflow";
import {
  defaultConfigForNode,
  type FlowNodeData,
  toReactFlowEdges,
  toReactFlowNodes,
} from "../utils/flowAdapter";

interface EditorState {
  activeWorkflowId: string | null;
  workflowName: string;
  workflowDescription: string;
  nodes: Node<FlowNodeData>[];
  edges: Edge[];
  selectedNodeId: string | null;
  dirty: boolean;
  validationIssues: ValidationIssue[];
  activeExecutionId: string | null;

  loadWorkflow: (wf: Workflow) => void;
  resetEditor: () => void;
  setWorkflowMeta: (name: string, description: string) => void;
  onNodesChange: (changes: NodeChange<Node<FlowNodeData>>[]) => void;
  onEdgesChange: (changes: EdgeChange[]) => void;
  onConnect: (connection: Connection) => void;
  addNode: (
    nodeType: string,
    label: string,
    position: { x: number; y: number },
  ) => void;
  updateNodeData: (
    nodeId: string,
    patch: Partial<Pick<FlowNodeData, "label" | "config">>,
  ) => void;
  deleteNode: (nodeId: string) => void;
  selectNode: (nodeId: string | null) => void;
  setValidationIssues: (issues: ValidationIssue[]) => void;
  markClean: () => void;
  setActiveExecutionId: (executionId: string | null) => void;
}

function nextNodeId(nodes: Node[]): string {
  let idx = nodes.length + 1;
  const existing = new Set(nodes.map((n) => n.id));
  while (existing.has(`node_${idx}`)) {
    idx += 1;
  }
  return `node_${idx}`;
}

export const useEditorStore = create<EditorState>((set) => ({
  activeWorkflowId: null,
  workflowName: "",
  workflowDescription: "",
  nodes: [],
  edges: [],
  selectedNodeId: null,
  dirty: false,
  validationIssues: [],
  activeExecutionId: null,

  loadWorkflow: (wf) =>
    set({
      activeWorkflowId: wf.id,
      workflowName: wf.name,
      workflowDescription: wf.description,
      nodes: toReactFlowNodes(wf.nodes),
      edges: toReactFlowEdges(wf.edges),
      selectedNodeId: null,
      dirty: false,
      validationIssues: [],
      activeExecutionId: null,
    }),

  resetEditor: () =>
    set({
      activeWorkflowId: null,
      workflowName: "",
      workflowDescription: "",
      nodes: [],
      edges: [],
      selectedNodeId: null,
      dirty: false,
      validationIssues: [],
      activeExecutionId: null,
    }),

  setWorkflowMeta: (name, description) =>
    set({ workflowName: name, workflowDescription: description, dirty: true }),

  onNodesChange: (changes) =>
    set((state) => {
      const updated = applyNodeChanges(changes, state.nodes);
      const removedSelection =
        state.selectedNodeId !== null &&
        !updated.some((n) => n.id === state.selectedNodeId);
      const hasMutation = changes.some((c) => c.type !== "select");
      return {
        nodes: updated,
        selectedNodeId: removedSelection ? null : state.selectedNodeId,
        dirty: state.dirty || hasMutation,
      };
    }),

  onEdgesChange: (changes) =>
    set((state) => {
      const hasMutation = changes.some((c) => c.type !== "select");
      return {
        edges: applyEdgeChanges(changes, state.edges),
        dirty: state.dirty || hasMutation,
      };
    }),

  onConnect: (connection) =>
    set((state) => {
      const sourceHandle = connection.sourceHandle ?? "default";
      const targetHandle = connection.targetHandle ?? "default";
      const edgeId = `e_${connection.source}_${sourceHandle}_${connection.target}_${Date.now()}`;
      const newEdge: Edge = {
        ...connection,
        id: edgeId,
        sourceHandle,
        targetHandle,
        label: sourceHandle !== "default" ? sourceHandle : undefined,
      };
      return {
        edges: addEdge(newEdge, state.edges),
        dirty: true,
        validationIssues: [],
      };
    }),

  addNode: (nodeType, label, position) =>
    set((state) => {
      const id = nextNodeId(state.nodes);
      const newNode: Node<FlowNodeData> = {
        id,
        type: "autoflowNode",
        position,
        data: {
          nodeType,
          label,
          config: defaultConfigForNode(nodeType),
        },
      };
      return {
        nodes: [...state.nodes, newNode],
        selectedNodeId: id,
        dirty: true,
        validationIssues: [],
      };
    }),

  updateNodeData: (nodeId, patch) =>
    set((state) => ({
      nodes: state.nodes.map((n) =>
        n.id === nodeId ? { ...n, data: { ...n.data, ...patch } } : n,
      ),
      dirty: true,
      validationIssues: [],
    })),

  deleteNode: (nodeId) =>
    set((state) => ({
      nodes: state.nodes.filter((n) => n.id !== nodeId),
      edges: state.edges.filter(
        (e) => e.source !== nodeId && e.target !== nodeId,
      ),
      selectedNodeId:
        state.selectedNodeId === nodeId ? null : state.selectedNodeId,
      dirty: true,
      validationIssues: [],
    })),

  selectNode: (nodeId) => set({ selectedNodeId: nodeId }),

  setValidationIssues: (issues) => set({ validationIssues: issues }),

  markClean: () => set({ dirty: false }),

  setActiveExecutionId: (executionId) =>
    set({ activeExecutionId: executionId }),
}));
