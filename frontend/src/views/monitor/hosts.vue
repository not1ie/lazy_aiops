<template>
  <el-card class="page-card">
    <div class="page-header motion-up delay-1">
      <div>
        <h2>主机监控</h2>
        <p class="page-desc">基于 Prometheus / Node Exporter 的主机指标与趋势。</p>
      </div>
      <div class="page-actions">
        <el-button icon="Refresh" @click="refreshAll">刷新</el-button>
      </div>
    </div>

    <el-alert
      v-if="!promConfigured"
      type="info"
      :closable="false"
      show-icon
      class="prom-setup-alert"
    >
      <template #title>
        <div class="prom-setup-row">
          <span>
            尚未接入 Prometheus 数据源（当前已自动启用 <strong>SSH 轻量采集兜底</strong>，CMDB 主机 {{ sshMeta.total_cmdb_hosts }} 台 / 已采回 {{ sshMeta.collected_count }} 台）。
          </span>
          <div style="display: flex; gap: 8px; flex-wrap: wrap;">
            <el-button size="small" type="primary" :loading="sshCollecting" @click="triggerSSHCollect">
              SSH 轻量采集（免 Prometheus）
            </el-button>
            <el-button v-if="sshMeta.total_cmdb_hosts === 0" size="small" type="success" plain @click="router.push('/cmdb/cloud?tab=resources')">
              去云资源一键纳管主机 →
            </el-button>
            <el-button size="small" @click="router.push('/monitor/metrics')">配置 Prometheus</el-button>
          </div>
        </div>
      </template>
    </el-alert>

    <div class="filter-bar">
      <el-select v-model="companyFilter" placeholder="公司" class="w-40" clearable>
        <el-option v-for="item in companies" :key="item" :label="item" :value="item" />
      </el-select>
      <el-select v-model="envFilter" placeholder="环境" class="w-40" clearable>
        <el-option v-for="item in envs" :key="item" :label="item" :value="item" />
      </el-select>
      <el-select v-model="instanceFilter" placeholder="全部主机" class="w-52" clearable>
        <el-option label="全部主机" value="" />
        <el-option v-for="inst in filteredInstances" :key="inst" :label="inst" :value="inst" />
      </el-select>
      <el-input v-model="keyword" placeholder="搜索主机/IP" class="w-52" clearable />
      <el-radio-group v-model="rangeHours" size="small">
        <el-radio-button v-for="opt in rangeOptions" :key="opt.value" :label="opt.value">
          {{ opt.label }}
        </el-radio-button>
      </el-radio-group>
      <el-popover placement="bottom-end" :width="340" trigger="click">
        <template #reference>
          <el-button size="small" plain style="margin-left: auto;">布局与列设置</el-button>
        </template>
        <div class="monitor-pop-settings">
          <div class="pop-sec-title">显示面板（支持拖拽排序）</div>
          <div class="layout-items" style="margin-bottom: 12px;">
            <div
              v-for="(panel, idx) in panels"
              :key="panel.id"
              class="layout-item"
              draggable="true"
              @dragstart="onDragStart(idx)"
              @dragover.prevent
              @drop="onDrop(idx)"
            >
              <span class="drag-handle">≡</span>
              <el-checkbox v-model="panel.visible">{{ panel.title }}</el-checkbox>
            </div>
          </div>
          <div class="pop-sec-title">表格列显示</div>
          <div style="display: grid; grid-template-columns: repeat(3, 1fr); gap: 6px; margin-bottom: 12px;">
            <el-checkbox v-model="columns.cpu">CPU</el-checkbox>
            <el-checkbox v-model="columns.memory">内存</el-checkbox>
            <el-checkbox v-model="columns.disk">磁盘</el-checkbox>
            <el-checkbox v-model="columns.load1">Load1</el-checkbox>
            <el-checkbox v-model="columns.network">网络</el-checkbox>
            <el-checkbox v-model="columns.uptime">运行时长</el-checkbox>
          </div>
          <div class="pop-sec-title">布局模板</div>
          <div style="display: flex; gap: 6px; flex-wrap: wrap;">
            <el-input v-model="layoutName" size="small" placeholder="模板名称" style="width: 120px;" />
            <el-button size="small" @click="saveLayout">保存</el-button>
            <el-select v-model="selectedLayout" size="small" placeholder="加载模板" style="width: 120px;" clearable @change="applyLayout">
              <el-option v-for="item in layouts" :key="item.name" :label="item.name" :value="item.name" />
            </el-select>
            <el-button size="small" type="danger" plain @click="deleteLayout" :disabled="!selectedLayout">删除</el-button>
          </div>
        </div>
      </el-popover>
    </div>

    <OpsSkeleton v-if="loading && filteredRows.length === 0" variant="kpi" style="margin-top: 14px;" />
    <div v-else class="bento-kpi-grid">
      <div class="bento-kpi-card">
        <div class="kpi-head">
          <span class="kpi-label">纳管监控主机</span>
          <span class="kpi-sub font-mono">正常 {{ healthSummary.ok }} / 异常 {{ healthSummary.warn + healthSummary.critical }}</span>
        </div>
        <div class="kpi-value font-mono">{{ summary.total }}</div>
        <div class="kpi-bar-track">
          <div class="kpi-bar-fill is-ok" :style="{ width: summary.total ? `${(healthSummary.ok / summary.total) * 100}%` : '0%' }"></div>
        </div>
        <div class="kpi-foot font-mono">
          <span>健康 {{ healthSummary.ok }}</span>
          <span>预警 {{ healthSummary.warn }}</span>
          <span>严重 {{ healthSummary.critical }}</span>
        </div>
      </div>

      <div class="bento-kpi-card">
        <div class="kpi-head">
          <span class="kpi-label">CPU 平均水位</span>
          <span class="kpi-sub font-mono">近 {{ rangeLabel }}</span>
        </div>
        <div class="kpi-value font-mono">{{ Number(summary.avgCpu || 0).toFixed(1) }}<span class="kpi-unit">%</span></div>
        <div class="kpi-bar-track">
          <div class="kpi-bar-fill" :class="Number(summary.avgCpu) >= 85 ? 'is-danger' : (Number(summary.avgCpu) >= 70 ? 'is-warn' : 'is-accent')" :style="{ width: `${Math.min(100, Number(summary.avgCpu || 0))}%` }"></div>
        </div>
        <div class="kpi-foot font-mono">
          <span>当前焦点: {{ selectedHost.cpu || '0.00' }}%</span>
        </div>
      </div>

      <div class="bento-kpi-card">
        <div class="kpi-head">
          <span class="kpi-label">内存平均水位</span>
          <span class="kpi-sub font-mono">全局均值</span>
        </div>
        <div class="kpi-value font-mono">{{ Number(summary.avgMem || 0).toFixed(1) }}<span class="kpi-unit">%</span></div>
        <div class="kpi-bar-track">
          <div class="kpi-bar-fill" :class="Number(summary.avgMem) >= 85 ? 'is-danger' : (Number(summary.avgMem) >= 70 ? 'is-warn' : 'is-ok')" :style="{ width: `${Math.min(100, Number(summary.avgMem || 0))}%` }"></div>
        </div>
        <div class="kpi-foot font-mono">
          <span>当前焦点: {{ selectedHost.memory || '0.00' }}%</span>
        </div>
      </div>

      <div class="bento-kpi-card">
        <div class="kpi-head">
          <span class="kpi-label">磁盘平均水位</span>
          <span class="kpi-sub font-mono" :title="selectedHost.instance || '-'">{{ formatHostDisplayName(selectedHost.instance) }}</span>
        </div>
        <div class="kpi-value font-mono">{{ Number(summary.avgDisk || 0).toFixed(1) }}<span class="kpi-unit">%</span></div>
        <div class="kpi-bar-track">
          <div class="kpi-bar-fill" :class="Number(summary.avgDisk) >= 85 ? 'is-danger' : (Number(summary.avgDisk) >= 70 ? 'is-warn' : 'is-accent')" :style="{ width: `${Math.min(100, Number(summary.avgDisk || 0))}%` }"></div>
        </div>
        <div class="kpi-foot font-mono">
          <span>实例: {{ selectedHost.instance || '-' }}</span>
        </div>
      </div>
    </div>

    <template v-for="panel in panels" :key="panel.id">
      <el-card v-if="panel.id === 'top' && panel.visible" class="panel-card motion-up delay-6">
        <div class="panel-header">
          <div>
            <h3>主机排行</h3>
            <p class="panel-desc">当前 CPU / 内存 Top 主机。</p>
          </div>
          <div class="panel-actions">
            <el-button size="small" :loading="topLoading" icon="Refresh" @click="handleRefreshTop">刷新排行</el-button>
          </div>
        </div>
        <el-row :gutter="16">
          <el-col :span="12"><div ref="topCpuChartRef" class="chart-box"></div></el-col>
          <el-col :span="12"><div ref="topMemChartRef" class="chart-box"></div></el-col>
        </el-row>
      </el-card>

      <el-card v-if="panel.id === 'trend' && panel.visible" class="panel-card" v-loading="chartLoading">
        <div class="panel-header">
          <div>
            <h3>主机趋势</h3>
            <p class="panel-desc">CPU / 内存 / 磁盘 / 网络（近 {{ rangeLabel }}）。</p>
          </div>
          <div class="panel-actions">
            <el-button v-if="promConfigured" size="small" @click="fetchCharts">刷新趋势</el-button>
            <el-button v-else size="small" plain @click="router.push('/monitor/metrics')">配置 Prometheus</el-button>
          </div>
        </div>
        <OpsEmpty
          v-if="!promConfigured"
          icon="activity"
          title="时序趋势图需接入 Prometheus 数据源"
          description="当前使用 SSH 轻量采集展示实时快照，接入 Prometheus 后将自动渲染多维历史趋势曲线。"
        />
        <template v-else>
          <el-row :gutter="16">
            <el-col :span="12"><div ref="cpuChartRef" class="chart-box"></div></el-col>
            <el-col :span="12"><div ref="memChartRef" class="chart-box"></div></el-col>
          </el-row>
          <el-row :gutter="16" class="chart-row">
            <el-col :span="12"><div ref="diskChartRef" class="chart-box"></div></el-col>
            <el-col :span="12"><div ref="netChartRef" class="chart-box"></div></el-col>
          </el-row>
        </template>
      </el-card>
    </template>

    <OpsSkeleton v-if="loading && filteredRows.length === 0" variant="table" :rows="6" :cols="7" style="margin-top: 16px;" />
    <el-table v-else :fit="true" class="monitor-host-table" :data="filteredRows" style="width: 100%; margin-top: 16px" @row-click="selectInstance">
      <template #empty>
        <OpsEmpty
          icon="activity"
          title="暂无主机监控指标"
          description="可触发一次 SSH 轻量采集立即拉取实时负载，或前往配置 Prometheus 数据源。"
        >
          <el-button type="primary" size="small" :loading="sshCollecting" @click="triggerSSHCollect">SSH 轻量采集</el-button>
          <el-button size="small" plain @click="router.push('/monitor/metrics')">配置 Prometheus</el-button>
        </OpsEmpty>
      </template>
        <el-table-column label="主机 / 实例" min-width="240">
        <template #default="{ row }">
          <div style="display: flex; flex-direction: column;">
            <span class="font-mono" style="font-weight: 600; color: var(--text-primary)">{{ formatHostDisplayName(row.instance) }}</span>
            <span class="font-mono" style="font-size: 11.5px; color: var(--text-muted)">{{ row.instance }}</span>
          </div>
        </template>
      </el-table-column>
      <el-table-column v-slot="scope" v-if="columns.cpu" label="CPU(%)" min-width="116" sortable>
        <span class="font-mono">{{ scope.row.cpu }}</span>
      </el-table-column>
      <el-table-column v-slot="scope" v-if="columns.memory" label="内存(%)" min-width="116" sortable>
        <span class="font-mono">{{ scope.row.memory }}</span>
      </el-table-column>
      <el-table-column v-slot="scope" v-if="columns.disk" label="磁盘(%)" min-width="116" sortable>
        <span class="font-mono">{{ scope.row.disk }}</span>
      </el-table-column>
      <el-table-column v-slot="scope" v-if="columns.load1" label="Load1" min-width="110" sortable>
        <span class="font-mono">{{ scope.row.load1 }}</span>
      </el-table-column>
      <el-table-column v-slot="scope" v-if="columns.network" label="网络(MB/s)" min-width="130" sortable>
        <span class="font-mono">{{ scope.row.network }}</span>
      </el-table-column>
      <el-table-column v-slot="scope" v-if="columns.uptime" label="运行时长" min-width="140">
        <span class="font-mono">{{ String(scope.row.uptime || '').endsWith('ms') ? '-' : (scope.row.uptime || '-') }}</span>
      </el-table-column>
    </el-table>
  </el-card>
