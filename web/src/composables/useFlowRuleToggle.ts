import type { Ref } from 'vue'
import type { MessageApi } from 'naive-ui'
import { flowsApi } from '@/api/client'
import type { Flow, LinearFlow, RuleTarget } from '@/types'
import { errText } from '@/utils/error'
import { applyPatchToFlowGraph } from '@/utils/flowGraph'
import { flowBodyOf } from '@/composables/useFlowDraft'

type FlowRulePatch = Partial<{ enabled: boolean; filter_ids: number[]; source_ids: number[]; targets: RuleTarget[] }>

interface UseFlowRuleToggleOptions {
  flows: Ref<Flow[]>
  rules: Ref<LinearFlow[]>
  message: Pick<MessageApi, 'success' | 'warning' | 'error'>
  // 落库成功后刷新编排数据。
  refresh: () => Promise<void>
}

// 概览画布上对 LinearFlow 投影的快捷操作（启停开关），直接落库不经过聚焦编辑草稿。
export function useFlowRuleToggle({ flows, rules, message, refresh }: UseFlowRuleToggleOptions) {
  // 全局开关基于真实 Flow 图打增量补丁，不走线性投影往返——投影会把
  // 聚焦编辑画出的非线性 DAG 压扁成线性链，静默丢掉分支结构和节点坐标。
  async function saveRule(rule: LinearFlow, patch: FlowRulePatch, okMessage: string) {
    const flow = flows.value.find((item) => item.id === rule.id)
    if (!flow) {
      message.error('Flow 数据未加载，请刷新后重试')
      return
    }
    const result = applyPatchToFlowGraph(flow, patch)
    if (!result.ok) {
      message.warning(`${result.reason}，请编辑此 Flow 后调整`)
      return
    }
    const body = flowBodyOf(result.flow)
    if (!body) return
    try {
      await flowsApi.update(rule.id, body)
      message.success(okMessage)
      await refresh()
    } catch (e) {
      message.error('更新 Flow 失败：' + errText(e))
    }
  }

  async function toggleRule(ruleId: number, value: boolean) {
    const rule = rules.value.find((r) => r.id === ruleId)
    if (!rule) return
    await saveRule(rule, { enabled: value }, value ? '已启用 Flow' : '已停用 Flow')
  }

  return { toggleRule }
}
