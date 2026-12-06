<script setup lang="ts">
import { computed, onMounted, ref, shallowRef } from 'vue'
import { useRouter, type RouteLocationRaw } from 'vue-router'
import { useMessage } from 'naive-ui'
import { dashboardApi, messagesApi } from '@/api/client'
import { useAuthStore } from '@/stores/auth'
import type { DashboardFailureBucket, DashboardSummary, DashboardTrendPoint, MessageItem } from '@/types'
import { errText } from '@/utils/error'
import ClayIcon from '@/components/ClayIcon.vue'

const message = useMessage()
const auth = useAuthStore()
const router = useRouter()

const windowHours = 24
const summary = ref<DashboardSummary | null>(null)
const recent = shallowRef<MessageItem[]>([])
const loading = ref(false)
const loaded = ref(false)

const statusCount = computed(() => summary.value?.status ?? {})
const count = (key: string) => statusCount.value[key] ?? 0
const windowTotal = computed(() => summary.value?.window_total ?? 0)
const failedTotal = computed(() => count('dead') + count('failed'))
// 失败包含 dead（重试用尽）与 failed 两种状态，投递记录一次只能按一种筛选，跳到数量多的那种。
const failedStatus = computed(() => (count('failed') > count('dead') ? 'failed' : 'dead'))

const successRate = computed(() => {
  if (windowTotal.value === 0) return '—'
  const ok = count('success')
  return ok === windowTotal.value ? '100%' : `${((ok / windowTotal.value) * 100).toFixed(1)}%`
})

// 指标行：每个数字都能直接跳到对应筛选的投递记录。
const metrics = computed<Array<{ label: string; value: number; tone?: string; to: RouteLocationRaw }>>(() => [
  { label: '总投递', value: windowTotal.value, to: { name: 'deliveries' } },
  { label: '成功', value: count('success'), tone: 'ok', to: { name: 'deliveries', query: { status: 'success' } } },
  { label: '失败', value: failedTotal.value, tone: failedTotal.value ? 'bad' : '', to: { name: 'deliveries', query: { status: failedStatus.value } } },
  { label: '待重试', value: count('retrying'), tone: count('retrying') ? 'warn' : '', to: { name: 'deliveries', query: { status: 'retrying' } } },
  { label: '待投递', value: count('pending'), to: { name: 'deliveries', query: { status: 'pending' } } },
])

const queue = computed(() => summary.value?.queue ?? { pending: 0, processing: 0, retrying: 0 })
const queueBusy = computed(() => queue.value.pending + queue.value.processing + queue.value.retrying > 0)

const resources = computed(() => {
  const r = summary.value?.resources ?? { accounts: 0, sources: 0, sinks: 0, flows: 0 }
  return [
    { label: 'Telegram 账号', value: r.accounts, icon: 'accounts', to: '/accounts' },
    { label: '监听源', value: r.sources, icon: 'sources', to: '/sources' },
    { label: '目标渠道', value: r.sinks, icon: 'sinks', to: '/sinks' },
    { label: '转发规则', value: r.flows, icon: 'flow', to: '/flow' },
  ]
})

const failureGroups = computed(() => {
  const tf = summary.value?.top_failures
  const groups: Array<{ title: string; items: DashboardFailureBucket[]; query: string }> = [
    { title: '目标渠道', items: tf?.sink ?? [], query: 'sink_id' },
    { title: '监听源', items: tf?.source ?? [], query: 'source_id' },
    { title: '转发规则', items: tf?.flow ?? [], query: '' },
  ]
  return groups.filter((g) => g.items.length > 0)
})

function failureLink(query: string, key: string): RouteLocationRaw {
  const q: Record<string, string> = { status: 'dead' }
  if (query && key && key !== '0') q[query] = key
  return { name: 'deliveries', query: q }
}

const issues = computed(() => summary.value?.account_issues ?? [])
const unauthorizedIssues = computed(() => issues.value.filter((i) => i.kind === 'unauthorized'))
const errorIssues = computed(() => issues.value.filter((i) => i.kind !== 'unauthorized'))
const stoppedSources = computed(() => unauthorizedIssues.value.reduce((n, i) => n + i.source_count, 0))

