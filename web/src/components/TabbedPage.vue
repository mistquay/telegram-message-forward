<script setup lang="ts">
/**
 * 把几个相关页面合并到同一个菜单项下，用标签切换。
 *
 * 当前标签保存在路由参数 ?tab= 中（默认标签不带参数），刷新和分享链接都能回到同一标签；
 * 切换标签时清掉其他页面自己的筛选参数。被合并页面里的 PageHeader 进入紧凑模式，不再重复显示大标题。
 */
import { computed, provide, type Component } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { PAGE_HEADER_COMPACT } from '@/components/pageHeaderContext'

export interface TabDef {
  key: string
  label: string
  component: Component
}

const props = defineProps<{ tabs: TabDef[] }>()

const route = useRoute()
const router = useRouter()

provide(PAGE_HEADER_COMPACT, true)

const defaultKey = computed(() => props.tabs[0]?.key ?? '')
const active = computed(() => {
  const raw = route.query.tab
  const key = Array.isArray(raw) ? raw[0] : raw
  return props.tabs.some((t) => t.key === key) ? (key as string) : defaultKey.value
})
const activeTab = computed(() => props.tabs.find((t) => t.key === active.value) ?? props.tabs[0])

function select(key: string) {
  if (key === active.value) return
  void router.replace({ query: key === defaultKey.value ? {} : { tab: key } })
}
</script>

<template>
  <div class="tabbed">
    <nav class="tabbed-bar" role="tablist">
      <button
        v-for="t in tabs"
        :key="t.key"
        type="button"
        role="tab"
        class="tabbed-tab"
        :class="{ active: t.key === active }"
        :aria-selected="t.key === active"
        @click="select(t.key)"
      >
        {{ t.label }}
      </button>
    </nav>
    <div role="tabpanel">
      <component :is="activeTab.component" :key="activeTab.key" />
    </div>
  </div>
</template>

<style scoped>
.tabbed-bar {
  display: flex;
  gap: 4px;
  margin-bottom: 16px;
  border-bottom: 1px solid var(--clay-border);
  overflow-x: auto;
}
.tabbed-tab {
  position: relative;
  padding: 8px 14px 10px;
  border: 0;
  background: transparent;
  color: var(--clay-text-2);
  font: inherit;
  font-size: 14px;
  font-weight: 600;
  white-space: nowrap;
  cursor: pointer;
  transition: color 0.15s ease;
}
.tabbed-tab:hover {
  color: var(--clay-text);
}
.tabbed-tab.active {
  color: var(--clay-primary);
}
.tabbed-tab.active::after {
  content: '';
  position: absolute;
  left: 10px;
  right: 10px;
  bottom: -1px;
  height: 2px;
  border-radius: 2px;
  background: var(--clay-primary);
}
.tabbed-tab:focus-visible {
  outline: 2px solid var(--clay-primary);
  outline-offset: -2px;
  border-radius: 6px;
}
</style>
