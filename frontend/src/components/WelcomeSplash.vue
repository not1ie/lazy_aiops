<template>
  <transition name="ipad-reveal">
    <div v-if="visible" class="welcome-splash" @click="dismiss">
      <div class="ambient-halo halo-a"></div>
      <div class="ambient-halo halo-b"></div>

      <div class="ipad-stage">
        <!-- Apple iPad first-activation inspired full-bleed calligraphic "hello" -->
        <svg
          class="hello-svg"
          viewBox="0 0 420 132"
          fill="none"
          xmlns="http://www.w3.org/2000/svg"
          aria-label="hello"
        >
          <defs>
            <linearGradient
              id="ipad-hello-grad"
              x1="0%"
              y1="20%"
              x2="100%"
              y2="80%"
            >
              <stop offset="0%" stop-color="#2563EB">
                <animate
                  attributeName="stop-color"
                  values="#2563EB;#7C3AED;#06B6D4;#2563EB"
                  dur="3.2s"
                  repeatCount="indefinite"
                />
              </stop>
              <stop offset="48%" stop-color="#6366F1">
                <animate
                  attributeName="stop-color"
                  values="#6366F1;#EC4899;#3B82F6;#6366F1"
                  dur="3.2s"
                  repeatCount="indefinite"
                />
              </stop>
              <stop offset="100%" stop-color="#06B6D4">
                <animate
                  attributeName="stop-color"
                  values="#06B6D4;#F59E0B;#6366F1;#06B6D4"
                  dur="3.2s"
                  repeatCount="indefinite"
                />
              </stop>
            </linearGradient>
          </defs>
          <path
            class="hello-path"
            d="M28 96 C44 64, 62 24, 52 18 C42 12, 34 62, 30 98 C34 74, 54 56, 68 58 C78 60, 74 88, 86 92 C98 96, 122 84, 134 68 C144 54, 136 46, 124 52 C110 59, 108 86, 126 93 C144 100, 174 72, 192 26 C198 12, 186 10, 178 26 C168 48, 162 84, 176 93 C190 102, 222 72, 240 26 C246 12, 234 10, 226 26 C216 48, 210 84, 226 93 C242 102, 266 78, 282 62 C298 46, 326 48, 330 68 C334 88, 314 102, 294 96 C276 90, 274 66, 292 54 C312 42, 342 66, 368 56"
            stroke="url(#ipad-hello-grad)"
            stroke-width="8.2"
            stroke-linecap="round"
            stroke-linejoin="round"
          />
          <circle class="hello-dot" cx="386" cy="88" r="5.2" fill="url(#ipad-hello-grad)" />
        </svg>

        <div class="splash-subtitle">
          <span class="splash-wordmark">LazyOps</span>
          <span class="splash-sep">·</span>
          <span class="splash-greeting">欢迎回来，{{ displayName }}</span>
        </div>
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
  }, 1950)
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
  background: #ffffff;
  overflow: hidden;
  user-select: none;
}

:global(html[data-theme='dark'] .welcome-splash) {
  background: #000000;
}

.ambient-halo {
  position: absolute;
  border-radius: 999px;
  filter: blur(110px);
  pointer-events: none;
  opacity: 0.24;
}

.halo-a {
  width: 560px;
  height: 560px;
  left: 50%;
  top: 50%;
  margin-left: -340px;
  margin-top: -280px;
  background: radial-gradient(circle, rgba(59, 130, 246, 0.55), transparent 70%);
  animation: haloBreathe 3.2s ease-in-out infinite alternate;
}

.halo-b {
  width: 480px;
  height: 480px;
  left: 50%;
  top: 50%;
  margin-left: -120px;
  margin-top: -220px;
  background: radial-gradient(circle, rgba(139, 92, 246, 0.48), transparent 70%);
  animation: haloBreathe 3.6s ease-in-out infinite alternate-reverse;
}

.ipad-stage {
  position: relative;
  z-index: 2;
  display: flex;
  flex-direction: column;
  align-items: center;
  animation: ipadStageFloat 1.5s cubic-bezier(0.22, 1, 0.36, 1) forwards;
}

.hello-svg {
  width: min(460px, 78vw);
  height: auto;
  overflow: visible;
  filter: drop-shadow(0 12px 28px rgba(59, 130, 246, 0.16));
}

.hello-path {
  stroke-dasharray: 1250;
  stroke-dashoffset: 1250;
  animation: drawAppleHello 1.28s cubic-bezier(0.32, 0.06, 0.2, 1) 0.12s forwards;
}

.hello-dot {
  opacity: 0;
  transform-origin: 386px 88px;
  transform: scale(0.2);
  animation: popAppleDot 0.36s cubic-bezier(0.34, 1.56, 0.64, 1) 1.24s forwards;
}

.splash-subtitle {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 22px;
  opacity: 0;
  transform: translateY(10px);
  animation: subtitleAppear 0.55s cubic-bezier(0.22, 1, 0.36, 1) 0.88s forwards;
}

.splash-wordmark {
  font-size: 16px;
  font-weight: 600;
  letter-spacing: -0.02em;
  color: #0f172a;
}

:global(html[data-theme='dark'] .splash-wordmark) {
  color: #f8fafc;
}

.splash-sep {
  color: #94a3b8;
}

.splash-greeting {
  font-size: 15px;
  font-weight: 400;
  color: #64748b;
  letter-spacing: 0.01em;
}

:global(html[data-theme='dark'] .splash-greeting) {
  color: #94a3b8;
}

@keyframes drawAppleHello {
  0% {
    stroke-dashoffset: 1250;
    opacity: 0.6;
  }
  15% {
    opacity: 1;
  }
  100% {
    stroke-dashoffset: 0;
    opacity: 1;
  }
}

@keyframes popAppleDot {
  to {
    opacity: 1;
    transform: scale(1);
  }
}

@keyframes ipadStageFloat {
  0% {
    opacity: 0;
    transform: scale(0.95) translateY(8px);
  }
  25% {
    opacity: 1;
  }
  100% {
    opacity: 1;
    transform: scale(1) translateY(0);
  }
}

@keyframes subtitleAppear {
  to {
    opacity: 1;
    transform: translateY(0);
  }
}

@keyframes haloBreathe {
  from {
    transform: scale(0.96);
    opacity: 0.18;
  }
  to {
    transform: scale(1.08);
    opacity: 0.32;
  }
}

/* iPad activation zoom-blur dissolve into workspace */
.ipad-reveal-leave-active {
  transition:
    opacity 0.56s cubic-bezier(0.22, 1, 0.36, 1),
    transform 0.56s cubic-bezier(0.22, 1, 0.36, 1),
    filter 0.56s cubic-bezier(0.22, 1, 0.36, 1);
}

.ipad-reveal-leave-to {
  opacity: 0;
  transform: scale(1.06);
  filter: blur(14px);
}
</style>
