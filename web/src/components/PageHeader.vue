<script setup lang="ts">
import { inject, useSlots } from 'vue'
import { PAGE_HEADER_COMPACT } from '@/components/pageHeaderContext'

// icon 保留为兼容参数：页面标题不再配彩色图标块，保持界面克制。
defineProps<{ title: string; desc?: string; icon?: string }>()

// 被合并到标签页容器时，标签名已经说明了页面，不再重复显示大标题。
const compact = inject(PAGE_HEADER_COMPACT, false)
const slots = useSlots()
</script>

<template>
  <header v-if="!compact || desc || slots.actions" class="page-header" :class="{ compact }">
    <div class="ph-titles">
      <h1 v-if="!compact" class="ph-title">{{ title }}</h1>
      <p v-if="desc" class="ph-desc">{{ desc }}</p>
    </div>
    <div v-if="slots.actions" class="ph-actions">
      <slot name="actions" />
    </div>
  </header>
</template>

<style scoped>
.page-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  flex-wrap: wrap;
  padding: 2px 0 4px;
}

.page-header.compact {
  align-items: center;
  padding: 0;
}

.ph-titles {
  min-width: 0;
}

.ph-title {
  margin: 0;
  color: var(--clay-text);
  font-size: 20px;
  font-weight: 700;
  line-height: 1.25;
  text-wrap: balance;
}

.ph-desc {
  margin: 4px 0 0;
  color: var(--clay-text-2);
  font-size: 13px;
}

.compact .ph-desc {
  margin: 0;
}

.ph-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

@media (max-width: 640px) {
  .ph-actions {
    width: 100%;
  }

  .ph-actions :deep(.n-button) {
    flex: 1;
  }
}
</style>
