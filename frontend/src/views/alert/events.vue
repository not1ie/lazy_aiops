<template>
  <el-card class="page-card">
    <div class="page-header">
      <div>
        <h2>告警事件</h2>
        <p class="page-desc">查看告警列表并进行 AI 根因诊断、故障自愈、工单流转与恢复确认。</p>
      </div>
      <div class="page-actions">
        <el-button icon="Refresh" @click="fetchAlerts">刷新</el-button>
      </div>
    </div>

    <!-- 4-Column Better Stack Bento KPI Grid -->
    <div class="alert-bento-grid">
      <div class="alert-kpi-card">
        <span class="kpi-label">活跃未处理</span>
        <div class="kpi-value font-mono">{{ alertStats.firing }}</div>
        <div v-if="alertStats.total > 0" class="kpi-bar"><div class="kpi-bar-fill is-danger" :style="{ width: `${(alertStats.firing / alertStats.total) * 100}%` }"></div></div>
      </div>
      <div class="alert-kpi-card">
        <span class="kpi-label">Critical 严重</span>
        <div class="kpi-value font-mono">{{ alertStats.critical }}</div>
        <div v-if="alertStats.total > 0" class="kpi-bar"><div class="kpi-bar-fill is-danger" :style="{ width: `${(alertStats.critical / alertStats.total) * 100}%` }"></div></div>
      </div>
      <div class="alert-kpi-card">
        <span class="kpi-label">Warning 警告</span>
        <div class="kpi-value font-mono">{{ alertStats.warning }}</div>
        <div v-if="alertStats.total > 0" class="kpi-bar"><div class="kpi-bar-fill is-warn" :style="{ width: `${(alertStats.warning / alertStats.total) * 100}%` }"></div></div>
      </div>
      <div class="alert-kpi-card">
        <span class="kpi-label">已确认 / 已恢复</span>
        <div class="kpi-value font-mono">{{ alertStats.resolved }}</div>
        <div v-if="alertStats.total > 0" class="kpi-bar"><div class="kpi-bar-fill is-ok" :style="{ width: `${(alertStats.resolved / alertStats.total) * 100}%` }"></div></div>
      </div>
    </div>

    <div class="alert-surface-card">
      <div class="filter-bar">
        <el-select v-model="status" placeholder="状态" class="w-40" clearable @change="fetchAlerts">
          <el-option label="未处理" :value="0" />
          <el-option label="已确认" :value="1" />
          <el-option label="已恢复" :value="2" />
          <el-option label="已抑制" :value="3" />
        </el-select>
        <el-select v-model="severity" placeholder="级别" class="w-40" clearable @change="fetchAlerts">
          <el-option label="critical" value="critical" />
          <el-option label="warning" value="warning" />
          <el-option label="info" value="info" />
        </el-select>
        <el-input v-model="target" placeholder="目标主机 / IP 包含..." class="w-52" clearable @change="fetchAlerts" />
        <el-button type="primary" @click="fetchAlerts">查询</el-button>
      </div>

      <!-- Better Stack Style High-Density Incident Stream -->
      <OpsSkeleton v-if="alertsLoading && alerts.length === 0" variant="list" :rows="5" />
      <div v-else-if="alerts.length === 0" class="incident-empty">
        <OpsEmpty
          icon="shield"
          title="当前无活跃告警事件"
          description="所有纳管节点与服务运行平稳，暂无需要处理的告警。"
        >
          <el-button v-if="status !== '' || severity || target" size="small" plain @click="status = ''; severity = ''; target = ''; fetchAlerts()">重置筛选</el-button>
        </OpsEmpty>
      </div>
      <div v-else class="incident-stream">
      <div
        v-for="row in alerts"
        :key="row.id"
        class="incident-item"
        :class="[`sev-${row.severity || 'info'}`, { 'is-expanded': expandedAlertId === row.id }]"
      >
        <div class="incident-main" @click="toggleAlertExpand(row.id)">
          <div class="incident-left">
            <ChevronRightIcon class="incident-chevron" :size="14" :stroke-width="1.75" />
            <div class="incident-title-block">
              <div class="incident-title-row">
                <span class="incident-rule">{{ row.rule_name || '未命名告警规则' }}</span>
                <span class="incident-sev-tag font-mono" :class="`sev-${row.severity || 'info'}`">{{ (row.severity || 'info').toUpperCase() }}</span>
                <StatusBadge
                  :text="alertStatusMeta(row).text"
                  :type="alertStatusMeta(row).type"
                  :source="alertStatusMeta(row).source"
                  :check-at="alertStatusMeta(row).checkAt"
                  :is-stale="alertStatusMeta(row).isStale"
                  :stale-text="alertStatusMeta(row).staleText"
                  :reason="alertStatusMeta(row).reason"
                />
              </div>
              <div class="incident-meta-row font-mono">
                <span class="meta-host">{{ row.target || '-' }}</span>
                <span class="meta-sep">·</span>
                <span>{{ row.metric || '-' }} = <strong>{{ row.value ?? '-' }}</strong></span>
                <span class="meta-sep">·</span>
                <span>{{ row.fired_at || '-' }}</span>
              </div>
            </div>
          </div>

          <div class="incident-actions" @click.stop>
            <el-button size="small" type="primary" plain @click="openAIModal(row)">AI 诊断</el-button>
            <el-button size="small" plain @click="openRemediationModal(row)">止血</el-button>
            <el-dropdown trigger="click">
              <button type="button" class="ops-icon-action" aria-label="更多告警操作">
                <MoreHorizontalIcon :size="15" :stroke-width="1.75" />
              </button>
              <template #dropdown>
                <el-dropdown-menu>
                  <el-dropdown-item @click="ack(row)">认领告警</el-dropdown-item>
                  <el-dropdown-item @click="resolve(row)">标记已恢复</el-dropdown-item>
                  <el-dropdown-item divided @click="silenceAlert(row, 2)">静默 2 小时</el-dropdown-item>
                  <el-dropdown-item @click="silenceAlert(row, 6)">静默 6 小时</el-dropdown-item>
                  <el-dropdown-item @click="silenceAlert(row, 24)">静默 24 小时</el-dropdown-item>
                  <el-dropdown-item divided :disabled="!!row.work_order_id" @click="createWorkOrder(row)">转为工单</el-dropdown-item>
                  <el-dropdown-item v-if="row.work_order_id" @click="openWorkOrder(row)">查看联动工单</el-dropdown-item>
                  <el-dropdown-item @click="openDetail(row)">完整事件页</el-dropdown-item>
                </el-dropdown-menu>
              </template>
            </el-dropdown>
          </div>
        </div>

        <!-- Inline Expandable Details & Related Host -->
        <div v-if="expandedAlertId === row.id" class="incident-detail">
          <div class="detail-grid">
            <div class="detail-kv"><span class="kv-k">告警目标</span><span class="kv-v font-mono">{{ row.target || '-' }}</span></div>
            <div class="detail-kv"><span class="kv-k">指标 / 触发值</span><span class="kv-v font-mono">{{ row.metric || '-' }} ({{ row.value ?? '-' }})</span></div>
            <div class="detail-kv"><span class="kv-k">触发时间</span><span class="kv-v font-mono">{{ row.fired_at || '-' }}</span></div>
            <div class="detail-kv">
              <span class="kv-k">工单 / 自愈联动</span>
              <span class="kv-v font-mono">
                <template v-if="row.work_order_id">工单 {{ shortID(row.work_order_id) }}</template>
                <template v-if="row.workflow_execution_id"> · 执行 {{ shortID(row.workflow_execution_id) }}</template>
                <template v-if="!row.work_order_id && !row.workflow_execution_id">暂无联动记录</template>
              </span>
            </div>
          </div>
          <div v-if="row.message || row.status_reason" class="detail-msg font-mono">
            {{ row.message || row.status_reason }}
          </div>
          <div class="detail-foot-actions">
            <el-button size="small" plain @click="jumpToTargetHost(row)">定位关联主机</el-button>
            <el-button size="small" plain @click="openDetail(row)">查看事件详情</el-button>
          </div>
        </div>
      </div>
    </div>
    </div>

    <!-- AI 根因诊断弹窗 -->
    <el-dialog
      v-model="aiVisible"
      :title="`AIOps 智能根因诊断 - ${currentAlert.rule_name || currentAlert.target}`"
      width="780px"
      append-to-body
    >
      <div class="ai-dialog-content" v-loading="aiLoading">
        <div class="ai-meta-bar">
          <span><strong>告警目标:</strong> {{ currentAlert.target }}</span>
          <span class="ml-4"><strong>告警级别:</strong> <el-tag size="small" :type="severityTag(currentAlert.severity)">{{ currentAlert.severity }}</el-tag></span>
          <span class="ml-4"><strong>触发指标:</strong> {{ currentAlert.metric }} ({{ currentAlert.value }})</span>
        </div>

        <div v-if="aiAnalysis" class="ai-result-box">
          <div class="ai-section" v-html="renderMarkdown(aiAnalysis)"></div>
          <div v-if="aiSuggestion" class="ai-section-sug" v-html="renderMarkdown(aiSuggestion)"></div>
        </div>
      </div>
      <template #footer>
        <el-button @click="aiVisible = false">关闭</el-button>
        <el-button type="primary" icon="Cpu" :loading="aiLoading" @click="runAIAnalysis">重新生成 AI 诊断</el-button>
      </template>
    </el-dialog>

    <!-- 自愈日志与手动触发弹窗 -->
    <el-dialog
      v-model="remediationVisible"
      :title="`故障自愈 - ${currentAlert.rule_name || currentAlert.target}`"
      width="780px"
      append-to-body
    >
      <div class="rem-header">
        <div class="rem-meta">
          <span><strong>目标主机:</strong> {{ currentAlert.target }}</span>
          <span class="ml-4"><strong>告警级别:</strong> <el-tag size="small" :type="severityTag(currentAlert.severity)">{{ currentAlert.severity }}</el-tag></span>
          <span class="ml-4"><strong>当前状态:</strong> {{ currentAlert.status === 2 ? '已恢复' : '触发中' }}</span>
        </div>
        <el-button type="primary" size="small" icon="VideoPlay" :loading="triggeringRem" @click="triggerRemediation">
          立即执行自愈
        </el-button>
      </div>

      <!-- 一键止血快捷预案 -->
      <div style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap; margin-top: 10px; padding: 10px 12px; border-radius: 10px; background: var(--el-fill-color-light);">
        <span style="font-size: 12px; font-weight: 600; color: var(--el-text-color-secondary);">快捷止血预案：</span>
        <el-button size="small" plain @click="jumpToTargetHost(currentAlert)">定位目标主机</el-button>
        <el-button size="small" type="warning" plain :loading="quickCleaning" @click="runAlertHostQuickClean('clean_logs')">清理 7 天前日志</el-button>
        <el-button size="small" type="warning" plain :loading="quickCleaning" @click="runAlertHostQuickClean('clean_docker')">清理 Docker 悬空镜像</el-button>
      </div>

      <el-divider style="margin: 12px 0;" />

      <div class="rem-logs-section" v-loading="remLogsLoading">
        <div v-if="remediationLogs.length === 0" class="rem-empty">
          <el-empty description="暂无该告警的自愈执行记录，可点击上方「立即执行自愈」进行修复" />
        </div>
        <div v-else class="rem-log-list">
          <el-card v-for="log in remediationLogs" :key="log.id" class="rem-log-card" shadow="never">
            <div class="log-card-header">
              <div class="log-status-badge">
                <el-tag :type="log.status === 'success' ? 'success' : (log.status === 'running' ? 'warning' : 'danger')" size="small">
                  {{ log.status === 'success' ? '执行成功' : (log.status === 'running' ? '执行中...' : '执行失败') }}
                </el-tag>
                <span class="log-time">{{ log.started_at }}</span>
                <span v-if="log.duration" class="log-dur">耗时: {{ log.duration }}s</span>
              </div>
            </div>
            <div class="log-action">
              <div class="log-label">执行动作/脚本:</div>
              <pre class="log-code">{{ log.action }}</pre>
            </div>
            <div v-if="log.stdout" class="log-output">
              <div class="log-label">标准输出 (Stdout):</div>
              <pre class="log-code output-stdout">{{ log.stdout }}</pre>
            </div>
            <div v-if="log.stderr || log.error" class="log-output">
              <div class="log-label text-danger">错误输出 (Stderr / Error):</div>
              <pre class="log-code output-stderr">{{ log.stderr || log.error }}</pre>
            </div>
          </el-card>
        </div>
      </div>
      <template #footer>
        <el-button @click="remediationVisible = false">关闭</el-button>
      </template>
    </el-dialog>
  </el-card>
