<template>
  <div class="login-container">
    <div class="login-topbar">
      <button class="theme-switch" type="button" @click="toggleTheme">
        <el-icon><component :is="isDark ? 'Sunny' : 'Moon'" /></el-icon>
        <span>{{ isDark ? '浅色模式' : '深色模式' }}</span>
      </button>
    </div>

    <div class="login-shell">
      <div class="login-panel">
        <div class="login-header">
          <div class="brand-row">
            <svg viewBox="0 0 28 28" fill="none" xmlns="http://www.w3.org/2000/svg" class="brand-svg" aria-hidden="true">
              <rect width="28" height="28" rx="6" fill="currentColor" />
              <path d="M9.5 8.5V18.5H18.5" stroke="var(--brand-fg)" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round" />
              <circle cx="17.5" cy="11" r="2.2" fill="#0066FF" />
            </svg>
            <span class="brand-name">LazyOps</span>
          </div>
          <p class="brand-subtitle">多云基础设施与运维控制面</p>
        </div>

        <el-form ref="formRef" :model="form" :rules="rules" class="login-form" label-position="top" @keyup.enter="handleLogin">
          <el-form-item label="用户名" prop="username">
            <el-input
              ref="usernameRef"
              v-model="form.username"
              class="auth-input"
              placeholder="请输入账号"
              autocomplete="username"
              @input="loginError = ''"
            />
          </el-form-item>

          <el-form-item label="密码" prop="password" class="password-item">
            <el-input
              v-model="form.password"
              class="auth-input"
              :type="showPassword ? 'text' : 'password'"
              placeholder="请输入密码"
              autocomplete="current-password"
              @input="loginError = ''"
              @keydown="handlePasswordKeyState"
              @keyup="handlePasswordKeyState"
            >
              <template #suffix>
                <button class="password-visibility" type="button" @click="showPassword = !showPassword">
                  {{ showPassword ? '隐藏' : '显示' }}
                </button>
              </template>
            </el-input>
            <div v-if="capsLockOn" class="caps-indicator">
              <el-icon><WarningFilled /></el-icon>
              <span>大写锁定已开启</span>
            </div>
          </el-form-item>

          <el-alert v-if="loginError" :title="loginError" type="error" :closable="false" class="login-error" />

          <el-form-item class="submit-item">
            <el-button
              type="primary"
              :loading="loading"
              :disabled="loading"
              class="login-submit"
              @click="handleLogin"
            >
              {{ loading ? '正在验证...' : '进入控制台' }}
            </el-button>
          </el-form-item>
        </el-form>
      </div>
    </div>

    <el-dialog
      v-model="changePwdVisible"
      title="首次登录请修改默认密码"
      width="440px"
      :close-on-click-modal="false"
      :close-on-press-escape="false"
      :show-close="false"
    >
      <el-alert type="warning" show-icon :closable="false" title="检测到当前账号仍在使用默认密码，需先修改后再进入系统。" />
      <el-form ref="changePwdRef" :model="changePwdForm" :rules="changePwdRules" label-position="top" style="margin-top: 14px;">
        <el-form-item label="新密码" prop="new_password">
          <el-input v-model="changePwdForm.new_password" type="password" show-password placeholder="请输入新密码（至少 8 位）" />
        </el-form-item>
        <el-form-item label="确认新密码" prop="confirm_password">
          <el-input v-model="changePwdForm.confirm_password" type="password" show-password placeholder="请再次输入新密码" @keyup.enter="submitChangePassword" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="cancelForceChange">退出登录</el-button>
        <el-button type="primary" :loading="changePwdLoading" @click="submitChangePassword">确认修改</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import axios from 'axios'
import { ElMessage, ElMessageBox } from 'element-plus'
import { WarningFilled } from '@element-plus/icons-vue'
import { useTheme } from '@/utils/theme'

const router = useRouter()
const { isDark, toggleTheme } = useTheme()
const formRef = ref(null)
const usernameRef = ref(null)
const loading = ref(false)
const showPassword = ref(false)
const capsLockOn = ref(false)
const changePwdVisible = ref(false)
const changePwdRef = ref(null)
const changePwdLoading = ref(false)
const pendingToken = ref('')
const pendingUserID = ref('')
const loginPassword = ref('')
const loginError = ref('')

