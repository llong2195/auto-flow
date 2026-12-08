package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/autoflow/autoflow-go/internal/core"
	"github.com/google/uuid"
)

// handleStreamExecutionEvents handles GET /api/executions/{id}/events.
//
// It subscribes to the live broadcast hub BEFORE querying historical events in SQLite,
// replays historical events deduplicated by event_seq, handles subscriber lag or channel
// closure via DB catch-up queries, emits 15s SSE keepalives, and closes cleanly after a
// terminal execution event.
func handleStreamExecutionEvents(state *AppState) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := parseUUIDParam(r, "id")
		if err != nil {
			writeError(w, http.StatusBadRequest, errCodeBadRequest, err.Error())
			return
		}

		if _, err := state.Storage.Executions().GetExecution(r.Context(), id); err != nil {
			writeDomainError(w, err)
			return
		}

		flusher, ok := w.(http.Flusher)
		if !ok {
			writeError(w, http.StatusInternalServerError, errCodeInternalError, "streaming unsupported")
			return
		}

		// Subscribe BEFORE querying SQLite so no event is lost across the replay boundary.
		sub := state.subscribeEvents(id)
		if sub != nil {
			defer sub.unsubscribe()
		}

		replayed, err := state.Storage.Executions().ListEvents(r.Context(), id)
		if err != nil {
			writeDomainError(w, err)
			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.WriteHeader(http.StatusOK)
		flusher.Flush()

		var lastSentSeq uint64
		emitIfNew := func(ev core.ExecutionEvent) (terminal bool, writeOK bool) {
			if ev.EventSeq <= lastSentSeq {
				return false, true
			}
			if err := writeSSEEvent(w, flusher, ev); err != nil {
				return false, false
			}
			lastSentSeq = ev.EventSeq
			return ev.EventType.IsTerminalExecutionEvent(), true
		}

		for _, ev := range replayed {
			terminal, writeOK := emitIfNew(ev)
			if !writeOK || terminal {
				return
			}
		}

		// No active hub means the execution already finished (or was cleaned up at startup).
		if sub == nil {
			return
		}

		ticker := time.NewTicker(state.keepAliveInterval())
		defer ticker.Stop()

		ctx := r.Context()
		for {
			select {
			case <-ctx.Done():
				return

			case <-sub.lagCh:
				done, ok := catchUpAndEmit(ctx, state, id, &lastSentSeq, emitIfNew)
				if !ok || done {
					return
				}

			case ev, open := <-sub.ch:
				if !open {
					// Hub closed after finishing: run one final DB catch-up before closing the stream.
					_, _ = catchUpAndEmit(ctx, state, id, &lastSentSeq, emitIfNew)
					return
				}
				terminal, writeOK := emitIfNew(ev)
				if !writeOK || terminal {
					return
				}

			case <-ticker.C:
				if err := writeSSEKeepAlive(w, flusher); err != nil {
					return
				}
			}
		}
	}
}

func catchUpAndEmit(
	ctx context.Context,
	state *AppState,
	executionID uuid.UUID,
	lastSentSeq *uint64,
	emitIfNew func(core.ExecutionEvent) (terminal bool, writeOK bool),
) (done bool, ok bool) {
	all, err := state.Storage.Executions().ListEvents(ctx, executionID)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			slog.Error("failed to query missed SSE events from sqlite",
				"execution_id", executionID.String(),
				"error", err,
			)
		}
		return false, false
	}
	for _, ev := range all {
		if ev.EventSeq <= *lastSentSeq {
			continue
		}
		terminal, writeOK := emitIfNew(ev)
		if !writeOK {
			return false, false
		}
		if terminal {
			return true, true
		}
	}
	return false, true
}

func writeSSEEvent(w io.Writer, flusher http.Flusher, ev core.ExecutionEvent) error {
	data, err := json.Marshal(ev)
	if err != nil {
		data = []byte("{}")
	}
	if _, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", ev.EventSeq, ev.EventType.String(), data); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}

func writeSSEKeepAlive(w io.Writer, flusher http.Flusher) error {
	if _, err := io.WriteString(w, ": keepalive\n\n"); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}
