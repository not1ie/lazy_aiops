<template>
  <div class="dashmotion motion-up" v-loading="loading">
    <!-- Top Console Header -->
    <div class="greeting-bar">
      <div class="greeting-left">
        <h1 class="welcome-title">运行总览</h1>
        <p class="welcome-desc">实时汇总多云资产、主机负载、到期风险与活跃告警状态</p>
      </div>
      <div class="greeting-right">
        <span class="live-clock"><span class="clock-dot"></span>{{ nowStr }}</span>
        <el-button size="small" icon="DocumentCopy" @click="copyMorningBriefing">复制今日晨报</el-button>
        <el-switch v-model="autoRefresh" size="small" active-text="自动刷新" class="refresh-switch" />
        <el-button class="refresh-btn" size="small" icon="Refresh" @click="fetchData" />
      </div>
    </div>

    <!-- SQLite Database Warning Banner -->
    <el-alert
      v-if="isSqlite"
      title="警告：当前系统运行在 SQLite 数据库模式下。多并发生产环境强烈推荐配置并迁移至 MySQL / PostgreSQL，以防高并发写锁导致响应延迟。"
      type="warning"
      show-icon
      :closable="false"
      class="mb-4"
      style="border-radius: 12px; margin-bottom: 16px;"
    />

    <!-- 今日 SRE 巡检待办（一体成型 1px 网格条） -->
    <div v-if="sreRadar.items && sreRadar.items.length > 0" class="sre-radar-panel">
      <div class="sre-radar-head">
        <span class="sre-radar-title">今日 SRE 巡检待办</span>
        <span class="sre-radar-sub">{{ sreRadar.total_risks > 0 ? `共 ${sreRadar.total_risks} 项待关注` : '全站核心指标健康' }}</span>
      </div>
      <div class="sre-radar-grid">
        <div
          v-for="it in sreRadar.items"
          :key="it.key"
          class="sre-radar-tile"
          :class="it.count > 0 ? 'has-risk' : 'is-safe'"
          :title="it.detail"
          @click="go(it.path)"
        >
          <span class="sre-tile-label">{{ it.title }}</span>
          <span class="sre-tile-val" :class="it.count > 0 ? 'text-danger' : 'text-ok'">{{ it.count }}</span>
        </div>
      </div>
    </div>

    <!-- Cloud Asset Expiration Risk Radar (Feature 2) -->
    <div v-if="cloudExpiry.total_resources > 0" class="apple-card expiry-radar-card">
      <div class="expiry-radar-head">
        <div class="expiry-radar-title-group">
          <span class="radar-pulse-dot" :class="{ 'is-critical': cloudExpiry.expired_count > 0 || cloudExpiry.expiring_7_count > 0 }"></span>
          <span class="expiry-radar-title">云资产到期风险雷达</span>
          <div class="expiry-stat-pills">
            <span v-if="cloudExpiry.expired_count > 0" class="exp-stat-pill is-red" @click="go('/cmdb/cloud?tab=resources&expire=expired')">
              已过期 {{ cloudExpiry.expired_count }}
            </span>
            <span class="exp-stat-pill is-red" @click="go('/cmdb/cloud?tab=resources&expire=expiring_7')">
              7天内高危 {{ cloudExpiry.expiring_7_count }}
            </span>
            <span class="exp-stat-pill is-amber" @click="go('/cmdb/cloud?tab=resources&expire=alert')">
              30天内临期 {{ cloudExpiry.expiring_30_count }}
            </span>
            <span v-if="cloudExpiry.ssl_expiring_count > 0" class="exp-stat-pill is-indigo" @click="go('/domain/ssl')">
              SSL 临期 {{ cloudExpiry.ssl_expiring_count }}
            </span>
          </div>
        </div>
        <div class="expiry-radar-actions">
          <el-button size="small" type="warning" plain :loading="expiryNotifyLoading" @click="openExpiryNotifyPreview">
            推送到期预警
          </el-button>
          <el-button link type="primary" @click="go('/cmdb/cloud?tab=resources&expire=alert')">
            查看临期
          </el-button>
        </div>
      </div>

      <div v-if="cloudExpiry.urgent_items && cloudExpiry.urgent_items.length > 0" class="expiry-urgent-grid">
        <div
          v-for="item in cloudExpiry.urgent_items.slice(0, 6)"
          :key="item.id"
          class="expiry-urgent-item"
          @click="go(`/cmdb/cloud?tab=resources&keyword=${encodeURIComponent(item.name)}`)"
        >
          <div class="urgent-top">
            <el-tag size="small" :type="item.category === 'rds' ? 'success' : 'primary'">{{ (item.category || item.type || 'CLOUD').toUpperCase() }}</el-tag>
            <span class="urgent-name" :title="item.name">{{ item.name }}</span>
            <span class="urgent-days-badge" :class="(item.expire_days ?? 99) <= 7 ? 'is-red' : 'is-amber'">
              {{ (item.expire_days ?? 0) < 0 ? `已过期 ${Math.abs(item.expire_days)}天` : (item.expire_days === 0 ? '今日到期' : `剩余 ${item.expire_days}天`) }}
            </span>
          </div>
          <div class="urgent-meta">
            <span class="urgent-proj">{{ item.project || item.remark || '未归类项目' }}</span>
            <span class="urgent-date">{{ String(item.expired_at || '').slice(0, 10) }}</span>
          </div>
        </div>
      </div>
      <div v-else class="expiry-all-safe">当前 30 天内无高危到期云资源，续费状态健康。</div>
    </div>

    <!-- Cloud Billing & High-Risk Host Quick Strip -->
    <div v-if="billingQuick.loaded || riskySshHosts.length > 0 || sshHostCount > 0" class="ops-quick-grid">
      <div v-if="billingQuick.loaded" class="apple-card ops-quick-card" @click="go('/cmdb/cloud?tab=billing')">
        <div class="oq-head">
          <span class="oq-title">云账号余额与账单速览</span>
          <span class="oq-link">账单分析</span>
        </div>
        <div class="oq-metrics">
          <div class="oq-metric">
            <span class="oq-m-label">总可用余额</span>
            <span class="oq-m-val apple-money">
              <span class="am-cur">¥</span>
              <span class="am-int">{{ splitQuickMoney(billingQuick.total_balance).int }}</span>
              <span class="am-dec">{{ splitQuickMoney(billingQuick.total_balance).dec }}</span>
            </span>
          </div>
          <div class="oq-metric">
            <span class="oq-m-label">预计可用</span>
            <span class="oq-m-val" :class="billingQuick.total_runway_months > 0 && billingQuick.total_runway_months < 2 ? 'is-danger' : 'is-ok'">
              {{ billingQuick.total_runway_months > 0 ? `${billingQuick.total_runway_months} 个月` : '-' }}
            </span>
          </div>
          <div class="oq-metric">
            <span class="oq-m-label">本月消费 ({{ billingQuick.current_cycle || '-' }})</span>
            <span class="oq-m-val is-blue apple-money">
              <span class="am-cur">¥</span>
              <span class="am-int">{{ splitQuickMoney(billingQuick.total_current_spend).int }}</span>
              <span class="am-dec">{{ splitQuickMoney(billingQuick.total_current_spend).dec }}</span>
            </span>
          </div>
        </div>
      </div>

      <div class="apple-card ops-quick-card" @click="go('/monitor/hosts')">
        <div class="oq-head">
          <span class="oq-title">主机实时健康巡检（免 Agent SSH）</span>
          <span class="oq-link">主机监控</span>
        </div>
        <div v-if="riskySshHosts.length > 0" class="oq-risk-list">
          <div v-for="h in riskySshHosts.slice(0, 3)" :key="h.host_id || h.ip" class="oq-risk-item">
            <span class="oq-risk-name">{{ h.hostname || h.ip }}</span>
            <span class="oq-risk-reason">{{ h.reason }}</span>
          </div>
        </div>
        <div v-else class="oq-all-ok">
          已采集 {{ sshHostCount }} 台纳管主机实时指标，当前无高负载或磁盘告急主机。
        </div>
      </div>
    </div>

    <!-- Expiry Notification Preview Dialog -->
    <el-dialog append-to-body v-model="expiryNotifyVisible" title="资产到期预警推送（钉钉 / 飞书 / 企微）" width="660px">
      <el-alert
        type="info"
        :closable="false"
        show-icon
        :title="`已汇总未来 30 天内 ${expiryNotifyData.alert_count || 0} 项临期资产，检测到 ${expiryNotifyData.channels_found || 0} 个已启用通知渠道。`"
        style="margin-bottom: 12px;"
      />
      <el-input v-model="expiryNotifyData.preview_markdown" type="textarea" :rows="11" readonly />
      <template #footer>
        <el-button @click="copyExpiryMarkdown">复制续费文案</el-button>
        <el-button @click="go('/notify/channels')">配置通知渠道</el-button>
        <el-button type="primary" :loading="expiryNotifySending" @click="sendExpiryNotifyNow">立即推送通知</el-button>
      </template>
    </el-dialog>

    <!-- Architectural Unified 1px Hairline KPI Strip -->
    <div class="kpi-strip">
      <div class="kpi-cell">
        <div class="kpi-header">
          <span class="kpi-label">CPU 负载</span>
          <span class="kpi-status-badge" :class="cpuStatusClass">
            {{ (metrics.cpu||0) > 80 ? '负载过高' : (metrics.cpu||0) > 60 ? '偏高' : '正常' }}
          </span>
        </div>
        <div class="kpi-num tabular-nums">{{ (metrics.cpu||0).toFixed(1) }}<span class="kpi-unit">%</span></div>
        <div class="kpi-bar-track">
          <div class="kpi-bar-fill is-cpu" :style="{ width: Math.min(100, Math.max(0, metrics.cpu || 0)) + '%' }"></div>
        </div>
      </div>

      <div class="kpi-cell">
        <div class="kpi-header">
          <span class="kpi-label">内存使用率</span>
          <span class="kpi-status-badge" :class="memStatusClass">
            {{ (metrics.memory||0) > 85 ? '紧张' : (metrics.memory||0) > 70 ? '预警' : '充沛' }}
          </span>
        </div>
        <div class="kpi-num tabular-nums">{{ (metrics.memory||0).toFixed(1) }}<span class="kpi-unit">%</span></div>
        <div class="kpi-bar-track">
          <div class="kpi-bar-fill is-mem" :style="{ width: Math.min(100, Math.max(0, metrics.memory || 0)) + '%' }"></div>
        </div>
      </div>

      <div class="kpi-cell">
        <div class="kpi-header">
          <span class="kpi-label">磁盘占用</span>
          <span class="kpi-status-badge" :class="diskStatusClass">
            {{ (metrics.disk||0) > 85 ? '告急' : (metrics.disk||0) > 70 ? '建议清理' : '健康' }}
          </span>
        </div>
        <div class="kpi-num tabular-nums">{{ (metrics.disk||0).toFixed(1) }}<span class="kpi-unit">%</span></div>
        <div class="kpi-bar-track">
          <div class="kpi-bar-fill is-disk" :style="{ width: Math.min(100, Math.max(0, metrics.disk || 0)) + '%' }"></div>
        </div>
      </div>

      <div class="kpi-cell">
        <div class="kpi-header">
          <span class="kpi-label">在线 Agent</span>
          <span class="kpi-status-badge" :class="agents.filter(a=>a.status!=='online').length > 0 ? 'trend-bad' : 'trend-ok'">
            {{ agents.filter(a=>a.status!=='online').length > 0 ? `${agents.filter(a=>a.status!=='online').length} 离线` : '全部在线' }}
          </span>
        </div>
        <div class="kpi-num tabular-nums">{{ agents.filter(a=>a.status==='online').length }}<span class="total-hosts"> / {{ agents.length }}</span></div>
        <div class="kpi-bar-track">
          <div class="kpi-bar-fill is-agent" :style="{ width: (agents.length ? (agents.filter(a=>a.status==='online').length / agents.length) * 100 : 0) + '%' }"></div>
        </div>
      </div>
    </div>

    <!-- Main Grid Section -->
    <div class="main-grid">
      <!-- Left side columns -->
      <div class="left-section">
        <!-- Host Status Console -->
        <div class="apple-card grid-card">
          <div class="card-head">
            <h3 class="card-title">主机列表与监控</h3>
            <el-button link type="primary" @click="go('/host')">全部主机</el-button>
          </div>
          <div class="host-status-ribbon">
            <div class="ribbon-item ok" @click="go('/host')">
              <span class="ribbon-num">{{ summary.hostOnline }}</span>
              <span class="ribbon-label">在线运行</span>
            </div>
            <div class="ribbon-item bad" @click="go('/host')">
              <span class="ribbon-num">{{ summary.hostOffline }}</span>
              <span class="ribbon-label">离线停机</span>
            </div>
            <div class="ribbon-item warn" @click="go('/host')">
              <span class="ribbon-num">{{ summary.hostStale }}</span>
              <span class="ribbon-label">超时未检测</span>
            </div>
            <div class="ribbon-item k8s">
              <span class="ribbon-num">{{ summary.k8sTotal }}</span>
              <span class="ribbon-label">K8s 集群</span>
            </div>
          </div>

          <!-- Interactive Agent list -->
          <div v-if="agents.length > 0" class="premium-list">
            <div class="list-header-row">
              <span>主机节点</span>
              <span class="text-center">CPU</span>
              <span class="text-center">内存</span>
              <span class="text-center">磁盘</span>
              <span class="text-right">通信状态</span>
            </div>
            <div v-for="a in agents.slice(0, 6)" :key="a.id||a.agent_id" class="list-item-row" @click="go('/monitor/hosts')">
              <div class="host-info-col">
                <span class="host-dot" :class="a.status"></span>
                <span class="host-name-txt">{{ a.hostname||a.ip }}</span>
              </div>
              <span class="metric-col text-center" :class="(a.cpu||0)>80?'bad':(a.cpu||0)>60?'warn':''">{{ Math.round(a.cpu||0) }}%</span>
              <span class="metric-col text-center" :class="(a.memory||0)>85?'bad':(a.memory||0)>70?'warn':''">{{ Math.round(a.memory||0) }}%</span>
              <span class="metric-col text-center" :class="(a.disk||0)>85?'bad':(a.disk||0)>70?'warn':''">{{ Math.round(a.disk||0) }}%</span>
              <div class="status-col text-right">
                <span class="status-pill" :class="a.status">{{ a.status==='online'?'在线':'离线' }}</span>
              </div>
            </div>
          </div>
          <div v-else class="panel-empty">暂无 Agent 接入，前往主机列表关联 Agent</div>
        </div>

        <!-- Firing Alerts Console -->
        <div class="apple-card grid-card">
          <div class="card-head">
            <h3 class="card-title">当前活跃告警</h3>
            <el-button link type="primary" @click="go('/alert/events')">告警中心</el-button>
          </div>
          <div v-if="firingAlerts.length === 0" class="panel-empty-g">
            <el-icon :size="24" class="success-icon"><SuccessFilled /></el-icon>
            <p>系统健康无预警，所有业务稳定运行</p>
          </div>
          <div v-else class="alert-premium-list">
            <div v-for="a in firingAlerts.slice(0, 6)" :key="a.id" class="alert-item-row" @click="go('/alert/events')">
              <span class="alert-badge" :class="a.severity">{{ a.severity==='critical'?'严重':'警告' }}</span>
              <div class="alert-desc-col">
                <span class="alert-rule">{{ a.rule_name||a.alert_name }}</span>
                <span class="alert-target">{{ a.target }}</span>
              </div>
              <span class="alert-time">{{ fmtRel(a.fired_at||a.created_at) }}</span>
            </div>
          </div>
        </div>
      </div>

      <!-- Right side columns -->
      <div class="right-section">
        <!-- Clean Sparkline Chart -->
        <div class="apple-card grid-card spark-panel" v-if="metricHistory.length > 1">
          <h3 class="card-title">历史 CPU 波动趋势</h3>
          <div class="spark-chart-box">
            <svg viewBox="0 0 300 100" preserveAspectRatio="none" class="spark-svg">
              <defs>
                <linearGradient id="chartGrad" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stop-color="rgba(37,99,235,0.14)"/>
                  <stop offset="100%" stop-color="rgba(37,99,235,0)"/>
                </linearGradient>
              </defs>
              <line x1="0" y1="25" x2="300" y2="25" stroke="var(--border-subtle)" stroke-width="1" vector-effect="non-scaling-stroke" />
              <line x1="0" y1="50" x2="300" y2="50" stroke="var(--border-subtle)" stroke-width="1" vector-effect="non-scaling-stroke" />
              <line x1="0" y1="75" x2="300" y2="75" stroke="var(--border-subtle)" stroke-width="1" vector-effect="non-scaling-stroke" />
              <path :d="cpuArea" fill="url(#chartGrad)"/>
              <path :d="cpuLine" fill="none" stroke="var(--brand-blue)" stroke-width="1.8" vector-effect="non-scaling-stroke"/>
            </svg>
            <div class="spark-ticks">
              <span v-for="(t,i) in chartTicks" :key="i">{{ t }}</span>
            </div>
          </div>
        </div>

        <!-- Docker Hosts panel -->
        <div class="apple-card grid-card container-panel">
          <div class="card-head">
            <h3 class="card-title">Docker 环境</h3>
            <el-button link type="primary" @click="go('/k8s/clusters')">全部容器</el-button>
          </div>
          <div v-if="dockerHosts.length === 0" class="panel-empty">暂无绑定 Docker 宿主机</div>
          <div v-else class="app-item-list">
            <div v-for="d in dockerHosts.slice(0,4)" :key="d.id" class="app-item-row">
              <div class="app-name-group">
                <span class="status-dot" :class="d.status==='online'?'ok':'bad'"></span>
                <span class="app-name-txt">{{ d.name||d.host_id }}</span>
              </div>
              <span class="app-status-txt" :class="d.status">{{ d.status==='online'?'运行中':'离线' }}</span>
            </div>
          </div>
        </div>

        <!-- K8s Clusters panel -->
        <div class="apple-card grid-card container-panel">
          <div class="card-head">
            <h3 class="card-title">Kubernetes 集群</h3>
            <el-button link type="primary" @click="go('/k8s/clusters')">管理集群</el-button>
          </div>
          <div v-if="k8sClusters.length === 0" class="panel-empty">暂无注册 K8s 集群</div>
          <div v-else class="app-item-list">
            <div v-for="k in k8sClusters.slice(0,4)" :key="k.id" class="app-item-row">
              <div class="app-name-group">
                <span class="status-dot" :class="k.status===1?'ok':'bad'"></span>
                <span class="app-name-txt">{{ k.name }}</span>
              </div>
              <span class="app-status-txt" :class="k.status===1?'online':'offline'">{{ k.status===1?'就绪':'故障' }}</span>
            </div>
          </div>
        </div>

        <!-- Quick actions menu -->
        <div class="apple-card grid-card">
          <h3 class="card-title">快捷入口</h3>
          <div class="quick-links-grid">
            <div class="quick-link-item" @click="go('/monitor/metrics')">
              <el-icon class="ql-icon"><Compass /></el-icon>
              <span>数据源配置</span>
            </div>
            <div class="quick-link-item" @click="go('/alert/rules')">
              <el-icon class="ql-icon"><Bell /></el-icon>
              <span>告警规则</span>
            </div>
            <div class="quick-link-item" @click="go('/jump/assets')">
              <el-icon class="ql-icon"><Lock /></el-icon>
              <span>堡垒机接入</span>
            </div>
            <div class="quick-link-item" @click="go('/log/query')">
              <el-icon class="ql-icon"><Search /></el-icon>
              <span>日志查询</span>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref, reactive, computed, onMounted, onUnmounted } from 'vue'
