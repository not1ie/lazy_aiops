<template>
  <div class="login-container" @mousemove="handlePointerMove" @mouseleave="handlePointerLeave">
    <div class="backdrop-glow glow-a"></div>
    <div class="backdrop-glow glow-b"></div>
    <canvas ref="bgCanvasRef" class="dynamic-bg-canvas" aria-hidden="true"></canvas>
    <div
      class="pointer-spotlight"
      :style="{
        '--mx': `${pointerPos.x}%`,
        '--my': `${pointerPos.y}%`
      }"
    ></div>

    <div class="login-topbar">
      <button class="theme-switch" type="button" @click="toggleTheme">
        <el-icon><component :is="isDark ? 'Sunny' : 'Moon'" /></el-icon>
        <span>{{ isDark ? '浅色模式' : '深色模式' }}</span>
      </button>
    </div>

    <div class="login-shell">
      <el-card class="login-card">
        <div class="login-header">
          <div class="brand-name">LazyOps</div>
          <p>统一接入多云资产、堡垒机、自动化与智能诊断</p>
        </div>

        <el-form ref="formRef" :model="form" :rules="rules" class="login-form" @keyup.enter="handleLogin">
          <el-form-item prop="username">
            <el-input
              ref="usernameRef"
              v-model="form.username"
              class="auth-input"
              placeholder="用户名"
              @input="loginError = ''"
            />
          </el-form-item>

          <el-form-item prop="password" class="password-item">
            <el-input
              v-model="form.password"
              class="auth-input"
              :type="showPassword ? 'text' : 'password'"
              placeholder="密码"
              @input="loginError = ''"
              @keydown="handlePasswordKeyState"
              @keyup="handlePasswordKeyState"
            >
              <template #suffix>
                <button class="password-visibility" type="button" @click="showPassword = !showPassword">
                  {{ showPassword ? '隐藏' : '查看' }}
                </button>
              </template>
            </el-input>
            <div v-if="capsLockOn" class="caps-indicator">
              <el-icon><WarningFilled /></el-icon>
              <span>Caps Lock 已开启</span>
            </div>
          </el-form-item>

          <el-alert v-if="loginError" :title="loginError" type="error" :closable="false" class="login-error" />

          <el-form-item>
            <el-button
              type="primary"
              :loading="loading"
              :disabled="loading"
              class="login-submit"
              @click="handleLogin"
            >
              {{ loading ? '登录中...' : '登录' }}
            </el-button>
          </el-form-item>
        </el-form>
      </el-card>
    </div>

    <el-dialog
      v-model="changePwdVisible"
      title="首次登录请修改默认密码"
      width="460px"
      :close-on-click-modal="false"
      :close-on-press-escape="false"
      :show-close="false"
    >
      <el-alert type="warning" show-icon :closable="false" title="检测到当前账号仍在使用默认密码，需先修改后再进入系统。" />
      <el-form ref="changePwdRef" :model="changePwdForm" :rules="changePwdRules" label-position="top" style="margin-top: 12px;">
        <el-form-item label="新密码" prop="new_password">
          <el-input v-model="changePwdForm.new_password" type="password" show-password placeholder="请输入新密码（至少8位）" />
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
import { onMounted, onUnmounted, reactive, ref } from 'vue'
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
const bgCanvasRef = ref(null)
const pointerPos = reactive({ x: 50, y: 45 })
let animFrameId = null
let resizeHandler = null
let mouseX = -9999
let mouseY = -9999

const handlePointerMove = (e) => {
  const w = window.innerWidth || 1
  const h = window.innerHeight || 1
  pointerPos.x = Math.round((e.clientX / w) * 100)
  pointerPos.y = Math.round((e.clientY / h) * 100)
  mouseX = e.clientX
  mouseY = e.clientY
}

const handlePointerLeave = () => {
  mouseX = -9999
  mouseY = -9999
}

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

