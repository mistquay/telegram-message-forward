import { createApp } from 'vue'
import { createPinia } from 'pinia'
import App from './App.vue'
import { router } from './router'
import { clearLegacyToken, setUnauthorizedHandler } from './api/client'
import { useAuthStore } from './stores/auth'
import './theme/clay.css'

const app = createApp(App)
const pinia = createPinia()

app.use(pinia)
app.use(router)

clearLegacyToken()

setUnauthorizedHandler(() => {
  const auth = useAuthStore(pinia)
  auth.clearSession()
  if (router.currentRoute.value.name !== 'login') {
    void router.push({ name: 'login' })
  }
})

app.mount('#app')
