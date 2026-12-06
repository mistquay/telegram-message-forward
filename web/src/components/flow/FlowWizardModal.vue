<script setup lang="ts">
/**
 * 分步新建转发规则：选来源 → 设关键词（可选）→ 选渠道与模板 → 命名确认。
 * 生成「来源 →（过滤）→ 渠道」的标准结构，复杂结构仍可在画布上继续编辑。
 */
import { computed, ref, watch } from 'vue'
import { useMessage } from 'naive-ui'
import { flowsApi } from '@/api/client'
import type { Flow, Sink, Source, Template } from '@/types'
import { buildWizardFlow } from '@/utils/flowTemplates'
import { sourceTypeLabel } from '@/utils/flowLabels'
import { errText } from '@/utils/error'

const props = defineProps<{ sources: Source[]; sinks: Sink[]; templates: Template[] }>()
const show = defineModel<boolean>('show', { required: true })
const emit = defineEmits<{ created: [flow: Flow] }>()

const message = useMessage()

const step = ref(1)
const sourceIds = ref<number[]>([])
const includeKeywords = ref<string[]>([])
const excludeKeywords = ref<string[]>([])
const sinkIds = ref<number[]>([])
// 0 表示使用默认格式（不绑定模板）。
const templateId = ref(0)
const name = ref('')
const nameTouched = ref(false)
const saving = ref(false)

watch(show, (open) => {
  if (!open) return
  step.value = 1
  sourceIds.value = []
  includeKeywords.value = []
  excludeKeywords.value = []
  sinkIds.value = []
  templateId.value = 0
  name.value = ''
  nameTouched.value = false
})

const sourceOptions = computed(() =>
  props.sources.map((s) => ({
    label: `${s.name}（${sourceTypeLabel(s)}）${s.enabled ? '' : ' · 已停用'}`,
    value: s.id,
  })),
)
const sinkOptions = computed(() =>
  props.sinks.map((s) => ({ label: `${s.name}${s.enabled ? '' : ' · 已停用'}`, value: s.id })),
)
const templateOptions = computed(() => [
  { label: '默认格式', value: 0 },
  ...props.templates.map((t) => ({ label: t.name, value: t.id })),
])

const nameOf = (list: Array<{ id: number; name: string }>, ids: number[]) =>
  ids.map((id) => list.find((x) => x.id === id)?.name ?? `#${id}`)

const suggestedName = computed(() => {
  const src = nameOf(props.sources, sourceIds.value)
  const dst = nameOf(props.sinks, sinkIds.value)
  const left = src.length > 1 ? `${src[0]} 等 ${src.length} 个来源` : (src[0] ?? '')
  const right = dst.length > 1 ? `${dst[0]} 等 ${dst.length} 个渠道` : (dst[0] ?? '')
  return left && right ? `${left} → ${right}` : ''
})
watch(suggestedName, (v) => {
  if (!nameTouched.value) name.value = v
})

const canNext = computed(() => {
  if (step.value === 1) return sourceIds.value.length > 0
  if (step.value === 3) return sinkIds.value.length > 0
  if (step.value === 4) return name.value.trim().length > 0
  return true
})

const summary = computed(() => ({
  sources: nameOf(props.sources, sourceIds.value).join('、'),
  sinks: nameOf(props.sinks, sinkIds.value).join('、'),
  template: props.templates.find((t) => t.id === templateId.value)?.name ?? '默认格式',
}))

