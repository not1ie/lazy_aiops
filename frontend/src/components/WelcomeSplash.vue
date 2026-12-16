<template>
  <transition name="welcome-dissolve">
    <div v-if="visible" class="welcome-splash" @click="dismiss">
      <div class="splash-orb orb-1"></div>
      <div class="splash-orb orb-2"></div>
      <div class="splash-orb orb-3"></div>

      <div class="splash-glass-stage">
        <!-- Apple-inspired calligraphic "hello" continuous stroke SVG -->
        <svg
          class="hello-svg"
          viewBox="0 0 420 132"
          fill="none"
          xmlns="http://www.w3.org/2000/svg"
          aria-label="hello"
        >
          <defs>
            <linearGradient id="hello-stroke-grad" x1="16" y1="20" x2="404" y2="112" gradientUnits="userSpaceOnUse">
              <stop offset="0%" stop-color="#2563EB" />
              <stop offset="45%" stop-color="#4F46E5" />
              <stop offset="80%" stop-color="#06B6D4" />
              <stop offset="100%" stop-color="#3B82F6" />
            </linearGradient>
          </defs>
          <path
            class="hello-path"
            d="M28 96 C44 64, 62 24, 52 18 C42 12, 34 62, 30 98 C34 74, 54 56, 68 58 C78 60, 74 88, 86 92 C98 96, 122 84, 134 68 C144 54, 136 46, 124 52 C110 59, 108 86, 126 93 C144 100, 174 72, 192 26 C198 12, 186 10, 178 26 C168 48, 162 84, 176 93 C190 102, 222 72, 240 26 C246 12, 234 10, 226 26 C216 48, 210 84, 226 93 C242 102, 266 78, 282 62 C298 46, 326 48, 330 68 C334 88, 314 102, 294 96 C276 90, 274 66, 292 54 C312 42, 342 66, 368 56"
            stroke="url(#hello-stroke-grad)"
            stroke-width="7.5"
            stroke-linecap="round"
            stroke-linejoin="round"
          />
          <circle class="hello-dot" cx="386" cy="88" r="5" fill="#06B6D4" />
        </svg>

        <div class="splash-brand-row">
          <span class="splash-wordmark">LazyOps</span>
          <span class="splash-sep">·</span>
          <span class="splash-greeting">欢迎回来，{{ displayName }}</span>
        </div>
        <div class="splash-hint">点击任意处或按 Esc 立即进入</div>
      </div>
    </div>
  </transition>
</template>

<script setup>
import { ref, onMounted, onUnmounted } from 'vue'

const visible = ref(false)
const displayName = ref('管理员')
let timer = null

const loadDisplayName = () => {
  try {
    const info = JSON.parse(localStorage.getItem('user_info') || '{}')
    displayName.value = info?.nickname || info?.username || '管理员'
  } catch {
    displayName.value = '管理员'
  }
}

const dismiss = () => {
  visible.value = false
  if (timer) {
    clearTimeout(timer)
    timer = null
  }
}

const play = () => {
  loadDisplayName()
  visible.value = true
  if (timer) clearTimeout(timer)
  timer = setTimeout(() => {
    visible.value = false
    timer = null
  }, 1450)
}

const onKeydown = (e) => {
  if (visible.value && (e.key === 'Escape' || e.key === 'Enter' || e.key === ' ')) {
    dismiss()
  }
}

defineExpose({ play, dismiss })

onMounted(() => {
  window.addEventListener('keydown', onKeydown)
  if (sessionStorage.getItem('lazyops_welcome_pending') === '1') {
    sessionStorage.removeItem('lazyops_welcome_pending')
    play()
  }
})

onUnmounted(() => {
  window.removeEventListener('keydown', onKeydown)
  if (timer) clearTimeout(timer)
})
</script>

<style scoped>
.welcome-splash {
  position: fixed;
  inset: 0;
  z-index: 9999;
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  background: rgba(244, 248, 253, 0.78);
  backdrop-filter: blur(36px) saturate(190%);
  -webkit-backdrop-filter: blur(36px) saturate(190%);
  overflow: hidden;
  user-select: none;
}

:global(html[data-theme='dark'] .welcome-splash) {
  background: rgba(9, 15, 29, 0.84);
}

