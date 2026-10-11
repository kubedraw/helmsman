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
} from "@xyflow/react"

import { K8sNode } from "@/components/k8s-node"
import { Palette } from "@/components/palette"
import { Inspector } from "@/components/inspector"
import { Topbar } from "@/components/topbar"
import { RunHistory } from "@/components/run-history"
import { TeamPanel } from "@/components/team-panel"
import { ProjectBar } from "@/components/project-bar"
import { CatalogProvider, useCatalog } from "@/components/catalog-provider"
import { clusterVersions, reconcileConfig, validateCatalog } from "@/lib/catalog-settings"
import { TopologyAnalysisPanel } from "@/components/topology-analysis-panel"
import { TopologyAnalysis } from "@/lib/topology-analysis"
import { verifyGeneratedBundle } from "@/lib/artifacts"
import { ApiError } from "@/lib/http"
import { buildNode, edgeStyle, createHATemplate } from "@/lib/topology-template"
import { DialogBox } from "@/components/ui/dialog"
import { Button } from "@/components/ui/button"
import { ProjectWorkspace } from "@/lib/project-workspace"
import type { AuthUser } from "@/lib/auth"
import { ApplyConsole, type LogLine } from "@/components/apply-console"
import { ACCENT_VAR, type ComponentSpec, type NodeKind, type CatalogByKind } from "@/lib/catalog"
import type { FlowNode, K8sNodeData } from "@/lib/cluster"
import { useAuth } from "@/components/auth-provider"
import { generateFromTopology, toBackendTopology, type GenerateResponse } from "@/lib/api"

