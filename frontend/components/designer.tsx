"use client"

import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react"
import {
  ReactFlow,
  ReactFlowProvider,
  Background,
  BackgroundVariant,
  Controls,
  MiniMap,
  addEdge,
  applyNodeChanges,
  applyEdgeChanges,
  useNodesInitialized,
  type NodeChange,
  type EdgeChange,
  type Connection,
  type Edge,
  type NodeTypes,
  type ReactFlowInstance,
  MarkerType,
} from "@xyflow/react"

import { K8sNode } from "@/components/k8s-node"
import { Palette } from "@/components/palette"
import { Inspector } from "@/components/inspector"
import { Topbar } from "@/components/topbar"
import { ProjectBar } from "@/components/project-bar"
import { CatalogProvider, useCatalog } from "@/components/catalog-provider"
import { clusterVersions, reconcileConfig, validateCatalog } from "@/lib/catalog-settings"
import { DialogBox } from "@/components/ui/dialog"
import { Button } from "@/components/ui/button"
import { ProjectWorkspace } from "@/lib/project-workspace"
import type { AuthUser } from "@/lib/auth"
import { ApplyConsole, type LogLine } from "@/components/apply-console"
import { ACCENT_VAR, type ComponentSpec, type NodeKind, type CatalogByKind } from "@/lib/catalog"
import {
  validateTopology,
  generateCommands,
  generateClusterYaml,
  type FlowNode,
  type K8sNodeData,
} from "@/lib/cluster"
import { useAuth } from "@/components/auth-provider"
import { generateFromTopology, toBackendTopology, validateTopologyRemote } from "@/lib/api"

const nodeTypes: NodeTypes = { k8s: K8sNode }

const nextId = () => crypto.randomUUID()

function buildNode(spec: ComponentSpec, position: { x: number; y: number }): FlowNode {
  const config: Record<string, string | number> = {}
  for (const f of spec.fields) config[f.key] = f.default
  return {
    id: nextId(),
    type: "k8s",
    position,
    data: { kind: spec.kind, label: spec.label, config, status: "idle" },
  }
}

const edgeStyle = (color: string) => ({
  style: { stroke: color },
  markerEnd: { type: MarkerType.ArrowClosed, color },
})

function initialGraph(byKind: CatalogByKind) {
  const initialNodes: FlowNode[] = [
    buildNode(byKind["load-balancer"], { x: 80, y: 220 }),
    buildNode(byKind["control-plane"], { x: 380, y: 120 }),
    buildNode(byKind["worker"], { x: 720, y: 40 }),
    buildNode(byKind["worker"], { x: 720, y: 220 }),
    buildNode(byKind["cni"], { x: 380, y: 340 }),
  ]
  // give the two workers distinct hostnames
  initialNodes[2].data.config.hostname = "worker-01"
  initialNodes[3].data.config.hostname = "worker-02"
  initialNodes[3].data.config.ip = "10.0.0.21"

  const initialEdges: Edge[] = [
    { id: "e1", source: initialNodes[0].id, target: initialNodes[1].id, ...edgeStyle("var(--info)") },
    { id: "e2", source: initialNodes[1].id, target: initialNodes[2].id, ...edgeStyle("var(--border)") },
    { id: "e3", source: initialNodes[1].id, target: initialNodes[3].id, ...edgeStyle("var(--border)") },
    { id: "e4", source: initialNodes[4].id, target: initialNodes[1].id, ...edgeStyle("var(--primary)") },
  ]

  return { nodes: initialNodes, edges: initialEdges }
}

