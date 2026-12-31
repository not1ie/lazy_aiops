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
      <span class="sdb-dot" aria-hidden="true"></span>
      <span>{{ text || '-' }}</span>
    </span>
  </el-tooltip>
  <span v-else class="status-dot-badge" :class="`is-${type || 'info'}`">
    <span class="sdb-dot" aria-hidden="true"></span>
    <span>{{ text || '-' }}</span>
  </span>
</template>

<script setup>
import { computed } from 'vue'

const props = defineProps({
  text: { type: String, default: '' },
  type: { type: String, default: 'info' },
  reason: { type: String, default: '' },
  source: { type: String, default: '' },
  checkAt: { type: [String, Number, Date], default: '' },
  isStale: { type: Boolean, default: false },
  staleText: { type: String, default: '' },
  updatedAt: { type: [String, Number, Date], default: '' },
  size: { type: String, default: 'default' },
  effect: { type: String, default: 'light' },
  placement: { type: String, default: 'top' }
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

/* Restrained Status Badge: translucent bg + 1px matching border + 6px dot */
.status-dot-badge {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 22px;
  padding: 0 8px;
  border-radius: 6px;
  font-size: 12px;
  font-weight: 500;
  line-height: 1;
  white-space: nowrap;
  background-color: var(--status-info-bg);
  border: 1px solid var(--status-info-border);
  color: var(--status-info);
}

.sdb-dot {
  width: 6px;
  height: 6px;
  border-radius: 999px;
  flex-shrink: 0;
  background-color: var(--status-info-dot);
}

.status-dot-badge.is-success {
  background-color: var(--status-success-bg);
  border-color: var(--status-success-border);
  color: var(--status-success);
}
.status-dot-badge.is-success .sdb-dot {
  background-color: var(--status-success-dot);
}

.status-dot-badge.is-danger {
  background-color: var(--status-danger-bg);
  border-color: var(--status-danger-border);
  color: var(--status-danger);
}
.status-dot-badge.is-danger .sdb-dot {
  background-color: var(--status-danger-dot);
}

.status-dot-badge.is-warning {
  background-color: var(--status-warning-bg);
  border-color: var(--status-warning-border);
  color: var(--status-warning);
}
.status-dot-badge.is-warning .sdb-dot {
  background-color: var(--status-warning-dot);
}

.status-dot-badge.is-primary {
  background-color: var(--accent-soft);
  border-color: var(--accent-border);
  color: var(--accent);
}
.status-dot-badge.is-primary .sdb-dot {
  background-color: var(--accent);
}
</style>
