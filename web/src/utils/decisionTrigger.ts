// 处理决策的触发方式标签，与后端 ingest 的 trigger 取值一致。
const DECISION_TRIGGER_LABELS: Record<string, string> = {
  new: '新消息判断',
  edit: '编辑补发判断',
  reconcile: '补处理判断',
}

export function decisionTriggerLabel(trigger: string): string {
  return DECISION_TRIGGER_LABELS[trigger] ?? trigger
}
