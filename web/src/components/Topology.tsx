import { useMemo } from "react";
import { Background, BaseEdge, Controls, Edge, EdgeLabelRenderer, EdgeProps, Handle, MarkerType, Node, NodeProps, Position, ReactFlow } from "@xyflow/react";
import { NodeInfo } from "../api";

// Layout: columns are start waves (a node's column is one more than its deepest
// dependency), rows are grouped into one lane per host. Arrows go from a
// dependency to the nodes that wait for it, left to right as `up` starts them.
const COL = 280;
const ROW = 84;
const LANE_PAD = 46;

type NodeData = { n: NodeInfo; selected: boolean };

function waves(nodes: NodeInfo[]): Map<string, number> {
  const byName = new Map(nodes.map((n) => [n.node, n]));
  const wave = new Map<string, number>();
  const visit = (name: string, seen: Set<string>): number => {
    if (wave.has(name)) return wave.get(name)!;
    if (seen.has(name)) return 0; // a cycle can't happen (validated), but don't loop
    seen.add(name);
    const deps = (byName.get(name)?.dependsOn ?? []).filter((d) => byName.has(d));
    const w = deps.length ? Math.max(...deps.map((d) => visit(d, seen))) + 1 : 0;
    wave.set(name, w);
    return w;
  };
  nodes.forEach((n) => visit(n.node, new Set()));
  return wave;
}

function tone(n: NodeInfo): string {
  if (n.fault) return "fault";
  if (n.state !== "running") return n.state === "paused" ? "paused" : "down";
  if (n.health === "unhealthy") return "down";
  if (n.health === "starting") return "starting";
  return "ok";
}

function ServiceNode({ data }: NodeProps<Node<NodeData>>) {
  const { n, selected } = data;
  return (
    <div className={`svc ${tone(n)} ${selected ? "selected" : ""}`} title={`${n.image}\n${n.status}`}>
      <Handle type="target" position={Position.Left} />
      <div className="svc-name">
        {n.fault && <span className="bolt" title={`chaos: ${n.fault}`}>⚡</span>}
        {n.node}
      </div>
      <div className="svc-sub">{n.health || n.state}{n.ports ? ` · ${n.ports.split(",")[0]}` : ""}</div>
      <Handle type="source" position={Position.Right} />
    </div>
  );
}

function HostLane({ data }: NodeProps<Node<{ host: string }>>) {
  return <div className="lane-label">{data.host === "local" ? "local (this machine)" : data.host}</div>;
}

// An edge that skips columns would run straight through the nodes in between:
// draw it as an arc above them instead, higher the more columns it spans.
function ArcEdge({ id, sourceX, sourceY, targetX, targetY, markerEnd, style, label, data }: EdgeProps<Edge<{ span: number }>>) {
  const lift = 28 + 22 * Math.max(0, (data?.span ?? 1) - 1);
  const top = Math.min(sourceY, targetY) - lift;
  const path = `M ${sourceX},${sourceY} C ${sourceX + 60},${top} ${targetX - 60},${top} ${targetX},${targetY}`;
  return (
    <>
      <BaseEdge id={id} path={path} markerEnd={markerEnd} style={style} />
      {label && (
        <EdgeLabelRenderer>
          <div className="edge-label" style={{ transform: `translate(-50%, -50%) translate(${(sourceX + targetX) / 2}px, ${top + lift / 4}px)` }}>{label}</div>
        </EdgeLabelRenderer>
      )}
    </>
  );
}

const nodeTypes = { svc: ServiceNode, lane: HostLane };
const edgeTypes = { arc: ArcEdge };

export default function Topology({ nodes, selected, onSelect }: { nodes: NodeInfo[]; selected: string | null; onSelect: (n: string | null) => void }) {
  const { flowNodes, edges } = useMemo(() => {
    const w = waves(nodes);
    const hosts = [...new Set(nodes.map((n) => n.host))].sort((a, b) => (a === "local" ? -1 : b === "local" ? 1 : a.localeCompare(b)));
    const maxWave = Math.max(0, ...w.values());
    const flowNodes: Node[] = [];
    let y = 0;
    for (const h of hosts) {
      const inHost = nodes.filter((n) => n.host === h);
      const perWave = new Map<number, number>();
      let rows = 1;
      const placed = inHost.map((n) => {
        const col = w.get(n.node) ?? 0;
        const row = perWave.get(col) ?? 0;
        perWave.set(col, row + 1);
        rows = Math.max(rows, row + 1);
        return { n, col, row };
      });
      const height = rows * ROW + LANE_PAD;
      flowNodes.push({
        id: `lane:${h}`, type: "lane", data: { host: h }, position: { x: -20, y },
        style: { width: (maxWave + 1) * COL + 20, height }, className: "lane", selectable: false, draggable: false, zIndex: -1,
      });
      for (const { n, col, row } of placed) {
        flowNodes.push({
          id: n.node, type: "svc", position: { x: col * COL, y: y + 30 + row * ROW },
          data: { n, selected: n.node === selected },
        });
      }
      y += height + 24;
    }
    const names = new Set(nodes.map((n) => n.node));
    const rowOf = new Map(flowNodes.filter((f) => f.type === "svc").map((f) => [f.id, f.position.y]));
    const edges: Edge[] = nodes.flatMap((n) =>
      (n.dependsOn ?? []).filter((d) => names.has(d)).map((d) => {
        const dep = nodes.find((x) => x.node === d)!;
        const crossHost = dep.host !== n.host;
        const span = (w.get(n.node) ?? 0) - (w.get(d) ?? 0);
        const arc = span > 1 && rowOf.get(d) === rowOf.get(n.node);
        return {
          id: `${d}->${n.node}`, source: d, target: n.node,
          type: arc ? "arc" : undefined,
          data: { span },
          markerEnd: { type: MarkerType.ArrowClosed },
          animated: n.state === "running" && dep.state === "running",
          className: crossHost ? "cross-host" : undefined,
          label: crossHost ? "via host IP" : undefined,
        };
      }),
    );
    return { flowNodes, edges };
  }, [nodes, selected]);

  return (
    <div className="topology">
      <ReactFlow
        nodes={flowNodes}
        edges={edges}
        nodeTypes={nodeTypes}
        edgeTypes={edgeTypes}
        fitView
        fitViewOptions={{ padding: 0.15 }}
        nodesConnectable={false}
        onNodeClick={(_, node) => node.type === "svc" && onSelect(node.id === selected ? null : node.id)}
        onPaneClick={() => onSelect(null)}
        proOptions={{ hideAttribution: true }}
        minZoom={0.3}
      >
        <Background gap={20} />
        <Controls showInteractive={false} />
      </ReactFlow>
    </div>
  );
}