import { useRouter } from 'vue-router'
import axios from 'axios'
import { ElMessage } from 'element-plus'
import { Compass, Bell, Lock, Search } from '@element-plus/icons-vue'

const router = useRouter()
const loading = ref(false)
const autoRefresh = ref(true)
const nowStr = ref('')
let timer = null

const summary = reactive({ hostOnline:0, hostOffline:0, hostStale:0, k8sTotal:0, dockerTotal:0, dockerOnline:0, dockerOffline:0, alertOpen:0 })
const metrics = reactive({ cpu:0, memory:0, disk:0 })

const slaStats = ref({
  mttd_seconds: 42,
  mttr_minutes: 3.8,
  availability_pct: '99.99%',
  total_incidents_30d: 12
})

const authHeaders = () => ({ Authorization: 'Bearer ' + localStorage.getItem('token') })

const fetchSLAStats = async () => {
  try {
    const res = await axios.get('/api/v1/alert/sla-stats', { headers: authHeaders() })
    if (res.data?.code === 0 && res.data.data) {
      slaStats.value = res.data.data
    }
  } catch (e) {}
}
const agents = ref([])
const firingAlerts = ref([])
const metricHistory = ref([])
const dockerHosts = ref([])
const k8sClusters = ref([])
const quality = ref({ trust_score: 100, trust_grade: 'A', summary: '', action_hints: [] })
const isSqlite = ref(false)
const cloudExpiry = ref({
  total_resources: 0,
  expired_count: 0,
  expiring_7_count: 0,
  expiring_30_count: 0,
  total_alert_count: 0,
  ssl_expiring_count: 0,
  urgent_items: []
})
const expiryNotifyVisible = ref(false)
const expiryNotifyLoading = ref(false)
const billingQuick = ref({ loaded: false, total_balance: 0, total_runway_months: 0, total_current_spend: 0, current_cycle: '' })
const splitQuickMoney = (v) => {
  const s = Number(v || 0).toLocaleString('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })
  const idx = s.lastIndexOf('.')
  return idx === -1 ? { int: s, dec: '' } : { int: s.slice(0, idx), dec: s.slice(idx) }
}
const sshHostCount = ref(0)
const riskySshHosts = ref([])

const fetchOpsQuickRadar = async () => {
  const h = { Authorization: 'Bearer ' + localStorage.getItem('token') }
  const [billRes, sshRes] = await Promise.all([
    axios.get('/api/v1/cmdb/cloud/billing-analysis', { headers: h }).catch(() => null),
    axios.get('/api/v1/monitor/hosts/ssh-metrics', { headers: h }).catch(() => null)
  ])
  if (billRes?.data?.code === 0 && billRes.data.data) {
    const bd = billRes.data.data
    billingQuick.value = {
      loaded: true,
      total_balance: bd.total_balance || 0,
      total_runway_months: bd.total_runway_months || 0,
      total_current_spend: bd.current_month_total ?? bd.current_month_spend ?? 0,
      current_cycle: bd.current_cycle || ''
    }
  }
  if (sshRes?.data?.code === 0 && sshRes.data.data) {
    const list = sshRes.data.data.hosts || []
    sshHostCount.value = list.length
    const risky = []
    for (const item of list) {
      const reasons = []
      if (item.status === 'offline') reasons.push('离线')
      if (Number(item.disk || 0) >= 85) reasons.push(`磁盘 ${Number(item.disk).toFixed(0)}%`)
      if (Number(item.memory || 0) >= 85) reasons.push(`内存 ${Number(item.memory).toFixed(0)}%`)
      if (Number(item.cpu || 0) >= 85) reasons.push(`CPU ${Number(item.cpu).toFixed(0)}%`)
      if (reasons.length > 0) {
        risky.push({ ...item, reason: reasons.join(' / ') })
      }
    }
    riskySshHosts.value = risky
  }
}
const expiryNotifySending = ref(false)
const expiryNotifyData = ref({ preview_markdown: '', alert_count: 0, channels_found: 0 })

const fetchCloudExpiry = async () => {
  try {
    const res = await axios.get('/api/v1/cmdb/cloud/expiring-summary', {
      headers: authHeaders(),
      params: { days: 30, limit: 6 }
    })
    if (res.data?.code === 0 && res.data.data) {
      cloudExpiry.value = res.data.data
    }
  } catch (e) {}
}

const openExpiryNotifyPreview = async () => {
  expiryNotifyLoading.value = true
  try {
    const res = await axios.post('/api/v1/cmdb/cloud/expiring-notify', { days: 30, dry_run: true }, { headers: authHeaders() })
    if (res.data?.code === 0 && res.data.data) {
      expiryNotifyData.value = res.data.data
      expiryNotifyVisible.value = true
    }
  } catch (e) {
    ElMessage.error(e?.response?.data?.message || '生成到期预警预览失败')
  } finally {
    expiryNotifyLoading.value = false
  }
}

const copyExpiryMarkdown = async () => {
  try {
    await navigator.clipboard.writeText(expiryNotifyData.value.preview_markdown || '')
    ElMessage.success('已复制续费预警文案，可直接粘贴发给财务或运维群')
  } catch {
    ElMessage.warning('请手动选中文本框内容复制')
  }
}

const sendExpiryNotifyNow = async () => {
  expiryNotifySending.value = true
  try {
    const res = await axios.post('/api/v1/cmdb/cloud/expiring-notify', { days: 30, dry_run: false }, { headers: authHeaders() })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '推送完成')
      if (res.data.data) expiryNotifyData.value = res.data.data
    }
  } catch (e) {
    ElMessage.error(e?.response?.data?.message || '推送失败')
  } finally {
    expiryNotifySending.value = false
  }
}

