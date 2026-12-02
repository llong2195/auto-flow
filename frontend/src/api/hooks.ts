import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { UpsertWorkflowRequest } from "../types/autoflow";
import {
  cancelExecution,
  createWorkflow,
  deleteWorkflow,
  executeWorkflow,
  fetchExecutionDetail,
  fetchNodes,
  fetchWorkflow,
  fetchWorkflowExecutions,
  fetchWorkflows,
  updateWorkflow,
  validateWorkflow,
} from "./client";

export const queryKeys = {
  nodes: ["nodes"] as const,
  workflows: ["workflows"] as const,
  workflow: (id: string) => ["workflow", id] as const,
  executions: (workflowId: string) => ["executions", workflowId] as const,
  executionDetail: (executionId: string) =>
    ["executionDetail", executionId] as const,
};

export function useNodeCatalog() {
  return useQuery({
    queryKey: queryKeys.nodes,
    queryFn: fetchNodes,
    staleTime: Infinity,
  });
}

export function useWorkflows() {
  return useQuery({
    queryKey: queryKeys.workflows,
    queryFn: fetchWorkflows,
  });
}

export function useWorkflow(id: string | null) {
  return useQuery({
    queryKey: id ? queryKeys.workflow(id) : ["workflow", "none"],
    queryFn: () => fetchWorkflow(id!),
    enabled: Boolean(id),
  });
}

export function useCreateWorkflow() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: UpsertWorkflowRequest) => createWorkflow(body),
    onSuccess: (created) => {
      qc.invalidateQueries({ queryKey: queryKeys.workflows });
      qc.setQueryData(queryKeys.workflow(created.id), created);
    },
  });
}

export function useUpdateWorkflow() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: UpsertWorkflowRequest }) =>
      updateWorkflow(id, body),
    onSuccess: (updated) => {
      qc.invalidateQueries({ queryKey: queryKeys.workflows });
      qc.setQueryData(queryKeys.workflow(updated.id), updated);
    },
  });
}

export function useDeleteWorkflow() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => deleteWorkflow(id),
    onSuccess: (_res, id) => {
      qc.invalidateQueries({ queryKey: queryKeys.workflows });
      qc.removeQueries({ queryKey: queryKeys.workflow(id) });
    },
  });
}

export function useValidateWorkflow() {
  return useMutation({
    mutationFn: (id: string) => validateWorkflow(id),
  });
}

export function useExecuteWorkflow() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, payload }: { id: string; payload?: unknown }) =>
      executeWorkflow(id, payload),
    onSuccess: (res) => {
      qc.invalidateQueries({ queryKey: queryKeys.executions(res.workflow_id) });
    },
  });
}

export function useWorkflowExecutions(workflowId: string | null) {
  return useQuery({
    queryKey: workflowId
      ? queryKeys.executions(workflowId)
      : ["executions", "none"],
    queryFn: () => fetchWorkflowExecutions(workflowId!),
    enabled: Boolean(workflowId),
  });
}

export function useExecutionDetail(executionId: string | null) {
  return useQuery({
    queryKey: executionId
      ? queryKeys.executionDetail(executionId)
      : ["executionDetail", "none"],
    queryFn: () => fetchExecutionDetail(executionId!),
    enabled: Boolean(executionId),
    // Temporary M5 refresh while active; replaced by SSE EventSource in Milestone 06.
    refetchInterval: (query) => {
      const status = query.state.data?.status;
      return status === "pending" || status === "running" ? 1000 : false;
    },
  });
}

export function useCancelExecution() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (executionId: string) => cancelExecution(executionId),
    onSuccess: (_res, executionId) => {
      qc.invalidateQueries({
        queryKey: queryKeys.executionDetail(executionId),
      });
      qc.invalidateQueries({ queryKey: ["executions"] });
    },
  });
}
