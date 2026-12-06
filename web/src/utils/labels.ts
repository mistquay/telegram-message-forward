// 界面上展示的枚举值中文名，未知值原样返回。

const MESSAGE_TYPES: Record<string, string> = {
  text: '文本',
  photo: '图片',
  video: '视频',
  document: '文件',
  audio: '音频',
  voice: '语音',
  sticker: '贴纸',
  animation: '动图',
}

export function messageTypeLabel(type?: string | null): string {
  if (!type) return '未知'
  return MESSAGE_TYPES[type] ?? type
}

const ACCOUNT_STATUSES: Record<string, string> = {
  active: '已登录',
  logging_in: '登录中',
  inactive: '未登录',
  error: '异常',
  banned: '已封禁',
}

export function accountStatusLabel(status?: string | null): string {
  if (!status) return '未知'
  return ACCOUNT_STATUSES[status] ?? status
}
