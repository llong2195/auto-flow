import { useEffect, useState } from "react";
import { useEditorStore } from "../store/editorStore";

export function NodeInspector() {
  const nodes = useEditorStore((s) => s.nodes);
  const selectedNodeId = useEditorStore((s) => s.selectedNodeId);
  const updateNodeData = useEditorStore((s) => s.updateNodeData);
  const deleteNode = useEditorStore((s) => s.deleteNode);
  const validationIssues = useEditorStore((s) => s.validationIssues);

  const selectedNode = nodes.find((n) => n.id === selectedNodeId);
  const [jsonText, setJsonText] = useState("");
  const [jsonError, setJsonError] = useState<string | null>(null);

  useEffect(() => {
    if (!selectedNode) return;
    if (selectedNode.data.nodeType === "manual_trigger") {
      const payload = selectedNode.data.config.default_payload;
      setJsonText(payload ? JSON.stringify(payload, null, 2) : "");
      setJsonError(null);
    } else if (selectedNode.data.nodeType === "http_request") {
      const body = selectedNode.data.config.body;
      setJsonText(body !== undefined ? JSON.stringify(body, null, 2) : "");
      setJsonError(null);
    }
  }, [selectedNodeId, selectedNode]);

  if (!selectedNode) {
    return (
      <div className="inspector-empty">
        <p className="muted">
          Chọn một Node trên canvas để chỉnh sửa cấu hình của Node đó.
        </p>
      </div>
    );
  }

  const { nodeType, label, config } = selectedNode.data;
  const nodeIssues = validationIssues.filter(
    (i) => i.node_id === selectedNode.id,
  );

  const updateConfig = (patch: Record<string, unknown>) => {
    updateNodeData(selectedNode.id, {
      config: { ...config, ...patch },
    });
  };

  return (
    <div className="inspector-body">
      <div className="inspector-header">
        <div>
          <span className="badge">{nodeType}</span>
          <span className="muted-xs">ID: {selectedNode.id}</span>
        </div>
        <button
          type="button"
          className="btn btn-sm btn-danger"
          onClick={() => deleteNode(selectedNode.id)}
        >
          Xóa Node
        </button>
      </div>

      {nodeIssues.length > 0 && (
        <div className="alert alert-error">
          {nodeIssues.map((iss, idx) => (
            <div key={idx}>
              <strong>{iss.code}</strong>: {iss.message}
            </div>
          ))}
        </div>
      )}

      <label className="field">
        <span>Label</span>
        <input
          type="text"
          value={label}
          onChange={(e) =>
            updateNodeData(selectedNode.id, { label: e.target.value })
          }
        />
      </label>

      {nodeType === "manual_trigger" && (
        <label className="field">
          <span>Default Payload (JSON tùy chọn)</span>
          <textarea
            rows={5}
            placeholder='{ "env": "dev" }'
            value={jsonText}
            onChange={(e) => {
              const raw = e.target.value;
              setJsonText(raw);
              if (!raw.trim()) {
                setJsonError(null);
                const next = { ...config };
                delete next.default_payload;
                updateNodeData(selectedNode.id, { config: next });
                return;
              }
              try {
                const parsed = JSON.parse(raw) as unknown;
                setJsonError(null);
                updateConfig({ default_payload: parsed });
              } catch {
                setJsonError("JSON không hợp lệ");
              }
            }}
          />
          {jsonError && <span className="field-error">{jsonError}</span>}
        </label>
      )}

      {nodeType === "http_request" && (
        <>
          <label className="field">
            <span>Method</span>
            <select
              value={String(config.method ?? "GET")}
              onChange={(e) => updateConfig({ method: e.target.value })}
            >
              {["GET", "POST", "PUT", "PATCH", "DELETE"].map((m) => (
                <option key={m} value={m}>
                  {m}
                </option>
              ))}
            </select>
          </label>

          <label className="field">
            <span>URL</span>
            <input
              type="text"
              placeholder="https://httpbin.org/get"
              value={String(config.url ?? "")}
              onChange={(e) => updateConfig({ url: e.target.value })}
            />
          </label>

          <label className="field">
            <span>Timeout (ms)</span>
            <input
              type="number"
              min={1}
              value={Number(config.timeout_ms ?? 30000)}
              onChange={(e) =>
                updateConfig({
                  timeout_ms: Math.max(1, Number(e.target.value) || 1),
                })
              }
            />
          </label>

          <label className="field">
            <span>Body (JSON tùy chọn)</span>
            <textarea
              rows={4}
              placeholder='{ "user": "{{input.payload.name}}" }'
              value={jsonText}
              onChange={(e) => {
                const raw = e.target.value;
                setJsonText(raw);
                if (!raw.trim()) {
                  setJsonError(null);
                  const next = { ...config };
                  delete next.body;
                  updateNodeData(selectedNode.id, { config: next });
                  return;
                }
                try {
                  const parsed = JSON.parse(raw) as unknown;
                  setJsonError(null);
                  updateConfig({ body: parsed });
                } catch {
                  setJsonError("JSON body không hợp lệ");
                }
              }}
            />
            {jsonError && <span className="field-error">{jsonError}</span>}
          </label>
        </>
      )}

      {nodeType === "condition" && (
        <>
          <label className="field">
            <span>Field (dot-path trên input)</span>
            <input
              type="text"
              placeholder="status hoặc body.ok"
              value={String(config.field ?? "")}
              onChange={(e) => updateConfig({ field: e.target.value })}
            />
          </label>

          <label className="field">
            <span>Operator</span>
            <select
              value={String(config.operator ?? "equals")}
              onChange={(e) => updateConfig({ operator: e.target.value })}
            >
              {[
                "equals",
                "not_equals",
                "contains",
                "gt",
                "lt",
                "exists",
                "is_truthy",
              ].map((op) => (
                <option key={op} value={op}>
                  {op}
                </option>
              ))}
            </select>
          </label>

          <label className="field">
            <span>Value (so sánh)</span>
            <input
              type="text"
              placeholder="200, true, admin..."
              value={
                config.value === undefined
                  ? ""
                  : typeof config.value === "string"
                    ? config.value
                    : JSON.stringify(config.value)
              }
              onChange={(e) => {
                const raw = e.target.value;
                if (raw === "") {
                  const next = { ...config };
                  delete next.value;
                  updateNodeData(selectedNode.id, { config: next });
                  return;
                }
                try {
                  updateConfig({ value: JSON.parse(raw) });
                } catch {
                  updateConfig({ value: raw });
                }
              }}
            />
          </label>
        </>
      )}

      {nodeType === "delay" && (
        <label className="field">
          <span>Duration (ms, tối đa 300000)</span>
          <input
            type="number"
            min={0}
            max={300000}
            value={Number(config.duration_ms ?? 1000)}
            onChange={(e) =>
              updateConfig({
                duration_ms: Math.max(0, Number(e.target.value) || 0),
              })
            }
          />
        </label>
      )}

      {nodeType === "log" && (
        <>
          <label className="field">
            <span>Level</span>
            <select
              value={String(config.level ?? "info")}
              onChange={(e) => updateConfig({ level: e.target.value })}
            >
              {["debug", "info", "warn", "error"].map((lvl) => (
                <option key={lvl} value={lvl}>
                  {lvl}
                </option>
              ))}
            </select>
          </label>

          <label className="field">
            <span>Message (hỗ trợ {"{{input.*}}"})</span>
            <textarea
              rows={3}
              value={String(config.message ?? "")}
              onChange={(e) => updateConfig({ message: e.target.value })}
            />
          </label>
        </>
      )}
    </div>
  );
}
