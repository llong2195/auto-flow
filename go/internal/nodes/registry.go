package nodes

import (
	"cmp"
	"slices"
	"sync"

	"github.com/autoflow/autoflow-go/internal/core"
)

var _ core.NodeResolver = (*NodeRegistry)(nil)

// NodeRegistry stores heterogeneous core.NodeExecutor implementations keyed by
// their declared node_type and implements core.NodeResolver in a race-free way.
type NodeRegistry struct {
	mu        sync.RWMutex
	executors map[string]core.NodeExecutor
}

// NewRegistry creates an empty NodeRegistry.
func NewRegistry() *NodeRegistry {
	return &NodeRegistry{
		executors: make(map[string]core.NodeExecutor),
	}
}

// NewDefaultRegistry creates a NodeRegistry pre-populated with all 5 MVP node types.
func NewDefaultRegistry() *NodeRegistry {
	reg := NewRegistry()
	reg.Register(NewManualTriggerNode())
	reg.Register(NewHttpRequestNode())
	reg.Register(NewConditionNode())
	reg.Register(NewDelayNode())
	reg.Register(NewLogNode())
	return reg
}

// Register adds or replaces a NodeExecutor under its Metadata().NodeType key.
func (r *NodeRegistry) Register(executor core.NodeExecutor) {
	if executor == nil {
		return
	}
	nodeType := executor.Metadata().NodeType

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.executors == nil {
		r.executors = make(map[string]core.NodeExecutor)
	}
	r.executors[nodeType] = executor
}

// Get looks up a registered NodeExecutor by node_type.
func (r *NodeRegistry) Get(nodeType string) (core.NodeExecutor, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	exec, ok := r.executors[nodeType]
	return exec, ok
}

// ListMetadata returns metadata for all registered nodes sorted deterministically by node_type.
func (r *NodeRegistry) ListMetadata() []core.NodeMetadata {
	r.mu.RLock()
	items := make([]core.NodeMetadata, 0, len(r.executors))
	for _, exec := range r.executors {
		items = append(items, exec.Metadata())
	}
	r.mu.RUnlock()

	// Sort deterministically so GET /api/nodes returns a stable catalog ordering.
	slices.SortFunc(items, func(a, b core.NodeMetadata) int {
		return cmp.Compare(a.NodeType, b.NodeType)
	})
	return items
}