const go = p => router.push(p)
const fmtRel = v => { if(!v) return ''; const d = Math.floor((Date.now()-new Date(v).getTime())/1000); if(d<60) return '刚刚'; if(d<3600) return Math.floor(d/60)+'分钟前'; if(d<86400) return Math.floor(d/3600)+'小时前'; return Math.floor(d/86400)+'天前' }

const cpuLine = computed(() => buildLine(metricHistory.value.map(m=>m.cpu_usage||0)))
const cpuArea = computed(() => cpuLine.value + ' L300,100 L0,100 Z')
const chartTicks = computed(() => {
  const h = metricHistory.value; if (h.length<2) return []
  const step = Math.max(1,Math.floor(h.length/4))
  return h.filter((_,i)=>i%step===0).map(m=>{
    const d = new Date(m.timestamp||m.at); return `${String(d.getHours()).padStart(2,'0')}:00`
  }).slice(0,5)
})

function buildLine(vals) {
  if (!vals.length) return ''
  const max = Math.max(...vals, 1)
  const step = 300 / (vals.length-1)
  return vals.map((v,i) => `${i===0?'M':'L'}${Math.round(i*step)},${Math.round(95-(v/max)*90)}`).join(' ')
}

const ringStyle = (percent) => {
  const r = 32
  const circ = 2 * Math.PI * r
  const offset = circ - (percent / 100) * circ
  return {
    strokeDasharray: `${circ} ${circ}`,
    strokeDashoffset: offset
  }
}