</template>

<script setup>
import { ref, computed, onMounted, watch, onBeforeUnmount, nextTick } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import axios from 'axios'
import { ElMessage } from 'element-plus'
import * as echarts from 'echarts'
import { useTheme } from '@/utils/theme'
import OpsSkeleton from '@/components/common/OpsSkeleton.vue'
import OpsEmpty from '@/components/common/OpsEmpty.vue'

const route = useRoute()
const router = useRouter()
const { isDark } = useTheme()
const promConfigured = ref(true)
const sshCollecting = ref(false)
const sshMeta = ref({ total_cmdb_hosts: 0, cred_cmdb_hosts: 0, collected_count: 0 })

watch(isDark, () => {
  // Dispose all existing chart instances to recreate them with the correct theme
  if (cpuChart) { try { cpuChart.dispose() } catch {} }
  cpuChart = null
  if (memChart) { try { memChart.dispose() } catch {} }
  memChart = null
  if (diskChart) { try { diskChart.dispose() } catch {} }
  diskChart = null
  if (netChart) { try { netChart.dispose() } catch {} }
  netChart = null
  if (topCpuChart) { try { topCpuChart.dispose() } catch {} }
  topCpuChart = null
  if (topMemChart) { try { topMemChart.dispose() } catch {} }
  topMemChart = null

  nextTick(() => {
    ensureCharts()
    fetchCharts()
    renderTopCharts()
  })
})

