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
  height: 24px;
  padding: 0 10px;
  border-radius: 999px;
  font-size: 12px;
  font-weight: 500;
  white-space: nowrap;
  background: var(--surface-input);
  border: none;
  color: var(--el-text-color-regular);
}
.sdb-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;
  background: #80868b;
}
.status-dot-badge.is-success .sdb-dot { background: #188038; }
.status-dot-badge.is-success { background: #e6f4ea; color: #137333; }
.status-dot-badge.is-danger .sdb-dot { background: #d93025; }
.status-dot-badge.is-danger { color: #c5221f; background: #fce8e6; }
.status-dot-badge.is-warning .sdb-dot { background: #e37400; }
.status-dot-badge.is-warning { color: #b06000; background: #fef7e0; }
.status-dot-badge.is-primary .sdb-dot { background: var(--accent-link); }
.status-dot-badge.is-primary { background: var(--tonal-blue-soft); color: var(--tonal-blue-text); }
:global(html[data-theme='dark'] .status-dot-badge.is-success) { background: rgba(129, 201, 149, 0.14); color: #81c995; }
:global(html[data-theme='dark'] .status-dot-badge.is-danger) { background: rgba(242, 139, 130, 0.14); color: #f28b82; }
:global(html[data-theme='dark'] .status-dot-badge.is-warning) { background: rgba(253, 214, 99, 0.14); color: #fdd663; }
</style>