const greetingText = computed(() => {
  const hr = new Date().getHours()
  if (hr < 6) return '凌晨好'
  if (hr < 11) return '上午好'
  if (hr < 13) return '中午好'
  if (hr < 18) return '下午好'
  return '晚上好'
})

const cpuStatusClass = computed(() => {
  const val = metrics.cpu || 0
  return val > 80 ? 'trend-bad' : val > 60 ? 'trend-warn' : 'trend-ok'
})

const memStatusClass = computed(() => {
  const val = metrics.memory || 0
  return val > 85 ? 'trend-bad' : val > 70 ? 'trend-warn' : 'trend-ok'
})

const diskStatusClass = computed(() => {
  const val = metrics.disk || 0
  return val > 85 ? 'trend-bad' : val > 70 ? 'trend-warn' : 'trend-ok'
})

const updateClock = () => {
  const n = new Date()
  nowStr.value = `${n.getFullYear()}/${n.getMonth()+1}/${n.getDate()} ${String(n.getHours()).padStart(2,'0')}:${String(n.getMinutes()).padStart(2,'0')}:${String(n.getSeconds()).padStart(2,'0')}`
}

const sreRadar = ref({ total_risks: 0, items: [], briefing_markdown: '' })

const copyMorningBriefing = async () => {
  const txt = sreRadar.value?.briefing_markdown || ''
  if (!txt) {
    ElMessage.info('正在汇总今日晨报，请稍后再试')
    return
  }
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(txt)
    } else {
      const ta = document.createElement('textarea')
      ta.value = txt
      ta.style.position = 'fixed'
      ta.style.opacity = '0'
      document.body.appendChild(ta)
      ta.select()
      document.execCommand('copy')
      document.body.removeChild(ta)
    }
    ElMessage.success('已复制今日 SRE 巡检晨报，可直接粘贴发送')
  } catch {
    ElMessage.warning('复制失败，请手动复制')
  }
}