const loading = ref(false)
const chartLoading = ref(false)
const keyword = ref('')

const savedCols = localStorage.getItem('hosts_table_columns')
const columns = ref(savedCols ? JSON.parse(savedCols) : {
  cpu: true,
  memory: true,
  disk: true,
  load1: true,
  network: true,
  uptime: true
})

watch(columns, (newVal) => {
  localStorage.setItem('hosts_table_columns', JSON.stringify(newVal))
}, { deep: true })
const instanceFilter = ref('')
const instances = ref([])
const instanceMeta = ref([])
const companies = ref([])
const envs = ref([])
const companyFilter = ref('')
const envFilter = ref('')
const rows = ref([])

const rangeHours = ref(1)
const rangeOptions = [
  { label: '1h', value: 1 },
  { label: '6h', value: 6 },
  { label: '24h', value: 24 },
  { label: '7d', value: 168 }
]

const cpuChartRef = ref(null)
const memChartRef = ref(null)
const diskChartRef = ref(null)
const netChartRef = ref(null)
const topCpuChartRef = ref(null)
const topMemChartRef = ref(null)
let cpuChart = null
let memChart = null
let diskChart = null
let netChart = null
let topCpuChart = null
let topMemChart = null
const panels = ref([
  { id: 'top', title: '主机排行', visible: true },
  { id: 'trend', title: '主机趋势', visible: true }
])
const dragIndex = ref(null)
const layoutName = ref('')
const selectedLayout = ref('')
const layouts = ref([])

const authHeaders = () => ({ Authorization: `Bearer ${localStorage.getItem('token')}` })

const rangeLabel = computed(() => {
  const found = rangeOptions.find(opt => opt.value === rangeHours.value)
  return found ? found.label : `${rangeHours.value}h`
})

const getErrorMessage = (err, fallback) => {
  const raw = err?.response?.data?.error || err?.response?.data?.message || err?.message || ''
  if (String(raw).includes('getContext')) return '图表容器初始化失败，请刷新页面后重试'
  return raw || fallback
}

const buildSelector = (base, instance) => {
  if (!instance) return base
  if (!base) return `instance="${instance}"`
  return `${base},instance="${instance}"`
}

const fetchProm = async (query) => {
  const res = await axios.get('/api/v1/monitor/prometheus/query', {
    headers: authHeaders(),
    params: { query: query.replace(/\s+/g, ' ').trim() }
  })
  if (res.data?.status && res.data.status !== 'success') {
    throw new Error(res.data?.error || 'Prometheus 查询失败')
  }
  return res.data?.data?.result || []
}

const fetchPromRange = async (query, start, end, step) => {
  const res = await axios.get('/api/v1/monitor/prometheus/query_range', {
    headers: authHeaders(),
    params: {
      query: query.replace(/\s+/g, ' ').trim(),
      start,
      end,
      step
    }
  })
  if (res.data?.status && res.data.status !== 'success') {
    throw new Error(res.data?.error || 'Prometheus 查询失败')
  }
  return res.data?.data?.result || []
}

const queryCpu = (instance) => `100 - (avg by(instance) (irate(node_cpu_seconds_total{${buildSelector('mode="idle"', instance)}}[5m])) * 100)`

const queryMem = (instance) => `100 * (1 - (node_memory_MemAvailable_bytes{${buildSelector('', instance)}} / node_memory_MemTotal_bytes{${buildSelector('', instance)}}))`

const queryDisk = (instance) => `max by(instance) (100 - (node_filesystem_free_bytes{${buildSelector('fstype!="tmpfs",mountpoint="/"', instance)}} / node_filesystem_size_bytes{${buildSelector('fstype!="tmpfs",mountpoint="/"', instance)}}) * 100)`

const queryNet = (instance) => `sum by(instance) (rate(node_network_receive_bytes_total{${buildSelector('', instance)}}[5m]) + rate(node_network_transmit_bytes_total{${buildSelector('', instance)}}[5m])) / 1024 / 1024`

const queryLoad = (instance) => `node_load1{${buildSelector('', instance)}}`

const queryUptime = (instance) => `time() - node_boot_time_seconds{${buildSelector('', instance)}}`

const filteredInstances = computed(() => {
  if (!companyFilter.value && !envFilter.value) return instances.value
  const metaMap = new Map(instanceMeta.value.map(item => [item.instance, item]))
  return instances.value.filter(inst => {
    const meta = metaMap.get(inst)
    if (!meta) return false
    if (companyFilter.value && meta.com !== companyFilter.value) return false
    if (envFilter.value && meta.env !== envFilter.value) return false
    return true
  })
})

