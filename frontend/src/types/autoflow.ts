export type ExecutionStatus =
  | "pending"
  | "running"
  | "completed"
  | "failed"
  | "cancelled";

export type NodeExecutionStatus =
  | "pending"
  | "running"
  | "completed"
  | "failed"
  | "skipped"
  | "cancelled";

export interface NodeMetadata {
  node_type: string;
  display_name: string;
  description: string;
  category: string;
  output_ports: string[];
  config_schema: Record<string, unknown>;
}

export interface WorkflowNode {
  id: string;
  node_type: string;
  label: string;
  position_x: number;
  position_y: number;
  config: Record<string, unknown>;
}

export interface WorkflowEdge {
  id: string;
  source_node_id: string;
  source_handle: string;
  target_node_id: string;
  target_handle: string;
}

export interface Workflow {
  id: string;
  name: string;
  description: string;
  nodes: WorkflowNode[];
  edges: WorkflowEdge[];
  created_at: string;
  updated_at: string;
}

export interface WorkflowSummary {
  id: string;
  name: string;
  description: string;
  node_count: number;
  created_at: string;
  updated_at: string;
}

export interface UpsertWorkflowRequest {
  name: string;
  description: string;
  nodes: WorkflowNode[];
  edges: WorkflowEdge[];
}

export interface ValidationIssue {
  code: string;
  node_id: string | null;
  message: string;
}

export interface ValidateWorkflowResponse {
  valid: boolean;
  errors: ValidationIssue[];
}

export interface ExecuteWorkflowResponse {
  execution_id: string;
  workflow_id: string;
  status: ExecutionStatus;
  created_at: string;
}

export interface Execution {
  id: string;
  workflow_id: string;
  status: ExecutionStatus;
  trigger_payload: unknown;
  error_message: string | null;
  started_at: string | null;
  finished_at: string | null;
  created_at: string;
}

export interface NodeExecution {
  id: string;
  execution_id: string;
  node_id: string;
  node_type: string;
  node_label: string;
  status: NodeExecutionStatus;
  input: unknown;
  output: unknown;
  error_message: string | null;
  started_at: string | null;
  finished_at: string | null;
}

export interface ExecutionDetail extends Execution {
  node_executions: NodeExecution[];
}

export interface CancelExecutionResponse {
  execution_id: string;
  status: string;
}

export type ExecutionEventType =
  | "execution_started"
  | "node_started"
  | "node_completed"
  | "node_skipped"
  | "node_failed"
  | "node_cancelled"
  | "execution_completed"
  | "execution_failed"
  | "execution_cancelled";

export interface ExecutionEvent {
  execution_id: string;
  event_seq: number;
  event_type: ExecutionEventType;
  node_id: string | null;
  payload: Record<string, unknown>;
  created_at: string;
}

export interface ApiErrorEnvelope {
  error: {
    code: string;
    message: string;
    details?: ValidationIssue[];
  };
}