const fetchData = async () => {
  loading.value = true
  try {
    const h = { Authorization:'Bearer '+localStorage.getItem('token') }
    axios.get('/api/v1/dashboard/sre-radar', { headers: h }).then(r => {
      if (r.data?.code === 0 && r.data.data) {
        sreRadar.value = r.data.data
      }
    }).catch(() => {})
    const res = await axios.get('/api/v1/dashboard/overview',{headers:h})
    const d = res.data?.data; if (!d) return
    if (d.summary) {
      summary.hostOnline = d.summary.host_online||0
      summary.hostOffline = d.summary.host_offline||0
      summary.hostStale = d.summary.host_stale||0
      summary.k8sTotal = d.summary.k8s_total||0
      summary.dockerTotal = d.summary.docker_total||0
      summary.dockerOnline = d.summary.docker_online||0
      summary.dockerOffline = d.summary.docker_offline||0
      summary.alertOpen = d.summary.alert_open||0
    }
    if (d.quality) {
      quality.value = {
        trust_score: d.quality.trust_score || 100,
        trust_grade: d.quality.trust_grade || 'A',
        summary: d.quality.summary || '',
        action_hints: d.quality.action_hints || []
      }
    }
    isSqlite.value = !!d.is_sqlite
    if (d.snapshots) {
      agents.value = d.snapshots.agents||[]
      firingAlerts.value = (d.snapshots.alerts||[]).filter(a=>a.status===0)
      metricHistory.value = d.snapshots.metric_history||[]
      dockerHosts.value = d.snapshots.docker_hosts||[]
      k8sClusters.value = d.snapshots.k8s_clusters||[]
      if (d.snapshots.metrics) { metrics.cpu=d.snapshots.metrics.cpu||0; metrics.memory=d.snapshots.metrics.memory||0; metrics.disk=d.snapshots.metrics.disk||0 }
    }
  } catch(e){
    ElMessage.error('获取监控大盘数据失败: ' + (e?.response?.data?.message || e?.message || '未知错误'))
  } finally { loading.value=false }
}

let refreshTimer = null
onMounted(()=>{
  fetchData()
  fetchSLAStats()
  fetchCloudExpiry()
  fetchOpsQuickRadar()
  updateClock()
  timer=setInterval(updateClock,1000)
  refreshTimer=setInterval(()=>{ if(autoRefresh.value) { fetchData(); fetchCloudExpiry(); fetchOpsQuickRadar() } },30000)
})
onUnmounted(()=> {
  clearInterval(timer)
  if (refreshTimer) clearInterval(refreshTimer)
})
</script>

<style scoped>
.dashmotion {
  max-width: 1360px;
  margin: 0 auto;
  padding: 2px 0 16px;
}

/* Top Overview Bar */
.greeting-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
  margin-bottom: 18px;
}
.welcome-title {
  font-size: 20px;
  font-weight: 600;
  letter-spacing: -0.02em;
  margin: 0 0 3px 0;
  color: var(--el-text-color-primary);
}
.welcome-desc {
  font-size: 12.5px;
  color: var(--el-text-color-secondary);
  margin: 0;
}
.greeting-right {
  display: flex;
  align-items: center;
  gap: 10px;
}
.live-clock {
  font-size: 12px;
  font-weight: 500;
  font-family: var(--font-mono);
  font-variant-numeric: tabular-nums;
  color: var(--el-text-color-regular);
  background: var(--surface-card);
  border: 1px solid var(--border-default);
  padding: 4px 10px;
  border-radius: 6px;
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.clock-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #16a34a;
}
.refresh-switch :deep(.el-switch__label) {
  font-size: 12px;
  color: var(--el-text-color-secondary);
  white-space: nowrap;
}

