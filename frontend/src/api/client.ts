import type {
  ApiErrorEnvelope,
  CancelExecutionResponse,
  ExecuteWorkflowResponse,
  Execution,
  ExecutionDetail,
  NodeMetadata,
  UpsertWorkflowRequest,
  ValidateWorkflowResponse,
  ValidationIssue,
  Workflow,
  WorkflowSummary,
} from "../types/autoflow";

export class ApiClientError extends Error {
  readonly status: number;
  readonly code: string;
  readonly details: ValidationIssue[];

  constructor(
    status: number,
    code: string,
    message: string,
    details: ValidationIssue[] = [],
  ) {
    super(message);
    this.name = "ApiClientError";
    this.status = status;
    this.code = code;
    this.details = details;
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    ...init,
    headers: {
      "Content-Type": "application/json",
      ...(init?.headers ?? {}),
    },
  });

  if (res.status === 204) {
    return undefined as T;
  }

  const text = await res.text();
  const parsed = text ? (JSON.parse(text) as unknown) : null;

  if (!res.ok) {
    const errObj = parsed as ApiErrorEnvelope | null;
    if (errObj && errObj.error) {
      throw new ApiClientError(
        res.status,
        errObj.error.code,
        errObj.error.message,
        errObj.error.details ?? [],
      );
    }
    throw new ApiClientError(
      res.status,
      "HTTP_ERROR",
      `Request failed with status ${res.status}`,
    );
  }

  return parsed as T;
}

export async function fetchNodes(): Promise<NodeMetadata[]> {
  const data = await request<{ nodes: NodeMetadata[] }>("/api/nodes");
  return data.nodes;
}

export async function fetchWorkflows(): Promise<WorkflowSummary[]> {
  const data = await request<{ workflows: WorkflowSummary[] }>("/api/workflows");
  return data.workflows;
}

export async function fetchWorkflow(id: string): Promise<Workflow> {
  return request<Workflow>(`/api/workflows/${id}`);
}

export async function createWorkflow(
  body: UpsertWorkflowRequest,
): Promise<Workflow> {
  return request<Workflow>("/api/workflows", {
    method: "POST",
    body: JSON.stringify(body),
  });
}

export async function updateWorkflow(
  id: string,
  body: UpsertWorkflowRequest,
): Promise<Workflow> {
  return request<Workflow>(`/api/workflows/${id}`, {
    method: "PUT",
    body: JSON.stringify(body),
  });
}

export async function deleteWorkflow(id: string): Promise<void> {
  return request<void>(`/api/workflows/${id}`, {
    method: "DELETE",
  });
}

export async function validateWorkflow(
  id: string,
): Promise<ValidateWorkflowResponse> {
  return request<ValidateWorkflowResponse>(`/api/workflows/${id}/validate`, {
    method: "POST",
  });
}

export async function executeWorkflow(
  id: string,
  payload?: unknown,
): Promise<ExecuteWorkflowResponse> {
  return request<ExecuteWorkflowResponse>(`/api/workflows/${id}/execute`, {
    method: "POST",
    body: JSON.stringify(payload === undefined ? {} : { payload }),
  });
}

export async function fetchWorkflowExecutions(
  id: string,
): Promise<Execution[]> {
  const data = await request<{ executions: Execution[] }>(
    `/api/workflows/${id}/executions?limit=20&offset=0`,
  );
  return data.executions;
}

export async function fetchExecutionDetail(
  id: string,
): Promise<ExecutionDetail> {
  return request<ExecutionDetail>(`/api/executions/${id}`);
}

export async function cancelExecution(
  id: string,
): Promise<CancelExecutionResponse> {
  return request<CancelExecutionResponse>(`/api/executions/${id}/cancel`, {
    method: "POST",
  });
}