</template>

<script setup>
import { ref, onMounted, computed } from 'vue'
import { useRouter } from 'vue-router'
import axios from 'axios'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Cpu, MagicStick, VideoPlay } from '@element-plus/icons-vue'
import { ChevronRight as ChevronRightIcon, MoreHorizontal as MoreHorizontalIcon } from 'lucide-vue-next'
import { marked } from 'marked'
import DOMPurify from 'dompurify'
import { getErrorMessage, isCancelError } from '@/utils/error'
import StatusBadge from '@/components/common/StatusBadge.vue'
import OpsSkeleton from '@/components/common/OpsSkeleton.vue'
import OpsEmpty from '@/components/common/OpsEmpty.vue'
import { monitorAlertStatusMeta } from '@/utils/status'
import { useAlertsStore } from '@/store/alerts'

const alertsStore = useAlertsStore()
const alerts = ref([])
const alertsLoading = ref(false)
const expandedAlertId = ref(null)
const toggleAlertExpand = (id) => {
  expandedAlertId.value = expandedAlertId.value === id ? null : id
}
const alertStats = computed(() => {
  const list = alerts.value || []
  return {
    total: list.length,
    firing: list.filter((a) => a.status === 0).length,
    critical: list.filter((a) => a.severity === 'critical').length,
    warning: list.filter((a) => a.severity === 'warning').length,
    resolved: list.filter((a) => a.status === 1 || a.status === 2).length
  }
})
const status = computed({
  get: () => alertsStore.status,
  set: (val) => { alertsStore.status = val }
})
const severity = computed({
  get: () => alertsStore.severity,
  set: (val) => { alertsStore.severity = val }
})
const target = computed({
  get: () => alertsStore.target,
  set: (val) => { alertsStore.target = val }
})
const router = useRouter()