const initDynamicBackground = () => {
  const canvas = bgCanvasRef.value
  if (!canvas) return
  if (window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches) return
  const ctx = canvas.getContext('2d')
  if (!ctx) return

  let width = window.innerWidth
  let height = window.innerHeight
  const dpr = Math.min(window.devicePixelRatio || 1, 2)

  // Google-inspired crisp multi-hue particle palette (blue/indigo primary + restrained Google accents)
  const lightPalette = [
    '#4285F4', '#4285F4', '#4285F4',
    '#6366F1', '#38BDF8',
    '#34A853', '#FBBC05', '#EA4335'
  ]
  const darkPalette = [
    '#60A5FA', '#60A5FA', '#60A5FA',
    '#818CF8', '#22D3EE',
    '#34D399', '#FBBF24', '#FB7185'
  ]

  let particles = []
  const buildParticles = () => {
    const count = Math.min(120, Math.max(68, Math.floor((width * height) / 14500)))
    particles = Array.from({ length: count }, (_, idx) => {
      const x = Math.random() * width
      const y = Math.random() * height
      return {
        ox: x,
        oy: y,
        x,
        y,
        vx: 0,
        vy: 0,
        size: 2.2 + Math.random() * 3.4,
        isPill: idx % 3 === 0,
        angle: Math.random() * Math.PI * 2,
        phase: Math.random() * Math.PI * 2,
        speed: 0.008 + Math.random() * 0.012,
        ampX: 16 + Math.random() * 26,
        ampY: 14 + Math.random() * 24,
        colorIdx: idx % lightPalette.length,
        alpha: 0.34 + Math.random() * 0.42
      }
    })
  }

  const setupSize = () => {
    width = window.innerWidth
    height = window.innerHeight
    canvas.width = Math.floor(width * dpr)
    canvas.height = Math.floor(height * dpr)
    canvas.style.width = `${width}px`
    canvas.style.height = `${height}px`
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
    buildParticles()
  }
  setupSize()
  resizeHandler = setupSize
  window.addEventListener('resize', resizeHandler)

  let t = 0
  const render = () => {
    t += 1
    ctx.clearRect(0, 0, width, height)
    const palette = isDark.value ? darkPalette : lightPalette
    const interactRadius = 175

    for (let i = 0; i < particles.length; i++) {
      const p = particles[i]
      // Organic Google-like wave current around home position
      const targetX = p.ox + Math.sin(t * p.speed + p.phase) * p.ampX
      const targetY = p.oy + Math.cos(t * p.speed * 0.85 + p.phase) * p.ampY

      // Spring pull toward flowing target
      p.vx += (targetX - p.x) * 0.022
      p.vy += (targetY - p.y) * 0.022

      // Smooth cursor ripple repulsion
      const dx = p.x - mouseX
      const dy = p.y - mouseY
      const dist = Math.hypot(dx, dy)
      let boost = 0
      if (dist > 1 && dist < interactRadius) {
        const force = (1 - dist / interactRadius) * 2.1
        p.vx += (dx / dist) * force
        p.vy += (dy / dist) * force
        boost = 1 - dist / interactRadius
      }

      // Damping for silky spring feel
      p.vx *= 0.86
      p.vy *= 0.86
      p.x += p.vx
      p.y += p.vy

      const color = palette[p.colorIdx]
      const drawAlpha = Math.min(0.92, p.alpha + boost * 0.38)
      const drawSize = p.size * (1 + boost * 0.45)

      ctx.save()
      ctx.globalAlpha = drawAlpha
      ctx.fillStyle = color
      if (p.isPill) {
        const rot = p.angle + Math.atan2(p.vy, p.vx) * 0.25 + Math.sin(t * 0.015 + p.phase) * 0.35
        ctx.translate(p.x, p.y)
        ctx.rotate(rot)
        const w = drawSize * 2.6
        const h = drawSize * 0.92
        const r = h / 2
        ctx.beginPath()
        ctx.roundRect(-w / 2, -h / 2, w, h, r)
        ctx.fill()
      } else {
        ctx.beginPath()
        ctx.arc(p.x, p.y, drawSize, 0, Math.PI * 2)
        ctx.fill()
      }
      ctx.restore()
    }
    animFrameId = window.requestAnimationFrame(render)
  }
  animFrameId = window.requestAnimationFrame(render)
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
        ElMessage.success('登录成功')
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
        sessionStorage.setItem('lazyops_welcome_pending', '1')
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
  initDynamicBackground()
  usernameRef.value?.focus?.()
})

onUnmounted(() => {
  if (animFrameId) {
    window.cancelAnimationFrame(animFrameId)
    animFrameId = null
  }
  if (resizeHandler) {
    window.removeEventListener('resize', resizeHandler)
    resizeHandler = null
  }
})
</script>

