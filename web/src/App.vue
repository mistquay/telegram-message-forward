<script setup lang="ts">
import { computed, h, onBeforeUnmount, onMounted, provide, shallowRef, watch } from 'vue'
import { RouterView, useRoute, useRouter } from 'vue-router'
import type { DropdownOption, MenuOption } from 'naive-ui'
import { darkTheme } from 'naive-ui'
import { useAuthStore } from '@/stores/auth'
import ClayIcon from '@/components/ClayIcon.vue'
import { PAGE_HEADER_COMPACT } from '@/components/pageHeaderContext'
import { clayDark, clayLight } from '@/theme/clay'

const router = useRouter()
const route = useRoute()
const auth = useAuthStore()

// 主题：用户选过就记住，否则跟随系统。
const THEME_KEY = 'tmf-theme'
function initialDark(): boolean {
  const saved = localStorage.getItem(THEME_KEY)
  if (saved === 'dark' || saved === 'light') return saved === 'dark'
  return window.matchMedia?.('(prefers-color-scheme: dark)').matches ?? false
}
const dark = shallowRef(initialDark())
function toggleTheme() {
  dark.value = !dark.value
  localStorage.setItem(THEME_KEY, dark.value ? 'dark' : 'light')
}

// 页面名统一显示在顶栏，页面内的 PageHeader 只保留说明与操作按钮。
provide(PAGE_HEADER_COMPACT, true)
const collapsed = shallowRef(false)
const drawerOpen = shallowRef(false)
const isMobile = shallowRef(false)

const theme = computed(() => (dark.value ? darkTheme : null))
const themeOverrides = computed(() => (dark.value ? clayDark : clayLight))
const isLoginRoute = computed(() => route.name === 'login')
const activeKey = computed(() => route.name as string)
const currentTitle = computed(() => (route.meta.title as string) ?? '')

const userOptions = computed<DropdownOption[]>(() => [
  { label: '账户与安全', key: 'settings', icon: icon('key') },
  { type: 'divider', key: 'd1' },
  { label: '退出登录', key: 'logout', icon: icon('logout') },
])

function handleUser(key: string) {
  if (key === 'settings') void router.push({ name: 'settings' })
  if (key === 'logout') void logout()
}

let mq: MediaQueryList | null = null

watch(
  dark,
  (value) => {
    document.documentElement.dataset.clayTheme = value ? 'dark' : 'light'
  },
  { immediate: true },
)

function icon(name: string) {
  return () => h(ClayIcon, { name, size: 18 })
}

// 菜单只保留顶层入口：投递记录、过滤器、模板、Telegram App 配置作为标签并入对应页面。
const menuOptions: MenuOption[] = [
  {
    type: 'group', label: '日常', key: 'workspace', children: [
      { label: '概览', key: 'dashboard', icon: icon('dashboard') },
      { label: '消息中心', key: 'messages', icon: icon('messages') },
      { label: '转发编排', key: 'flow', icon: icon('flow') },
    ],
  },
  {
    type: 'group', label: '接入', key: 'resources', children: [
      { label: 'Telegram 账号', key: 'accounts', icon: icon('accounts') },
      { label: '监听源', key: 'sources', icon: icon('sources') },
      { label: '目标渠道', key: 'sinks', icon: icon('sinks') },
    ],
  },
  {
    type: 'group', label: '扩展', key: 'processing', children: [
      { label: 'AI 整理', key: 'ai-digests', icon: icon('ai') },
      { label: '聊天归档', key: 'chat-archives', icon: icon('archive') },
    ],
  },
  {
    type: 'group', label: '系统', key: 'system', children: [
      { label: '设置', key: 'settings', icon: icon('settings') },
    ],
  },
]

function applyMedia() {
  isMobile.value = mq?.matches ?? false
  if (!isMobile.value) drawerOpen.value = false
}

onMounted(() => {
  mq = window.matchMedia('(max-width: 768px)')
  applyMedia()
  mq.addEventListener('change', applyMedia)
})

