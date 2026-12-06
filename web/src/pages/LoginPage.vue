<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useMessage } from 'naive-ui'
import { useAuthStore } from '@/stores/auth'
import { errText } from '@/utils/error'
import ClayIcon from '@/components/ClayIcon.vue'
import { setupApi } from '@/api/client'
import { randomUsername } from '@/utils/randomUsername'

const router = useRouter()
const message = useMessage()
const auth = useAuthStore()

const loading = ref(false)
const ready = ref(false)

// 表单输入。
const username = ref('')
const password = ref('')
const bootstrapUsername = ref(randomUsername())
const bootstrapPassword = ref('')
const bootstrapConfirm = ref('')
const bootstrapSetupCode = ref('')

// 安装向导（数据库连接）表单。
const setupCode = ref('')
const setupDSN = ref('')
const setupKey = ref('')
const showMigrateKey = ref(false)
const waitingStart = ref(false)
let pollTimer: ReturnType<typeof setTimeout> | null = null

// 展示模式：setup（填写数据库） / starting（服务启动中） / dev（免鉴权） /
// bootstrap（首次创建管理员） / login（登录）。
const mode = computed<'setup' | 'starting' | 'dev' | 'bootstrap' | 'login'>(() => {
  if (auth.setup?.needs_setup) return 'setup'
  if (auth.inSetup || waitingStart.value) return 'starting'
  if (auth.devNoAuth) return 'dev'
  if (auth.canBootstrap) return 'bootstrap'
  return 'login'
})
const dsnFromEnv = computed(() => auth.setup?.database_source === 'env')
const keyConfigured = computed(() => !!auth.setup && auth.setup.key_source !== 'none')
const startFailed = computed(() => auth.setup?.phase === 'start_failed')

onMounted(async () => {
  try {
    await auth.ensureInitialized()
  } catch (e) {
    message.error('无法连接后端：' + errText(e))
  } finally {
    ready.value = true
  }
  if (auth.inSetup && !auth.setup?.needs_setup) {
    // 打开页面时服务正在启动（或启动失败重试中），等待其就绪。
    waitForReady()
    return
  }
  // 免鉴权或已登录时直接进入后台。
  if (auth.canEnter) {
    void router.replace({ name: 'dashboard' })
  }
})

onBeforeUnmount(() => {
  if (pollTimer) clearTimeout(pollTimer)
})

// 轮询服务状态：安装完成后服务会切换到正式模式（连接数据库、执行迁移），完成后进入下一步。
function waitForReady() {
  waitingStart.value = true
  const tick = async () => {
    let isReady = false
    try {
      isReady = await auth.fetchSetup()
    } catch {
      // 切换期间短暂不可达，继续等待。
    }
    if (!isReady) {
      pollTimer = setTimeout(tick, 2000)
      return
    }
    try {
      await auth.fetchMe()
    } catch (e) {
      message.error('服务已启动，但读取登录状态失败：' + errText(e))
    }
    waitingStart.value = false
    bootstrapSetupCode.value = auth.setupCode || bootstrapSetupCode.value
    if (auth.canEnter) {
      enter()
    }
  }
  pollTimer = setTimeout(tick, 1500)
}

async function doSetup() {
  if (!setupCode.value.trim()) {
    message.warning('请输入启动日志中的首次初始化码')
    return
  }
  if (!dsnFromEnv.value && !setupDSN.value.trim()) {
    message.warning('请填写 PostgreSQL 连接串')
    return
  }
  const key = setupKey.value.trim()
  if (key && key.length !== 32) {
    message.warning('加密密钥必须是 32 个字符')
    return
  }
  loading.value = true
  try {
    await setupApi.saveDatabase(setupCode.value.trim(), dsnFromEnv.value ? '' : setupDSN.value.trim(), key)
    auth.setupCode = setupCode.value.trim()
    setupDSN.value = ''
    setupKey.value = ''
    message.success('数据库已连接，配置已保存，正在启动服务…')
    await auth.fetchSetup().catch(() => undefined)
    waitForReady()
  } catch (e) {
    const text = errText(e)
    if (text.includes('原来的加密密钥') || text.includes('不匹配')) showMigrateKey.value = true
    message.error(text)
  } finally {
    loading.value = false
  }
}