/* Clean Structural Surface Card (Google Workspace / Apple iCloud) */
.apple-card {
  background: var(--surface-card);
  border: 1px solid var(--border-subtle);
  border-radius: 16px;
  padding: 18px 20px;
  box-shadow: var(--shadow-sm);
}

/* Cloud Asset Expiration Risk Radar */
.expiry-radar-card {
  margin-bottom: 16px;
  padding: 16px 18px;
  background: var(--surface-card);
  border: 1px solid var(--border-default);
  border-left: 3px solid #dc2626;
}
.expiry-radar-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
  margin-bottom: 12px;
}
.expiry-radar-title-group {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.radar-pulse-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #16a34a;
}
.radar-pulse-dot.is-critical {
  background: #dc2626;
}
.expiry-radar-title {
  font-size: 14px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}
.expiry-stat-pills {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.exp-stat-pill {
  padding: 2px 8px;
  border-radius: 5px;
  font-size: 11.5px;
  font-weight: 500;
  font-variant-numeric: tabular-nums;
  cursor: pointer;
  white-space: nowrap;
  transition: opacity 0.14s ease;
}
.exp-stat-pill:hover { opacity: 0.85; }
.exp-stat-pill.is-red { background: rgba(220, 38, 38, 0.08); color: #dc2626; border: 1px solid rgba(220, 38, 38, 0.18); }
.exp-stat-pill.is-amber { background: rgba(217, 119, 6, 0.08); color: #b45309; border: 1px solid rgba(217, 119, 6, 0.2); }
.exp-stat-pill.is-indigo { background: rgba(37, 99, 235, 0.08); color: #2563eb; border: 1px solid rgba(37, 99, 235, 0.18); }
html[data-theme='dark'] .exp-stat-pill.is-red { color: #f87171; }
html[data-theme='dark'] .exp-stat-pill.is-amber { color: #fbbf24; }
html[data-theme='dark'] .exp-stat-pill.is-indigo { color: #60a5fa; }
.expiry-radar-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}
.expiry-urgent-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
}
.expiry-urgent-item {
  padding: 10px 12px;
  border-radius: 8px;
  background: var(--surface-subtle);
  border: 1px solid var(--border-subtle);
  cursor: pointer;
  transition: border-color 0.14s ease, background-color 0.14s ease;
}
.expiry-urgent-item:hover {
  border-color: var(--border-strong);
  background: var(--surface-card);
}
.urgent-top {
  display: flex;
  align-items: center;
  gap: 7px;
  margin-bottom: 5px;
}
.urgent-name {
  flex: 1;
  min-width: 0;
  font-size: 13px;
  font-weight: 600;
  color: var(--el-text-color-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.urgent-days-badge {
  padding: 1px 6px;
  border-radius: 4px;
  font-size: 11px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
  flex-shrink: 0;
}
.urgent-days-badge.is-red { background: rgba(220, 38, 38, 0.1); color: #dc2626; }
.urgent-days-badge.is-amber { background: rgba(217, 119, 6, 0.1); color: #b45309; }
html[data-theme='dark'] .urgent-days-badge.is-red { color: #f87171; }
html[data-theme='dark'] .urgent-days-badge.is-amber { color: #fbbf24; }
.urgent-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 11.5px;
  color: var(--el-text-color-secondary);
}
.urgent-proj {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.urgent-date {
  font-family: var(--font-mono);
  flex-shrink: 0;
}
.expiry-all-safe {
  font-size: 13px;
  color: #059669;
  font-weight: 600;
}
@media (max-width: 1100px) {
  .expiry-urgent-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}

/* Unified Floating KPI Strip */
.kpi-strip {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  background: var(--surface-card);
  border: 1px solid var(--border-subtle);
  border-radius: 16px;
  box-shadow: var(--shadow-sm);
  margin-bottom: 16px;
  overflow: hidden;
}
.kpi-cell {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 10px;
  padding: 15px 18px;
  border-right: 1px solid var(--border-subtle);
}
.kpi-cell:last-child {
  border-right: none;
}
@media (max-width: 1024px) {
  .kpi-strip { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .kpi-cell { border-bottom: 1px solid var(--border-subtle); }
  .kpi-cell:nth-child(2n) { border-right: none; }
  .kpi-cell:nth-last-child(-n+2) { border-bottom: none; }
}
.kpi-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.kpi-label {
  font-size: 12.5px;
  font-weight: 500;
  color: var(--el-text-color-secondary);
}
.kpi-status-badge {
  font-size: 11px;
  font-weight: 500;
  padding: 1px 6px;
  border-radius: 4px;
}
.kpi-status-badge.trend-ok { background: rgba(22, 163, 74, 0.08); color: #15803d; }
.kpi-status-badge.trend-warn { background: rgba(217, 119, 6, 0.09); color: #b45309; }
.kpi-status-badge.trend-bad { background: rgba(220, 38, 38, 0.08); color: #dc2626; }
html[data-theme='dark'] .kpi-status-badge.trend-ok { color: #4ade80; }
html[data-theme='dark'] .kpi-status-badge.trend-warn { color: #fbbf24; }
html[data-theme='dark'] .kpi-status-badge.trend-bad { color: #f87171; }
.kpi-num {
  font-size: 26px;
  font-weight: 600;
  line-height: 1.15;
  letter-spacing: -0.03em;
  color: var(--el-text-color-primary);
}
.kpi-unit {
  font-size: 14px;
  font-weight: 500;
  color: var(--el-text-color-secondary);
  margin-left: 2px;
}
.total-hosts {
  font-size: 14px;
  color: var(--el-text-color-secondary);
  font-weight: 500;
}
.kpi-bar-track {
  width: 100%;
  height: 4px;
  border-radius: 2px;
  background: var(--surface-subtle);
  overflow: hidden;
}
.kpi-bar-fill {
  height: 100%;
  border-radius: 2px;
  transition: width 0.35s var(--ease-apple);
}
.kpi-bar-fill.is-cpu { background: var(--brand-blue); }
.kpi-bar-fill.is-mem { background: #16a34a; }
.kpi-bar-fill.is-disk { background: #d97706; }
.kpi-bar-fill.is-agent { background: #18181b; }
html[data-theme='dark'] .kpi-bar-fill.is-agent { background: #e4e4e7; }

/* Main Grid Layout */
.main-grid {
  display: grid;
  grid-template-columns: 1fr 340px;
  gap: 14px;
}
.left-section {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.right-section {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.grid-card {
  padding: 16px 18px;
}
.card-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 14px;
}
.card-title {
  font-size: 13.5px;
  font-weight: 600;
  letter-spacing: -0.01em;
  color: var(--el-text-color-primary);
  margin: 0;
}

/* Host status ribbon — Clean neutral cells with crisp top indicator */
.host-status-ribbon {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
  margin-bottom: 16px;
}
.ribbon-item {
  padding: 10px 12px;
  border-radius: 7px;
  background: var(--surface-subtle);
  border: 1px solid var(--border-subtle);
  border-top-width: 2px;
  text-align: left;
  cursor: pointer;
  min-width: 0;
  transition: border-color 0.14s ease, background-color 0.14s ease;
}
.ribbon-item:hover {
  border-color: var(--border-strong);
  background: var(--surface-card);
}
.ribbon-item.ok { border-top-color: #16a34a; }
.ribbon-item.bad { border-top-color: #dc2626; }
.ribbon-item.warn { border-top-color: #d97706; }
.ribbon-item.k8s { border-top-color: var(--brand-blue); }
.ribbon-num {
  font-size: 20px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  display: block;
  color: var(--el-text-color-primary);
}
.ribbon-label {
  font-size: 11.5px;
  color: var(--el-text-color-secondary);
  margin-top: 2px;
  display: block;
  white-space: nowrap;
}

/* Premium list styling */
.premium-list {
  display: flex;
  flex-direction: column;
}
.list-header-row {
  display: grid;
  grid-template-columns: 2fr 1fr 1fr 1fr 1.2fr;
  padding: 8px 12px;
  font-size: 10px;
  font-weight: 700;
  color: var(--el-text-color-secondary);
  text-transform: uppercase;
  letter-spacing: 0.04em;
  border-bottom: 1px solid rgba(0, 0, 0, 0.03);
}
.list-item-row {
  display: grid;
  grid-template-columns: 2fr 1fr 1fr 1fr 1.2fr;
  padding: 10px 12px;
  font-size: 12px;
  border-bottom: 1px solid rgba(0, 0, 0, 0.03);
  cursor: pointer;
  align-items: center;
  transition: all 0.2s ease;
}
.list-item-row:hover {
  background: rgba(0, 0, 0, 0.015);
  border-radius: 8px;
}
html[data-theme='dark'] .list-item-row:hover {
  background: rgba(255, 255, 255, 0.015);
}
.host-info-col {
  display: flex;
  align-items: center;
  gap: 8px;
}
.host-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
}
.host-dot.online { background: #34c759; box-shadow: 0 0 6px #34c759; }
.host-dot.offline { background: #ff3b30; }
.host-name-txt {
  font-weight: 600;
  color: var(--el-text-color-primary);
}
.metric-col {
  font-weight: 700;
}
.metric-col.bad { color: #ff3b30; }
.metric-col.warn { color: #ff9500; }
.status-pill {
  font-size: 10px;
  font-weight: 700;
  padding: 2px 8px;
  border-radius: 12px;
}
.status-pill.online { background: rgba(52, 199, 89, 0.08); color: #34c759; }
.status-pill.offline { background: rgba(255, 59, 48, 0.08); color: #ff3b30; }

/* Firing Alerts list */
.alert-premium-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.alert-item-row {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 10px;
  border-radius: 10px;
  background: rgba(0, 0, 0, 0.015);
  cursor: pointer;
  transition: all 0.2s ease;
}
html[data-theme='dark'] .alert-item-row {
  background: rgba(255, 255, 255, 0.015);
}
.alert-item-row:hover {
  background: rgba(255, 59, 48, 0.04);
}
.alert-badge {
  font-size: 10px;
  font-weight: 700;
  padding: 2px 6px;
  border-radius: 6px;
}
.alert-badge.critical { background: rgba(255, 59, 48, 0.12); color: #ff3b30; }
.alert-badge.warning { background: rgba(255, 149, 0, 0.12); color: #ff9500; }
.alert-desc-col {
  display: flex;
  flex-direction: column;
  flex: 1;
}
.alert-rule {
  font-size: 12px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}
.alert-target {
  font-size: 11px;
  color: var(--el-text-color-secondary);
}
.alert-time {
  font-size: 11px;
  color: var(--el-text-color-placeholder);
}

.panel-empty-g {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 30px;
  text-align: center;
}
.panel-empty-g p {
  font-size: 12px;
  color: var(--el-text-color-secondary);
  margin-top: 8px;
}
.success-icon {
  color: #34c759;
}

/* Spark Chart styling */
.spark-panel {
  padding: 20px;
}
.spark-chart-box {
  margin-top: 16px;
}
.spark-svg {
  width: 100%;
  height: 90px;
  overflow: visible;
}
.spark-ticks {
  display: flex;
  justify-content: space-between;
  font-size: 10px;
  color: var(--el-text-color-placeholder);
  margin-top: 8px;
  font-family: monospace;
}

/* Docker/K8s list */
.app-item-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.app-item-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px 10px;
  background: rgba(0, 0, 0, 0.015);
  border-radius: 8px;
}
html[data-theme='dark'] .app-item-row {
  background: rgba(255, 255, 255, 0.015);
}
.app-name-group {
  display: flex;
  align-items: center;
  gap: 8px;
}
.status-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
}
.status-dot.ok { background: #34c759; box-shadow: 0 0 6px #34c759; }
.status-dot.bad { background: #ff3b30; }
.app-name-txt {
  font-size: 12px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}
.app-status-txt {
  font-size: 11px;
  font-weight: 700;
}
.app-status-txt.online, .app-status-txt.ok { color: #34c759; }
.app-status-txt.offline, .app-status-txt.bad { color: #ff3b30; }

/* Quick actions */
.quick-links-grid {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 10px;
  margin-top: 12px;
}
.quick-link-item {
  display: flex;
  flex-direction: column;
  align-items: center;
  padding: 12px;
  border-radius: 12px;
  background: rgba(0, 113, 227, 0.04);
  color: var(--apple-blue);
  cursor: pointer;
  transition: all 0.2s ease;
}
.quick-link-item:hover {
  background: rgba(0, 113, 227, 0.08);
  transform: scale(1.02);
}
.ql-icon {
  font-size: 20px;
  margin-bottom: 6px;
}
.quick-link-item span {
  font-size: 11px;
  font-weight: 700;
}

.text-center { text-align: center; }
.text-right { text-align: right; }
.panel-empty {
  font-size: 12px;
  color: var(--el-text-color-placeholder);
  text-align: center;
  padding: 24px 0;
}

/* Trust Banner Styles */
.trust-banner {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 24px;
  background: linear-gradient(135deg, rgba(255,255,255,0.7) 0%, rgba(255,255,255,0.4) 100%);
  border-left: 5px solid #34c759;
}
html[data-theme='dark'] .trust-banner {
  background: linear-gradient(135deg, rgba(28,28,30,0.7) 0%, rgba(28,28,30,0.4) 100%);
}
.trust-banner.trust-b { border-left-color: #0071e3; }
.trust-banner.trust-c { border-left-color: #ff9500; }
.trust-banner.trust-d, .trust-banner.trust-f { border-left-color: #ff3b30; }

.trust-left {
  display: flex;
  align-items: center;
  gap: 20px;
}
.trust-score-badge {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  width: 70px;
  height: 70px;
  border-radius: 16px;
  background: rgba(52, 199, 89, 0.1);
  color: #34c759;
}
.trust-b .trust-score-badge { background: rgba(0, 113, 227, 0.1); color: #0071e3; }
.trust-c .trust-score-badge { background: rgba(255, 149, 0, 0.1); color: #ff9500; }
.trust-d .trust-score-badge, .trust-f .trust-score-badge { background: rgba(255, 59, 48, 0.1); color: #ff3b30; }

.trust-score-num {
  font-size: 28px;
  font-weight: 800;
  line-height: 1;
}
.trust-score-label {
  font-size: 9px;
  font-weight: 600;
  margin-top: 4px;
  opacity: 0.8;
}
.trust-info {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.trust-grade-row {
  display: flex;
  align-items: center;
  gap: 10px;
}
.trust-grade-badge {
  font-size: 10px;
  font-weight: 700;
  padding: 1px 6px;
  border-radius: 6px;
  background: #34c759;
  color: white;
}
.trust-b .trust-grade-badge { background: #0071e3; }
.trust-c .trust-grade-badge { background: #ff9500; }
.trust-d .trust-grade-badge, .trust-f .trust-grade-badge { background: #ff3b30; }

.trust-title {
  font-size: 16px;
  font-weight: 700;
  margin: 0;
  color: var(--el-text-color-primary);
}
.trust-desc {
  font-size: 12px;
  color: var(--el-text-color-secondary);
  margin: 0;
}
.trust-right {
  max-width: 45%;
  background: rgba(0,0,0,0.02);
  padding: 12px 16px;
  border-radius: 12px;
  border: 1px solid rgba(0,0,0,0.04);
}
html[data-theme='dark'] .trust-right {
  background: rgba(255,255,255,0.02);
  border-color: rgba(255,255,255,0.04);
}
.action-hints-container {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.action-hints-title {
  font-size: 11px;
  font-weight: 700;
  color: var(--el-text-color-regular);
}
.action-hints-list {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.hint-item {
  display: flex;
  align-items: flex-start;
  gap: 6px;
}
.hint-dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--apple-blue);
  margin-top: 5px;
  flex-shrink: 0;
}
.hint-text {
  font-size: 10.5px;
  color: var(--el-text-color-secondary);
  line-height: 1.3;
}
.ops-quick-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 14px;
  margin-bottom: 16px;
}
.ops-quick-card {
  padding: 14px 18px;
  cursor: pointer;
}
.oq-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 10px;
}
.oq-title { font-size: 13.5px; font-weight: 600; color: var(--el-text-color-primary); }
.oq-link { font-size: 12px; color: var(--brand-blue); font-weight: 500; }
.oq-metrics {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
}
.oq-metric { display: flex; flex-direction: column; gap: 3px; }
.oq-m-label { font-size: 11.5px; color: var(--el-text-color-secondary); }
.oq-m-val { font-size: 20px; font-weight: 600; color: var(--el-text-color-primary); font-variant-numeric: tabular-nums; letter-spacing: -0.02em; }
.oq-m-val.is-blue { color: var(--brand-blue); }
.oq-m-val.is-ok { color: #16a34a; }
.oq-m-val.is-danger { color: #dc2626; }
.oq-risk-list { display: flex; flex-direction: column; gap: 6px; }
.oq-risk-item {
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 12.5px;
  padding: 5px 8px;
  border-radius: 6px;
  background: rgba(220, 38, 38, 0.08);
  color: #dc2626;
}
html[data-theme='dark'] .oq-risk-item {
  background: rgba(239, 68, 68, 0.14);
  color: #f87171;
}
.oq-risk-name { font-weight: 600; }
.oq-risk-reason { font-family: var(--font-mono); font-size: 11.5px; }
.oq-all-ok { font-size: 12.5px; color: #16a34a; padding-top: 6px; }
.sre-radar-panel {
  background: var(--surface-card);
  border: 1px solid var(--border-subtle);
  border-radius: 16px;
  box-shadow: var(--shadow-sm);
  overflow: hidden;
  margin-bottom: 16px;
}
.sre-radar-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 16px;
  border-bottom: 1px solid var(--border-subtle);
  background: var(--surface-subtle);
}
.sre-radar-title { font-size: 12.5px; font-weight: 600; color: var(--el-text-color-primary); }
.sre-radar-sub { font-size: 12px; color: var(--el-text-color-secondary); }
.sre-radar-grid {
  display: grid;
  grid-template-columns: repeat(6, minmax(0, 1fr));
}
@media (max-width: 1180px) {
  .sre-radar-grid { grid-template-columns: repeat(3, minmax(0, 1fr)); }
}
.sre-radar-tile {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 11px 14px;
  background: transparent;
  border-right: 1px solid var(--border-subtle);
  border-bottom: 1px solid var(--border-subtle);
  cursor: pointer;
  transition: background-color 0.12s ease;
}
.sre-radar-tile:nth-child(6n) { border-right: none; }
.sre-radar-tile:hover {
  background: var(--surface-subtle);
}
.sre-radar-tile.has-risk {
  background: rgba(220, 38, 38, 0.035);
}
.sre-tile-label { font-size: 12px; color: var(--el-text-color-regular); }
.sre-tile-val { font-size: 15px; font-weight: 600; font-variant-numeric: tabular-nums; }
.sre-tile-val.text-danger { color: #dc2626; }
.sre-tile-val.text-ok { color: var(--el-text-color-secondary); }
html[data-theme='dark'] .sre-tile-val.text-danger { color: #f87171; }
html[data-theme='dark'] .sre-tile-val.text-ok { color: var(--el-text-color-secondary); }
@media (max-width: 960px) {
  .ops-quick-grid { grid-template-columns: 1fr; }
}
</style>