async function create() {
  if (!canNext.value || saving.value) return
  saving.value = true
  try {
    const flow = buildWizardFlow({
      name: name.value,
      sourceIds: sourceIds.value,
      sinkIds: sinkIds.value,
      templateId: templateId.value || null,
      includeKeywords: includeKeywords.value,
      excludeKeywords: excludeKeywords.value,
    })
    const saved = await flowsApi.create({
      name: flow.name,
      enabled: flow.enabled,
      priority: flow.priority,
      stop_on_match: flow.stop_on_match,
      nodes: flow.nodes,
      edges: flow.edges,
    })
    message.success(`转发规则「${saved.name}」已创建并启用`)
    show.value = false
    emit('created', saved)
  } catch (e) {
    message.error('创建失败：' + errText(e))
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <n-modal v-model:show="show" preset="card" title="新建转发规则" style="width: min(640px, calc(100vw - 32px))" :mask-closable="!saving">
    <n-steps :current="step" size="small" class="steps">
      <n-step title="来源" />
      <n-step title="筛选" />
      <n-step title="发送到" />
      <n-step title="确认" />
    </n-steps>

    <div class="body">
      <template v-if="step === 1">
        <p class="hint">要转发哪些频道、群组或订阅的消息？可以多选。</p>
        <n-select v-model:value="sourceIds" :options="sourceOptions" multiple filterable placeholder="选择监听源" />
        <p v-if="!sources.length" class="hint warn">还没有监听源，请先到「监听源」页添加。</p>
      </template>

      <template v-else-if="step === 2">
        <p class="hint">只转发需要的消息（可跳过，跳过表示全部转发）。输入后按回车添加。</p>
        <n-form-item label="包含任一关键词才转发" :show-feedback="false">
          <n-dynamic-tags v-model:value="includeKeywords" />
        </n-form-item>
        <n-form-item label="包含任一排除词则不转发" :show-feedback="false" class="mt">
          <n-dynamic-tags v-model:value="excludeKeywords" />
        </n-form-item>
        <p class="hint">需要正则、按发送者等更细的条件，可以创建后在画布上编辑，或在「过滤器」中配置。</p>
      </template>

      <template v-else-if="step === 3">
        <p class="hint">发送到哪些渠道？可以多选。</p>
        <n-select v-model:value="sinkIds" :options="sinkOptions" multiple filterable placeholder="选择目标渠道" />
        <p v-if="!sinks.length" class="hint warn">还没有目标渠道，请先到「目标渠道」页添加。</p>
        <n-form-item label="消息格式" :show-feedback="false" class="mt">
          <n-select v-model:value="templateId" :options="templateOptions" />
        </n-form-item>
      </template>

      <template v-else>
        <n-form-item label="名称" :show-feedback="false">
          <n-input v-model:value="name" maxlength="100" placeholder="给这条转发规则起个名字" @update:value="nameTouched = true" />
        </n-form-item>
        <dl class="summary">
          <dt>来源</dt>
          <dd>{{ summary.sources }}</dd>
          <dt>筛选</dt>
          <dd>
            <template v-if="!includeKeywords.length && !excludeKeywords.length">全部转发</template>
            <template v-else>
              <span v-if="includeKeywords.length">包含：{{ includeKeywords.join('、') }}</span>
              <span v-if="includeKeywords.length && excludeKeywords.length">；</span>
              <span v-if="excludeKeywords.length">排除：{{ excludeKeywords.join('、') }}</span>
            </template>
          </dd>
          <dt>发送到</dt>
          <dd>{{ summary.sinks }}</dd>
          <dt>格式</dt>
          <dd>{{ summary.template }}</dd>
        </dl>
        <p class="hint">创建后立即启用。</p>
      </template>
    </div>

    <template #footer>
      <div class="footer">
        <n-button v-if="step > 1" :disabled="saving" @click="step--">上一步</n-button>
        <span class="spacer" />
        <n-button v-if="step === 2 && !includeKeywords.length && !excludeKeywords.length" quaternary @click="step++">
          跳过
        </n-button>
        <n-button v-if="step < 4" type="primary" :disabled="!canNext" @click="step++">下一步</n-button>
        <n-button v-else type="primary" :disabled="!canNext" :loading="saving" @click="create">创建</n-button>
      </div>
    </template>
  </n-modal>
</template>

<style scoped>
.steps {
  margin-bottom: 20px;
}
.body {
  min-height: 180px;
}
.hint {
  margin: 0 0 10px;
  color: var(--clay-text-3);
  font-size: 13px;
}
.hint.warn {
  margin-top: 10px;
  color: #d9822b;
}
.mt {
  margin-top: 14px;
}
.summary {
  display: grid;
  grid-template-columns: 64px 1fr;
  gap: 8px 12px;
  margin: 16px 0 12px;
  padding: 12px 14px;
  border-radius: 10px;
  background: var(--clay-surface-2);
  font-size: 13px;
}
.summary dt {
  color: var(--clay-text-3);
}
.summary dd {
  margin: 0;
  color: var(--clay-text);
  word-break: break-all;
}
.footer {
  display: flex;
  align-items: center;
  gap: 8px;
}
.spacer {
  flex: 1;
}
</style>
