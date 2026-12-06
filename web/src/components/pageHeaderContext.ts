import type { InjectionKey } from 'vue'

// 页面被合并到标签页容器中时为 true：PageHeader 不再显示大标题，只保留说明与操作按钮。
export const PAGE_HEADER_COMPACT: InjectionKey<boolean> = Symbol('page-header-compact')