<style scoped>
.login-container {
  position: relative;
  min-height: 100vh;
  display: flex;
  justify-content: center;
  align-items: center;
  overflow: hidden;
  padding: 32px 20px;
  font-family: "SF Pro Text", "PingFang SC", "Segoe UI", "Helvetica Neue", sans-serif;
  background:
    radial-gradient(circle at 20% 20%, rgba(66, 133, 244, 0.08), transparent 42%),
    radial-gradient(circle at 82% 80%, rgba(99, 102, 241, 0.07), transparent 42%),
    linear-gradient(180deg, #ffffff 0%, #f7f9fe 55%, #f2f6fd 100%);
}

:global(html[data-theme='dark'] .login-container) {
  background:
    radial-gradient(circle at 20% 18%, rgba(66, 133, 244, 0.16), transparent 40%),
    radial-gradient(circle at 82% 82%, rgba(99, 102, 241, 0.14), transparent 40%),
    linear-gradient(180deg, #060913 0%, #0a1020 55%, #0d1528 100%);
}

.backdrop-glow {
  position: absolute;
  border-radius: 999px;
  filter: blur(88px);
  opacity: 0.68;
  pointer-events: none;
  will-change: transform;
}

.glow-a {
  width: 520px;
  height: 520px;
  left: -90px;
  top: -60px;
  background: rgba(96, 165, 250, 0.44);
  animation: auroraDriftA 18s ease-in-out infinite alternate;
}
.glow-b {
  width: 420px;
  height: 420px;
  right: 4%;
  top: 6%;
  background: rgba(129, 140, 248, 0.34);
  animation: auroraDriftB 22s ease-in-out infinite alternate;
}
.glow-c {
  width: 380px;
  height: 380px;
  left: 12%;
  bottom: -100px;
  background: rgba(56, 189, 248, 0.3);
  animation: auroraDriftC 20s ease-in-out infinite alternate;
}
.glow-d {
  width: 460px;
  height: 460px;
  right: 10%;
  bottom: -130px;
  background: rgba(167, 139, 250, 0.28);
  animation: auroraDriftD 24s ease-in-out infinite alternate;
}

.backdrop-aurora-ribbon {
  position: absolute;
  inset: -25%;
  pointer-events: none;
  background: conic-gradient(
    from 120deg at 50% 50%,
    rgba(37, 99, 235, 0.08) 0deg,
    rgba(79, 70, 229, 0.1) 90deg,
    rgba(6, 182, 212, 0.08) 180deg,
    rgba(147, 197, 253, 0.07) 270deg,
    rgba(37, 99, 235, 0.08) 360deg
  );
  filter: blur(64px);
  animation: auroraSpin 34s linear infinite;
}

.dynamic-bg-canvas {
  position: absolute;
  inset: 0;
  z-index: 1;
  pointer-events: none;
}

.pointer-spotlight {
  position: absolute;
  inset: 0;
  z-index: 1;
  pointer-events: none;
  background: radial-gradient(
    520px circle at var(--mx, 50%) var(--my, 45%),
    rgba(59, 130, 246, 0.11),
    transparent 65%
  );
  transition: background 0.12s ease-out;
}

:global(html[data-theme='dark'] .pointer-spotlight) {
  background: radial-gradient(
    560px circle at var(--mx, 50%) var(--my, 45%),
    rgba(56, 189, 248, 0.14),
    transparent 68%
  );
}

.backdrop-grid {
  position: absolute;
  inset: 0;
  pointer-events: none;
  opacity: 0.52;
  background-image:
    linear-gradient(to right, rgba(51, 87, 132, 0.08) 1px, transparent 1px),
    linear-gradient(to bottom, rgba(51, 87, 132, 0.07) 1px, transparent 1px);
  background-size: 56px 56px;
  mask-image: radial-gradient(circle at 50% 42%, black 28%, transparent 86%);
}

.backdrop-vignette {
  position: absolute;
  inset: 0;
  pointer-events: none;
  background: radial-gradient(circle at 50% 44%, transparent 52%, rgba(16, 31, 55, 0.12) 100%);
}

:global(html[data-theme='dark'] .backdrop-grid) {
  opacity: 0.36;
  background-image:
    linear-gradient(to right, rgba(152, 179, 214, 0.09) 1px, transparent 1px),
    linear-gradient(to bottom, rgba(152, 179, 214, 0.08) 1px, transparent 1px);
}

:global(html[data-theme='dark'] .backdrop-vignette) {
  background: radial-gradient(circle at 50% 44%, transparent 44%, rgba(2, 6, 23, 0.5) 100%);
}

.particle-layer {
  position: absolute;
  inset: 0;
  pointer-events: none;
}

.particle-dot {
  position: absolute;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.28);
  box-shadow: 0 0 8px rgba(255, 255, 255, 0.34);
  animation: drift linear infinite;
}

:global(html[data-theme='dark'] .particle-dot) {
  background: rgba(148, 189, 255, 0.26);
  box-shadow: 0 0 10px rgba(83, 138, 228, 0.34);
}

.login-topbar {
  position: absolute;
  inset: 24px 24px auto auto;
  z-index: 4;
}

.theme-switch {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  border: 1px solid rgba(255, 255, 255, 0.42);
  border-radius: 999px;
  padding: 10px 14px;
  background: rgba(255, 255, 255, 0.42);
  color: #0f172a;
  font: inherit;
  cursor: pointer;
  backdrop-filter: blur(18px);
  box-shadow: 0 18px 48px rgba(104, 126, 156, 0.12);
}

:global(html[data-theme='dark'] .theme-switch) {
  background: rgba(13, 24, 42, 0.62);
  border-color: rgba(148, 163, 184, 0.18);
  color: #e2e8f0;
}

.login-shell {
  position: relative;
  z-index: 3;
  width: min(460px, calc(100vw - 40px));
}

.login-card {
  width: 100%;
  border-radius: 28px !important;
  border: 1px solid rgba(255, 255, 255, 0.72) !important;
  background: rgba(255, 255, 255, 0.56) !important;
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.92),
    inset 0 0 0 1px rgba(255, 255, 255, 0.32),
    0 32px 96px rgba(37, 99, 235, 0.14),
    0 8px 24px rgba(15, 23, 42, 0.08) !important;
  backdrop-filter: blur(30px) saturate(190%) !important;
  -webkit-backdrop-filter: blur(30px) saturate(190%) !important;
  animation: loginCardFloatIn 0.55s cubic-bezier(0.22, 1, 0.36, 1) forwards;
}

