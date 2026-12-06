import test from 'node:test'
import assert from 'node:assert/strict'
import { buildFlowFromTemplate, buildLinearSkeleton, isPlaceholderNode, buildWizardFlow } from './flowTemplates.ts'

test('linear skeleton has source → filter → target chain', () => {
  const flow = buildLinearSkeleton()
  assert.deepEqual(
    flow.nodes.map((n) => n.type),
    ['source', 'filter', 'target'],
  )
  assert.equal(flow.edges.length, 2)
  assert.equal(flow.edges[0].from_node_id, flow.nodes[0].id)
  assert.equal(flow.edges[0].to_node_id, flow.nodes[1].id)
  assert.equal(isPlaceholderNode(flow.nodes[0]), true)
  assert.equal(isPlaceholderNode(flow.nodes[2]), true)
})

test('keyword template uses keyword_contains', () => {
  const flow = buildFlowFromTemplate('keyword', { sourceId: 3, sinkId: 9 })
  const filter = flow.nodes.find((n) => n.type === 'filter')
  assert.equal(filter?.config.conditions?.[0]?.type, 'keyword_contains')
  assert.equal(flow.nodes.find((n) => n.type === 'source')?.ref_id, 3)
  assert.equal(flow.nodes.find((n) => n.type === 'target')?.ref_id, 9)
})

test('multi source has two sources into one filter', () => {
  const flow = buildFlowFromTemplate('multi_source')
  const sources = flow.nodes.filter((n) => n.type === 'source')
  assert.equal(sources.length, 2)
  const filterId = flow.nodes.find((n) => n.type === 'filter')?.id
  const intoFilter = flow.edges.filter((e) => e.to_node_id === filterId)
  assert.equal(intoFilter.length, 2)
})

test('template delivery uses processor node', () => {
  const flow = buildFlowFromTemplate('template_delivery')
  assert.equal(
    flow.nodes.some((n) => n.type === 'processor'),
    true,
  )
})

test('buildWizardFlow 无关键词时来源直连渠道', () => {
  const flow = buildWizardFlow({ name: ' 快讯 ', sourceIds: [1, 2], sinkIds: [9] })
  assert.equal(flow.name, '快讯')
  assert.deepEqual(flow.nodes.map((n) => n.type), ['source', 'source', 'target'])
  assert.equal(flow.edges.length, 2)
  assert.ok(flow.edges.every((e) => e.to_node_id === flow.nodes[2].id))
})

test('buildWizardFlow 有关键词时经过一个过滤节点并带模板', () => {
  const flow = buildWizardFlow({
    name: '',
    sourceIds: [1],
    sinkIds: [7, 8],
    templateId: 3,
    includeKeywords: ['美联储', ' ', '加息'],
    excludeKeywords: ['广告'],
  })
  assert.equal(flow.name, '新转发规则')
  const filter = flow.nodes.find((n) => n.type === 'filter')
  assert.ok(filter)
  assert.deepEqual(filter.config.conditions?.map((c) => c.type), ['keyword_contains', 'keyword_excludes'])
  assert.deepEqual((filter.config.conditions?.[0].config as { keywords: string[] }).keywords, ['美联储', '加息'])
  const targets = flow.nodes.filter((n) => n.type === 'target')
  assert.deepEqual(targets.map((t) => t.ref_id), [7, 8])
  assert.ok(targets.every((t) => t.template_id === 3))
  // 1 条来源→过滤 + 2 条过滤→渠道
  assert.equal(flow.edges.length, 3)
  assert.equal(new Set(flow.nodes.map((n) => n.id)).size, flow.nodes.length)
})
