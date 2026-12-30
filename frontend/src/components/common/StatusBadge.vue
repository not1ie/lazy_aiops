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
  gap: 6px;
  height: 22px;
  padding: 0 8px;
  border-radius: 5px;
  font-size: 12px;
  font-weight: 500;
  white-space: nowrap;
  background: var(--surface-subtle);
  border: 1px solid var(--border-default);
  color: var(--el-text-color-regular);
}
.sdb-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;
  background: #71717a;
}
.status-dot-badge.is-success .sdb-dot { background: #16a34a; }
.status-dot-badge.is-success { color: var(--el-text-color-primary); }
.status-dot-badge.is-danger .sdb-dot { background: #dc2626; }
.status-dot-badge.is-danger { border-color: rgba(220, 38, 38, 0.24); color: #dc2626; background: rgba(220, 38, 38, 0.05); }
.status-dot-badge.is-warning .sdb-dot { background: #d97706; }
.status-dot-badge.is-warning { border-color: rgba(217, 119, 6, 0.24); color: #b45309; background: rgba(217, 119, 6, 0.05); }
.status-dot-badge.is-primary .sdb-dot { background: var(--accent-link); }
:global(html[data-theme='dark'] .status-dot-badge.is-danger) { color: #f87171; }
:global(html[data-theme='dark'] .status-dot-badge.is-warning) { color: #fbbf24; }
</style>
