import { computed, ref, shallowRef } from 'vue'
import type { MessageApi } from 'naive-ui'
import type { CanvasConnection, CanvasEdgeInput } from '@/components/flow/types'
import type { Flow, FlowNode, FlowNodeType } from '@/types'
import { cloneConditions } from '@/utils/filterConditions'

// 深拷贝 Flow 作为可编辑草稿，并补齐编辑器需要的可变字段。
export function cloneFlow(flow: Flow): Flow {
  const copy = JSON.parse(JSON.stringify(flow)) as Flow
  for (const node of copy.nodes) {
    if (node.config.conditions) node.config.conditions = cloneConditions(node.config.conditions)
    for (const processor of node.config.processors ?? []) processor.config ??= {}
  }
  return copy
}

// 保存接口的请求体，同时也是脏检查快照的内容。
export function flowBodyOf(draft: Flow | null) {
  if (!draft) return null
  return {
    name: draft.name,
    enabled: draft.enabled,
    priority: draft.priority,
    stop_on_match: draft.stop_on_match,
    nodes: draft.nodes,
    edges: draft.edges,
  }
}

function canvasKindOf(type: FlowNodeType) {
  if (type === 'target') return 'target' as const
  return type
}

interface UseFlowDraftOptions {
  // 没有草稿时新增节点用的空白草稿（依赖页面当前选中的来源/渠道）。
  createEmptyDraft: () => Flow
  message: Pick<MessageApi, 'info' | 'warning'>
}

// 聚焦编辑的草稿状态：草稿本身、已保存基线与脏检查、节点/连线增删。
export function useFlowDraft({ createEmptyDraft, message }: UseFlowDraftOptions) {
  const flowDraft = ref<Flow | null>(null)
  const flowDraftBaseline = shallowRef('null')
  const flowError = shallowRef('')

  const flowDraftDirty = computed(() => draftSnapshot() !== flowDraftBaseline.value)
  const draftHasNodes = computed(() => Boolean(flowDraft.value?.nodes.length))

  // 聚焦编辑实时状态：按草稿连线统计每个节点的入线/出线，连线增删立即反映到节点卡片。
  const draftEdgeCountByNode = computed(() => {
    const counts = new Map<number, number>()
    for (const edge of flowDraft.value?.edges ?? []) {
      counts.set(edge.from_node_id, (counts.get(edge.from_node_id) ?? 0) + 1)
      counts.set(edge.to_node_id, (counts.get(edge.to_node_id) ?? 0) + 1)
    }
    return counts
  })

  const draftEdges = computed<CanvasEdgeInput[]>(() => {
    const draft = flowDraft.value
    if (!draft) return []
    const kindByNode = new Map(draft.nodes.map((node) => [node.id, canvasKindOf(node.type)]))
    const out: CanvasEdgeInput[] = []
    for (const edge of draft.edges) {
      const fromKind = kindByNode.get(edge.from_node_id)
      const toKind = kindByNode.get(edge.to_node_id)
      if (!fromKind || !toKind) continue
      out.push({
        key: `e${edge.from_node_id}:${edge.to_node_id}`,
        from: { kind: fromKind, id: edge.from_node_id },
        to: { kind: toKind, id: edge.to_node_id },
      })
    }
    return out
  })

  function draftSnapshot(): string {
    return JSON.stringify(flowBodyOf(flowDraft.value))
  }

  function rememberFlowDraftBaseline() {
    flowDraftBaseline.value = draftSnapshot()
  }

  // 用新草稿替换当前草稿，清空错误并以它作为未修改基线。
  function loadDraft(draft: Flow | null) {
    flowDraft.value = draft
    flowError.value = ''
    rememberFlowDraftBaseline()
  }

  // 开关类改动只把开关字段本身落库：以「已保存」的 Flow 结构为底再打补丁，
  // 避免把草稿里未保存的节点/连线一起静默提交（结构改动仍需显式点保存）。
  function patchDraftBaseline(patch: Partial<Pick<Flow, 'enabled' | 'stop_on_match'>>) {
    const base = JSON.parse(flowDraftBaseline.value) as ReturnType<typeof flowBodyOf>
    if (!base) return
    Object.assign(base, patch)
    flowDraftBaseline.value = JSON.stringify(base)
  }

  function draftNodes(type: FlowNodeType): FlowNode[] {
    return flowDraft.value?.nodes.filter((node) => node.type === type) ?? []
  }

  function nextTempNodeId(): number {
    const ids = flowDraft.value?.nodes.map((node) => node.id) ?? []
    return Math.min(0, ...ids) - 1
  }

  // 新节点默认纵向错开摆放，避免与已有节点重叠。
  function nextNodePosY(): number {
    return flowDraft.value?.nodes.length ? flowDraft.value.nodes.length * 90 : 0
  }

  function addNode(node: Omit<FlowNode, 'id'>) {
    if (!flowDraft.value) flowDraft.value = createEmptyDraft()
    flowDraft.value.nodes = [...flowDraft.value.nodes, { ...node, id: nextTempNodeId() }]
    flowError.value = ''
  }

  function connectDraftNodes({ from, to }: CanvasConnection) {
    const draft = flowDraft.value
    if (!draft) return
    if (from.id === to.id) {
      message.warning('不能连接节点自身')
      return
    }
    if (draft.edges.some((edge) => edge.from_node_id === from.id && edge.to_node_id === to.id)) {
      message.info('这条连线已经存在')
      return
    }
    draft.edges = [...draft.edges, { id: 0, from_node_id: from.id, to_node_id: to.id }]
    flowError.value = ''
  }

  function moveDraftNode(_kind: string, id: number, position: { x: number; y: number }) {
    const node = flowDraft.value?.nodes.find((item) => item.id === id)
    if (!node) return
    node.pos_x = Math.round(position.x)
    node.pos_y = Math.round(position.y)
  }

  function removeDraftEdge(key: string) {
    const match = /^e(-?\d+):(-?\d+)$/.exec(key)
    if (!match || !flowDraft.value) return
    const from = Number(match[1])
    const to = Number(match[2])
    flowDraft.value.edges = flowDraft.value.edges.filter((edge) => edge.from_node_id !== from || edge.to_node_id !== to)
  }

  // 删除节点时一并删除与它相连的连线。
  function removeDraftNode(id: number) {
    if (!flowDraft.value) return
    flowDraft.value.nodes = flowDraft.value.nodes.filter((item) => item.id !== id)
    flowDraft.value.edges = flowDraft.value.edges.filter((edge) => edge.from_node_id !== id && edge.to_node_id !== id)
  }

  return {
    flowDraft,
    flowError,
    flowDraftDirty,
    draftHasNodes,
    draftEdgeCountByNode,
    draftEdges,
    rememberFlowDraftBaseline,
    loadDraft,
    patchDraftBaseline,
    draftNodes,
    nextNodePosY,
    addNode,
    connectDraftNodes,
    moveDraftNode,
    removeDraftEdge,
    removeDraftNode,
  }
}