:global(html[data-theme='dark'] .login-card) {
  border-color: rgba(255, 255, 255, 0.14) !important;
  background: rgba(15, 23, 42, 0.62) !important;
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.16),
    0 40px 100px rgba(2, 6, 23, 0.58) !important;
}

.brand-emblem {
  width: 44px;
  height: 44px;
  border-radius: 14px;
  margin-bottom: 10px;
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.45),
    0 10px 24px rgba(37, 99, 235, 0.32);
  overflow: hidden;
}
.brand-emblem-svg {
  width: 44px;
  height: 44px;
  display: block;
}
.login-hello-script {
  width: 126px;
  height: auto;
  margin-bottom: 2px;
  overflow: visible;
}
.login-hello-path {
  stroke-dasharray: 620;
  stroke-dashoffset: 620;
  animation: drawLoginHello 1.2s cubic-bezier(0.32, 0.08, 0.24, 1) 0.15s forwards;
}
@keyframes drawLoginHello {
  to { stroke-dashoffset: 0; }
}
@keyframes loginCardFloatIn {
  from { opacity: 0; transform: translateY(16px) scale(0.97); }
  to { opacity: 1; transform: translateY(0) scale(1); }
}

.login-header {
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  padding: 8px 0 24px;
}

.brand-eyebrow {
  margin-bottom: 16px;
  border-radius: 999px;
  padding: 6px 12px;
  background: rgba(255, 255, 255, 0.54);
  color: rgba(15, 23, 42, 0.72);
  font-size: 12px;
  letter-spacing: 0.08em;
}

:global(html[data-theme='dark'] .brand-eyebrow) {
  background: rgba(30, 41, 59, 0.64);
  color: rgba(226, 232, 240, 0.82);
}