const resolveChartEl = (value) => {
  if (!value) return null
  if (Array.isArray(value)) {
    for (const item of value) {
      const resolved = resolveChartEl(item)
      if (resolved instanceof HTMLElement) return resolved
    }
    return null
  }
  if (value?.$el) return resolveChartEl(value.$el)
  if (value instanceof HTMLElement) return value
  return null
}

const ensureChartInstance = (instance, holderRef) => {
  const el = resolveChartEl(holderRef.value)
  if (!el || !el.isConnected || el.clientWidth <= 0 || el.clientHeight <= 0) {
    if (instance) {
      try { instance.dispose() } catch {}
    }
    return null
  }
  const existing = echarts.getInstanceByDom(el)
  if (existing && existing !== instance) {
    try { existing.dispose() } catch {}
  }
  if (instance && instance.getDom && instance.getDom() !== el) {
    try { instance.dispose() } catch {}
    instance = null
  }
  try {
    if (!instance) {
      instance = echarts.init(el, isDark.value ? 'dark' : null, { renderer: 'svg' })
    }
  } catch {
    if (instance) {
      try { instance.dispose() } catch {}
    }
    return null
  }
  return instance
}

const panelVisible = (panelId) => panels.value.find((panel) => panel.id === panelId)?.visible !== false

const ensureCharts = () => {
  if (panelVisible('trend')) {
    cpuChart = ensureChartInstance(cpuChart, cpuChartRef)
    memChart = ensureChartInstance(memChart, memChartRef)
    diskChart = ensureChartInstance(diskChart, diskChartRef)
    netChart = ensureChartInstance(netChart, netChartRef)
  } else {
    cpuChart = ensureChartInstance(cpuChart, { value: null })
    memChart = ensureChartInstance(memChart, { value: null })
    diskChart = ensureChartInstance(diskChart, { value: null })
    netChart = ensureChartInstance(netChart, { value: null })
  }
  if (panelVisible('top')) {
    topCpuChart = ensureChartInstance(topCpuChart, topCpuChartRef)
    topMemChart = ensureChartInstance(topMemChart, topMemChartRef)
  } else {
    topCpuChart = ensureChartInstance(topCpuChart, { value: null })
    topMemChart = ensureChartInstance(topMemChart, { value: null })
  }
}

const OPS_CHART_PALETTE = ['#2563EB', '#10B981', '#F59E0B', '#6366F1', '#0EA5E9', '#64748B']

const renderChart = (chart, title, labels, series, unit) => {
  if (!chart) return chart
  const mutedText = isDark.value ? '#A1A1AA' : '#71717A'
  const gridLine = isDark.value ? 'rgba(255, 255, 255, 0.06)' : 'rgba(24, 24, 27, 0.06)'
  const styledSeries = (series || []).map((s, idx) => ({
    ...s,
    smooth: 0.25,
    showSymbol: false,
    lineStyle: { width: 1.8 },
    color: OPS_CHART_PALETTE[idx % OPS_CHART_PALETTE.length]
  }))
  const option = {
    backgroundColor: 'transparent',
    color: OPS_CHART_PALETTE,
    title: { text: title, left: 'left', textStyle: { fontSize: 12.5, fontWeight: 600, color: isDark.value ? '#F4F4F5' : '#18181B' } },
    tooltip: {
      trigger: 'axis',
      backgroundColor: 'rgba(24, 24, 27, 0.92)',
      borderColor: 'rgba(255, 255, 255, 0.12)',
      borderWidth: 1,
      textStyle: { color: '#F4F4F5', fontSize: 12 },
      extraCssText: 'backdrop-filter: blur(10px); border-radius: 8px; box-shadow: 0 8px 24px rgba(0, 0, 0, 0.32);',
      valueFormatter: (val) => `${Number(val).toFixed(2)} ${unit}`
    },
    legend: { top: 24, type: 'scroll', textStyle: { color: mutedText, fontSize: 11.5 } },
    grid: { left: 48, right: 16, top: 56, bottom: 26 },
    xAxis: {
      type: 'category',
      data: labels,
      axisLine: { show: false },
      axisTick: { show: false },
      axisLabel: { color: mutedText, fontSize: 11 }
    },
    yAxis: {
      type: 'value',
      axisLine: { show: false },
      axisTick: { show: false },
      splitLine: { lineStyle: { color: gridLine, type: 'dashed' } },
      axisLabel: { color: mutedText, fontSize: 11 }
    },
    series: styledSeries
  }
  try {
    chart.setOption(option, true)
    chart.resize()
    return chart
  } catch {
    const dom = chart.getDom?.()
    try {
      chart.dispose()
      if (!dom) return null
      const recreated = echarts.init(dom, isDark.value ? 'dark' : null, { renderer: 'svg' })
      recreated.setOption(option, true)
      recreated.resize()
      return recreated
    } catch {
      return null
    }
  }
}

const cmdbHostsMap = ref(new Map())

const fetchCmdbHosts = async () => {
  try {
    const res = await axios.get('/api/v1/cmdb/hosts', { headers: authHeaders() })
    const list = res.data?.data?.list || res.data?.data || []
    const map = new Map()
    list.forEach(h => {
      if (h.ip) map.set(h.ip.trim(), h)
      if (h.name) map.set(h.name.trim(), h)
    })
    cmdbHostsMap.value = map
  } catch (err) {
    // fallback
  }
}

const formatHostDisplayName = (rawInstance) => {
  if (!rawInstance) return '-'
  const inst = String(rawInstance).trim()

  // 1. 从 instance 提取 IP 并尝试与 CMDB 关联匹配
  const ipMatch = inst.match(/\b(?:\d{1,3}\.){3}\d{1,3}\b/)
  if (ipMatch && cmdbHostsMap.value.has(ipMatch[0])) {
    const h = cmdbHostsMap.value.get(ipMatch[0])
    if (h && h.name) return h.name
  }

  // 2. 匹配 CMDB 主机名
  for (const [key, h] of cmdbHostsMap.value.entries()) {
    if (h.name && inst.toLowerCase().includes(h.name.toLowerCase())) {
      return h.name
    }
  }

  // 3. 无 CMDB 匹配时，清理冗长网络后缀与端口 (如 sdcc2-baoshengkeji.netbird.cxist:9100 -> sdcc2-baoshengkeji)
  let cleaned = inst
    .replace(/:\d+$/, '')                       // 移除 :9100 / :9090 端口号
    .replace(/\.netbird\.cxist$/i, '')          // 移除 .netbird.cxist 等内部网络域名后缀
    .replace(/\.netbird\.cloud$/i, '')
    .replace(/\.local(domain)?$/i, '')
    .replace(/\.internal$/i, '')

  return cleaned
}

