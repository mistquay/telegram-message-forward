import { defineAsyncComponent, type Component } from 'vue'
import { createRouter, createWebHistory, type LocationQuery, type RouteRecordRaw } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import TabbedPage from '@/components/TabbedPage.vue'

// 标签页里的页面按需加载，保持各页面独立分包。
const lazy = (loader: () => Promise<{ default: Component }>) => defineAsyncComponent(loader)

function toTab(path: string, tab: string, query: LocationQuery) {
  return { path, query: { ...query, tab } }
}

const routes: RouteRecordRaw[] = [
  { path: '/', redirect: '/dashboard' },
  {
    path: '/login',
    name: 'login',
    component: () => import('@/pages/LoginPage.vue'),
    meta: { title: '登录', public: true },
  },
  { path: '/dashboard', name: 'dashboard', component: () => import('@/pages/DashboardPage.vue'), meta: { title: '概览' } },
  {
    path: '/messages',
    name: 'messages',
    component: TabbedPage,
    props: {
      tabs: [
        { key: 'messages', label: '消息', component: lazy(() => import('@/pages/MessagesPage.vue')) },
        { key: 'deliveries', label: '投递记录', component: lazy(() => import('@/pages/DeliveriesPage.vue')) },
      ],
    },
    meta: { title: '消息中心' },
  },
  {
    path: '/flow',
    name: 'flow',
    component: TabbedPage,
    props: {
      tabs: [
        { key: 'flow', label: '转发规则', component: lazy(() => import('@/pages/FlowPage.vue')) },
        { key: 'filters', label: '过滤器', component: lazy(() => import('@/pages/FiltersPage.vue')) },
        { key: 'templates', label: '消息模板', component: lazy(() => import('@/pages/TemplatesPage.vue')) },
      ],
    },
    meta: { title: '转发编排' },
  },
  {
    path: '/accounts',
    name: 'accounts',
    component: TabbedPage,
    props: {
      tabs: [
        { key: 'accounts', label: '账号', component: lazy(() => import('@/pages/AccountsPage.vue')) },
        { key: 'app', label: 'App 与代理', component: lazy(() => import('@/pages/TelegramConfigPage.vue')) },
      ],
    },
    meta: { title: 'Telegram 账号' },
  },
  { path: '/sources', name: 'sources', component: () => import('@/pages/SourcesPage.vue'), meta: { title: '监听源' } },
  { path: '/sinks', name: 'sinks', component: () => import('@/pages/SinksPage.vue'), meta: { title: '目标渠道' } },
  { path: '/chat-archives', name: 'chat-archives', component: () => import('@/pages/ChatArchivesPage.vue'), meta: { title: '聊天归档' } },
  { path: '/ai-digests', name: 'ai-digests', component: () => import('@/pages/AIDigestsPage.vue'), meta: { title: 'AI 整理' } },
  { path: '/settings', name: 'settings', component: () => import('@/pages/SettingsPage.vue'), meta: { title: '设置' } },

  // 合并进标签页后的旧地址：保留原有筛选参数，跳到对应标签（代码里按名称跳转的链接也继续可用）。
  { path: '/rules', redirect: '/flow' },
  { path: '/deliveries', name: 'deliveries', redirect: (to) => toTab('/messages', 'deliveries', to.query) },
  { path: '/filters', name: 'filters', redirect: (to) => toTab('/flow', 'filters', to.query) },
  { path: '/templates', name: 'templates', redirect: (to) => toTab('/flow', 'templates', to.query) },
  { path: '/telegram-config', name: 'telegram-config', redirect: (to) => toTab('/accounts', 'app', to.query) },
]

export const router = createRouter({
  history: createWebHistory(),
  routes,
})

// 全局登录守卫：识别鉴权模式后决定是否放行或跳转登录页。
router.beforeEach(async (to) => {
  const auth = useAuthStore()
  try {
    await auth.ensureInitialized()
  } catch {
    // /auth/me 请求失败（如后端不可用）不阻断到登录页的导航。
  }

  if (to.meta.public) {
    // 已可进入后台时，登录页重定向到仪表盘。
    if (to.name === 'login' && auth.canEnter) {
      return { name: 'dashboard' }
    }
    return true
  }

  if (!auth.canEnter) {
    return { name: 'login' }
  }
  return true
})