function DesignerInner({ user }: { user: AuthUser }) {
  const { logout } = useAuth()
  const { catalog, byKind, components } = useCatalog()
  const [workspace] = useState(() => new ProjectWorkspace(user.id, user.role, initialGraph(byKind), { catalog: byKind }))
  const projectState = useSyncExternalStore(workspace.subscribe, workspace.getSnapshot, workspace.getSnapshot)
  const { nodes, edges } = projectState
  const { setNodes, setEdges } = workspace
  const dirty = workspace.isDirty()
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [running, setRunning] = useState(false)
  const [consoleOpen, setConsoleOpen] = useState(false)
  const [pendingChange, setPendingChange] = useState<"clear" | "template" | "logout" | null>(null)
  const canEdit = workspace.canWrite && !running && projectState.operation === null
  const nodesInitialized = useNodesInitialized()
  const restoredView = useRef(-1)
  const [logs, setLogs] = useState<LogLine[]>([])
  const wrapperRef = useRef<HTMLDivElement>(null)
  const rfRef = useRef<ReactFlowInstance<FlowNode, Edge> | null>(null)

  useEffect(() => {
    void workspace.initialize()
    return workspace.dispose
  }, [workspace])

  useEffect(() => {
    if (!dirty) return
    const warn = (event: BeforeUnloadEvent) => { event.preventDefault(); event.returnValue = "" }
    window.addEventListener("beforeunload", warn)
    return () => window.removeEventListener("beforeunload", warn)
  }, [dirty])

  useEffect(() => {
    if (!rfRef.current || restoredView.current === projectState.viewRevision ||
        (!nodesInitialized && nodes.length > 0)) return
    restoredView.current = projectState.viewRevision
    if (projectState.restoreViewport) void rfRef.current.setViewport(projectState.restoreViewport)
    else if (nodes.length === 0) void rfRef.current.setViewport({ x: 0, y: 0, zoom: 1 })
    else void rfRef.current.fitView({ padding: 0.25 })
  }, [nodesInitialized, nodes.length, projectState.viewRevision, projectState.restoreViewport])

  const onNodesChange = useCallback((changes: NodeChange<FlowNode>[]) => {
    setNodes((current) => applyNodeChanges(changes.filter((change) =>
      canEdit || change.type === "select" || change.type === "dimensions"), current))
  }, [canEdit, setNodes])
  const onEdgesChange = useCallback((changes: EdgeChange[]) => {
    setEdges((current) => applyEdgeChanges(changes.filter((change) => canEdit || change.type === "select"), current))
  }, [canEdit, setEdges])

  const selectedNode = useMemo(() => nodes.find((n) => n.id === selectedId) ?? null, [nodes, selectedId])
  const topology = useMemo(() => toBackendTopology(nodes, edges), [nodes, edges])
  const catalogErrors = useMemo(() => validateCatalog(catalog, topology), [catalog, topology])
  const clusters = useMemo(() => clusterVersions(catalog, topology), [catalog, topology])
  const issues = useMemo(() => [...validateTopology(nodes, edges),
    ...catalogErrors.map((error) => ({ level: "error" as const, message: error.field + ": " + error.message }))], [nodes, edges, catalogErrors])
  const steps = useMemo(() => generateCommands(nodes), [nodes])
  const yaml = useMemo(() => generateClusterYaml(nodes), [nodes])

  const onConnect = useCallback(
    (conn: Connection) => {
      if (!canEdit) return
      const src = nodes.find((n) => n.id === conn.source)
      const color = src ? ACCENT_VAR[byKind[src.data.kind].accent] : "var(--primary)"
      setEdges((eds) => addEdge({ ...conn, ...edgeStyle(color) }, eds))
    },
    [nodes, setEdges, canEdit, byKind],
  )

  const addSpec = useCallback(
    (spec: ComponentSpec, position?: { x: number; y: number }) => {
      if (!canEdit) return
      const pos = position ?? {
        x: 360 + Math.random() * 200,
        y: 120 + Math.random() * 200,
      }
      const node = buildNode(spec, pos)
      setNodes((nds) => [...nds, node])
      setSelectedId(node.id)
    },
    [setNodes, canEdit],
  )

  const onDrop = useCallback(
    (event: React.DragEvent) => {
      event.preventDefault()
      const kind = event.dataTransfer.getData("application/k8s-kind") as NodeKind
      if (!kind || !Object.hasOwn(byKind, kind) || !rfRef.current) return
      const position = rfRef.current.screenToFlowPosition({ x: event.clientX, y: event.clientY })
      addSpec(byKind[kind], position)
    },
    [addSpec, byKind],
  )

  const onConfigChange = useCallback(
    (nodeId: string, key: string, value: string | number) => {
      if (!canEdit) return
      setNodes((nds) =>
        nds.map((n) => (n.id === nodeId ? { ...n, data: { ...n.data, config: reconcileConfig(catalog, byKind[n.data.kind], n.data.config, key, value, clusters) } } : n)),
      )
    },
    [setNodes, canEdit, catalog, byKind, clusters],
  )

  const onRename = useCallback(
    (nodeId: string, label: string) => {
      if (!canEdit) return
      setNodes((nds) => nds.map((n) => (n.id === nodeId ? { ...n, data: { ...n.data, label } } : n)))
    },
    [setNodes, canEdit],
  )

  const onDelete = useCallback(
    (nodeId: string) => {
      if (!canEdit) return
      setNodes((nds) => nds.filter((n) => n.id !== nodeId))
      setEdges((eds) => eds.filter((e) => e.source !== nodeId && e.target !== nodeId))
      setSelectedId((cur) => (cur === nodeId ? null : cur))
    },
    [setNodes, setEdges, canEdit],
  )

  const setStatus = useCallback(
    (nodeId: string, status: K8sNodeData["status"]) => {
      setNodes((nds) => nds.map((n) => (n.id === nodeId ? { ...n, data: { ...n.data, status } } : n)))
    },
    [setNodes],
  )

  const setAllStatus = useCallback(
    (status: K8sNodeData["status"]) => {
      setNodes((nds) => nds.map((n) => ({ ...n, data: { ...n.data, status } })))
    },
    [setNodes],
  )

  const animateEdges = useCallback(
    (on: boolean) => {
      setEdges((eds) => eds.map((e) => ({ ...e, className: on ? "edge-animated" : undefined })))
    },
    [setEdges],
  )

  const pushLog = (text: string, tone: LogLine["tone"] = "default") =>
    setLogs((l) => [...l, { id: `${Date.now()}-${Math.random()}`, text, tone }])

  const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms))

  const onApply = useCallback(async () => {
    if (user?.role !== "editor" && user?.role !== "admin") return
    setConsoleOpen(true)
    setRunning(true)
    setLogs([])
    animateEdges(true)

    const computedSteps = generateCommands(nodes)
    const topology = toBackendTopology(nodes, edges)

    pushLog("helmsman apply — sending topology properties to backend", "muted")
    pushLog(`${nodes.length} nodes · ${edges.length} links · ${computedSteps.length} local steps`, "muted")
    pushLog("")

    setAllStatus("queued")
    await sleep(200)

    try {
      pushLog("▶ POST /api/v1/validate", "warning")
      const validation = await validateTopologyRemote(topology)
      if (!validation.valid) {
        for (const err of validation.errors) {
          pushLog(`✗ ${err.field}: ${err.message}`, "error")
        }
        setAllStatus("error")
        animateEdges(false)
        setRunning(false)
        return
      }
      pushLog("✓ topology valid", "success")
      pushLog("")

      pushLog("▶ POST /api/v1/generate — forwarding node properties", "warning")
      for (const n of topology.nodes) {
        const props = Object.entries(n.properties ?? {})
          .map(([k, v]) => `${k}=${v}`)
          .join(" ")
        pushLog(`  ${n.type}/${n.name}: ${props || "(no props)"}`, "muted")
      }

      const generated = await generateFromTopology(topology)
      pushLog("✓ provisioner returned kubeadm config", "success")
      pushLog("")
      for (const line of generated.kubeadm_config.split("\n")) {
        pushLog(line, "cmd")
      }
      pushLog("")
    } catch (err) {
      const message = err instanceof Error ? err.message : String(err)
      pushLog(`✗ backend unreachable or failed: ${message}`, "error")
      setAllStatus("error")
      animateEdges(false)
      setRunning(false)
      return
    }

    for (const step of computedSteps) {
      setStatus(step.nodeId, "provisioning")
      pushLog(`▶ ${step.title}`, "warning")
      for (const cmd of step.commands) {
        pushLog(cmd.replace(/\n/g, " "), "cmd")
        await sleep(180 + Math.random() * 180)
      }
      setStatus(step.nodeId, "ready")
      pushLog(`✓ ${step.title} — done`, "success")
      pushLog("")
    }

    animateEdges(false)
    pushLog("Cluster bootstrap plan complete.", "success")
    setRunning(false)
  }, [nodes, edges, animateEdges, setAllStatus, setStatus, user?.role])

  const onClear = useCallback(() => {
    setNodes([])
    setEdges([])
    setSelectedId(null)
  }, [setNodes, setEdges])

  const onLoadTemplate = useCallback(() => {
    const lb = buildNode(byKind["load-balancer"], { x: 60, y: 240 })
    const cp1 = buildNode(byKind["control-plane"], { x: 340, y: 80 })
    const cp2 = buildNode(byKind["control-plane"], { x: 340, y: 360 })
    cp2.data.config.hostname = "cp-02"
    cp2.data.config.ip = "10.0.0.11"
    const etcd = buildNode(byKind["etcd"], { x: 340, y: 220 })
    const cni = buildNode(byKind["cni"], { x: 620, y: 360 })
    const w1 = buildNode(byKind["worker"], { x: 660, y: 40 })
    const w2 = buildNode(byKind["worker"], { x: 660, y: 180 })
    w2.data.config.hostname = "worker-02"
    w2.data.config.ip = "10.0.0.21"
    const ing = buildNode(byKind["ingress"], { x: 940, y: 60 })
    const mon = buildNode(byKind["monitoring"], { x: 940, y: 220 })

    const tNodes = [lb, cp1, cp2, etcd, cni, w1, w2, ing, mon]
    const mk = (s: string, t: string, c: string) => ({ id: `${s}-${t}`, source: s, target: t, ...edgeStyle(c) })
    const tEdges: Edge[] = [
      mk(lb.id, cp1.id, "var(--info)"),
      mk(lb.id, cp2.id, "var(--info)"),
      mk(etcd.id, cp1.id, "var(--warning)"),
      mk(cni.id, cp1.id, "var(--primary)"),
      mk(cp1.id, w1.id, "var(--border)"),
      mk(cp1.id, w2.id, "var(--border)"),
      mk(w1.id, ing.id, "var(--success)"),
      mk(cp1.id, mon.id, "var(--success)"),
    ]
    setNodes(tNodes)
    setEdges(tEdges)
    setSelectedId(null)
    setTimeout(() => rfRef.current?.fitView({ padding: 0.2, duration: 600 }), 50)
  }, [setNodes, setEdges, byKind])

  return (
    <div className="flex h-screen w-full flex-col overflow-hidden bg-background">
      <Topbar
        nodeCount={nodes.length}
        edgeCount={edges.length}
        issues={issues}
        running={running}
        onApply={onApply}
        editingDisabled={!canEdit}
        onLogout={() => { if (workspace.isDirty()) setPendingChange("logout"); else logout() }}
        onClear={() => { if (workspace.isDirty()) setPendingChange("clear"); else onClear() }}
        onLoadTemplate={() => { if (workspace.isDirty()) setPendingChange("template"); else onLoadTemplate() }}
      />
      <ProjectBar workspace={workspace} state={projectState} dirty={dirty} locked={running} />
      <div className="flex min-h-0 flex-1">
        <Palette components={components} revision={catalog.revision} onAdd={(spec) => addSpec(spec)} disabled={!canEdit} />

        <div className="flex min-w-0 flex-1 flex-col">
          <div className="relative min-h-0 flex-1" ref={wrapperRef}>
            <ReactFlow
              nodes={nodes}
              edges={edges}
              nodeTypes={nodeTypes}
              onNodesChange={onNodesChange}
              onEdgesChange={onEdgesChange}
              onConnect={onConnect}
              nodesDraggable={canEdit}
              nodesConnectable={canEdit}
              edgesReconnectable={canEdit}
              deleteKeyCode={canEdit ? ["Backspace", "Delete"] : null}
              onMoveEnd={(_event, viewport) => workspace.setViewport(viewport)}
              minZoom={0.01}
              maxZoom={10}
              onInit={(inst) => (rfRef.current = inst)}
              onDrop={onDrop}
              onDragOver={(e) => {
                e.preventDefault()
                e.dataTransfer.dropEffect = "move"
              }}
              onNodeClick={(_, node) => setSelectedId(node.id)}
              onPaneClick={() => setSelectedId(null)}
              fitView
              fitViewOptions={{ padding: 0.25 }}
              proOptions={{ hideAttribution: true }}
              defaultEdgeOptions={{ type: "smoothstep" }}
            >
              <Background variant={BackgroundVariant.Dots} gap={22} size={1.5} color="var(--border)" />
              <Controls className="!bottom-4 !left-4" showInteractive={false} />
              <MiniMap
                pannable
                zoomable
                className="!bottom-4 !right-4"
                maskColor="oklch(0.14 0.012 255 / 0.7)"
                nodeColor={(n) => {
                  const data = n.data as K8sNodeData
                  return ACCENT_VAR[byKind[data.kind].accent]
                }}
              />
            </ReactFlow>
          </div>

          <ApplyConsole
            open={consoleOpen}
            onClose={() => setConsoleOpen(false)}
            logs={logs}
            steps={steps}
            yaml={yaml}
            running={running}
          />
        </div>

        <Inspector errors={catalogErrors} nodeIndex={nodes.findIndex((node) => node.id === selectedId)} clusters={clusters} node={selectedNode} onChange={onConfigChange} onRename={onRename} onDelete={onDelete} disabled={!canEdit} />
      </div>
      <DialogBox open={pendingChange !== null} onOpenChange={(open) => { if (!open) setPendingChange(null) }}
        title="Discard unsaved changes?" description="Your changes have not been saved. Save the project first if you want to keep them.">
        <div className="flex justify-end gap-2">
          <Button variant="outline" onClick={() => setPendingChange(null)}>Cancel</Button>
          <Button onClick={() => {
            if (pendingChange === "clear") onClear()
            else if (pendingChange === "template") onLoadTemplate()
            else if (pendingChange === "logout") logout()
            setPendingChange(null)
          }}>Discard and continue</Button>
        </div>
      </DialogBox>
    </div>
  )
}

export function Designer({ user }: { user: AuthUser }) {
  return (
    <CatalogProvider>
      <ReactFlowProvider>
        <DesignerInner user={user} />
      </ReactFlowProvider>
    </CatalogProvider>
  )
}
