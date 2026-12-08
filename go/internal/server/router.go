package server

import (
	"net/http"

	"github.com/autoflow/autoflow-go/internal/core"
)

type healthResponse struct {
	Status string `json:"status"`
}

type nodesResponse struct {
	Nodes []core.NodeMetadata `json:"nodes"`
}

// NewRouter builds the stdlib net/http router wired with AppState and dev CORS middleware.
func NewRouter(state *AppState) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", handleHealth)
	mux.HandleFunc("GET /api/nodes", handleListNodes(state))

	mux.HandleFunc("POST /api/workflows", handleCreateWorkflow(state))
	mux.HandleFunc("GET /api/workflows", handleListWorkflows(state))
	mux.HandleFunc("GET /api/workflows/{id}", handleGetWorkflow(state))
	mux.HandleFunc("PUT /api/workflows/{id}", handleUpdateWorkflow(state))
	mux.HandleFunc("DELETE /api/workflows/{id}", handleDeleteWorkflow(state))
	mux.HandleFunc("POST /api/workflows/{id}/validate", handleValidateWorkflow(state))

	mux.HandleFunc("POST /api/workflows/{id}/execute", handleExecuteWorkflow(state))
	mux.HandleFunc("GET /api/workflows/{id}/executions", handleListWorkflowExecutions(state))
	mux.HandleFunc("GET /api/executions/{id}", handleGetExecutionDetail(state))
	mux.HandleFunc("POST /api/executions/{id}/cancel", handleCancelExecution(state))
	mux.HandleFunc("GET /api/executions/{id}/events", handleStreamExecutionEvents(state))

	return corsMiddleware(mux)
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")

		allowHeaders := r.Header.Get("Access-Control-Request-Headers")
		if allowHeaders == "" {
			allowHeaders = "Content-Type, Authorization, Accept, Cache-Control, Last-Event-ID"
		}
		w.Header().Set("Access-Control-Allow-Headers", allowHeaders)

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, healthResponse{Status: "ok"})
}

func handleListNodes(state *AppState) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		var list []core.NodeMetadata
		if state != nil && state.Registry != nil {
			list = state.Registry.ListMetadata()
		}
		if list == nil {
			list = []core.NodeMetadata{}
		}
		writeJSON(w, http.StatusOK, nodesResponse{Nodes: list})
	}
}