.splash-orb {
  position: absolute;
  border-radius: 999px;
  filter: blur(86px);
  opacity: 0.52;
  pointer-events: none;
}
.orb-1 {
  width: 420px;
  height: 420px;
  left: 12%;
  top: 10%;
  background: rgba(59, 130, 246, 0.34);
  animation: orbFloat 6s ease-in-out infinite alternate;
}
.orb-2 {
  width: 360px;
  height: 360px;
  right: 14%;
  bottom: 12%;
  background: rgba(99, 102, 241, 0.3);
  animation: orbFloat 7s ease-in-out infinite alternate-reverse;
}
.orb-3 {
  width: 280px;
  height: 280px;
  left: 44%;
  top: 56%;
  background: rgba(6, 182, 212, 0.24);
}

.splash-glass-stage {
  position: relative;
  z-index: 2;
  display: flex;
  flex-direction: column;
  align-items: center;
  padding: 40px 56px 34px;
  border-radius: 32px;
  background: rgba(255, 255, 255, 0.56);
  border: 1px solid rgba(255, 255, 255, 0.76);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.95),
    inset 0 0 0 1px rgba(255, 255, 255, 0.4),
    0 32px 84px rgba(15, 23, 42, 0.12);
  backdrop-filter: blur(24px) saturate(180%);
  -webkit-backdrop-filter: blur(24px) saturate(180%);
  animation: stageIn 0.5s cubic-bezier(0.22, 1, 0.36, 1) forwards;
}

:global(html[data-theme='dark'] .splash-glass-stage) {
  background: rgba(22, 30, 46, 0.62);
  border-color: rgba(255, 255, 255, 0.14);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.16),
    0 32px 84px rgba(2, 6, 23, 0.58);
}

.hello-svg {
  width: min(360px, 72vw);
  height: auto;
  overflow: visible;
  filter: drop-shadow(0 8px 22px rgba(37, 99, 235, 0.2));
}

.hello-path {
  stroke-dasharray: 1200;
  stroke-dashoffset: 1200;
  animation: drawHello 0.92s cubic-bezier(0.32, 0.08, 0.24, 1) 0.08s forwards;
}

.hello-dot {
  opacity: 0;
  transform-origin: 386px 88px;
  transform: scale(0.3);
  animation: popDot 0.32s cubic-bezier(0.34, 1.56, 0.64, 1) 0.86s forwards;
}

.splash-brand-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 14px;
  opacity: 0;
  transform: translateY(8px);
  animation: subtitleRise 0.45s cubic-bezier(0.22, 1, 0.36, 1) 0.48s forwards;
}

.splash-wordmark {
  font-size: 16px;
  font-weight: 700;
  letter-spacing: -0.02em;
  background: linear-gradient(135deg, #2563eb 0%, #4f46e5 100%);
  -webkit-background-clip: text;
  background-clip: text;
  color: transparent;
}

.splash-sep {
  color: #94a3b8;
}

.splash-greeting {
  font-size: 14px;
  font-weight: 500;
  color: var(--el-text-color-regular);
}

.splash-hint {
  margin-top: 14px;
  font-size: 11px;
  color: #94a3b8;
  letter-spacing: 0.03em;
  opacity: 0;
  animation: subtitleRise 0.4s ease 0.72s forwards;
}

@keyframes drawHello {
  to {
    stroke-dashoffset: 0;
  }
}

@keyframes popDot {
  to {
    opacity: 1;
    transform: scale(1);
  }
}

@keyframes stageIn {
  from {
    opacity: 0;
    transform: scale(0.94) translateY(10px);
  }
  to {
    opacity: 1;
    transform: scale(1) translateY(0);
  }
}

@keyframes subtitleRise {
  to {
    opacity: 1;
    transform: translateY(0);
  }
}

@keyframes orbFloat {
  from {
    transform: translate3d(0, 0, 0) scale(1);
  }
  to {
    transform: translate3d(18px, -16px, 0) scale(1.08);
  }
}

.welcome-dissolve-leave-active {
  transition: opacity 0.42s cubic-bezier(0.22, 1, 0.36, 1), transform 0.42s cubic-bezier(0.22, 1, 0.36, 1);
}
.welcome-dissolve-leave-to {
  opacity: 0;
  transform: scale(1.03);
}
</style>