onBeforeUnmount(() => mq?.removeEventListener('change', applyMedia))

function toggleNav() {
  if (isMobile.value) drawerOpen.value = !drawerOpen.value
  else collapsed.value = !collapsed.value
}

function handleMenu(key: string) {
  router.push({ name: key })
  drawerOpen.value = false
}

async function logout() {
  await auth.logout()
  router.push({ name: 'login' })
}
</script>

<template>
  <NConfigProvider :theme="theme" :theme-overrides="themeOverrides">
    <NMessageProvider>
      <NDialogProvider>
        <RouterView v-if="isLoginRoute" />

        <NLayout v-else has-sider class="shell">
          <NLayoutSider
            v-if="!isMobile"
            :bordered="false"
            :width="248"
            :collapsed="collapsed"
            :collapsed-width="72"
            collapse-mode="width"
            :native-scrollbar="false"
            class="sider"
            :class="{ collapsed }"
          >
            <div class="brand" :class="{ collapsed }">
              <div class="brand-badge">
                <ClayIcon name="telegram" :size="22" />
              </div>
              <div v-show="!collapsed" class="brand-text">
                <span class="brand-name">TG Forward</span>
                <span class="brand-sub">消息转发中枢</span>
              </div>
            </div>

            <NMenu
              :value="activeKey"
              :options="menuOptions"
              :collapsed="collapsed"
              :collapsed-width="72"
              :collapsed-icon-size="21"
              :indent="16"
              @update:value="handleMenu"
            />
          </NLayoutSider>

          <NLayout class="main">
            <NLayoutHeader class="header">
              <div class="top-left">
                <button class="nav-toggle" type="button" aria-label="切换导航" @click="toggleNav">
                  <ClayIcon name="menu" :size="20" />
                </button>
                <h1 class="route-title">{{ currentTitle }}</h1>
              </div>
              <div class="top-actions">
                <NTag v-if="auth.devNoAuth" size="small" type="warning" :bordered="false">免鉴权模式</NTag>
                <NTooltip>
                  <template #trigger>
                    <button
                      class="icon-btn"
                      type="button"
                      :aria-label="dark ? '切换到浅色' : '切换到深色'"
                      @click="toggleTheme"
                    >
                      <ClayIcon :name="dark ? 'sun' : 'moon'" :size="18" />
                    </button>
                  </template>
                  {{ dark ? '切换到浅色' : '切换到深色' }}
                </NTooltip>
                <NDropdown
                  v-if="!auth.devNoAuth"
                  trigger="click"
                  placement="bottom-end"
                  :options="userOptions"
                  @select="handleUser"
                >
                  <button class="user-btn" type="button" aria-label="账号菜单">
                    <span class="user-avatar"><ClayIcon name="user" :size="16" /></span>
                    <span class="user-name">{{ auth.username || '管理员' }}</span>
                  </button>
                </NDropdown>
              </div>
            </NLayoutHeader>

            <NLayoutContent class="content" :native-scrollbar="false">
              <main class="content-inner">
                <RouterView />
              </main>
            </NLayoutContent>
          </NLayout>
        </NLayout>

        <NDrawer v-model:show="drawerOpen" :width="252" placement="left" class="mobile-drawer">
          <NDrawerContent :body-content-style="{ padding: '0' }" :native-scrollbar="false">
            <div class="brand drawer-brand">
              <div class="brand-badge">
                <ClayIcon name="telegram" :size="22" />
              </div>
              <div class="brand-text">
                <span class="brand-name">TG Forward</span>
                <span class="brand-sub">消息转发中枢</span>
              </div>
            </div>
            <NMenu :value="activeKey" :options="menuOptions" :indent="16" @update:value="handleMenu" />
          </NDrawerContent>
        </NDrawer>
      </NDialogProvider>
    </NMessageProvider>
  </NConfigProvider>
</template>

<style scoped>
.shell {
  height: 100vh;
  background: var(--clay-bg);
}