const renderBarChart = (chart, title, items, valueKey, unit) => {
  if (!chart) return chart
  const ordered = [...(items || [])].sort((a, b) => Number(a[valueKey] || 0) - Number(b[valueKey] || 0))
  const labels = ordered.map(item => formatHostDisplayName(item.instance))
  const rawInstances = ordered.map(item => item.instance)
  const data = ordered.map(item => Number(item[valueKey] || 0))
  const mutedText = isDark.value ? '#A1A1AA' : '#71717A'
  const gridLine = isDark.value ? 'rgba(255, 255, 255, 0.06)' : 'rgba(24, 24, 27, 0.06)'

  const option = {
    backgroundColor: 'transparent',
    color: [valueKey === 'memory' ? '#10B981' : '#2563EB'],
    title: { text: title, left: 'left', textStyle: { fontSize: 12.5, fontWeight: 600, color: isDark.value ? '#F4F4F5' : '#18181B' } },
    tooltip: {
      trigger: 'axis',
      backgroundColor: 'rgba(24, 24, 27, 0.92)',
      borderColor: 'rgba(255, 255, 255, 0.12)',
      borderWidth: 1,
      textStyle: { color: '#F4F4F5', fontSize: 12 },
      extraCssText: 'backdrop-filter: blur(10px); border-radius: 8px; box-shadow: 0 8px 24px rgba(0, 0, 0, 0.32);',
      formatter: (params) => {
        if (!params || !params.length) return ''
        const p = params[0]
        const idx = p.dataIndex
        const rawInst = rawInstances[idx] || ''
        const val = Number(p.value).toFixed(2)
        return `<div style="font-size:12px; padding:2px 4px; font-family:var(--font-mono);">
                  <strong style="color:#F4F4F5;">${p.name}</strong><br/>
                  <span style="color:#A1A1AA; font-size:11px;">${rawInst}</span><br/>
                  <span style="color:#60A5FA;">${val} ${unit}</span>
                </div>`
      }
    },
    grid: { left: 150, right: 24, top: 38, bottom: 22 },
    xAxis: {
      type: 'value',
      axisLine: { show: false },
      axisTick: { show: false },
      splitLine: { lineStyle: { color: gridLine, type: 'dashed' } },
      axisLabel: { color: mutedText, fontSize: 11, formatter: `{value}${unit}` }
    },
    yAxis: {
      type: 'category',
      data: labels,
      axisLine: { show: false },
      axisTick: { show: false },
      axisLabel: {
        color: mutedText,
        fontSize: 11.5,
        width: 136,
        overflow: 'truncate',
        interval: 0
      }
    },
    series: [{
      type: 'bar',
      barMaxWidth: 14,
      data,
      itemStyle: {
        borderRadius: [0, 4, 4, 0]
      }
    }]
  }
  try {
    chart.setOption(option, true)
    chart.resize()
    return chart
  } catch {
    const dom = chart.getDom?.()
    try {
      chart.dispose()
      if (!dom) return null
      const recreated = echarts.init(dom, isDark.value ? 'dark' : null, { renderer: 'svg' })
      recreated.setOption(option, true)
      recreated.resize()
      return recreated
    } catch {
      return null
    }
  }
}

const topLoading = ref(false)

const handleRefreshTop = async () => {
  topLoading.value = true
  try {
    await fetchTable()
    ElMessage.success('主机排行指标已实时更新')
  } catch (err) {
    ElMessage.error('刷新排行失败: ' + (err.message || ''))
  } finally {
    topLoading.value = false
  }
}

const renderTopCharts = () => {
  if (!panelVisible('top')) return
  ensureCharts()
  if (!topCpuChart || !topMemChart) return
  const topCpu = [...filteredRows.value].sort((a, b) => Number(b.cpu || 0) - Number(a.cpu || 0)).slice(0, 10)
  const topMem = [...filteredRows.value].sort((a, b) => Number(b.memory || 0) - Number(a.memory || 0)).slice(0, 10)
  topCpuChart = renderBarChart(topCpuChart, 'CPU Top 10 (%)', topCpu, 'cpu', '%')
  topMemChart = renderBarChart(topMemChart, '内存 Top 10 (%)', topMem, 'memory', '%')
}

const onDragStart = (idx) => {
  dragIndex.value = idx
}

const onDrop = (idx) => {
  if (dragIndex.value === null || dragIndex.value === idx) return
  const next = [...panels.value]
  const [moved] = next.splice(dragIndex.value, 1)
  next.splice(idx, 0, moved)
  panels.value = next
  dragIndex.value = null
  persistLayouts()
}

const layoutScope = 'hosts'
const layoutStorageKey = 'lazy_aiops_monitor_hosts_layouts'

const persistLayouts = () => {
  localStorage.setItem(layoutStorageKey, JSON.stringify(layouts.value))
}

const loadLocalLayouts = () => {
  try {
    const raw = localStorage.getItem(layoutStorageKey)
    layouts.value = raw ? JSON.parse(raw) : []
  } catch (e) {
    layouts.value = []
  }
}

const fetchLayouts = async () => {
  try {
    const res = await axios.get('/api/v1/monitor/dashboards', {
      headers: authHeaders(),
      params: { scope: layoutScope }
    })
    if (res.data?.code === 0) {
      layouts.value = (res.data.data || []).map(item => ({
        id: item.id,
        name: item.name,
        payload: item.payload,
        created_by: item.created_by,
        updated_at: item.updated_at
      }))
      persistLayouts()
      return
    }
  } catch (err) {
    // fallback to local
  }
  loadLocalLayouts()
}

