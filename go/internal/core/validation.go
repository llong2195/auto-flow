package core

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// ValidateWorkflowStructure validates the graph structure of a Workflow without requiring a NodeResolver.
//
// Checks performed:
//  1. Workflow must contain at least one node.
//  2. Node IDs and edge IDs must be non-empty and unique.
//  3. Edges must reference existing distinct nodes (no self-loops or dangling endpoints).
//  4. Workflow must contain at least one manual_trigger node with zero incoming edges.
//  5. Non-trigger nodes with zero incoming edges are flagged as orphan roots.
//  6. Graph must be acyclic (verified with Kahn's algorithm).
func ValidateWorkflowStructure(wf Workflow) error {
	var issues []ValidationIssue
	validateStructureInto(wf, &issues)
	if len(issues) == 0 {
		return nil
	}
	return NewValidationError(issues)
}

// ValidateWorkflowWithResolver validates both the DAG structure of a Workflow and every
// node's type, configuration, and outgoing edge handles against the provided NodeResolver.
func ValidateWorkflowWithResolver(wf Workflow, resolver NodeResolver) error {
	var issues []ValidationIssue
	nodeOrder, nodeMap, validEdges := validateStructureInto(wf, &issues)
	validateNodesAndHandles(nodeOrder, nodeMap, validEdges, resolver, &issues)
	if len(issues) == 0 {
		return nil
	}
	return NewValidationError(issues)
}

func validateStructureInto(
	wf Workflow,
	issues *[]ValidationIssue,
) ([]string, map[string]WorkflowNode, []WorkflowEdge) {
	if len(wf.Nodes) == 0 {
		*issues = append(*issues, NewValidationIssue(
			ValidationEmptyWorkflow,
			nil,
			"workflow must contain at least one node",
		))
		return nil, map[string]WorkflowNode{}, nil
	}

	nodeOrder, nodeMap := collectUniqueNodes(wf.Nodes, issues)
	validEdges := collectValidEdges(wf.Edges, nodeMap, issues)
	checkTriggerAndDAG(nodeOrder, nodeMap, validEdges, issues)
	return nodeOrder, nodeMap, validEdges
}

func validateNodesAndHandles(
	nodeOrder []string,
	nodeMap map[string]WorkflowNode,
	validEdges []WorkflowEdge,
	resolver NodeResolver,
	issues *[]ValidationIssue,
) {
	portsByNode := make(map[string][]string, len(nodeMap))

	for _, id := range nodeOrder {
		node := nodeMap[id]
		var exec NodeExecutor
		var ok bool
		if resolver != nil {
			exec, ok = resolver.Get(node.NodeType)
		}
		if !ok {
			nodeID := id
			*issues = append(*issues, NewValidationIssue(
				ValidationUnknownNodeType,
				&nodeID,
				fmt.Sprintf("unknown node type '%s'", node.NodeType),
			))
			continue
		}

		cfg := node.Config
		if len(cfg) == 0 {
			cfg = json.RawMessage("{}")
		}
		if err := exec.ValidateConfig(cfg); err != nil {
			nodeID := id
			*issues = append(*issues, NewValidationIssue(
				ValidationInvalidNodeConfig,
				&nodeID,
				err.Error(),
			))
		}

		portsByNode[id] = exec.Metadata().OutputPorts
	}

	for _, edge := range validEdges {
		ports, ok := portsByNode[edge.SourceNodeID]
		if !ok {
			continue
		}
		if !slices.Contains(ports, edge.SourceHandle) {
			srcID := edge.SourceNodeID
			*issues = append(*issues, NewValidationIssue(
				ValidationInvalidSourceHandle,
				&srcID,
				fmt.Sprintf(
					"edge '%s' uses invalid source_handle '%s' for node '%s' (allowed: %s)",
					edge.ID,
					edge.SourceHandle,
					edge.SourceNodeID,
					strings.Join(ports, ", "),
				),
			))
		}
	}
}

func collectUniqueNodes(
	nodes []WorkflowNode,
	issues *[]ValidationIssue,
) ([]string, map[string]WorkflowNode) {
	nodeMap := make(map[string]WorkflowNode, len(nodes))
	nodeOrder := make([]string, 0, len(nodes))

	for _, node := range nodes {
		if strings.TrimSpace(node.ID) == "" {
			*issues = append(*issues, NewValidationIssue(
				ValidationEmptyNodeID,
				nil,
				"node id must not be empty",
			))
			continue
		}

		if _, exists := nodeMap[node.ID]; exists {
			nodeID := node.ID
			*issues = append(*issues, NewValidationIssue(
				ValidationDuplicateNodeID,
				&nodeID,
				fmt.Sprintf("duplicate node id '%s'", node.ID),
			))
			continue
		}

		nodeMap[node.ID] = node
		nodeOrder = append(nodeOrder, node.ID)
	}

	return nodeOrder, nodeMap
}