// AI 诊断
const aiVisible = ref(false)
const aiLoading = ref(false)
const aiAnalysis = ref('')
const aiSuggestion = ref('')

// 自愈状态
const remediationVisible = ref(false)
const remLogsLoading = ref(false)
const triggeringRem = ref(false)
const currentAlert = ref({})
const remediationLogs = ref([])

const authHeaders = () => ({ Authorization: `Bearer ${localStorage.getItem('token')}` })

const renderMarkdown = (text) => {
  if (!text) return ''
  return DOMPurify.sanitize(marked.parse(text))
}

const fetchAlerts = async () => {
  alertsLoading.value = true
  try {
    const res = await axios.get('/api/v1/alert/alerts', {
      headers: authHeaders(),
      params: {
        status: status.value === '' ? undefined : status.value,
        severity: severity.value || undefined,
        target: target.value || undefined
      }
    })
    alerts.value = res.data.data || []
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '加载告警事件失败'))
  } finally {
    alertsLoading.value = false
  }
}

// 打开 AI 诊断弹窗
const openAIModal = async (row) => {
  currentAlert.value = row
  aiVisible.value = true
  if (row.ai_analysis) {
    aiAnalysis.value = row.ai_analysis
    aiSuggestion.value = row.ai_suggestion
  } else {
    await runAIAnalysis()
  }
}