const saveLayout = async () => {
  const name = layoutName.value.trim()
  if (!name) {
    ElMessage.warning('请输入模板名称')
    return
  }
  const payload = {
    name,
    panels: panels.value,
    filters: {
      company: companyFilter.value,
      env: envFilter.value,
      instance: instanceFilter.value,
      rangeHours: rangeHours.value
    }
  }
  const existing = layouts.value.find(item => item.name === name)
  const data = {
    name,
    scope: layoutScope,
    payload: JSON.stringify(payload)
  }
  try {
    if (existing?.id) {
      await axios.put(`/api/v1/monitor/dashboards/${existing.id}`, data, { headers: authHeaders() })
    } else {
      await axios.post('/api/v1/monitor/dashboards', data, { headers: authHeaders() })
    }
    await fetchLayouts()
    selectedLayout.value = name
    ElMessage.success('模板已保存')
  } catch (err) {
    const next = layouts.value.filter(item => item.name !== name)
    next.push({ name, payload })
    layouts.value = next
    persistLayouts()
    selectedLayout.value = name
    ElMessage.warning(`远端保存失败，已回退到本地模板：${getErrorMessage(err, '保存失败')}`)
  }
}

const applyLayout = async () => {
  const selected = layouts.value.find(item => item.name === selectedLayout.value)
  if (!selected) return
  let rawPayload = selected.payload || selected
  if (typeof rawPayload === 'string') {
    try {
      rawPayload = JSON.parse(rawPayload)
    } catch (e) {
      rawPayload = selected
    }
  }
  panels.value = rawPayload.panels || panels.value
  const filters = rawPayload.filters || {}
  companyFilter.value = filters.company || ''
  envFilter.value = filters.env || ''
  instanceFilter.value = filters.instance || ''
  rangeHours.value = Number(filters.rangeHours) || 1
  await fetchTable()
  await fetchCharts()
}

const deleteLayout = async () => {
  if (!selectedLayout.value) return
  const selected = layouts.value.find(item => item.name === selectedLayout.value)
  try {
    if (selected?.id) {
      await axios.delete(`/api/v1/monitor/dashboards/${selected.id}`, { headers: authHeaders() })
    }
    await fetchLayouts()
    selectedLayout.value = ''
    ElMessage.success('模板已删除')
  } catch (err) {
    layouts.value = layouts.value.filter(item => item.name !== selectedLayout.value)
    persistLayouts()
    selectedLayout.value = ''
    ElMessage.warning(`远端删除失败，已仅删除本地模板：${getErrorMessage(err, '删除失败')}`)
  }
}

const calcStep = (hours) => {
  if (hours <= 1) return 30
  if (hours <= 6) return 60
  if (hours <= 24) return 120
  return 300
}

const fetchInstances = async () => {
  try {
    let res = await fetchProm('up{job=~"node.*"}')
    if (!res.length) {
      res = await fetchProm('up{job=~"node.*"}')
    }
    const instSet = new Set()
    const comSet = new Set()
    const envSet = new Set()
    const metaMap = new Map()
    res.forEach(item => {
      const m = item.metric || {}
      if (m.instance) {
        instSet.add(m.instance)
        metaMap.set(m.instance, { instance: m.instance, com: m.com || '', env: m.env || '' })
      }
      if (m.com) comSet.add(m.com)
      if (m.env) envSet.add(m.env)
    })
    instances.value = Array.from(instSet)
    companies.value = Array.from(comSet)
    envs.value = Array.from(envSet)
    instanceMeta.value = Array.from(metaMap.values())
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '获取主机列表失败'))
  }
}

const fetchTable = async () => {
  loading.value = true
  try {
    const settled = await Promise.allSettled([
      fetchProm(queryCpu('')),
      fetchProm(queryMem('')),
      fetchProm(queryDisk('')),
      fetchProm(queryNet('')),
      fetchProm(queryLoad('')),
      fetchProm(queryUptime(''))
    ])
    const cpuRes = settled[0].status === 'fulfilled' ? settled[0].value : []
    const memRes = settled[1].status === 'fulfilled' ? settled[1].value : []
    const diskRes = settled[2].status === 'fulfilled' ? settled[2].value : []
    const netRes = settled[3].status === 'fulfilled' ? settled[3].value : []
    const loadRes = settled[4].status === 'fulfilled' ? settled[4].value : []
    const upRes = settled[5].status === 'fulfilled' ? settled[5].value : []
    const metricNames = ['CPU', '内存', '磁盘', '网络', '负载', '运行时长']
    const failedParts = settled
      .map((item, idx) => (item.status === 'rejected' ? `${metricNames[idx]}(${getErrorMessage(item.reason, '查询失败')})` : ''))
      .filter(Boolean)
    if (failedParts.length && failedParts.length < settled.length) {
      ElMessage.warning(`部分主机指标查询失败：${failedParts.join('；')}`)
    }
    if (failedParts.length === settled.length) {
      throw new Error(failedParts.join('；'))
    }
    const map = {}
    const apply = (res, key, format) => {
      res.forEach(item => {
        const inst = item.metric?.instance || '-'
        map[inst] = map[inst] || { instance: inst, cpu: 0, memory: 0, disk: 0, network: 0, load1: 0, uptime: '-' }
        map[inst][key] = format(Number(item.value?.[1] || 0))
      })
    }
    apply(cpuRes, 'cpu', v => v.toFixed(2))
    apply(memRes, 'memory', v => v.toFixed(2))
    apply(diskRes, 'disk', v => v.toFixed(2))
    apply(netRes, 'network', v => v.toFixed(2))
    apply(loadRes, 'load1', v => v.toFixed(2))
    apply(upRes, 'uptime', v => {
      const hours = v / 3600
      if (!Number.isFinite(hours)) return '-'
      return hours > 24 ? `${(hours / 24).toFixed(1)}d` : `${hours.toFixed(1)}h`
    })
    rows.value = Object.values(map)
    renderTopCharts()
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '主机指标获取失败'))
  } finally {
    loading.value = false
  }
}