.brand-name {
  font-size: 40px;
  font-weight: 700;
  letter-spacing: -0.04em;
  line-height: 1.1;
  background: linear-gradient(135deg, #0f172a 0%, #1d4ed8 58%, #4f46e5 100%);
  -webkit-background-clip: text;
  background-clip: text;
  color: transparent;
}

:global(html[data-theme='dark'] .brand-name) {
  background: linear-gradient(135deg, #ffffff 0%, #bfdbfe 60%, #818cf8 100%);
  -webkit-background-clip: text;
  background-clip: text;
  color: transparent;
}

.login-header p {
  margin: 10px 0 0;
  font-size: 14px;
  color: rgba(15, 23, 42, 0.58);
}

:global(html[data-theme='dark'] .login-header p) {
  color: rgba(226, 232, 240, 0.7);
}

.login-form {
  width: 100%;
}

.login-error {
  margin: 4px 0 18px;
}

.login-submit {
  width: 100%;
  height: 52px;
  border: none;
  border-radius: 999px !important;
  background: linear-gradient(135deg, #0a7aff 0%, #2563eb 52%, #4f46e5 100%) !important;
  font-weight: 700;
  letter-spacing: 0.03em;
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.38), 0 14px 36px rgba(10, 122, 255, 0.32) !important;
}

:deep(.login-card .el-card__body) {
  padding: 36px 34px 32px;
}

:deep(.login-form .el-form-item) {
  margin-bottom: 16px;
}

:deep(.login-form .el-input__wrapper) {
  min-height: 54px;
  border-radius: 16px;
  background: rgba(248, 250, 252, 0.86);
  box-shadow: inset 0 0 0 1px rgba(148, 163, 184, 0.12);
  padding: 0 16px;
}

:global(html[data-theme='dark'] .login-form .el-input__wrapper) {
  background: rgba(15, 23, 42, 0.58);
  box-shadow: inset 0 0 0 1px rgba(148, 163, 184, 0.18);
}

:deep(.login-form .el-input__wrapper.is-focus) {
  box-shadow: inset 0 0 0 1px rgba(10, 132, 255, 0.36), 0 0 0 4px rgba(10, 132, 255, 0.08);
}

:deep(.login-form .el-input__inner) {
  color: #0f172a;
  font-size: 15px;
}

:global(html[data-theme='dark'] .login-form .el-input__inner) {
  color: #f8fafc;
}

:deep(.login-form .el-input__inner::placeholder) {
  color: rgba(15, 23, 42, 0.38);
}

:global(html[data-theme='dark'] .login-form .el-input__inner::placeholder) {
  color: rgba(226, 232, 240, 0.44);
}

:deep(.login-form .el-input__prefix) {
  display: none;
}

.password-item :deep(.el-form-item__content) {
  display: block;
}

.password-visibility {
  border: none;
  background: transparent;
  color: #0a84ff;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
}

.caps-indicator {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  margin-top: 10px;
  color: #d97706;
  font-size: 12px;
}

:global(html[data-theme='dark'] .caps-indicator) {
  color: #fbbf24;
}

@keyframes auroraDriftA {
  0% { transform: translate3d(0, 0, 0) scale(1); }
  50% { transform: translate3d(64px, 38px, 0) scale(1.12); }
  100% { transform: translate3d(24px, 82px, 0) scale(0.96); }
}

@keyframes auroraDriftB {
  0% { transform: translate3d(0, 0, 0) scale(1); }
  50% { transform: translate3d(-58px, 44px, 0) scale(1.1); }
  100% { transform: translate3d(-24px, -30px, 0) scale(0.94); }
}

@keyframes auroraDriftC {
  0% { transform: translate3d(0, 0, 0) scale(1); }
  50% { transform: translate3d(52px, -48px, 0) scale(1.14); }
  100% { transform: translate3d(-20px, -24px, 0) scale(0.95); }
}

@keyframes auroraDriftD {
  0% { transform: translate3d(0, 0, 0) scale(1); }
  50% { transform: translate3d(-46px, -54px, 0) scale(1.1); }
  100% { transform: translate3d(32px, -18px, 0) scale(0.96); }
}

@keyframes auroraSpin {
  from { transform: rotate(0deg) scale(1.06); }
  to { transform: rotate(360deg) scale(1.06); }
}

@media (max-width: 640px) {
  .login-topbar { inset: 18px 18px auto auto; }
  .login-shell { width: calc(100vw - 24px); }
  :deep(.login-card .el-card__body) { padding: 28px 22px 24px; }
  .brand-name { font-size: 32px; }
}
</style>