const runAIAnalysis = async () => {
  if (!currentAlert.value?.id) return
  aiLoading.value = true
  try {
    const res = await axios.post(`/api/v1/alert/alerts/${currentAlert.value.id}/analyze-ai`, {}, {
      headers: authHeaders()
    })
    if (res.data?.code === 0) {
      aiAnalysis.value = res.data.data.ai_analysis
      aiSuggestion.value = res.data.data.ai_suggestion
      ElMessage.success('AIOps 根因诊断完成！')
      await fetchAlerts()
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, 'AI 根因分析失败'))
  } finally {
    aiLoading.value = false
  }
}

const ack = async (row) => {
  try {
    await ElMessageBox.confirm('确认认领该告警？', '提示', { type: 'warning' })
    await axios.post(`/api/v1/alert/alerts/${row.id}/ack`, {}, { headers: authHeaders() })
    ElMessage.success('已认领')
    await fetchAlerts()
  } catch (err) {
    if (!isCancelError(err)) {
      ElMessage.error(getErrorMessage(err, '认领告警失败'))
    }
  }
}

const silenceAlert = async (row, hours) => {
  try {
    const res = await axios.post(`/api/v1/alert/alerts/${row.id}/silence`, { duration_hours: hours }, { headers: authHeaders() })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || `已静默 ${hours} 小时`)
      await fetchAlerts()
    } else {
      ElMessage.error(res.data?.message || '静默失败')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '静默告警失败'))
  }
}