const nodeTypes: NodeTypes = { k8s: K8sNode }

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
  const [analysisOpen, setAnalysisOpen] = useState(false)
  const [analyzer] = useState(() => new TopologyAnalysis())
  const analysisState = useSyncExternalStore(analyzer.subscribe, analyzer.getSnapshot, analyzer.getSnapshot)
  const [generated, setGenerated] = useState<{ key: string; artifacts: GenerateResponse } | null>(null)
  const [generationKey, setGenerationKey] = useState("")
  const [generationErrors, setGenerationErrors] = useState<{ key: string; errors: { field: string; message: string }[] } | null>(null)
  const artifactRequest = useRef<AbortController | null>(null)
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
  const graphKey = JSON.stringify(topology)
  useEffect(() => { analyzer.update(topology) }, [analyzer, topology])
  useEffect(() => () => { analyzer.dispose(); artifactRequest.current?.abort() }, [analyzer])
  const analysis = analysisState.key === graphKey ? analysisState.result : null
  const analysisError = analysisState.key === graphKey ? analysisState.error : null
  const analysisPending = !analysis && !analysisError
  const catalogErrors = useMemo(() => validateCatalog(catalog, topology), [catalog, topology])
  const clusters = useMemo(() => clusterVersions(catalog, topology), [catalog, topology])
  const fieldErrors = useMemo(() => [...new Map([...catalogErrors, ...(analysis?.errors ?? []), ...(generationErrors?.key === graphKey ? generationErrors.errors : [])]
    .map((error) => [error.field + "|" + error.message, error])).values()], [catalogErrors, analysis, generationErrors, graphKey])
  const issues = useMemo(() => [
    ...fieldErrors.map((error) => ({ level: "error" as const, message: error.message })),
    ...(analysis?.warnings ?? []).map((warning) => ({ level: "warning" as const, message: warning.message })),
    ...(analysisError ? [{ level: "error" as const, message: analysisError }] : []),
  ], [fieldErrors, analysis, analysisError])
  const displayEdges = useMemo(() => edges.map((edge, index) => fieldErrors.some((error) => error.field.startsWith("edges[" + index + "]"))
    ? { ...edge, style: { ...edge.style, stroke: "var(--destructive)", strokeWidth: 2.5 } }
    : edge), [edges, fieldErrors])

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

  const onApply = async () => {
    if (!canEdit || !analysis?.valid || fieldErrors.length > 0) return
    setConsoleOpen(true)
    setAnalysisOpen(false)
    setRunning(true)
    setLogs([])
    setGenerationErrors(null)
    setGenerated(null)
    setGenerationKey(graphKey)
    const controller = new AbortController()
    artifactRequest.current?.abort()
    artifactRequest.current = controller
    const pushLog = (text: string, tone: LogLine["tone"] = "default") =>
      setLogs((current) => [...current, { id: crypto.randomUUID(), text, tone }])
    pushLog("Server topology analysis passed.", "success")
    pushLog("API endpoint: " + analysis.api_endpoint, "muted")
    for (const stage of analysis.stages) {
      const names = stage.node_ids.map((id) => topology.nodes.find((node) => node.id === id)?.name ?? id)
      pushLog("Stage " + (stage.index + 1) + ": " + names.join(", "), "muted")
    }
    try {
      pushLog("Generating configuration and bootstrap scripts…", "warning")
      const artifacts = await verifyGeneratedBundle(await generateFromTopology(topology, undefined, { signal: controller.signal }), topology)
      if (controller.signal.aborted) return
      setGenerated({ key: graphKey, artifacts })
      pushLog("Plan and artifacts are ready for review.", "success")
      pushLog("Verified " + artifacts.artifacts.length + " files · revision " + artifacts.topology_hash.slice(0, 12), "muted")
      for (const warning of artifacts.warnings) pushLog(warning.message, "warning")
      pushLog("To install this graph, save it and select Install on configured hosts.", "muted")
    } catch (failure) {
      if (!controller.signal.aborted) {
        if (failure instanceof ApiError && failure.details?.length) setGenerationErrors({ key: graphKey, errors: failure.details })
        const message = failure instanceof Error ? failure.message : "Generation failed."
        pushLog(message + (failure instanceof ApiError && failure.requestId ? " (Request: " + failure.requestId + ")" : ""), "error")
      }
    } finally {
      if (!controller.signal.aborted) setRunning(false)
    }
  }

  const onClear = useCallback(() => {
    setNodes([])
    setEdges([])
    setSelectedId(null)
  }, [setNodes, setEdges])

  const onLoadTemplate = useCallback(() => {
    const template = createHATemplate(byKind)
    setNodes(template.nodes)
    setEdges(template.edges)
    setSelectedId(null)
    setTimeout(() => rfRef.current?.fitView({ padding: 0.2, duration: 600 }), 50)
  }, [setNodes, setEdges, byKind])

  return (
    <div className="flex h-screen w-full flex-col overflow-hidden bg-background">
      <Topbar
        nodeCount={nodes.length}
        edgeCount={edges.length}
        issues={issues}
        analysisPending={analysisPending}
        analysisReady={!!analysis?.valid}
        onAnalysis={() => { setAnalysisOpen(true); setConsoleOpen(false) }}
        running={running}
        onApply={onApply}
        editingDisabled={!canEdit}
        onLogout={() => { if (workspace.isDirty()) setPendingChange("logout"); else logout() }}
        onClear={() => { if (workspace.isDirty()) setPendingChange("clear"); else onClear() }}
        onLoadTemplate={() => { if (workspace.isDirty()) setPendingChange("template"); else onLoadTemplate() }}
      />
      <ProjectBar workspace={workspace} state={projectState} dirty={dirty} locked={running} />
      <TeamPanel workspace={workspace} state={projectState} locked={running || projectState.operation !== null} />
      <RunHistory workspace={workspace} locked={running || projectState.operation !== null} />
      <div className="flex min-h-0 flex-1">
        <Palette components={components} revision={catalog.revision} onAdd={(spec) => addSpec(spec)} disabled={!canEdit} />

        <div className="flex min-w-0 flex-1 flex-col">
          <div className="relative min-h-0 flex-1" ref={wrapperRef}>
            <ReactFlow
              nodes={nodes}
              edges={displayEdges}
              nodeTypes={nodeTypes}
              onNodesChange={onNodesChange}
              onEdgesChange={onEdgesChange}
              onConnect={onConnect}
              isValidConnection={({ source, target }) => Boolean(source && target && source !== target)}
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

          <TopologyAnalysisPanel open={analysisOpen} pending={analysisPending} error={analysisError} result={analysis}
            graph={topology} nodes={nodes} onSelect={setSelectedId} onRetry={analyzer.retry} onClose={() => setAnalysisOpen(false)} />
          <ApplyConsole
            open={consoleOpen}
            onClose={() => setConsoleOpen(false)}
            logs={generationKey === graphKey ? logs : []}
            result={analysis}
            nodes={nodes}
            onSelect={setSelectedId}
            artifacts={generated?.key === graphKey ? generated.artifacts : null}
            running={running}
          />
        </div>

        <Inspector errors={fieldErrors} nodeIndex={nodes.findIndex((node) => node.id === selectedId)} clusters={clusters} node={selectedNode} onChange={onConfigChange} onRename={onRename} onDelete={onDelete} disabled={!canEdit} />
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
