<template>
  <el-tooltip
    v-if="tooltipLines.length"
    :placement="placement"
    effect="dark"
  >
    <template #content>
      <div class="status-tooltip-content">
        <div v-for="(line, idx) in tooltipLines" :key="idx">{{ line }}</div>
      </div>
    </template>
    <span class="status-dot-badge" :class="`is-${type || 'info'}`">
      <span class="sdb-dot"></span>
      <span>{{ text || '-' }}</span>
    </span>
  </el-tooltip>
  <span v-else class="status-dot-badge" :class="`is-${type || 'info'}`">
    <span class="sdb-dot"></span>
    <span>{{ text || '-' }}</span>
  </span>
</template>

<script setup>
import { computed } from 'vue'

const props = defineProps({
  text: {
    type: String,
    default: ''
  },
  type: {
    type: String,
    default: 'info'
  },
  reason: {
    type: String,
    default: ''
  },
  source: {
    type: String,
    default: ''
  },
  checkAt: {
    type: [String, Number, Date],
    default: ''
  },
  isStale: {
    type: Boolean,
    default: false
  },
  staleText: {
    type: String,
    default: ''
  },
  updatedAt: {
    type: [String, Number, Date],
    default: ''
  },
  size: {
    type: String,
    default: 'default'
  },
  effect: {
    type: String,
    default: 'light'
  },
  placement: {
    type: String,
    default: 'top'
  }
})

const formatTime = (value) => {
  if (!value) return ''
  const ts = new Date(value).getTime()
  if (Number.isNaN(ts)) return ''
  return new Date(ts).toLocaleString()
}

const tooltipLines = computed(() => {
  const lines = []
  const sourceText = String(props.source || '').trim()
  if (sourceText) lines.push(`来源: ${sourceText}`)

  const checkText = formatTime(props.checkAt)
  const updateText = formatTime(props.updatedAt)
  if (checkText) lines.push(`检测时间: ${checkText}`)
  else if (updateText) lines.push(`更新时间: ${updateText}`)

  if (props.isStale) {
    const stale = String(props.staleText || '').trim() || '状态已过期，请重新检测'
    lines.push(stale)
  }

  const reasonText = String(props.reason || '').trim()
  if (reasonText) lines.push(`说明: ${reasonText}`)
  return lines
})
</script>

<style scoped>
.status-tooltip-content {
  line-height: 1.5;
  max-width: 380px;
}
.status-dot-badge {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 22px;
  padding: 0 8px;
  border-radius: 6px;
  font-size: 12px;
  font-weight: 500;
  white-space: nowrap;
  background: rgba(118, 118, 128, 0.11);
  border: none;
  color: var(--el-text-color-regular);
}
.sdb-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;
  background: #8e8e93;
}
.status-dot-badge.is-success .sdb-dot { background: #34c759; }
.status-dot-badge.is-success { background: rgba(52, 199, 89, 0.13); color: #248a3d; }
.status-dot-badge.is-danger .sdb-dot { background: #ff3b30; }
.status-dot-badge.is-danger { color: #d70015; background: rgba(255, 59, 48, 0.12); }
.status-dot-badge.is-warning .sdb-dot { background: #ff9500; }
.status-dot-badge.is-warning { color: #c96a00; background: rgba(255, 149, 0, 0.14); }
.status-dot-badge.is-primary .sdb-dot { background: var(--apple-blue); }
.status-dot-badge.is-primary { background: rgba(0, 122, 255, 0.11); color: var(--apple-blue); }
:global(html[data-theme='dark'] .status-dot-badge.is-success) { background: rgba(48, 209, 88, 0.16); color: #30d158; }
:global(html[data-theme='dark'] .status-dot-badge.is-danger) { background: rgba(255, 69, 58, 0.16); color: #ff453a; }
:global(html[data-theme='dark'] .status-dot-badge.is-warning) { background: rgba(255, 159, 10, 0.16); color: #ff9f0a; }
</style>