const fetchCharts = async () => {
  if (!panelVisible('trend')) return
  chartLoading.value = true
  try {
    await nextTick()
    ensureCharts()
    const end = Math.floor(Date.now() / 1000)
    const start = end - (rangeHours.value * 3600)
    const step = calcStep(rangeHours.value)
    const inst = instanceFilter.value
    const settled = await Promise.allSettled([
      fetchPromRange(queryCpu(inst), start, end, step),
      fetchPromRange(queryMem(inst), start, end, step),
      fetchPromRange(queryDisk(inst), start, end, step),
      fetchPromRange(queryNet(inst), start, end, step)
    ])
    const cpuRes = settled[0].status === 'fulfilled' ? settled[0].value : []
    const memRes = settled[1].status === 'fulfilled' ? settled[1].value : []
    const diskRes = settled[2].status === 'fulfilled' ? settled[2].value : []
    const netRes = settled[3].status === 'fulfilled' ? settled[3].value : []
    const metricNames = ['CPU趋势', '内存趋势', '磁盘趋势', '网络趋势']
    const failedParts = settled
      .map((item, idx) => (item.status === 'rejected' ? `${metricNames[idx]}(${getErrorMessage(item.reason, '查询失败')})` : ''))
      .filter(Boolean)
    if (failedParts.length && failedParts.length < settled.length) {
      ElMessage.warning(`部分趋势查询失败：${failedParts.join('；')}`)
    }
    if (failedParts.length === settled.length) {
      throw new Error(failedParts.join('；'))
    }
    const labels = (cpuRes[0]?.values || memRes[0]?.values || []).map(v =>
      new Date(Number(v[0]) * 1000).toLocaleTimeString()
    )
    const seriesCpu = cpuRes.map(item => ({ name: item.metric?.instance || 'cpu', type: 'line', showSymbol: false, data: item.values.map(v => Number(v[1])) }))
    const seriesMem = memRes.map(item => ({ name: item.metric?.instance || 'mem', type: 'line', showSymbol: false, data: item.values.map(v => Number(v[1])) }))
    const seriesDisk = diskRes.map(item => ({ name: item.metric?.instance || 'disk', type: 'line', showSymbol: false, data: item.values.map(v => Number(v[1])) }))
    const seriesNet = netRes.map(item => ({ name: item.metric?.instance || 'net', type: 'line', showSymbol: false, data: item.values.map(v => Number(v[1])) }))

    cpuChart = renderChart(cpuChart, 'CPU 使用率(%)', labels, seriesCpu, '%')
    memChart = renderChart(memChart, '内存 使用率(%)', labels, seriesMem, '%')
    diskChart = renderChart(diskChart, '磁盘 使用率(%)', labels, seriesDisk, '%')
    netChart = renderChart(netChart, '网络 吞吐(MB/s)', labels, seriesNet, 'MB/s')
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '趋势图加载失败'))
  } finally {
    chartLoading.value = false
  }
}

const onResize = () => {
  if (cpuChart) cpuChart.resize()
  if (memChart) memChart.resize()
  if (diskChart) diskChart.resize()
  if (netChart) netChart.resize()
  if (topCpuChart) topCpuChart.resize()
  if (topMemChart) topMemChart.resize()
}

const checkPromConfigured = async () => {
  try {
    const res = await axios.get('/api/v1/monitor/settings', { headers: authHeaders() })
    const list = res.data?.data || []
    const hasProm = Array.isArray(list) && list.some(
      (item) => String(item.type || '').toLowerCase() === 'prometheus' && Boolean(String(item.url || '').trim())
    )
    promConfigured.value = hasProm
    return hasProm
  } catch {
    return promConfigured.value
  }
}

const applySSHHostsToTable = (hosts) => {
  rows.value = (hosts || []).map((h) => ({
    instance: h.ip || h.hostname || h.host_id || '-',
    cpu: Number(h.cpu_usage || h.cpu || 0).toFixed(2),
    memory: Number(h.mem_usage || h.memory || 0).toFixed(2),
    disk: Number(h.disk_usage || h.disk || 0).toFixed(2),
    load1: Number(h.load_avg1 || h.load1 || 0).toFixed(2),
    network: Number(h.net_mbps || 0).toFixed(2),
    uptime: h.uptime || (h.status === 'online' ? '在线 (SSH)' : '-')
  }))
  instances.value = rows.value.map((r) => r.instance)
  nextTick(renderTopCharts)
}

const fetchSSHMetrics = async () => {
  try {
    const res = await axios.get('/api/v1/monitor/hosts/ssh-metrics', { headers: authHeaders() })
    if (res.data?.code === 0 && res.data.data) {
      sshMeta.value = {
        total_cmdb_hosts: res.data.data.total_cmdb_hosts || 0,
        cred_cmdb_hosts: res.data.data.cred_cmdb_hosts || 0,
        collected_count: res.data.data.collected_count || 0
      }
      applySSHHostsToTable(res.data.data.hosts || [])
    }
  } catch {}
}

const triggerSSHCollect = async () => {
  sshCollecting.value = true
  try {
    const res = await axios.post('/api/v1/monitor/hosts/ssh-collect', {}, { headers: authHeaders() })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || 'SSH 采集完成')
      if (res.data.data) {
        sshMeta.value = {
          total_cmdb_hosts: res.data.data.total_cmdb_hosts || 0,
          cred_cmdb_hosts: res.data.data.cred_cmdb_hosts || 0,
          collected_count: res.data.data.collected_count || 0
        }
        applySSHHostsToTable(res.data.data.hosts || [])
      }
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, 'SSH 轻量采集失败'))
  } finally {
    sshCollecting.value = false
  }
}

const refreshAll = async () => {
  await nextTick()
  const ok = await checkPromConfigured()
  if (!ok) {
    await fetchSSHMetrics()
    return
  }
  await fetchInstances()
  await fetchTable()
  await fetchCharts()
}

const selectInstance = (row) => {
  if (row?.instance) instanceFilter.value = row.instance
}

const progressColor = (val) => {
  if (val >= 80) return '#F56C6C'
  if (val >= 60) return '#E6A23C'
  return '#67C23A'
}

const filteredRows = computed(() => {
  const key = keyword.value.trim().toLowerCase()
  const metaMap = new Map(instanceMeta.value.map(item => [item.instance, item]))
  return rows.value.filter(r => {
    if (instanceFilter.value && r.instance !== instanceFilter.value) return false
    if (companyFilter.value || envFilter.value) {
      const meta = metaMap.get(r.instance)
      if (companyFilter.value && meta?.com !== companyFilter.value) return false
      if (envFilter.value && meta?.env !== envFilter.value) return false
    }
    if (!key) return true
    return (r.instance || '').toLowerCase().includes(key)
  })
})

const summary = computed(() => {
  const total = filteredRows.value.length
  const avg = (key) => {
    if (!filteredRows.value.length) return '0.00'
    const sum = filteredRows.value.reduce((acc, r) => acc + Number(r[key] || 0), 0)
    return (sum / filteredRows.value.length).toFixed(2)
  }
  return {
    total,
    avgCpu: avg('cpu'),
    avgMem: avg('memory'),
    avgDisk: avg('disk')
  }
})