// ---------- 配置检查清单：必需项全部完成后不再展示 ----------
type ChecklistItem = { key: string; done: boolean; label: string; route: string; optional?: boolean }

const checklistItems = computed<ChecklistItem[]>(() => {
  const s = summary.value?.setup
  if (!s) return []
  const items: ChecklistItem[] = [
    { key: 'app', done: s.has_telegram_app, label: '配置 Telegram App ID / Hash', route: '/accounts?tab=app' },
    { key: 'account', done: s.has_active_account, label: '登录至少一个 Telegram 账号', route: '/accounts' },
    { key: 'source', done: s.has_enabled_source, label: '启用至少一个监听源', route: '/sources' },
    { key: 'sink', done: s.has_enabled_sink, label: '启用至少一个目标渠道', route: '/sinks' },
    { key: 'flow', done: s.has_enabled_flow, label: '启用至少一条转发规则', route: '/flow' },
  ]
  if (s.media_url_recommended) {
    items.push({
      key: 'media',
      done: s.has_media_public_url,
      label: '配置媒体公网地址或 S3（钉钉、Bark 等渠道发图片需要）',
      route: '/settings',
      optional: true,
    })
  }
  return items
})
const checklistDone = computed(() => checklistItems.value.filter((i) => i.done).length)
const showChecklist = computed(
  () => checklistItems.value.length > 0 && !checklistItems.value.every((i) => i.done || i.optional),
)

// ---------- 逐小时趋势（内联 SVG 柱状图） ----------
const trend = computed<DashboardTrendPoint[]>(() => summary.value?.trend ?? [])
const trendMax = computed(() => Math.max(1, ...trend.value.map((p) => p.total)))
const chartH = 96
function barHeight(v: number): number {
  return v <= 0 ? 0 : Math.max(2, (v / trendMax.value) * chartH)
}
function hourLabel(iso: string): string {
  const d = new Date(iso)
  return `${String(d.getHours()).padStart(2, '0')}:00`
}
const hoveredBar = ref<number | null>(null)
const hoveredPoint = computed(() => (hoveredBar.value === null ? null : trend.value[hoveredBar.value] ?? null))

