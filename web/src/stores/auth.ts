import { defineStore } from 'pinia'
import { isAxiosError } from 'axios'
import { authApi, clearLegacyToken, setupApi } from '@/api/client'
import type { SetupStatus } from '@/types'

// AuthMode 表示当前后端鉴权模式。
type AuthMode = 'unknown' | 'enabled' | 'disabled'

export const useAuthStore = defineStore('auth', {
  state: () => ({
    mode: 'unknown' as AuthMode,
    authenticated: false,
    username: '',
    credentialType: '',
    canBootstrap: false,
    initialized: false,
    // 安装向导状态；phase 不是 ready 时服务尚未正式运行，只能停留在引导页。
    setup: null as SetupStatus | null,
    // 安装向导里输入过的初始化码，用于预填创建管理员表单（只保存在内存）。
    setupCode: '',
  }),
  getters: {
    // 服务处于安装向导或启动中，管理 API 尚不可用。
    inSetup: (state) => !!state.setup && state.setup.phase !== 'ready',
    // 开发免鉴权模式。
    devNoAuth: (state) => state.mode === 'disabled',
    // 是否已具备进入后台的条件。
    canEnter: (state) => state.mode === 'disabled' || state.authenticated,
  },
  actions: {
    // 会话凭证保存在 HttpOnly Cookie 中，前端只维护登录状态。
    clearSession() {
      clearLegacyToken()
      this.authenticated = false
      this.username = ''
      this.credentialType = ''
    },
    // 从后端刷新当前身份状态（公开端点，登录前也可调用）。
    async fetchMe() {
      const me = await authApi.me()
      this.mode = me.auth_enabled ? 'enabled' : 'disabled'
      this.authenticated = me.authenticated
      this.username = me.username ?? ''
      this.credentialType = me.credential_type ?? ''
      this.canBootstrap = me.can_bootstrap
      this.initialized = true
      return me
    },
    // 刷新安装向导状态；返回 true 表示服务已正式运行。
    async fetchSetup() {
      try {
        this.setup = await setupApi.status()
      } catch (e) {
        // 只有旧版后端（没有该接口，返回 404）才按已就绪处理；
        // 网络错误或 5xx（如安装服务切换到正式服务的空窗）需要抛出，由调用方重试。
        if (isAxiosError(e) && e.response?.status === 404) {
          this.setup = null
          return true
        }
        throw e
      }
      return this.setup.phase === 'ready'
    },
    // 首次访问时确保已识别鉴权模式；安装模式下不请求 /auth/me。
    async ensureInitialized() {
      if (this.initialized) return
      if (!(await this.fetchSetup())) {
        this.initialized = true
        return
      }
      await this.fetchMe()
    },
    // 校验并登录：会话由后端写入 HttpOnly Cookie，随后刷新身份。
    async login(username: string, password: string) {
      await authApi.login(username, password)
      await this.fetchMe()
    },
    // 创建首个管理员：会话由后端写入 HttpOnly Cookie，随后刷新身份。
    async bootstrap(username: string, password: string, setupCode: string) {
      const created = await authApi.bootstrapAdmin(username, password, setupCode)
      await this.fetchMe()
      return created
    },
    async changePassword(currentPassword: string, newPassword: string) {
      await authApi.changePassword(currentPassword, newPassword)
      this.clearSession()
    },
    async changeUsername(currentPassword: string, newUsername: string) {
      await authApi.changeUsername(currentPassword, newUsername)
      this.clearSession()
    },
    // 退出登录：清理本地凭证并回到未登录态。
    async logout() {
      try {
        await authApi.logout()
      } catch {
        // 后端不可达时仍清理本地凭证。
      }
      this.clearSession()
    },
  },
})
