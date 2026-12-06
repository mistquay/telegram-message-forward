// 转发编排相关的纯展示函数：只依赖入参，不读取组件状态。
// 本文件只能有 type-only 导入，保证 node:test 可以直接运行。
import type { RuleItemDescriptor, Sink, Source } from '@/types'

// 运行状态里的短时间（月/日 时:分），来源、渠道、编排页共用同一格式。
export function formatRuntimeTime(value?: string): string {
  if (!value) return ''
  return new Intl.DateTimeFormat('zh-CN', {
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  }).format(new Date(value))
}

export function sourceTypeLabel(source: Source): string {
  if (source.type === 'rss') return 'RSS'
  if (source.type === 'webhook') return 'Webhook'
  const displayType = source.config?.display_type
  if (typeof displayType === 'string' && displayType) return displayType
  return 'Telegram'
}

// accountName 由调用方按 source.account_id 查出；RSS/Webhook 来源不使用。
export function sourceAccountLabel(source: Source, accountName?: string): string {
  if (source.type === 'rss') return 'RSS'
  if (source.type === 'webhook') return 'Webhook'
  return accountName ? `${accountName} (#${source.account_id})` : `账号 #${source.account_id}`
}

export function sourceRuntimeLabel(source: Source): string {
  if (!source.enabled) return '未启用'
  if (source.runner_status === 'running') {
    return source.runner_recent_message_at ? `运行中 · 最近 ${formatRuntimeTime(source.runner_recent_message_at)}` : '运行中'
  }
  return source.runner_last_error ? `未运行 · ${source.runner_last_error}` : '未运行'
}

export function sinkDeliveryLabel(sink: Sink): string {
  const total = sink.observability?.delivery_total_24h ?? 0
  if (!total) return '24h 无投递'
  const success = sink.observability?.delivery_success_24h ?? 0
  const rate = Math.round((sink.observability?.success_rate_24h ?? 0) * 100)
  return `24h ${rate}% · ${success}/${total}`
}

export function draftLinkLabel(count: number): string {
  return count ? `已连 ${count} 条线` : '未连线'
}

// 处理器/条件描述里带默认值的字段，作为新建配置的初始值。
export function defaultsFor(desc?: RuleItemDescriptor): Record<string, unknown> {
  const out: Record<string, unknown> = {}
  for (const field of desc?.fields ?? []) {
    if (field.default !== undefined) out[field.key] = field.default
  }
  return out
}