// ---------- 最近消息 ----------
function timeText(iso: string): string {
  const d = new Date(iso)
  const diff = Date.now() - d.getTime()
  if (diff < 60_000) return '刚刚'
  if (diff < 3600_000) return `${Math.floor(diff / 60_000)} 分钟前`
  if (diff < 86_400_000) return `${Math.floor(diff / 3600_000)} 小时前`
  return `${d.getMonth() + 1}-${d.getDate()} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}
function snippet(m: MessageItem): string {
  const text = (m.text ?? '').replace(/\s+/g, ' ').trim()
  if (text) return text.length > 90 ? text.slice(0, 90) + '…' : text
  if (m.media?.length) return `[${m.message_type === 'photo' ? '图片' : '媒体'}]`
  return '（无文本）'
}
function deliveryBadge(m: MessageItem): { text: string; tone: string } {
  const d = m.deliveries
  if (!d || d.total === 0) return { text: '未转发', tone: '' }
  if (d.dead + d.failed > 0) return { text: `${d.dead + d.failed} 失败`, tone: 'bad' }
  if (d.pending + d.processing + d.retrying > 0) return { text: '投递中', tone: 'warn' }
  return { text: `已送达 ${d.success}`, tone: 'ok' }
}

async function load() {
  if (!auth.canEnter) return
  loading.value = true
  try {
    const [sum, msgs] = await Promise.all([
      dashboardApi.summary(windowHours),
      messagesApi.page({ limit: 8 }).catch(() => null),
    ])
    summary.value = sum
    recent.value = msgs?.data ?? []
  } catch (e) {
    message.error('加载失败：' + errText(e))
  } finally {
    loading.value = false
    loaded.value = true
  }
}

onMounted(load)
</script>

<template>
  <div class="dash">
    <!-- 需要处理的问题：只在有问题时出现 -->
    <div v-if="unauthorizedIssues.length || errorIssues.length || failedTotal" class="issues">
      <div v-if="unauthorizedIssues.length" class="issue tone-bad" role="alert">
        <ClayIcon name="alert" :size="18" class="issue-icon" />
        <div class="issue-body">
          <strong>{{ unauthorizedIssues.length }} 个 Telegram 账号登录已失效</strong>
          <span>
            {{ unauthorizedIssues.map((i) => i.name).join('、') }}
            <template v-if="stoppedSources">——相关的 {{ stoppedSources }} 个监听源已停止接收消息。</template>
          </span>
        </div>
        <n-button size="small" type="error" secondary @click="router.push('/accounts')">去重新登录</n-button>
      </div>
      <div v-if="errorIssues.length" class="issue tone-warn" role="alert">
        <ClayIcon name="alert" :size="18" class="issue-icon" />
        <div class="issue-body">
          <strong>{{ errorIssues.length }} 个账号监听异常</strong>
          <span>{{ errorIssues.map((i) => i.name).join('、') }}，正在自动重试。</span>
        </div>
        <n-button size="small" secondary @click="router.push('/accounts')">查看账号</n-button>
      </div>
      <div v-if="failedTotal" class="issue tone-warn">
        <ClayIcon name="alert" :size="18" class="issue-icon" />
        <div class="issue-body">
          <strong>近 {{ windowHours }} 小时有 {{ failedTotal }} 条投递失败</strong>
          <span>失败的投递不会自动重发，可在投递记录中查看原因并重试。</span>
        </div>
        <n-button size="small" secondary @click="router.push({ name: 'deliveries', query: { status: failedStatus } })">
          查看失败
        </n-button>
      </div>
    </div>

    <!-- 配置检查清单：只在必需项未完成时出现 -->
    <section v-if="showChecklist" class="card checklist">
      <header class="card-head">
        <h2>开始使用</h2>
        <span class="muted">已完成 {{ checklistDone }}/{{ checklistItems.length }}</span>
      </header>
      <div class="checklist-items">
        <button
          v-for="item in checklistItems"
          :key="item.key"
          class="check-item"
          :class="{ done: item.done }"
          type="button"
          @click="router.push(item.route)"
        >
          <span class="check-mark"><ClayIcon v-if="item.done" name="check" :size="14" /></span>
          <span class="check-label">{{ item.label }}</span>
          <n-tag v-if="item.optional && !item.done" size="tiny" :bordered="false">建议</n-tag>
          <ClayIcon name="chevron" :size="16" class="check-go" />
        </button>
      </div>
    </section>

    <!-- 近 24 小时投递 -->
    <section class="card">
      <header class="card-head">
        <h2>近 {{ windowHours }} 小时投递</h2>
        <n-button size="small" quaternary :loading="loading" @click="load">
          <template #icon><ClayIcon name="refresh" :size="15" /></template>
          刷新
        </n-button>
      </header>

      <n-skeleton v-if="!loaded" text :repeat="3" />
      <template v-else>
        <div class="metrics">
          <div class="metric metric-rate">
            <span class="metric-value">{{ successRate }}</span>
            <span class="metric-label">成功率</span>
          </div>
          <button
            v-for="m in metrics"
            :key="m.label"
            type="button"
            class="metric"
            :class="m.tone && `tone-${m.tone}`"
            @click="router.push(m.to)"
          >
            <span class="metric-value">{{ m.value }}</span>
            <span class="metric-label">{{ m.label }}</span>
          </button>
        </div>

        <div v-if="trend.length" class="chart" @mouseleave="hoveredBar = null">
          <div class="chart-tip muted">
            <template v-if="hoveredPoint">
              {{ hourLabel(hoveredPoint.hour) }}：共 {{ hoveredPoint.total }}，成功 {{ hoveredPoint.success }}，失败
              {{ hoveredPoint.failed }}
            </template>
            <template v-else>每小时投递量（鼠标移到柱子上查看明细）</template>
          </div>
          <svg
            class="chart-svg"
            :viewBox="`0 0 ${trend.length * 12} ${chartH}`"
            preserveAspectRatio="none"
            role="img"
            :aria-label="`近 ${windowHours} 小时逐小时投递量`"
          >
            <g v-for="(p, i) in trend" :key="p.hour" @mouseenter="hoveredBar = i">
              <rect :x="i * 12" y="0" width="12" :height="chartH" class="bar-hit" />
              <rect
                :x="i * 12 + 2"
                :y="chartH - barHeight(p.total)"
                width="8"
                :height="barHeight(p.total - p.failed)"
                rx="1.5"
                class="bar-ok"
                :class="{ active: hoveredBar === i }"
              />
              <rect
                v-if="p.failed"
                :x="i * 12 + 2"
                :y="chartH - barHeight(p.failed)"
                width="8"
                :height="barHeight(p.failed)"
                rx="1.5"
                class="bar-bad"
              />
            </g>
          </svg>
          <div class="chart-axis muted">
            <span>{{ hourLabel(trend[0].hour) }}</span>
            <span>{{ hourLabel(trend[Math.floor(trend.length / 2)].hour) }}</span>
            <span>现在</span>
          </div>
        </div>

        <div class="queue muted" :class="{ busy: queueBusy }">
          队列：{{ queue.pending }} 待领取 · {{ queue.processing }} 处理中 · {{ queue.retrying }} 等待重试
        </div>
      </template>
    </section>

    <div class="grid">
      <!-- 最近消息 -->
      <section class="card">
        <header class="card-head">
          <h2>最近消息</h2>
          <n-button size="small" quaternary icon-placement="right" @click="router.push('/messages')">
            全部消息
            <template #icon><ClayIcon name="chevron" :size="15" /></template>
          </n-button>
        </header>
        <n-skeleton v-if="!loaded" text :repeat="5" />
        <div v-else-if="!recent.length" class="empty muted">还没有收到消息。</div>
        <ul v-else class="recent">
          <li v-for="m in recent" :key="m.id">
            <button type="button" class="recent-item" @click="router.push('/messages')">
              <span class="recent-meta">
                <span class="recent-source">{{ m.source_name || `来源 #${m.source_id}` }}</span>
                <span class="muted">{{ timeText(m.received_at) }}</span>
              </span>
              <span class="recent-text">{{ snippet(m) }}</span>
              <span class="badge" :class="`tone-${deliveryBadge(m).tone}`">{{ deliveryBadge(m).text }}</span>
            </button>
          </li>
        </ul>
      </section>

      <div class="side">
        <!-- 资源入口 -->
        <section class="card">
          <header class="card-head"><h2>资源</h2></header>
          <div class="resources">
            <button v-for="r in resources" :key="r.label" type="button" class="resource" @click="router.push(r.to)">
              <ClayIcon :name="r.icon" :size="18" class="resource-icon" />
              <span class="resource-label">{{ r.label }}</span>
              <span class="resource-value">{{ r.value }}</span>
              <ClayIcon name="chevron" :size="15" class="resource-go" />
            </button>
          </div>
        </section>

        <!-- 失败排行：只在有失败时出现 -->
        <section v-if="failureGroups.length" class="card">
          <header class="card-head"><h2>失败最多</h2></header>
          <div v-for="g in failureGroups" :key="g.title" class="fail-group">
            <div class="fail-title muted">{{ g.title }}</div>
            <button
              v-for="item in g.items"
              :key="item.key + item.label"
              type="button"
              class="fail-item"
              @click="router.push(failureLink(g.query, item.key))"
            >
              <span>{{ item.label }}</span>
              <strong>{{ item.count }}</strong>
            </button>
          </div>
        </section>

        <!-- AI 整理：配置过才显示 -->
        <section v-if="summary?.ai && summary.ai.profiles > 0" class="card">
          <header class="card-head">
            <h2>AI 整理</h2>
            <n-button size="small" quaternary @click="router.push('/ai-digests')">
              <template #icon><ClayIcon name="chevron" :size="15" /></template>
            </n-button>
          </header>
          <p class="ai-line">
            {{ summary.ai.profiles }} 个任务，近 {{ windowHours }} 小时运行 {{ summary.ai.runs }} 次<span
              v-if="summary.ai.failed"
              class="text-bad"
              >（失败 {{ summary.ai.failed }}）</span
            >，消耗 {{ summary.ai.tokens.toLocaleString() }} tokens。
          </p>
        </section>
      </div>
    </div>
  </div>
</template>

<style scoped>
.dash {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.muted {
  color: var(--clay-text-3);
  font-size: 13px;
}
button {
  font: inherit;
  color: inherit;
}

/* ---------- 卡片 ---------- */
.card {
  padding: 18px 20px;
  border: 1px solid var(--clay-border);
  border-radius: 12px;
  background: var(--clay-surface);
}
.card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 14px;
}
.card-head h2 {
  margin: 0;
  font-size: 15px;
  font-weight: 700;
  color: var(--clay-text);
}

/* ---------- 问题提示 ---------- */
.issues {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.issue {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px 16px;
  border-radius: 12px;
  border: 1px solid transparent;
}
.issue.tone-bad {
  background: var(--clay-error-soft);
  border-color: rgba(229, 92, 84, 0.3);
}
.issue.tone-warn {
  background: var(--clay-warning-soft);
  border-color: rgba(239, 154, 76, 0.3);
}
.issue-icon {
  flex-shrink: 0;
}
.tone-bad .issue-icon {
  color: var(--clay-error);
}
.tone-warn .issue-icon {
  color: #d9822b;
}
.issue-body {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
  font-size: 13px;
  color: var(--clay-text-2);
}
.issue-body strong {
  font-size: 14px;
  color: var(--clay-text);
}

/* ---------- 检查清单 ---------- */
.checklist-items {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  gap: 8px;
}
.check-item {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px 12px;
  border: 1px solid var(--clay-border);
  border-radius: 10px;
  background: var(--clay-surface);
  cursor: pointer;
  text-align: left;
  transition: border-color 0.15s ease;
}
.check-item:hover {
  border-color: var(--clay-primary);
}
.check-mark {
  width: 20px;
  height: 20px;
  border-radius: 50%;
  border: 1.5px solid var(--clay-border-strong);
  display: grid;
  place-items: center;
  flex-shrink: 0;
}
.check-item.done .check-mark {
  border-color: #2fb896;
  background: #2fb896;
  color: #fff;
}
.check-item.done .check-label {
  color: var(--clay-text-3);
  text-decoration: line-through;
}
.check-label {
  flex: 1;
  font-size: 13px;
}
.check-go {
  color: var(--clay-text-3);
}

/* ---------- 指标行 ---------- */
.metrics {
  display: grid;
  grid-template-columns: 1.2fr repeat(5, 1fr);
  gap: 10px;
}
@media (max-width: 900px) {
  .metrics {
    grid-template-columns: repeat(3, 1fr);
  }
}
.metric {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 2px;
  padding: 12px 14px;
  border: 1px solid var(--clay-border);
  border-radius: 10px;
  background: var(--clay-surface);
  cursor: pointer;
  text-align: left;
  transition: border-color 0.15s ease;
}
button.metric:hover {
  border-color: var(--clay-primary);
}
.metric-rate {
  cursor: default;
  background: var(--clay-primary-soft);
  border-color: transparent;
}
.metric-value {
  font-size: 22px;
  font-weight: 700;
  line-height: 1.2;
  color: var(--clay-text);
  font-variant-numeric: tabular-nums;
}
.metric-rate .metric-value {
  color: var(--clay-primary);
}
.metric-label {
  font-size: 12px;
  color: var(--clay-text-3);
}
.metric.tone-ok .metric-value {
  color: #22a07f;
}
.metric.tone-bad .metric-value {
  color: var(--clay-error);
}
.metric.tone-warn .metric-value {
  color: #d9822b;
}

/* ---------- 趋势图 ---------- */
.chart {
  margin-top: 16px;
}
.chart-tip {
  min-height: 18px;
  margin-bottom: 6px;
  font-size: 12px;
}
.chart-svg {
  display: block;
  width: 100%;
  height: 96px;
}
.bar-hit {
  fill: transparent;
}
.bar-ok {
  fill: var(--clay-primary);
  opacity: 0.55;
  transition: opacity 0.12s ease;
}
.bar-ok.active {
  opacity: 1;
}
.bar-bad {
  fill: var(--clay-error);
}
.chart-axis {
  display: flex;
  justify-content: space-between;
  margin-top: 4px;
  font-size: 11px;
}
.queue {
  margin-top: 12px;
  padding-top: 12px;
  border-top: 1px solid var(--clay-border);
  font-size: 12px;
}
.queue.busy {
  color: #d9822b;
}

/* ---------- 下半部分 ---------- */
.grid {
  display: grid;
  grid-template-columns: minmax(0, 2fr) minmax(280px, 1fr);
  gap: 16px;
  align-items: start;
}
@media (max-width: 1000px) {
  .grid {
    grid-template-columns: 1fr;
  }
}
.side {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.empty {
  padding: 24px 0;
  text-align: center;
}

.recent {
  list-style: none;
  margin: 0;
  padding: 0;
}
.recent li + li {
  border-top: 1px solid var(--clay-border);
}
.recent-item {
  width: 100%;
  display: grid;
  grid-template-columns: 150px minmax(0, 1fr) auto;
  align-items: center;
  gap: 12px;
  padding: 10px 6px;
  border: 0;
  background: transparent;
  cursor: pointer;
  text-align: left;
  border-radius: 8px;
}
.recent-item:hover {
  background: var(--clay-surface-2);
}
.recent-meta {
  display: flex;
  flex-direction: column;
  min-width: 0;
}
.recent-source {
  font-size: 13px;
  font-weight: 600;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.recent-meta .muted {
  font-size: 12px;
}
.recent-text {
  font-size: 13px;
  color: var(--clay-text-2);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
@media (max-width: 640px) {
  .recent-item {
    grid-template-columns: minmax(0, 1fr) auto;
  }
  .recent-text {
    grid-column: 1 / -1;
    grid-row: 2;
  }
}
.badge {
  font-size: 12px;
  padding: 2px 8px;
  border-radius: 999px;
  background: var(--clay-sunken);
  color: var(--clay-text-3);
  white-space: nowrap;
}
.badge.tone-ok {
  background: var(--clay-success-soft);
  color: #22a07f;
}
.badge.tone-bad {
  background: var(--clay-error-soft);
  color: var(--clay-error);
}
.badge.tone-warn {
  background: var(--clay-warning-soft);
  color: #d9822b;
}

.resources {
  display: flex;
  flex-direction: column;
}
.resource {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px 6px;
  border: 0;
  border-radius: 8px;
  background: transparent;
  cursor: pointer;
  text-align: left;
}
.resource:hover {
  background: var(--clay-surface-2);
}
.resource + .resource {
  border-top: 1px solid var(--clay-border);
  border-radius: 0;
}
.resource-icon {
  color: var(--clay-text-3);
}
.resource-label {
  flex: 1;
  font-size: 13px;
}
.resource-value {
  font-weight: 700;
  font-variant-numeric: tabular-nums;
}
.resource-go {
  color: var(--clay-text-3);
}

.fail-group + .fail-group {
  margin-top: 12px;
}
.fail-title {
  font-size: 12px;
  margin-bottom: 4px;
}
.fail-item {
  width: 100%;
  display: flex;
  justify-content: space-between;
  gap: 12px;
  padding: 6px 4px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  cursor: pointer;
  font-size: 13px;
  text-align: left;
}
.fail-item:hover {
  background: var(--clay-surface-2);
}
.fail-item strong {
  color: var(--clay-error);
}
.ai-line {
  margin: 0;
  font-size: 13px;
  color: var(--clay-text-2);
  line-height: 1.7;
}
.text-bad {
  color: var(--clay-error);
}
</style>