const quickCleaning = ref(false)

const extractTargetIP = (targetStr) => {
  const m = String(targetStr || '').match(/\b(?:\d{1,3}\.){3}\d{1,3}\b/)
  return m ? m[0] : String(targetStr || '').trim()
}

const jumpToTargetHost = (row) => {
  const kw = extractTargetIP(row?.target)
  remediationVisible.value = false
  router.push({ path: '/host', query: kw ? { keyword: kw } : {} })
}

const runAlertHostQuickClean = async (action) => {
  const ip = extractTargetIP(currentAlert.value?.target)
  if (!ip) {
    ElMessage.warning('无法从告警目标解析主机地址')
    return
  }
  quickCleaning.value = true
  try {
    const hostRes = await axios.get('/api/v1/cmdb/hosts', {
      headers: authHeaders(),
      params: { keyword: ip }
    })
    const hostList = Array.isArray(hostRes.data?.data) ? hostRes.data.data : (hostRes.data?.data?.list || [])
    const matched = hostList.find(h => h.ip === ip || h.name === ip) || hostList[0]
    if (!matched?.id) {
      ElMessage.warning(`未在 CMDB 主机资产中匹配到 ${ip}，请先纳管该主机`)
      return
    }
    const cleanRes = await axios.post(`/api/v1/cmdb/hosts/${matched.id}/quick-clean`, { action }, { headers: authHeaders(), timeout: 45000 })
    if (cleanRes.data?.code === 0) {
      ElMessage.success(cleanRes.data.message || '止血清理完成')
    } else {
      ElMessage.error(cleanRes.data?.message || '止血清理失败')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '执行止血预案失败'))
  } finally {
    quickCleaning.value = false
  }
}

const resolve = async (row) => {
  try {
    await ElMessageBox.confirm('标记为已恢复？', '提示', { type: 'warning' })
    await axios.post(`/api/v1/alert/alerts/${row.id}/resolve`, {}, { headers: authHeaders() })
    ElMessage.success('已恢复')
    await fetchAlerts()
  } catch (err) {
    if (!isCancelError(err)) {
      ElMessage.error(getErrorMessage(err, '恢复告警失败'))
    }
  }
}

const openDetail = (row) => {
  router.push({ path: '/alert/events/detail', query: { id: row.id } })
}

// 打开自愈详情弹窗
const openRemediationModal = async (row) => {
  currentAlert.value = row
  remediationVisible.value = true
  await fetchRemediationLogs(row.id)
}

const fetchRemediationLogs = async (alertId) => {
  remLogsLoading.value = true
  try {
    const res = await axios.get('/api/v1/remediation/logs', {
      params: { alert_id: alertId },
      headers: authHeaders()
    })
    remediationLogs.value = res.data.data || []
  } catch (err) {
    ElMessage.error('加载自愈日志失败')
  } finally {
    remLogsLoading.value = false
  }
}

// 立即触发自愈
const triggerRemediation = async () => {
  if (!currentAlert.value?.id) return
  triggeringRem.value = true
  try {
    const res = await axios.post(`/api/v1/remediation/trigger/${currentAlert.value.id}`, {}, {
      headers: authHeaders()
    })
    if (res.data?.code === 0) {
      ElMessage.success('已下发自愈任务，正在远程执行...')
      setTimeout(async () => {
        await fetchRemediationLogs(currentAlert.value.id)
        await fetchAlerts()
      }, 3000)
    } else {
      ElMessage.error(res.data?.message || '触发失败')
    }
  } catch (err) {
    ElMessage.error(err.response?.data?.message || '触发自愈发生异常')
  } finally {
    triggeringRem.value = false
  }
}

