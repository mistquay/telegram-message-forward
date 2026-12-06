import test from 'node:test'
import assert from 'node:assert/strict'
import { buildFlowFromTemplate, buildLinearSkeleton, isPlaceholderNode } from './flowTemplates.ts'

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
