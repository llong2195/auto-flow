package nodes_test

import (
	"context"
	"encoding/json"
	"reflect"
	"sync"
	"testing"

	"github.com/autoflow/autoflow-go/internal/core"
	"github.com/autoflow/autoflow-go/internal/nodes"
)

type customEchoNode struct{}

func (customEchoNode) Metadata() core.NodeMetadata {
	return core.NodeMetadata{
		NodeType:     "custom_echo",
		DisplayName:  "Custom Echo",
		Description:  "Test extension node",
		Category:     "utility",
		OutputPorts:  []string{core.DefaultHandle},
		ConfigSchema: json.RawMessage(`{}`),
	}
}

func (customEchoNode) ValidateConfig(_ json.RawMessage) error {
	return nil
}

func (customEchoNode) Execute(_ context.Context, _ core.NodeContext, input core.NodeInput) (core.NodeOutput, error) {
	return core.NewDefaultNodeOutput(input.Data), nil
}

func TestDefaultRegistryContainsFiveMVPNodesSortedDeterministically(t *testing.T) {
	reg := nodes.NewDefaultRegistry()
	meta := reg.ListMetadata()
	if len(meta) != 5 {
		t.Fatalf("expected 5 default nodes, got %d", len(meta))
	}

	gotOrder := make([]string, len(meta))
	for i, m := range meta {
		gotOrder[i] = m.NodeType
		if !json.Valid(m.ConfigSchema) {
			t.Fatalf("node %s has invalid config_schema JSON: %s", m.NodeType, m.ConfigSchema)
		}
		if len(m.OutputPorts) == 0 {
			t.Fatalf("node %s has empty output_ports", m.NodeType)
		}
	}

	wantOrder := []string{"condition", "delay", "http_request", "log", "manual_trigger"}
	if !reflect.DeepEqual(gotOrder, wantOrder) {
		t.Fatalf("metadata order mismatch:\ngot:  %v\nwant: %v", gotOrder, wantOrder)
	}

	for _, nt := range wantOrder {
		if _, ok := reg.Get(nt); !ok {
			t.Fatalf("expected node %q to be registered", nt)
		}
	}
	if _, ok := reg.Get("unknown"); ok {
		t.Fatal("expected unknown node lookup to return false")
	}
}

func TestCustomNodeRegistrationAndConcurrency(t *testing.T) {
	reg := nodes.NewDefaultRegistry()
	reg.Register(customEchoNode{})

	if _, ok := reg.Get("custom_echo"); !ok {
		t.Fatal("expected custom_echo to be registered")
	}
	if got := len(reg.ListMetadata()); got != 6 {
		t.Fatalf("expected 6 nodes after custom registration, got %d", got)
	}

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if idx%4 == 0 {
				reg.Register(customEchoNode{})
			}
			_, _ = reg.Get("http_request")
			_ = reg.ListMetadata()
		}(i)
	}
	wg.Wait()
}
