package storage

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/autoflow/autoflow-go/internal/core"
	"github.com/google/uuid"
)

// WorkflowSummary is the lightweight workflow projection returned by GET /api/workflows.
type WorkflowSummary struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	NodeCount   int       `json:"node_count"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// WorkflowRepository provides SQLite-backed CRUD operations for Workflow definitions.
type WorkflowRepository struct {
	db *sql.DB
}

// Create inserts a new Workflow along with all of its nodes and edges in one transaction.
func (r *WorkflowRepository) Create(ctx context.Context, wf core.Workflow) (core.Workflow, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	err := withTx(ctx, r.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO workflows (id, name, description, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?)`,
			wf.ID.String(),
			wf.Name,
			wf.Description,
			formatTimestamp(wf.CreatedAt),
			formatTimestamp(wf.UpdatedAt),
		)
		if err != nil {
			return wrapDBErr("insert workflow", err)
		}
		return insertNodesAndEdges(ctx, tx, wf)
	})
	if err != nil {
		return core.Workflow{}, err
	}

	wf.Nodes = cloneNodes(wf.Nodes)
	wf.Edges = cloneEdges(wf.Edges)
	return wf, nil
}

// List returns all workflows ordered by updated_at DESC.
func (r *WorkflowRepository) List(ctx context.Context) ([]WorkflowSummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	rows, err := r.db.QueryContext(
		ctx,
		`SELECT w.id, w.name, w.description, COUNT(n.id) AS node_count, w.created_at, w.updated_at
		 FROM workflows w
		 LEFT JOIN workflow_nodes n ON n.workflow_id = w.id
		 GROUP BY w.id
		 ORDER BY w.updated_at DESC`,
	)
	if err != nil {
		return nil, wrapDBErr("list workflows", err)
	}
	defer rows.Close()

	summaries := make([]WorkflowSummary, 0)
	for rows.Next() {
		var (
			idStr        string
			name         string
			description  string
			nodeCount    int
			createdAtStr string
			updatedAtStr string
		)
		if err := rows.Scan(&idStr, &name, &description, &nodeCount, &createdAtStr, &updatedAtStr); err != nil {
			return nil, wrapDBErr("scan workflow summary", err)
		}

		id, err := parseUUID(idStr, "workflows.id")
		if err != nil {
			return nil, err
		}
		createdAt, err := parseTimestamp(createdAtStr, "workflows.created_at")
		if err != nil {
			return nil, err
		}
		updatedAt, err := parseTimestamp(updatedAtStr, "workflows.updated_at")
		if err != nil {
			return nil, err
		}

		summaries = append(summaries, WorkflowSummary{
			ID:          id,
			Name:        name,
			Description: description,
			NodeCount:   nodeCount,
			CreatedAt:   createdAt,
			UpdatedAt:   updatedAt,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, wrapDBErr("iterate workflow summaries", err)
	}

	return summaries, nil
}

// GetByID loads a full Workflow with its nodes and edges, returning ErrNotFound when absent.
func (r *WorkflowRepository) GetByID(ctx context.Context, id uuid.UUID) (core.Workflow, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	idStr := id.String()
	var (
		wfIDStr      string
		name         string
		description  string
		createdAtStr string
		updatedAtStr string
	)
	err := r.db.QueryRowContext(
		ctx,
		`SELECT id, name, description, created_at, updated_at
		 FROM workflows
		 WHERE id = ?`,
		idStr,
	).Scan(&wfIDStr, &name, &description, &createdAtStr, &updatedAtStr)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return core.Workflow{}, newNotFoundError("workflow", idStr)
		}
		return core.Workflow{}, wrapDBErr("get workflow", err)
	}

	wfID, err := parseUUID(wfIDStr, "workflows.id")
	if err != nil {
		return core.Workflow{}, err
	}
	createdAt, err := parseTimestamp(createdAtStr, "workflows.created_at")
	if err != nil {
		return core.Workflow{}, err
	}
	updatedAt, err := parseTimestamp(updatedAtStr, "workflows.updated_at")
	if err != nil {
		return core.Workflow{}, err
	}

	nodes, err := r.loadNodes(ctx, idStr)
	if err != nil {
		return core.Workflow{}, err
	}
	edges, err := r.loadEdges(ctx, idStr)
	if err != nil {
		return core.Workflow{}, err
	}

	return core.Workflow{
		ID:          wfID,
		Name:        name,
		Description: description,
		Nodes:       nodes,
		Edges:       edges,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}, nil
}

// Update atomically replaces a workflow's metadata, nodes, and edges while preserving
// its original created_at timestamp.
func (r *WorkflowRepository) Update(ctx context.Context, wf core.Workflow) (core.Workflow, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	idStr := wf.ID.String()
	var originalCreatedAt time.Time

	err := withTx(ctx, r.db, func(tx *sql.Tx) error {
		var createdAtStr string
		err := tx.QueryRowContext(ctx, "SELECT created_at FROM workflows WHERE id = ?", idStr).Scan(&createdAtStr)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return newNotFoundError("workflow", idStr)
			}
			return wrapDBErr("query existing workflow", err)
		}

		originalCreatedAt, err = parseTimestamp(createdAtStr, "workflows.created_at")
		if err != nil {
			return err
		}

		if _, err := tx.ExecContext(
			ctx,
			"UPDATE workflows SET name = ?, description = ?, updated_at = ? WHERE id = ?",
			wf.Name,
			wf.Description,
			formatTimestamp(wf.UpdatedAt),
			idStr,
		); err != nil {
			return wrapDBErr("update workflow", err)
		}

		// Delete edges before nodes to satisfy foreign-key constraints cleanly.
		if _, err := tx.ExecContext(ctx, "DELETE FROM workflow_edges WHERE workflow_id = ?", idStr); err != nil {
			return wrapDBErr("delete workflow edges", err)
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM workflow_nodes WHERE workflow_id = ?", idStr); err != nil {
			return wrapDBErr("delete workflow nodes", err)
		}

		return insertNodesAndEdges(ctx, tx, wf)
	})
	if err != nil {
		return core.Workflow{}, err
	}

	wf.CreatedAt = originalCreatedAt
	wf.Nodes = cloneNodes(wf.Nodes)
	wf.Edges = cloneEdges(wf.Edges)
	return wf, nil
}