const form = reactive({
  username: '',
  password: ''
})

const changePwdForm = reactive({
  new_password: '',
  confirm_password: ''
})

const rules = {
  username: [{ required: true, message: '请输入用户名', trigger: 'blur' }],
  password: [{ required: true, message: '请输入密码', trigger: 'blur' }]
}

const changePwdRules = {
  new_password: [
    { required: true, message: '请输入新密码', trigger: 'blur' },
    { min: 8, message: '新密码至少 8 位', trigger: 'blur' }
  ],
  confirm_password: [
    { required: true, message: '请再次输入新密码', trigger: 'blur' },
    {
      validator: (rule, value, callback) => {
        void rule
        if (value !== changePwdForm.new_password) {
          callback(new Error('两次输入的新密码不一致'))
          return
        }
        callback()
      },
      trigger: 'blur'
    }
  ]
}

const setLoginSession = (payload) => {
  localStorage.setItem('token', payload.token)
  const userInfo = payload.user_info || null
  if (userInfo) {
    localStorage.setItem('user_info', JSON.stringify(userInfo))
    const rCode = userInfo.role?.code || (typeof userInfo.role === 'string' ? userInfo.role : '') || (form.username === 'admin' ? 'admin' : '')
    localStorage.setItem('role_code', rCode)
    let perms = userInfo.role?.permissions?.map((p) => p.code) || []
    if (rCode === 'admin' || userInfo.username === 'admin' || perms.length === 0) {
      perms = ['*']
    }
    localStorage.setItem('permissions', JSON.stringify(perms))
  } else {
    localStorage.setItem('user_info', JSON.stringify({ username: form.username || 'admin', role: 'admin' }))
    localStorage.setItem('role_code', 'admin')
    localStorage.setItem('permissions', JSON.stringify(['*']))
  }
}

const clearLoginSession = () => {
  localStorage.removeItem('token')
  localStorage.removeItem('permissions')
  localStorage.removeItem('user_info')
  localStorage.removeItem('role_code')
}

const cancelForceChange = () => {
  clearLoginSession()
  changePwdVisible.value = false
  changePwdForm.new_password = ''
  changePwdForm.confirm_password = ''
  pendingToken.value = ''
  pendingUserID.value = ''
  loginPassword.value = ''
}

const submitChangePassword = async () => {
  if (!changePwdRef.value || !pendingToken.value || !pendingUserID.value) return
  await changePwdRef.value.validate(async (valid) => {
    if (!valid) return
    changePwdLoading.value = true
    try {
      const res = await axios.put(
        `/api/v1/rbac/users/${pendingUserID.value}/password`,
        {
          old_password: loginPassword.value,
          new_password: changePwdForm.new_password
        },
        {
          headers: { Authorization: `Bearer ${pendingToken.value}` }
        }
      )
      if (res.data.code !== 0) {
        ElMessage.error(res.data.message || '修改密码失败')
        return
      }
      ElMessage.success('密码修改成功，请重新登录')
      cancelForceChange()
    } catch (e) {
      ElMessage.error(e?.response?.data?.message || '修改密码失败')
    } finally {
      changePwdLoading.value = false
    }
  })
}

const parseLoginError = (rawMessage, statusCode = 0, errorCode = '') => {
  const message = String(rawMessage || '').trim()
  const lower = message.toLowerCase()

  if (errorCode === 'ECONNABORTED') return '请求超时，请稍后重试'
  if (!statusCode) return '网络错误：无法连接到服务端'
  if (statusCode >= 500) return '服务端异常，请稍后重试'
  if (lower.includes('用户不存在')) return '账号不存在，请检查用户名'
  if (lower.includes('密码错误')) return '密码错误，请重新输入'
  if (lower.includes('用户已被禁用')) return '账号已被禁用，请联系管理员'
  if (lower.includes('token')) return '登录态无效，请重新登录'
  if (lower.includes('参数错误')) return '登录参数错误，请检查输入'
  return message || '登录失败，请稍后重试'
}