const shortID = (value) => {
  const text = String(value || '').trim()
  if (!text) return '-'
  return text.slice(0, 8)
}

const createWorkOrder = async (row) => {
  try {
    await ElMessageBox.confirm('确认将该告警转换为工单吗？工单将进入审批流程。', '告警联动', { type: 'warning' })
    const priority = row.severity === 'critical' ? 1 : (row.severity === 'warning' ? 2 : 3)
    await axios.post(
      `/api/v1/alert/alerts/${row.id}/create-workorder`,
      { type_code: 'incident', priority },
      { headers: authHeaders() }
    )
    ElMessage.success('已生成联动工单')
    await fetchAlerts()
  } catch (err) {
    if (!isCancelError(err)) {
      ElMessage.error(getErrorMessage(err, '告警转工单失败'))
    }
  }
}

const openWorkOrder = (row) => {
  if (!row?.work_order_id) return
  router.push({ path: '/workorder/tickets', query: { workorder_id: row.work_order_id } })
}

const alertStatusMeta = (row) => {
  const meta = monitorAlertStatusMeta(row)
  const reason = [
    row?.status_reason,
    row?.message,
    row?.target ? `目标: ${row.target}` : '',
    row?.metric ? `指标: ${row.metric}` : ''
  ].filter(Boolean).join(' | ')
  return {
    ...meta,
    reason: reason || meta.reason
  }
}

const severityTag = (s) => {
  if (s === 'critical') return 'danger'
  if (s === 'warning') return 'warning'
  return 'info'
}

onMounted(fetchAlerts)
</script>

<style scoped>
.page-card { max-width: 100%; margin: 0; }
.page-header { display: flex; align-items: flex-start; justify-content: space-between; margin-bottom: 16px; }
.page-desc { color: var(--text-muted); margin: 4px 0 0; font-size: 12.5px; }
.page-actions { display: flex; gap: 8px; }
.filter-bar { display: flex; gap: 8px; flex-wrap: wrap; margin-bottom: 16px; }
.w-40 { width: 150px; }
.w-52 { width: 220px; }