function regenerateUsername() {
  bootstrapUsername.value = randomUsername()
}

function enter() {
  void router.replace({ name: 'dashboard' })
}

async function doLogin() {
  if (!username.value.trim() || !password.value) {
    message.warning('请输入用户名和密码')
    return
  }
  loading.value = true
  try {
    await auth.login(username.value.trim(), password.value)
    message.success('登录成功')
    enter()
  } catch (e) {
    message.error('登录失败：' + errText(e))
  } finally {
    loading.value = false
  }
}

async function doBootstrap() {
  if (!bootstrapSetupCode.value.trim()) {
    message.warning('请输入启动日志中的首次初始化码')
    return
  }
  const name = bootstrapUsername.value.trim()
  if (!name || !bootstrapPassword.value) {
    message.warning('请输入管理员用户名和密码')
    return
  }
  if ([...bootstrapPassword.value].length < 16) {
    message.warning('密码至少需要 16 个字符，建议使用密码管理器生成')
    return
  }
  if ([...name].length < 3 || [...name].length > 64 || /[\s\p{Cc}]/u.test(name)) {
    message.warning('用户名需要 3～64 个字符，不能包含空白')
    return
  }
  if (bootstrapPassword.value !== bootstrapConfirm.value) {
    message.warning('两次输入的密码不一致')
    return
  }
  loading.value = true
  try {
    await auth.bootstrap(name, bootstrapPassword.value, bootstrapSetupCode.value.trim())
    auth.setupCode = ''
    message.success(`管理员 ${name} 已创建，请记住用户名`)
    enter()
  } catch (e) {
    message.error('初始化失败：' + errText(e))
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <div class="login-wrap">
    <div class="login-card">
      <div class="brand">
        <div class="brand-badge">
          <ClayIcon name="telegram" :size="30" />
        </div>
        <div class="brand-text">
          <span class="brand-name">TG Forward</span>
          <span class="brand-sub">消息转发管理后台</span>
        </div>
      </div>

      <n-spin :show="!ready">
        <!-- 安装向导：连接数据库 -->
        <div v-if="mode === 'setup'">
          <n-alert type="info" title="首次启动：连接数据库">
            服务需要一个 PostgreSQL 数据库。请先在服务启动日志中找到「首次初始化码」（如
            <n-text code>docker compose logs app</n-text>），下一步创建管理员时会继续使用它。
          </n-alert>
          <n-space vertical class="mt">
            <n-input v-model:value="setupCode" placeholder="首次初始化码，如 ABCD-EFGH-JKMN" />
            <n-alert v-if="dsnFromEnv" type="success" :show-icon="true">
              数据库连接已由环境变量 <n-text code>TMF_DATABASE_DSN</n-text> 指定，将直接使用它。
            </n-alert>
            <n-input
              v-else
              v-model:value="setupDSN"
              type="password"
              show-password-on="click"
              :input-props="{ autocomplete: 'off', spellcheck: false }"
              placeholder="postgres://user:pass@host:5432/db?sslmode=require"
            />
            <template v-if="!keyConfigured">
              <n-checkbox v-model:checked="showMigrateKey">迁移已有数据库（填写原加密密钥）</n-checkbox>
              <n-input
                v-if="showMigrateKey"
                v-model:value="setupKey"
                type="password"
                show-password-on="click"
                :input-props="{ autocomplete: 'off', spellcheck: false }"
                placeholder="原 encryption_key（32 个字符）"
              />
              <n-text v-else depth="3" style="font-size: 12px">
                新数据库会自动生成加密密钥，保存在数据卷的配置文件中，请注意备份数据卷。
              </n-text>
            </template>
            <n-button type="primary" block :loading="loading" @click="doSetup">
              测试连接并保存
            </n-button>
          </n-space>
        </div>

        <!-- 服务启动中 -->
        <div v-else-if="mode === 'starting'">
          <n-alert v-if="startFailed" type="warning" title="服务启动失败，正在自动重试">
            常见原因：数据库暂时不可用，或另一个实例仍在使用同一数据库。详细原因请查看
            <n-text code>docker compose logs app</n-text>。
          </n-alert>
          <n-space v-else vertical align="center" class="mt">
            <n-spin size="medium" />
            <n-text depth="3">正在连接数据库并初始化，通常需要几秒钟…</n-text>
          </n-space>
        </div>

        <!-- 开发免鉴权 -->
        <div v-else-if="mode === 'dev'">
          <n-alert type="warning" title="开发免鉴权模式">
            当前后端已关闭管理 API 鉴权（<n-text code>auth_enabled=false</n-text>），
            仅建议在本地开发或单人使用。
          </n-alert>
          <n-button class="mt" type="primary" block @click="enter">直接进入后台</n-button>
        </div>

        <!-- 首次初始化 -->
        <div v-else-if="mode === 'bootstrap'">
          <n-alert type="info" title="首次使用：创建管理员">
            系统尚无管理员。用户名已随机生成，可以直接使用、点「换一个」，或改成自己想要的名字。
            初始化码见服务启动日志（<n-text code>docker compose logs app</n-text>）。
          </n-alert>
          <n-space vertical class="mt">
            <n-input v-model:value="bootstrapSetupCode" placeholder="首次初始化码，如 ABCD-EFGH-JKMN" />
            <n-input-group>
              <n-input
                v-model:value="bootstrapUsername"
                :input-props="{ autocomplete: 'username' }"
                placeholder="管理员用户名（3～64 个字符）"
              />
              <n-button @click="regenerateUsername">换一个</n-button>
            </n-input-group>
            <n-input
              v-model:value="bootstrapPassword"
              type="password"
              show-password-on="click"
              placeholder="登录密码（至少 16 个字符）"
            />
            <n-input
              v-model:value="bootstrapConfirm"
              type="password"
              show-password-on="click"
              placeholder="再次输入密码"
              @keyup.enter="doBootstrap"
            />
            <n-button type="primary" block :loading="loading" @click="doBootstrap">
              创建管理员
            </n-button>
          </n-space>
        </div>

        <!-- 登录 -->
        <div v-else>
          <n-space vertical>
            <n-text depth="3">输入管理员用户名和密码登录后台。</n-text>
            <n-input
              v-model:value="username"
              placeholder="用户名"
              @keyup.enter="doLogin"
            />
            <n-input
              v-model:value="password"
              type="password"
              show-password-on="click"
              placeholder="密码"
              @keyup.enter="doLogin"
            />
            <n-button type="primary" block :loading="loading" @click="doLogin">登录</n-button>
            <n-text depth="3" style="font-size: 12px">
              API Token 仍可在设置页维护，供脚本或运维调用使用。
            </n-text>
          </n-space>
        </div>
      </n-spin>
    </div>
  </div>
</template>

<style scoped>
.login-wrap {
  position: relative;
  min-height: 100vh;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 20px;
  overflow: hidden;
  background: var(--clay-bg);
}

.login-card {
  position: relative;
  z-index: 1;
  width: 428px;
  max-width: 100%;
  padding: 36px 34px;
  border: 1px solid var(--clay-border);
  border-radius: 12px;
  background: var(--clay-surface);
  box-shadow: var(--clay-extruded);
}

.brand {
  display: flex;
  align-items: center;
  gap: 15px;
  margin-bottom: 24px;
}
.brand-badge {
  width: 60px;
  height: 60px;
  border-radius: 12px;
  display: grid;
  place-items: center;
  color: #fff;
  background: linear-gradient(150deg, #56b0ea, #2f8fd6);
  box-shadow: 0 4px 12px rgba(24, 108, 170, 0.24);
  flex-shrink: 0;
}
.brand-text {
  display: flex;
  flex-direction: column;
  line-height: 1.25;
}
.brand-name {
  font-size: 24px;
  font-weight: 900;
  letter-spacing: 0.3px;
  color: var(--n-text-color, #22364a);
}
.brand-sub {
  font-size: 13px;
  font-weight: 600;
  color: var(--clay-text-2);
}
.mt {
  margin-top: 16px;
}

.login-card :deep(.n-input) {
  min-height: 42px;
}

.login-card :deep(.n-button) {
  min-height: 42px;
}

@media (max-width: 480px) {
  .login-card {
    padding: 28px 22px;
    border-radius: 10px;
  }
}
</style>