const healthSummary = computed(() => {
  let ok = 0
  let warn = 0
  let critical = 0
  filteredRows.value.forEach((r) => {
    const cpu = Number(r.cpu || 0)
    const mem = Number(r.memory || 0)
    const disk = Number(r.disk || 0)
    if (cpu >= 85 || mem >= 90 || disk >= 90) {
      critical++
    } else if (cpu >= 70 || mem >= 80 || disk >= 80) {
      warn++
    } else {
      ok++
    }
  })
  return { ok, warn, critical }
})

const selectedHost = computed(() => {
  if (instanceFilter.value) {
    const found = rows.value.find(item => item.instance === instanceFilter.value)
    if (found) return found
  }
  return filteredRows.value[0] || {}
})

watch(rangeHours, fetchCharts)
watch(instanceFilter, fetchCharts)
watch(filteredRows, renderTopCharts)
watch([companyFilter, envFilter], () => {
  if (instanceFilter.value && !filteredInstances.value.includes(instanceFilter.value)) {
    instanceFilter.value = filteredInstances.value[0] || ''
  }
  fetchTable()
  fetchCharts()
})

onMounted(() => {
  const seedKeyword = String(route.query?.keyword || '').trim()
  const seedInstance = String(route.query?.instance || '').trim()
  if (seedKeyword) keyword.value = seedKeyword
  if (seedInstance) instanceFilter.value = seedInstance
  fetchCmdbHosts()
  fetchLayouts()
  refreshAll().then(() => {
    if (!instanceFilter.value && keyword.value) {
      const found = rows.value.find((item) => String(item.instance || '').toLowerCase().includes(keyword.value.toLowerCase()))
      if (found?.instance) instanceFilter.value = found.instance
    }
  })
  window.addEventListener('resize', onResize)
})

onBeforeUnmount(() => {
  window.removeEventListener('resize', onResize)
  if (cpuChart) cpuChart.dispose()
  if (memChart) memChart.dispose()
  if (diskChart) diskChart.dispose()
  if (netChart) netChart.dispose()
  if (topCpuChart) topCpuChart.dispose()
  if (topMemChart) topMemChart.dispose()
  cpuChart = null
  memChart = null
  diskChart = null
  netChart = null
  topCpuChart = null
  topMemChart = null
})
</script>

<style scoped>
.page-card {
  max-width: 100%;
  margin: 0;
  border-radius: var(--radius-card);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
}
.page-header { display: flex; align-items: flex-start; justify-content: space-between; margin-bottom: 16px; }
.page-header h2 { margin: 0; font-weight: 600; letter-spacing: -0.015em; color: var(--text-primary); }
.page-desc { color: var(--text-muted); margin: 4px 0 0; font-size: 12.5px; }
.page-actions { display: flex; gap: 8px; }
.prom-setup-alert { margin-bottom: 14px; border-radius: var(--radius-control); }
.prom-setup-row { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap; width: 100%; }

.filter-bar {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 12px;
  padding: 10px 12px;
  border: 1px solid var(--border-subtle);
  border-radius: 10px;
  background: var(--bg-muted);
}
.layout-bar {
  margin-bottom: 12px;
  padding: 10px 12px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  border-radius: 10px;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 12px;
}
.layout-title { font-weight: 600; font-size: 12.5px; color: var(--text-muted); }
.layout-items { display: flex; gap: 8px; flex-wrap: wrap; }
.layout-item {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 4px 10px;
  border: 1px dashed var(--border-default);
  border-radius: 8px;
  background: var(--bg-canvas);
  cursor: grab;
}
.drag-handle { font-weight: 700; color: var(--text-faint); }
.layout-actions { display: flex; gap: 8px; flex-wrap: wrap; align-items: center; }

/* 4-Column Better Stack / Netdata Bento KPI Grid */
.bento-kpi-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 16px;
  margin-top: 14px;
}
.bento-kpi-card {
  padding: 16px 18px;
  border-radius: var(--radius-card);
  border: 1px solid var(--border-subtle);
  background-color: var(--bg-surface);
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.kpi-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.kpi-label {
  font-size: 12px;
  font-weight: 500;
  color: var(--text-muted);
}
.kpi-sub {
  font-size: 11px;
  color: var(--text-faint);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 140px;
}
.kpi-value {
  font-size: 28px;
  font-weight: 600;
  line-height: 1.1;
  letter-spacing: -0.02em;
  color: var(--text-primary);
}
.kpi-unit {
  font-size: 14px;
  font-weight: 500;
  color: var(--text-muted);
  margin-left: 2px;
}
.kpi-bar-track {
  width: 100%;
  height: 4px;
  border-radius: 999px;
  background-color: var(--bg-muted);
  overflow: hidden;
}
.kpi-bar-fill {
  height: 100%;
  border-radius: 999px;
  transition: width 0.3s ease;
}
.kpi-bar-fill.is-accent { background-color: var(--accent); }
.kpi-bar-fill.is-ok { background-color: var(--status-success-dot); }
.kpi-bar-fill.is-warn { background-color: var(--status-warning-dot); }
.kpi-bar-fill.is-danger { background-color: var(--status-danger-dot); }
.kpi-foot {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 11.5px;
  color: var(--text-muted);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.panel-card {
  margin-top: 16px;
  border-radius: var(--radius-card);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
}
.panel-header { display: flex; align-items: flex-start; justify-content: space-between; margin-bottom: 10px; }
.panel-header h3 { margin: 0; font-size: 14.5px; font-weight: 600; color: var(--text-primary); }
.panel-desc { color: var(--text-muted); font-size: 12px; margin: 2px 0 0; }
.panel-actions { display: flex; align-items: center; gap: 8px; }
.chart-box { width: 100%; height: 260px; }
.chart-row { margin-top: 12px; }
.pop-sec-title {
  font-size: 11.5px;
  font-weight: 600;
  color: var(--text-muted);
  margin-bottom: 6px;
}
.w-52 { width: 220px; }
.w-40 { width: 140px; }

@media (max-width: 1100px) {
  .bento-kpi-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
@media (max-width: 640px) {
  .bento-kpi-grid { grid-template-columns: 1fr; }
}
</style>