const handlePasswordKeyState = (event) => {
  capsLockOn.value = Boolean(event?.getModifierState?.('CapsLock'))
}

const handleLogin = async () => {
  if (!formRef.value || loading.value) return
  loginError.value = ''
  await formRef.value.validate(async (valid) => {
    if (!valid) return
    loading.value = true
    try {
      const res = await axios.post('/api/v1/login', form)
      if (res.data.code === 0) {
        loginError.value = ''
        const payload = res.data.data || {}
        setLoginSession(payload)
        if (payload.must_change_password) {
          pendingToken.value = payload.token || ''
          pendingUserID.value = payload.user_info?.id || ''
          loginPassword.value = form.password
          changePwdVisible.value = true
          return
        }
        if (payload.recommend_change_password) {
          await ElMessageBox.alert('当前使用的是默认管理员密码，建议立即修改密码以提升安全性。', '安全提示', {
            confirmButtonText: '我知道了',
            type: 'warning'
          })
        }
        router.push('/')
        return
      }
      loginError.value = parseLoginError(res.data.message, 401)
      ElMessage.error(loginError.value)
    } catch (e) {
      const statusCode = Number(e?.response?.status || 0)
      const msg = e?.response?.data?.message || e?.message || ''
      loginError.value = parseLoginError(msg, statusCode, e?.code)
      ElMessage.error(loginError.value)
    } finally {
      loading.value = false
    }
  })
}

onMounted(() => {
  usernameRef.value?.focus?.()
})
</script>

<style scoped>
.login-container {
  position: relative;
  min-height: 100vh;
  display: flex;
  justify-content: center;
  align-items: center;
  padding: 24px 16px;
  background-color: var(--page-bg);
  background-image: radial-gradient(var(--border-default) 1px, transparent 1px);
  background-size: 24px 24px;
}

.login-topbar {
  position: absolute;
  top: 20px;
  right: 24px;
}

.theme-switch {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 32px;
  padding: 0 11px;
  border: 1px solid var(--border-default);
  border-radius: 6px;
  background: var(--surface-card);
  color: var(--el-text-color-secondary);
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
  transition: border-color 0.12s ease, color 0.12s ease;
}
.theme-switch:hover {
  border-color: var(--border-strong);
  color: var(--el-text-color-primary);
}

.login-shell {
  width: min(388px, calc(100vw - 32px));
}

.login-panel {
  background: var(--surface-card);
  border: 1px solid var(--border-default);
  border-radius: 10px;
  padding: 32px 28px 28px;
  box-shadow: var(--shadow-md);
}

.login-header {
  margin-bottom: 24px;
}

.brand-row {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  color: var(--ink-primary);
  --brand-fg: var(--ink-on-primary);
}

.brand-svg {
  width: 28px;
  height: 28px;
  display: block;
}

.brand-name {
  font-size: 20px;
  font-weight: 700;
  letter-spacing: -0.025em;
  color: var(--el-text-color-primary);
}

.brand-subtitle {
  margin: 8px 0 0;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}

.login-form :deep(.el-form-item) {
  margin-bottom: 16px;
}

.login-form :deep(.el-form-item__label) {
  font-size: 12.5px;
  font-weight: 500;
  color: var(--el-text-color-primary);
  padding-bottom: 5px;
  line-height: 1.4;
}

.login-form :deep(.el-input__wrapper) {
  min-height: 40px;
  padding: 0 12px;
}

.login-form :deep(.el-input__inner) {
  font-size: 13.5px;
}

.password-item :deep(.el-form-item__content) {
  display: block;
}

.password-visibility {
  border: none;
  background: transparent;
  color: var(--el-text-color-secondary);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  padding: 0 2px;
}
.password-visibility:hover {
  color: var(--el-text-color-primary);
}

.caps-indicator {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  margin-top: 6px;
  color: #b45309;
  font-size: 12px;
}

.login-error {
  margin: 2px 0 16px;
}

.submit-item {
  margin-bottom: 0 !important;
  margin-top: 20px;
}

.login-submit {
  width: 100%;
  height: 40px;
  font-size: 13.5px;
  font-weight: 500;
}
</style>
