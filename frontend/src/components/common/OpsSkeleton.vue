<template>
  <!-- 4-Column Bento KPI Skeleton -->
  <div v-if="variant === 'kpi'" class="ops-sk-kpi-grid" aria-busy="true" aria-label="加载指标中">
    <div v-for="n in 4" :key="n" class="ops-sk-kpi-card">
      <div class="ops-sk-line" style="width: 42%; height: 12px;"></div>
      <div class="ops-sk-line" style="width: 58%; height: 28px; margin-top: 6px;"></div>
      <div class="ops-sk-line" style="width: 100%; height: 4px; margin-top: 8px;"></div>
      <div class="ops-sk-line" style="width: 68%; height: 11px; margin-top: 4px;"></div>
    </div>
  </div>

  <!-- Incident / Timeline List Skeleton -->
  <div v-else-if="variant === 'list'" class="ops-sk-list" aria-busy="true" aria-label="加载列表中">
    <div v-for="n in rows" :key="n" class="ops-sk-list-row">
      <div class="ops-sk-list-left">
        <div class="ops-sk-line" :style="{ width: `${42 + (n % 3) * 14}%`, height: '14px' }"></div>
        <div class="ops-sk-line" :style="{ width: `${60 + (n % 2) * 15}%`, height: '11px' }"></div>
      </div>
      <div class="ops-sk-list-right">
        <div class="ops-sk-line" style="width: 64px; height: 24px; border-radius: 6px;"></div>
        <div class="ops-sk-line" style="width: 28px; height: 24px; border-radius: 6px;"></div>
      </div>
    </div>
  </div>

  <!-- Chart Skeleton -->
  <div v-else-if="variant === 'chart'" class="ops-sk-chart" aria-busy="true" aria-label="加载图表中">
    <div class="ops-sk-line" style="width: 28%; height: 14px;"></div>
    <div class="ops-sk-chart-bars">
      <div v-for="n in 12" :key="n" class="ops-sk-bar" :style="{ height: `${28 + ((n * 29) % 62)}%` }"></div>
    </div>
  </div>

  <!-- Default Data Table Skeleton -->
  <div v-else class="ops-sk-table" aria-busy="true" aria-label="加载表格中">
    <div class="ops-sk-table-head">
      <div v-for="c in cols" :key="c" class="ops-sk-line" style="height: 12px;" :style="{ width: c === 1 ? '18%' : `${Math.floor(72 / Math.max(1, cols - 1))}%` }"></div>
    </div>
    <div v-for="r in rows" :key="r" class="ops-sk-table-row">
      <div v-for="c in cols" :key="c" class="ops-sk-line" style="height: 13px;" :style="{ width: c === 1 ? `${14 + (r % 3) * 4}%` : `${Math.max(8, Math.floor(66 / Math.max(1, cols - 1)) - ((r + c) % 4) * 2)}%` }"></div>
    </div>
  </div>
</template>

<script setup>
defineProps({
  variant: {
    type: String,
    default: 'table' // 'table' | 'kpi' | 'list' | 'chart'
  },
  rows: {
    type: Number,
    default: 6
  },
  cols: {
    type: Number,
    default: 6
  }
})
</script>

<style scoped>
@keyframes ops-shimmer {
  0% { opacity: 0.45; }
  50% { opacity: 0.9; }
  100% { opacity: 0.45; }
}

.ops-sk-line,
.ops-sk-bar {
  border-radius: 5px;
  background-color: var(--bg-muted);
  animation: ops-shimmer 1.5s ease-in-out infinite;
}

.ops-sk-table {
  border: 1px solid var(--border-subtle);
  border-radius: 10px;
  background-color: var(--bg-surface);
  overflow: hidden;
}

.ops-sk-table-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 12px 16px;
  background-color: var(--bg-muted);
  border-bottom: 1px solid var(--border-subtle);
}

.ops-sk-table-head .ops-sk-line {
  background-color: var(--border-default);
}

.ops-sk-table-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 14px 16px;
  border-bottom: 1px solid var(--border-subtle);
}

.ops-sk-table-row:last-child {
  border-bottom: none;
}

.ops-sk-kpi-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 16px;
}

.ops-sk-kpi-card {
  padding: 16px 18px;
  border-radius: var(--radius-card);
  border: 1px solid var(--border-subtle);
  background-color: var(--bg-surface);
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.ops-sk-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.ops-sk-list-row {
  padding: 14px 16px;
  border-radius: 10px;
  border: 1px solid var(--border-subtle);
  border-left: 3px solid var(--border-default);
  background-color: var(--bg-surface);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
}

.ops-sk-list-left {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.ops-sk-list-right {
  display: flex;
  align-items: center;
  gap: 8px;
}

.ops-sk-chart {
  padding: 16px;
  border-radius: var(--radius-card);
  border: 1px solid var(--border-subtle);
  background-color: var(--bg-surface);
  height: 260px;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
}

.ops-sk-chart-bars {
  display: flex;
  align-items: flex-end;
  gap: 10px;
  height: 190px;
  padding-top: 12px;
}

.ops-sk-bar {
  flex: 1;
  border-radius: 4px 4px 0 0;
}

@media (max-width: 1100px) {
  .ops-sk-kpi-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@media (max-width: 640px) {
  .ops-sk-kpi-grid {
    grid-template-columns: 1fr;
  }
}
</style>