/* 4-Column Bento KPI Strip */
.alert-bento-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 16px;
  margin-bottom: 16px;
}
.alert-kpi-card {
  padding: 14px 16px;
  border-radius: var(--radius-card);
  border: 1px solid var(--border-subtle);
  background-color: var(--bg-surface);
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.kpi-label { font-size: 12px; font-weight: 500; color: var(--text-muted); }
.kpi-value { font-size: 26px; font-weight: 600; line-height: 1.1; color: var(--text-primary); }
.kpi-bar { width: 100%; height: 4px; border-radius: 999px; background-color: var(--bg-muted); overflow: hidden; }
.kpi-bar-fill { height: 100%; border-radius: 999px; }
.kpi-bar-fill.is-danger { background-color: var(--status-danger-dot); }
.kpi-bar-fill.is-warn { background-color: var(--status-warning-dot); }
.kpi-bar-fill.is-ok { background-color: var(--status-success-dot); }

.alert-surface-card {
  padding: 16px 18px;
  border-radius: var(--radius-card);
  border: 1px solid var(--border-subtle);
  background-color: var(--bg-surface);
  box-shadow: var(--shadow-xs);
}
/* Better Stack Incident Stream */
.incident-stream {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.incident-item {
  border-radius: 10px;
  border: 1px solid var(--border-subtle);
  border-left-width: 3px;
  background-color: var(--bg-surface);
  overflow: hidden;
  transition: border-color 0.14s ease, background-color 0.14s ease;
}
.incident-item.sev-critical { border-left-color: var(--status-danger-dot); }
.incident-item.sev-warning { border-left-color: var(--status-warning-dot); }
.incident-item.sev-info { border-left-color: var(--accent); }
.incident-main {
  padding: 12px 14px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  cursor: pointer;
}
.incident-main:hover { background-color: var(--bg-hover); }
.incident-left {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  min-width: 0;
  flex: 1;
}
.incident-chevron {
  margin-top: 3px;
  color: var(--text-muted);
  transition: transform 0.16s ease;
  flex-shrink: 0;
}
.incident-item.is-expanded .incident-chevron { transform: rotate(90deg); }
.incident-title-block { display: flex; flex-direction: column; gap: 4px; min-width: 0; }
.incident-title-row { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.incident-rule { font-size: 13.5px; font-weight: 600; color: var(--text-primary); }
.incident-sev-tag {
  font-size: 10.5px;
  font-weight: 600;
  padding: 1px 6px;
  border-radius: 4px;
  border: 1px solid var(--border-subtle);
}
.incident-sev-tag.sev-critical { background: var(--status-danger-bg); border-color: var(--status-danger-border); color: var(--status-danger); }
.incident-sev-tag.sev-warning { background: var(--status-warning-bg); border-color: var(--status-warning-border); color: var(--status-warning); }
.incident-sev-tag.sev-info { background: var(--accent-soft); border-color: var(--accent-border); color: var(--accent); }
.incident-meta-row {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  font-size: 12px;
  color: var(--text-muted);
}
.meta-host { color: var(--text-secondary); font-weight: 500; }
.meta-sep { opacity: 0.5; }
.incident-actions { display: flex; align-items: center; gap: 6px; flex-shrink: 0; }
.ops-icon-action {
  appearance: none;
  width: 28px;
  height: 28px;
  border-radius: 6px;
  border: 1px solid var(--border-subtle);
  background-color: var(--bg-surface);
  color: var(--text-secondary);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 0;
  cursor: pointer;
}
.ops-icon-action:hover { background-color: var(--bg-hover); color: var(--text-primary); }

.incident-detail {
  padding: 12px 16px 14px 38px;
  border-top: 1px solid var(--border-subtle);
  background-color: var(--bg-canvas);
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.detail-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px 16px;
}
.detail-kv { display: flex; align-items: center; gap: 8px; font-size: 12.5px; }
.kv-k { color: var(--text-muted); min-width: 84px; }
.kv-v { color: var(--text-primary); }
.detail-msg {
  padding: 8px 10px;
  border-radius: 6px;
  background-color: var(--bg-muted);
  border: 1px solid var(--border-subtle);
  font-size: 12px;
  color: var(--text-secondary);
  white-space: pre-wrap;
  word-break: break-word;
}
.detail-foot-actions { display: flex; gap: 8px; }
@media (max-width: 1024px) {
  .alert-bento-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .detail-grid { grid-template-columns: 1fr; }
}

.ai-meta-bar {
  background: var(--bg-muted);
  border: 1px solid var(--border-subtle);
  padding: 10px 14px;
  border-radius: 8px;
  margin-bottom: 14px;
  font-size: 13px;
  color: var(--text-secondary);
}
.ai-result-box {
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  border-radius: 8px;
  padding: 14px 18px;
}
.ai-section {
  color: var(--text-primary);
  font-size: 13px;
  line-height: 1.65;
}
.ai-section-sug {
  margin-top: 14px;
  padding-top: 14px;
  border-top: 1px dashed var(--border-default);
  color: var(--accent);
  font-size: 13px;
  line-height: 1.65;
}

.rem-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.rem-meta {
  font-size: 13px;
  color: var(--text-primary);
}
.ml-4 { margin-left: 16px; }
.rem-log-card {
  margin-bottom: 12px;
  background-color: var(--bg-canvas);
  border: 1px solid var(--border-subtle);
}
.log-card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 8px;
}
.log-status-badge {
  display: flex;
  align-items: center;
  gap: 10px;
}
.log-time {
  font-size: 12px;
  color: var(--text-muted);
  font-family: var(--font-mono);
}
.log-dur {
  font-size: 12px;
  color: var(--accent);
  font-family: var(--font-mono);
}
.log-label {
  font-size: 12px;
  font-weight: 600;
  color: var(--text-muted);
  margin: 6px 0 4px;
}
.text-danger { color: var(--status-danger); }
.log-code {
  background: #111113;
  color: #e4e4e7;
  border: 1px solid rgba(255, 255, 255, 0.1);
  padding: 8px 12px;
  border-radius: 6px;
  font-family: var(--font-mono);
  font-size: 12px;
  white-space: pre-wrap;
  word-break: break-all;
  margin: 0;
}
.output-stdout {
  background: #0f172a;
  color: #38bdf8;
}
.output-stderr {
  background: #2a1215;
  color: #fca5a5;
}
</style>
