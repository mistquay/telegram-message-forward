import test from 'node:test'
import assert from 'node:assert/strict'
import type { RuleItemDescriptor, Sink, Source } from '@/types'
import {
  defaultsFor,
  draftLinkLabel,
  formatRuntimeTime,
  sinkDeliveryLabel,
  sourceAccountLabel,
  sourceRuntimeLabel,
  sourceTypeLabel,
} from './flowLabels.ts'

function source(patch: Partial<Source>): Source {
  return { id: 1, type: 'telegram', account_id: 7, name: 's', enabled: true, ...patch } as Source
}

test('formatRuntimeTime keeps month/day hour:minute format', () => {
  assert.equal(formatRuntimeTime(), '')
  assert.equal(formatRuntimeTime(''), '')
  // 不带时区后缀按本地时间解析，输出与运行环境时区无关。
  assert.equal(formatRuntimeTime('2026-03-04T05:06:00'), '03/04 05:06')
})

test('sourceTypeLabel prefers fixed types then display_type', () => {
  assert.equal(sourceTypeLabel(source({ type: 'rss' })), 'RSS')
  assert.equal(sourceTypeLabel(source({ type: 'webhook' })), 'Webhook')
  assert.equal(sourceTypeLabel(source({ config: { display_type: '频道' } })), '频道')
  assert.equal(sourceTypeLabel(source({ config: { display_type: '' } })), 'Telegram')
  assert.equal(sourceTypeLabel(source({})), 'Telegram')
})

test('sourceAccountLabel uses account name when known', () => {
  assert.equal(sourceAccountLabel(source({ type: 'rss' }), 'x'), 'RSS')
  assert.equal(sourceAccountLabel(source({ type: 'webhook' })), 'Webhook')
  assert.equal(sourceAccountLabel(source({}), '主号'), '主号 (#7)')
  assert.equal(sourceAccountLabel(source({})), '账号 #7')
})

test('sourceRuntimeLabel reflects enabled and runner state', () => {
  assert.equal(sourceRuntimeLabel(source({ enabled: false })), '未启用')
  assert.equal(sourceRuntimeLabel(source({ runner_status: 'running' })), '运行中')
  assert.equal(
    sourceRuntimeLabel(source({ runner_status: 'running', runner_recent_message_at: '2026-03-04T05:06:00' })),
    '运行中 · 最近 03/04 05:06',
  )
  assert.equal(sourceRuntimeLabel(source({ runner_last_error: 'boom' })), '未运行 · boom')
  assert.equal(sourceRuntimeLabel(source({})), '未运行')
})

test('sinkDeliveryLabel summarizes 24h delivery', () => {
  assert.equal(sinkDeliveryLabel({ observability: undefined } as Sink), '24h 无投递')
  assert.equal(
    sinkDeliveryLabel({ observability: { delivery_total_24h: 4, delivery_success_24h: 3, success_rate_24h: 0.75 } } as Sink),
    '24h 75% · 3/4',
  )
})

test('draftLinkLabel and defaultsFor', () => {
  assert.equal(draftLinkLabel(0), '未连线')
  assert.equal(draftLinkLabel(2), '已连 2 条线')
  assert.deepEqual(defaultsFor(), {})
  const desc = { type: 'x', fields: [{ key: 'a', default: 1 }, { key: 'b' }] } as unknown as RuleItemDescriptor
  assert.deepEqual(defaultsFor(desc), { a: 1 })
})