.sider {
  height: 100vh;
  border-right: 1px solid var(--clay-border);
  background: var(--clay-surface) !important;
  box-shadow: 6px 0 18px rgba(15, 23, 42, 0.04);
}

.brand {
  display: flex;
  align-items: center;
  gap: 12px;
  height: 64px;
  padding: 0 18px;
  border-bottom: 1px solid var(--clay-border);
  overflow: hidden;
}

.brand.collapsed {
  justify-content: center;
  padding: 0;
}

.brand-badge {
  width: 36px;
  height: 36px;
  display: grid;
  place-items: center;
  flex-shrink: 0;
  border-radius: 9px;
  color: #fff;
  background: linear-gradient(135deg, #45a9ea, #237fc2);
  box-shadow: 0 2px 6px rgba(35, 127, 194, 0.24);
}

.brand-text {
  display: flex;
  flex-direction: column;
  min-width: 0;
  line-height: 1.2;
}

.brand-name {
  color: var(--clay-text);
  font-size: 17px;
  font-weight: 800;
}

.brand-sub {
  margin-top: 2px;
  color: var(--clay-text-3);
  font-size: 12px;
}

.sider :deep(.n-menu) {
  padding: 12px 10px;
}

.sider :deep(.n-menu-item-group-title) {
  padding-top: 14px;
  color: var(--clay-text-3);
  font-size: 11px;
  font-weight: 700;
}

.sider :deep(.n-menu-item-content) {
  position: relative;
  border-radius: 10px !important;
  box-shadow: none !important;
  transform: none !important;
  transition: background-color 0.14s ease, color 0.14s ease !important;
}

.sider :deep(.n-menu-item-content:hover),
.sider :deep(.n-menu-item-content:active),
.sider :deep(.n-menu-item-content:focus),
.sider :deep(.n-menu-item-content:focus-visible),
.sider :deep(.n-menu-item-content.n-menu-item-content--selected),
.sider :deep(.n-menu-item-content.n-menu-item-content--selected:hover),
.sider :deep(.n-menu-item-content.n-menu-item-content--selected:active) {
  box-shadow: none !important;
  transform: none !important;
}

.sider :deep(.n-menu-item-content.n-menu-item-content--selected) {
  transform: none;
}

/* naive 的 ::before 是整块背景层且自带 background-color 过渡，不能挪作指示条：
   取消选中时几何覆盖立即失效，残留的颜色过渡会把整块菜单项闪成主色。
   选中态背景层保持透明，指示条改画在 ::after 上。 */
.sider :deep(.n-menu-item-content.n-menu-item-content--selected::before),
.sider :deep(.n-menu-item-content.n-menu-item-content--selected:hover::before) {
  background-color: transparent;
}

.sider :deep(.n-menu-item-content.n-menu-item-content--selected::after) {
  position: absolute;
  left: 8px;
  top: 11px;
  width: 3px;
  height: 20px;
  border-radius: 999px;
  background: var(--clay-primary);
  content: '';
}

.sider.collapsed :deep(.n-menu) {
  padding: 12px 0;
}

.sider.collapsed :deep(.n-menu-item-group-title) {
  display: none;
}

.sider.collapsed :deep(.n-menu-item) {
  display: flex;
  justify-content: center;
}

.sider.collapsed :deep(.n-menu-item-content) {
  /* naive-ui 的菜单项是 grid("icon content arrow")，图标列宽为 auto；
     绝对定位图标时包含块会退化为 0 宽的 icon 网格区域导致 left:50% 失效，
     因此收起态改为单区域网格并用 place-items 居中。 */
  width: 48px !important;
  height: 48px !important;
  margin: 0 auto;
  padding: 0 !important;
  grid-template-areas: 'icon' !important;
  grid-template-columns: 1fr !important;
  place-items: center !important;
}

.sider.collapsed :deep(.n-menu-item-content-header) {
  display: none;
}

.sider.collapsed :deep(.n-menu-item-content__icon) {
  width: 24px !important;
  height: 24px !important;
  margin: 0 !important;
  display: grid !important;
  place-items: center !important;
}

.sider.collapsed :deep(.n-menu-item-content__icon svg) {
  display: block;
  margin: 0;
}

.sider.collapsed :deep(.n-menu-item-content.n-menu-item-content--selected::after) {
  display: none;
}

.main {
  min-width: 0;
}

.header {
  position: sticky;
  top: 0;
  z-index: 20;
  height: 64px;
  padding: 0 22px;
  border-bottom: 1px solid var(--clay-border);
  background: color-mix(in srgb, var(--clay-surface) 92%, transparent) !important;
  backdrop-filter: blur(14px);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
}

.top-left,
.top-actions {
  display: flex;
  align-items: center;
  min-width: 0;
}

.top-left {
  gap: 12px;
}

.top-actions {
  gap: 12px;
  flex-shrink: 0;
}

.nav-toggle {
  width: 36px;
  height: 36px;
  border: none;
  border-radius: 10px;
  display: grid;
  place-items: center;
  flex-shrink: 0;
  cursor: pointer;
  color: var(--clay-text-2);
  background: var(--clay-surface);
  border: 1px solid var(--clay-border);
  box-shadow: none;
  transition: box-shadow 0.15s ease-out, transform 0.15s ease-out, color 0.18s ease;
}

.nav-toggle:hover {
  color: var(--clay-primary);
  border-color: var(--clay-border-strong);
  background: var(--clay-surface-2);
}

.nav-toggle:focus-visible {
  color: var(--clay-primary);
  outline: 2px solid var(--clay-primary);
  outline-offset: 2px;
}

.nav-toggle:active {
  color: var(--clay-primary);
  box-shadow: var(--clay-press);
  transform: scale(0.97);
  transition-duration: 0.08s;
}

.route-title {
  margin: 0;
  color: var(--clay-text);
  font-size: 17px;
  font-weight: 700;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.icon-btn {
  width: 36px;
  height: 36px;
  display: grid;
  place-items: center;
  border: 1px solid var(--clay-border);
  border-radius: 10px;
  color: var(--clay-text-2);
  background: var(--clay-surface);
  cursor: pointer;
  transition: color 0.15s ease, border-color 0.15s ease, background 0.15s ease;
}

.icon-btn:hover {
  color: var(--clay-primary);
  border-color: var(--clay-border-strong);
  background: var(--clay-surface-2);
}

.user-btn {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  height: 36px;
  max-width: 200px;
  padding: 0 12px 0 4px;
  border: 1px solid var(--clay-border);
  border-radius: 999px;
  color: var(--clay-text);
  background: var(--clay-surface);
  font: inherit;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
  transition: border-color 0.15s ease, background 0.15s ease;
}

.user-btn:hover {
  border-color: var(--clay-border-strong);
  background: var(--clay-surface-2);
}

.user-avatar {
  width: 28px;
  height: 28px;
  display: grid;
  place-items: center;
  border-radius: 50%;
  color: var(--clay-primary);
  background: var(--clay-primary-soft);
  flex-shrink: 0;
}

.user-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.icon-btn:focus-visible,
.user-btn:focus-visible {
  outline: 2px solid var(--clay-primary);
  outline-offset: 2px;
}

.content {
  padding: 0;
}

.content-inner {
  width: min(100% - 40px, 1480px);
  min-height: calc(100vh - 64px);
  margin: 0 auto;
  padding: 22px 0 32px;
}

.drawer-brand {
  background: var(--clay-surface);
}

.mobile-drawer :deep(.n-drawer-content) {
  background: var(--clay-surface) !important;
}

@media (max-width: 768px) {
  .header {
    height: 58px;
    padding: 0 14px;
  }

  .content-inner {
    width: calc(100% - 24px);
    min-height: calc(100vh - 58px);
    padding: 16px 0 24px;
  }

  .route-title {
    font-size: 16px;
  }

  .user-name {
    display: none;
  }

  .user-btn {
    padding: 0 4px;
  }
}
</style>