// Delete removes a workflow unless it has an active (pending or running) execution.
func (r *WorkflowRepository) Delete(ctx context.Context, id uuid.UUID) error {
	if ctx == nil {
		ctx = context.Background()
	}

	idStr := id.String()
	return withTx(ctx, r.db, func(tx *sql.Tx) error {
		var activeCount int
		err := tx.QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM executions
			 WHERE workflow_id = ? AND status IN ('pending', 'running')`,
			idStr,
		).Scan(&activeCount)
		if err != nil {
			return wrapDBErr("check active executions", err)
		}
		if activeCount > 0 {
			return newConflictError("cannot delete workflow while an execution is running")
		}

		res, err := tx.ExecContext(ctx, "DELETE FROM workflows WHERE id = ?", idStr)
		if err != nil {
			return wrapDBErr("delete workflow", err)
		}
		rowsAffected, err := res.RowsAffected()
		if err != nil {
			return wrapDBErr("check deleted workflow rows", err)
		}
		if rowsAffected == 0 {
			return newNotFoundError("workflow", idStr)
		}
		return nil
	})
}

func (r *WorkflowRepository) loadNodes(ctx context.Context, workflowID string) ([]core.WorkflowNode, error) {
	rows, err := r.db.QueryContext(
		ctx,
		`SELECT id, node_type, label, position_x, position_y, config_json
		 FROM workflow_nodes
		 WHERE workflow_id = ?
		 ORDER BY rowid ASC`,
		workflowID,
	)
	if err != nil {
		return nil, wrapDBErr("load workflow nodes", err)
	}
	defer rows.Close()

	nodes := make([]core.WorkflowNode, 0)
	for rows.Next() {
		var (
			node       core.WorkflowNode
			configJSON string
		)
		if err := rows.Scan(&node.ID, &node.NodeType, &node.Label, &node.PositionX, &node.PositionY, &configJSON); err != nil {
			return nil, wrapDBErr("scan workflow node", err)
		}
		cfg, err := parseRequiredJSON(configJSON, "workflow_nodes.config_json")
		if err != nil {
			return nil, err
		}
		node.Config = cfg
		nodes = append(nodes, node)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapDBErr("iterate workflow nodes", err)
	}
	return nodes, nil
}

func (r *WorkflowRepository) loadEdges(ctx context.Context, workflowID string) ([]core.WorkflowEdge, error) {
	rows, err := r.db.QueryContext(
		ctx,
		`SELECT id, source_node_id, source_handle, target_node_id, target_handle
		 FROM workflow_edges
		 WHERE workflow_id = ?
		 ORDER BY rowid ASC`,
		workflowID,
	)
	if err != nil {
		return nil, wrapDBErr("load workflow edges", err)
	}
	defer rows.Close()

	edges := make([]core.WorkflowEdge, 0)
	for rows.Next() {
		var edge core.WorkflowEdge
		if err := rows.Scan(&edge.ID, &edge.SourceNodeID, &edge.SourceHandle, &edge.TargetNodeID, &edge.TargetHandle); err != nil {
			return nil, wrapDBErr("scan workflow edge", err)
		}
		edges = append(edges, edge)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapDBErr("iterate workflow edges", err)
	}
	return edges, nil
}

func insertNodesAndEdges(ctx context.Context, tx *sql.Tx, wf core.Workflow) error {
	wfID := wf.ID.String()

	for _, node := range wf.Nodes {
		configJSON, err := validateJSONOrDefault(node.Config, "{}", "workflow_nodes.config_json")
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(
			ctx,
			`INSERT INTO workflow_nodes (workflow_id, id, node_type, label, position_x, position_y, config_json)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			wfID,
			node.ID,
			node.NodeType,
			node.Label,
			node.PositionX,
			node.PositionY,
			configJSON,
		)
		if err != nil {
			return wrapDBErr("insert workflow node", err)
		}
	}

	for _, edge := range wf.Edges {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO workflow_edges (workflow_id, id, source_node_id, source_handle, target_node_id, target_handle)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			wfID,
			edge.ID,
			edge.SourceNodeID,
			edge.SourceHandle,
			edge.TargetNodeID,
			edge.TargetHandle,
		)
		if err != nil {
			return wrapDBErr("insert workflow edge", err)
		}
	}

	return nil
}

func cloneNodes(nodes []core.WorkflowNode) []core.WorkflowNode {
	if len(nodes) == 0 {
		return []core.WorkflowNode{}
	}
	return slices.Clone(nodes)
}

func cloneEdges(edges []core.WorkflowEdge) []core.WorkflowEdge {
	if len(edges) == 0 {
		return []core.WorkflowEdge{}
	}
	return slices.Clone(edges)
}