func collectValidEdges(
	edges []WorkflowEdge,
	nodeMap map[string]WorkflowNode,
	issues *[]ValidationIssue,
) []WorkflowEdge {
	seenEdgeIDs := make(map[string]struct{}, len(edges))
	validEdges := make([]WorkflowEdge, 0, len(edges))

	for _, edge := range edges {
		if strings.TrimSpace(edge.ID) == "" {
			*issues = append(*issues, NewValidationIssue(
				ValidationEmptyEdgeID,
				nil,
				"edge id must not be empty",
			))
		} else if _, dup := seenEdgeIDs[edge.ID]; dup {
			*issues = append(*issues, NewValidationIssue(
				ValidationDuplicateEdgeID,
				nil,
				fmt.Sprintf("duplicate edge id '%s'", edge.ID),
			))
		} else {
			seenEdgeIDs[edge.ID] = struct{}{}
		}

		_, sourceExists := nodeMap[edge.SourceNodeID]
		_, targetExists := nodeMap[edge.TargetNodeID]
		if !sourceExists || !targetExists {
			*issues = append(*issues, NewValidationIssue(
				ValidationUnknownEdgeNode,
				nil,
				fmt.Sprintf(
					"edge '%s' references unknown node(s): '%s' -> '%s'",
					edge.ID,
					edge.SourceNodeID,
					edge.TargetNodeID,
				),
			))
			continue
		}

		if edge.SourceNodeID == edge.TargetNodeID {
			srcID := edge.SourceNodeID
			*issues = append(*issues, NewValidationIssue(
				ValidationSelfLoop,
				&srcID,
				fmt.Sprintf("edge '%s' creates a self-loop on node '%s'", edge.ID, edge.SourceNodeID),
			))
			continue
		}

		validEdges = append(validEdges, edge)
	}

	return validEdges
}

func checkTriggerAndDAG(
	nodeOrder []string,
	nodeMap map[string]WorkflowNode,
	validEdges []WorkflowEdge,
	issues *[]ValidationIssue,
) {
	inDegree := make(map[string]int, len(nodeMap))
	adjacency := make(map[string][]string, len(nodeMap))

	for _, id := range nodeOrder {
		inDegree[id] = 0
	}

	for _, edge := range validEdges {
		inDegree[edge.TargetNodeID]++
		adjacency[edge.SourceNodeID] = append(adjacency[edge.SourceNodeID], edge.TargetNodeID)
	}

	// Verify manual_trigger entry points and flag orphan root nodes.
	triggerCount := 0
	for _, id := range nodeOrder {
		node := nodeMap[id]
		deg := inDegree[id]
		if node.NodeType == ManualTriggerType {
			triggerCount++
			if deg > 0 {
				nodeID := id
				*issues = append(*issues, NewValidationIssue(
					ValidationTriggerHasIncomingEdge,
					&nodeID,
					fmt.Sprintf("manual_trigger node '%s' must not have incoming edges", id),
				))
			}
		} else if deg == 0 {
			nodeID := id
			*issues = append(*issues, NewValidationIssue(
				ValidationOrphanRootNode,
				&nodeID,
				fmt.Sprintf("node '%s' has no incoming edges and is not a manual_trigger", id),
			))
		}
	}

	if triggerCount == 0 {
		*issues = append(*issues, NewValidationIssue(
			ValidationMissingTrigger,
			nil,
			"workflow must contain at least one 'manual_trigger' node",
		))
	}

	// Kahn's algorithm: peel zero-in-degree nodes iteratively to detect cycles.
	queue := make([]string, 0, len(nodeOrder))
	for _, id := range nodeOrder {
		if inDegree[id] == 0 {
			queue = append(queue, id)
		}
	}

	visited := 0
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		visited++

		for _, next := range adjacency[current] {
			inDegree[next]--
			if inDegree[next] == 0 {
				queue = append(queue, next)
			}
		}
	}

	if visited < len(nodeMap) {
		var cycleNodes []string
		for id, deg := range inDegree {
			if deg > 0 {
				cycleNodes = append(cycleNodes, id)
			}
		}
		slices.Sort(cycleNodes)
		*issues = append(*issues, NewValidationIssue(
			ValidationCycleDetected,
			nil,
			fmt.Sprintf("workflow contains a cycle involving node(s): %s", strings.Join(cycleNodes, ", ")),
		))
	}
}
