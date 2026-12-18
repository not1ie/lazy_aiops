<template>
  <el-card class="page-card release-page" shadow="never">
    <!-- 顶部标题与操作栏 -->
    <div class="page-header">
      <div>
        <div class="title-row">
          <h2>应用发布中心</h2>
          <span class="sub-tag">主机直连 / 滚动分批 / 备份回滚</span>
        </div>
        <p class="page-desc">直接选择 CMDB 主机或按分组编排生产发布，内置发布前预检、自动版本备份、失败熔断、健康检查与真实 SSH 回滚。</p>
      </div>
      <div class="page-actions">
        <el-select v-model="envFilter" placeholder="环境筛选" clearable class="w-32">
          <el-option label="全部环境" value="" />
          <el-option label="生产 (prod)" value="prod" />
          <el-option label="预发 (pre)" value="pre" />
          <el-option label="测试 (test)" value="test" />
          <el-option label="开发 (dev)" value="dev" />
        </el-select>
        <el-input v-model="keyword" placeholder="搜索应用名 / 版本 / 主机" prefix-icon="Search" clearable class="w-56" />
        <el-button type="primary" icon="Plus" @click="openCreate">新建发布单</el-button>
        <el-button plain icon="Refresh" @click="fetchData">刷新</el-button>
      </div>
    </div>

    <!-- KPI 指标带 -->
    <div class="stat-strip">
      <div class="stat-tile">
        <div class="tile-head"><span class="tile-label">全部发布单</span><el-icon class="tile-ico"><Document /></el-icon></div>
        <div class="tile-value">{{ releaseStats.total }}</div>
        <div class="tile-sub">主机直连 {{ releaseStats.hostMode }} 项</div>
      </div>
      <div class="stat-tile">
        <div class="tile-head"><span class="tile-label">已发布成功</span><span class="tile-dot is-emerald"></span></div>
        <div class="tile-value">{{ releaseStats.success }}</div>
        <div class="tile-sub">已通过校验或部署完成</div>
      </div>
      <div class="stat-tile">
        <div class="tile-head"><span class="tile-label">发布中 / 待发布</span><span class="tile-dot is-blue"></span></div>
        <div class="tile-value">{{ releaseStats.pendingOrRunning }}</div>
        <div class="tile-sub">支持预检后一键触发</div>
      </div>
      <div class="stat-tile">
        <div class="tile-head"><span class="tile-label">异常 / 已回滚</span><span class="tile-dot is-amber"></span></div>
        <div class="tile-value">{{ releaseStats.failedOrRollback }}</div>
        <div class="tile-sub">支持单机级日志排障</div>
      </div>
    </div>

    <!-- 发布单表格 -->
    <div class="table-frame" v-loading="loading">
      <el-table :data="filteredReleases" class="refined-table" style="width: 100%; min-width: 1040px">
        <el-table-column label="应用 / 版本" min-width="200">
          <template #default="{ row }">
            <div class="rel-name">{{ row.name }}</div>
            <div class="rel-meta">
              <span class="ver-pill">{{ row.version || 'latest' }}</span>
              <span class="env-pill" :class="`env-${row.environment || 'prod'}`">{{ (row.environment || 'prod').toUpperCase() }}</span>
            </div>
          </template>
        </el-table-column>

        <el-table-column label="目标主机 / 流水线" min-width="210">
          <template #default="{ row }">
            <template v-if="isHostMode(row)">
              <div class="target-head">
                <el-icon class="target-ico"><Monitor /></el-icon>
                <span>主机直连 ({{ row.host_count || parseHostIds(row.host_ids).length }} 台)</span>
              </div>
              <div class="host-summary" :title="row.host_names || ''">{{ row.host_names || '未选择主机' }}</div>
            </template>
            <template v-else>
              <div class="target-head">
                <el-icon class="target-ico"><Connection /></el-icon>
                <span>{{ row.pipeline_name || '关联流水线' }}</span>
              </div>
            </template>
          </template>
        </el-table-column>

        <el-table-column label="发布策略与护栏" min-width="180">
          <template #default="{ row }">
            <template v-if="isHostMode(row)">
              <div class="guard-line">
                <span class="guard-chip">{{ strategyLabel(row.strategy, row.batch_size) }}</span>
                <span v-if="row.backup_enabled" class="guard-chip is-safe">自动备份</span>
              </div>
              <div class="guard-sub">
                <span>{{ row.stop_on_error ? '失败熔断' : '继续后续批次' }}</span>
                <span v-if="row.health_check_type && row.health_check_type !== 'none'"> · {{ healthLabel(row.health_check_type) }}</span>
              </div>
            </template>
            <span v-else class="muted-text">-</span>
          </template>
        </el-table-column>

        <el-table-column label="状态" width="110" align="center">
          <template #default="{ row }">
            <span class="status-badge" :class="statusBadgeClass(row.status)">
              <span class="status-dot" :class="{ 'is-pulse': row.status === 4 }"></span>
              {{ statusLabel(row.status) }}
            </span>
          </template>
        </el-table-column>

        <el-table-column label="执行摘要 / 发布时间" min-width="190">
          <template #default="{ row }">
            <div class="summary-text" :title="row.summary || row.notes || ''">{{ row.summary || row.notes || '待执行' }}</div>
            <div class="time-sub">{{ formatTime(row.release_at || row.created_at) }} · {{ row.operator || 'admin' }}</div>
          </template>
        </el-table-column>

        <el-table-column label="操作" width="268" fixed="right" align="center" class-name="action-col-cell">
          <template #default="{ row }">
            <div class="row-actions">
              <button
                v-if="isHostMode(row)"
                type="button"
                class="tbl-action is-primary"
                :disabled="row.status === 4"
                @click="triggerDeploy(row)"
              >
                发布
              </button>
              <button type="button" class="tbl-action is-edit" @click="openDetailDrawer(row)">日志</button>
              <button type="button" class="tbl-action is-warn" :disabled="row.status === 4" @click="handleRollback(row)">回滚</button>
              <button type="button" class="tbl-action" @click="openEdit(row)">编辑</button>
              <button type="button" class="tbl-action is-del" @click="handleDelete(row)">删除</button>
            </div>
          </template>
        </el-table-column>

        <template #empty>
          <el-empty description="暂无发布单，点击右上角「新建发布单」直接选择主机编排生产发布" :image-size="68">
            <el-button type="primary" icon="Plus" @click="openCreate">新建发布单</el-button>
          </el-empty>
        </template>
      </el-table>
    </div>
  </el-card>

  <!-- 新建 / 编辑发布单弹窗（支持直接选主机与生产护栏配置） -->
  <el-dialog
    append-to-body
    v-model="dialogVisible"
    :title="isEdit ? '编辑生产发布单' : '新建生产发布单'"
    width="780px"
    top="5vh"
    @closed="handleDialogClosed"
  >
    <el-form :model="form" label-width="108px" class="release-form">
      <el-form-item label="发布模式">
        <div class="mode-segmented">
          <button type="button" class="mode-btn" :class="{ active: form.deploy_mode === 'host' }" @click="form.deploy_mode = 'host'">
            <el-icon><Monitor /></el-icon>
            <span>直接选择主机发布</span>
          </button>
          <button type="button" class="mode-btn" :class="{ active: form.deploy_mode === 'pipeline' }" @click="form.deploy_mode = 'pipeline'">
            <el-icon><Connection /></el-icon>
            <span>关联 CI/CD 流水线</span>
          </button>
        </div>
      </el-form-item>

      <div class="two-col">
        <el-form-item label="发布名称" required>
          <el-input v-model="form.name" placeholder="如：wechatSrv 生产发版" />
        </el-form-item>
        <el-form-item label="发布版本" required>
          <el-input v-model="form.version" placeholder="如：v2.4.1 / main" />
        </el-form-item>
      </div>

      <div class="two-col">
        <el-form-item label="发布环境">
          <el-select v-model="form.environment" style="width: 100%">
            <el-option label="生产 (prod)" value="prod" />
            <el-option label="预发 (pre)" value="pre" />
            <el-option label="测试 (test)" value="test" />
            <el-option label="开发 (dev)" value="dev" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="form.deploy_mode === 'pipeline'" label="关联流水线" required>
          <el-select v-model="form.pipeline_id" style="width: 100%" @change="syncPipelineName">
            <el-option v-for="pipe in pipelines" :key="pipe.id" :label="pipe.name" :value="pipe.id" />
          </el-select>
        </el-form-item>
        <el-form-item v-else label="部署目录">
          <el-input v-model="form.deploy_dir" placeholder="如：/opt/app/wechatSrv（用于自动备份与回滚）" />
        </el-form-item>
      </div>

      <!-- 主机直连专属配置 -->
      <template v-if="form.deploy_mode === 'host'">
        <el-form-item label="目标主机" required>
          <div class="host-picker-box">
            <div class="host-picker-bar">
              <el-select
                v-model="quickGroupId"
                placeholder="按项目分组快速勾选主机"
                clearable
                size="small"
                style="width: 220px"
                @change="selectHostsByGroup"
              >
                <el-option v-for="g in hostGroups" :key="g.id" :label="g.name" :value="g.id" />
              </el-select>
              <span class="picker-count">已选 {{ selectedHostIds.length }} / {{ hosts.length }} 台主机</span>
            </div>
            <el-select
              v-model="selectedHostIds"
              multiple
              filterable
              collapse-tags
              collapse-tags-tooltip
              :max-collapse-tags="4"
              placeholder="直接搜索并多选 CMDB 主机（优先选择已配置免密 SSH 的主机）"
              style="width: 100%"
            >
              <el-option
                v-for="h in hosts"
                :key="h.id"
                :label="`${h.name} (${h.ip}:${h.port || 22})`"
                :value="h.id"
              >
                <div class="host-opt-row">
                  <span class="host-opt-dot" :class="h.status === 1 ? 'is-online' : 'is-offline'"></span>
                  <span class="host-opt-name">{{ h.name }}</span>
                  <span class="host-opt-ip">{{ h.ip }}:{{ h.port || 22 }}</span>
                  <span v-if="h.group?.name" class="host-opt-grp">{{ h.group.name }}</span>
                </div>
              </el-option>
            </el-select>
          </div>
        </el-form-item>

        <!-- 生产模板快捷填充 -->
        <el-form-item label="生产模板">
          <div class="tpl-bar">
            <button type="button" class="tpl-chip" @click="applyTemplate('java')">Java / Spring Boot</button>
            <button type="button" class="tpl-chip" @click="applyTemplate('tomcat')">Tomcat (.war)</button>
            <button type="button" class="tpl-chip" @click="applyTemplate('docker')">Docker 容器更新</button>
            <button type="button" class="tpl-chip" @click="applyTemplate('nginx')">前端 / Nginx 静态包</button>
            <button type="button" class="tpl-chip" @click="applyTemplate('shell')">轻量 Shell 发布</button>
          </div>
        </el-form-item>

        <div class="two-col">
          <el-form-item label="制品交付方式">
            <el-select v-model="form.artifact_type" style="width: 100%">
              <el-option label="Shell 发布脚本（最灵活）" value="script" />
              <el-option label="制品 URL 下载（Nexus / OSS）" value="url" />
              <el-option label="Git 仓库拉取检出" value="git" />
              <el-option label="Docker 镜像拉取" value="docker" />
            </el-select>
          </el-form-item>
          <el-form-item v-if="form.artifact_type !== 'script'" :label="artifactLabel">
            <el-input v-model="form.artifact_url" :placeholder="artifactPlaceholder" />
          </el-form-item>
        </div>

        <el-form-item label="发布脚本" required>
          <el-input
            v-model="form.deploy_script"
            type="textarea"
            :rows="4"
            class="code-input"
            placeholder="支持变量：{{APP_NAME}} {{VERSION}} {{DEPLOY_DIR}} {{BACKUP_DIR}} {{ARTIFACT_URL}} {{HOST_IP}}"
          />
        </el-form-item>

        <el-form-item label="回滚脚本">
          <el-input
            v-model="form.rollback_script"
            type="textarea"
            :rows="2"
            class="code-input"
            placeholder="可选：系统会自动将 {{BACKUP_DIR}} 还原到 {{DEPLOY_DIR}}，此处填写重启服务命令即可"
          />
        </el-form-item>

        <!-- 生产安全护栏面板 -->
        <div class="guardrail-panel">
          <div class="panel-title">生产发布策略与安全护栏</div>
          <div class="two-col">
            <el-form-item label="分批策略">
              <el-select v-model="form.strategy" style="width: 100%">
                <el-option label="滚动分批（逐批发布，推荐生产）" value="rolling" />
                <el-option label="金丝雀灰度（先发 1 台验证再全量）" value="canary" />
                <el-option label="并行发布（全量同时执行）" value="parallel" />
              </el-select>
            </el-form-item>
            <el-form-item label="每批台数">
              <el-input-number v-model="form.batch_size" :min="1" :max="50" style="width: 100%" :disabled="form.strategy === 'parallel'" />
            </el-form-item>
          </div>
          <div class="guard-switches">
            <el-checkbox v-model="form.backup_enabled">自动备份旧版本目录</el-checkbox>
            <el-checkbox v-model="form.stop_on_error">批次失败自动熔断后续主机</el-checkbox>
            <el-checkbox v-model="form.auto_rollback">单机失败自动回滚</el-checkbox>
          </div>
          <div class="hc-grid">
            <el-form-item label="健康检查">
              <el-select v-model="form.health_check_type" style="width: 100%">
                <el-option label="不启用探测" value="none" />
                <el-option label="HTTP 接口探测" value="http" />
                <el-option label="监听端口探测" value="port" />
                <el-option label="自定义命令探测" value="cmd" />
              </el-select>
            </el-form-item>
            <el-form-item v-if="form.health_check_type !== 'none'" label="探测目标">
              <el-input
                v-model="form.health_check_val"
                :placeholder="form.health_check_type === 'http' ? 'http://127.0.0.1:8080/health' : form.health_check_type === 'port' ? '8080' : 'pgrep -f app.jar'"
              />
            </el-form-item>
            <el-form-item v-if="form.health_check_type !== 'none'" label="超时(秒)">
              <el-input-number v-model="form.health_timeout" :min="5" :max="300" style="width: 100%" />
            </el-form-item>
          </div>
        </div>
      </template>

      <el-form-item label="发布说明" style="margin-top: 12px;">
        <el-input v-model="form.notes" type="textarea" :rows="2" placeholder="变更内容、回滚预案或值班人说明" />
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="dialogVisible = false">取消</el-button>
      <el-button type="primary" :loading="saving" @click="saveRelease(false)">保存发布单</el-button>
      <el-button v-if="form.deploy_mode === 'host'" type="primary" plain :loading="saving" @click="saveRelease(true)">保存并打开执行台</el-button>
    </template>
  </el-dialog>

  <!-- 抽屉：生产发布执行中心（预检 + 实时逐台日志 + 一键回滚） -->
  <el-drawer
    v-model="detailVisible"
    :title="`发布执行中心 · ${activeRelease?.name || ''}`"
    size="680px"
    append-to-body
    @closed="stopPolling"
  >
    <div v-if="activeRelease" class="exec-drawer">
      <div class="exec-summary-card">
        <div class="exec-top">
          <div class="exec-title-group">
            <span class="exec-ver">{{ activeRelease.version || 'latest' }}</span>
            <span class="env-pill" :class="`env-${activeRelease.environment || 'prod'}`">{{ (activeRelease.environment || 'prod').toUpperCase() }}</span>
            <span class="status-badge" :class="statusBadgeClass(activeRelease.status)">
              <span class="status-dot" :class="{ 'is-pulse': activeRelease.status === 4 }"></span>
              {{ statusLabel(activeRelease.status) }}
            </span>
          </div>
          <div class="exec-actions">
            <el-button v-if="isHostMode(activeRelease)" size="small" plain icon="CircleCheck" :loading="prechecking" @click="runPrecheck">
              发布前预检
            </el-button>
            <el-button
              v-if="isHostMode(activeRelease)"
              size="small"
              type="primary"
              icon="VideoPlay"
              :disabled="activeRelease.status === 4"
              @click="triggerDeploy(activeRelease)"
            >
              立即执行发布
            </el-button>
            <el-button
              size="small"
              type="warning"
              plain
              icon="RefreshLeft"
              :disabled="activeRelease.status === 4"
              @click="handleRollback(activeRelease)"
            >
              一键回滚
            </el-button>
          </div>
        </div>
        <div class="exec-meta-grid">
          <div><span class="mk">目标主机：</span>{{ activeRelease.host_names || '-' }}</div>
          <div><span class="mk">策略：</span>{{ strategyLabel(activeRelease.strategy, activeRelease.batch_size) }}</div>
          <div><span class="mk">部署目录：</span><code>{{ activeRelease.deploy_dir || '未指定' }}</code></div>
          <div><span class="mk">摘要：</span>{{ activeRelease.summary || '尚未执行' }}</div>
        </div>
      </div>

      <!-- 发布前预检结果卡片 -->
      <div v-if="precheckResults.length > 0" class="precheck-section">
        <div class="section-head">
          <span>发布前预检报告</span>
          <el-button link size="small" @click="precheckResults = []">收起</el-button>
        </div>
        <div class="precheck-list">
          <div v-for="item in precheckResults" :key="item.host_id" class="precheck-row">
            <div class="pc-left">
              <span class="status-dot" :class="item.ok ? 'dot-ok' : 'dot-fail'"></span>
              <strong>{{ item.host_name }}</strong>
              <span class="mono-sub">{{ item.host_ip }}:{{ item.host_port || 22 }}</span>
            </div>
            <span class="pc-msg" :class="item.ok ? 'is-ok' : 'is-fail'">{{ item.message }}</span>
          </div>
        </div>
      </div>

      <!-- 逐台主机实时执行日志 -->
      <div class="logs-section">
        <div class="section-head">
          <span>主机执行明细与实时日志 ({{ hostLogs.length }})</span>
          <el-button link size="small" icon="Refresh" @click="refreshDetail">刷新日志</el-button>
        </div>

        <div v-if="hostLogs.length === 0" class="empty-logs">
          暂无执行记录。你可以先点击「发布前预检」确认 SSH 与磁盘空间，再点击「立即执行发布」。
        </div>

        <div v-else class="host-log-list">
          <div v-for="lg in hostLogs" :key="lg.id" class="host-log-card">
            <div class="hl-head">
              <div class="hl-left">
                <span class="batch-pill">{{ lg.action === 'rollback' ? '回滚' : `第 ${lg.batch_no} 批` }}</span>
                <strong class="hl-name">{{ lg.host_name }}</strong>
                <span class="mono-sub">{{ lg.host_ip }}:{{ lg.host_port || 22 }}</span>
              </div>
              <div class="hl-right">
                <span v-if="lg.duration_ms" class="dur-text">{{ (lg.duration_ms / 1000).toFixed(1) }}s</span>
                <span class="hl-status" :class="`hs-${lg.status}`">{{ hostLogStatusLabel(lg.status) }}</span>
              </div>
            </div>
            <div v-if="lg.backup_path" class="hl-backup">备份路径：<code>{{ lg.backup_path }}</code></div>
            <div v-if="lg.error" class="hl-err">{{ lg.error }}</div>
            <pre v-if="lg.output" class="hl-console">{{ lg.output }}</pre>
          </div>
        </div>
      </div>
    </div>
  </el-drawer>
</template>

<script setup>
import { ref, reactive, computed, onMounted, onUnmounted } from 'vue'
import axios from 'axios'
import { ElMessage, ElMessageBox } from 'element-plus'

const releases = ref([])
const pipelines = ref([])
const hosts = ref([])
const hostGroups = ref([])
const loading = ref(false)
const saving = ref(false)
const envFilter = ref('')
const keyword = ref('')

const dialogVisible = ref(false)
const isEdit = ref(false)
const currentId = ref('')
const selectedHostIds = ref([])
const quickGroupId = ref('')

// 执行中心抽屉状态
const detailVisible = ref(false)
const activeRelease = ref(null)
const hostLogs = ref([])
const prechecking = ref(false)
const precheckResults = ref([])
let pollTimer = null

const form = reactive({
  name: '',
  deploy_mode: 'host',
  pipeline_id: '',
  pipeline_name: '',
  version: 'v1.0.0',
  environment: 'prod',
  status: 0,
  strategy: 'rolling',
  batch_size: 1,
  stop_on_error: true,
  auto_rollback: false,
  backup_enabled: true,
  artifact_type: 'script',
  artifact_url: '',
  deploy_dir: '/opt/app',
  pre_script: '',
  deploy_script: '',
  rollback_script: '',
  health_check_type: 'none',
  health_check_val: '',
  health_timeout: 30,
  notes: ''
})

const resetForm = () => {
  Object.assign(form, {
    name: '',
    deploy_mode: 'host',
    pipeline_id: '',
    pipeline_name: '',
    version: 'v1.0.0',
    environment: 'prod',
    status: 0,
    strategy: 'rolling',
    batch_size: 1,
    stop_on_error: true,
    auto_rollback: false,
    backup_enabled: true,
    artifact_type: 'script',
    artifact_url: '',
    deploy_dir: '/opt/app',
    pre_script: '',
    deploy_script: '',
    rollback_script: '',
    health_check_type: 'none',
    health_check_val: '',
    health_timeout: 30,
    notes: ''
  })
  selectedHostIds.value = []
  quickGroupId.value = ''
}

const headers = () => ({ Authorization: `Bearer ${localStorage.getItem('token')}` })
const getErrorMessage = (error, fallback) => error?.response?.data?.message || error?.message || fallback

const parseHostIds = (raw) => {
  if (!raw) return []
  try {
    const arr = JSON.parse(raw)
    return Array.isArray(arr) ? arr : []
  } catch {
    return String(raw).split(',').map((s) => s.trim()).filter(Boolean)
  }
}

const isHostMode = (row) => row?.deploy_mode === 'host' || parseHostIds(row?.host_ids).length > 0

const filteredReleases = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  return releases.value.filter((r) => {
    if (envFilter.value && r.environment !== envFilter.value) return false
    if (!kw) return true
    return `${r.name || ''} ${r.version || ''} ${r.host_names || ''} ${r.pipeline_name || ''}`.toLowerCase().includes(kw)
  })
})

const releaseStats = computed(() => {
  const list = releases.value
  return {
    total: list.length,
    hostMode: list.filter((r) => isHostMode(r)).length,
    success: list.filter((r) => r.status === 1).length,
    pendingOrRunning: list.filter((r) => r.status === 0 || r.status === 4).length,
    failedOrRollback: list.filter((r) => r.status === 2 || r.status === 3 || r.status === 5).length
  }
})

const artifactLabel = computed(() => ({
  url: '制品下载 URL',
  git: 'Git 仓库地址',
  docker: 'Docker 镜像地址'
}[form.artifact_type] || '制品地址'))

const artifactPlaceholder = computed(() => ({
  url: 'https://nexus.example.com/repository/releases/app-v1.0.0.jar',
  git: 'https://gitlab.example.com/team/service.git',
  docker: 'registry.cn-hangzhou.aliyuncs.com/ns/app'
}[form.artifact_type] || ''))

const fetchPipelines = async () => {
  try {
    const res = await axios.get('/api/v1/cicd/pipelines', { headers: headers() })
    if (res.data?.code === 0) pipelines.value = res.data.data || []
  } catch {}
}

const fetchHostsAndGroups = async () => {
  try {
    const [hRes, gRes] = await Promise.all([
      axios.get('/api/v1/cmdb/hosts', { headers: headers() }),
      axios.get('/api/v1/cmdb/groups', { headers: headers() })
    ])
    hosts.value = hRes.data?.data || []
    hostGroups.value = gRes.data?.data || []
  } catch {}
}

const fetchData = async () => {
  loading.value = true
  try {
    const res = await axios.get('/api/v1/cicd/releases', { headers: headers() })
    if (res.data?.code === 0) releases.value = res.data.data || []
  } catch (error) {
    ElMessage.error(getErrorMessage(error, '加载发布列表失败'))
  } finally {
    loading.value = false
  }
}

const syncPipelineName = () => {
  const pipe = pipelines.value.find((item) => item.id === form.pipeline_id)
  form.pipeline_name = pipe ? pipe.name : ''
}

const selectHostsByGroup = (groupId) => {
  if (!groupId) return
  const matched = hosts.value.filter((h) => h.group_id === groupId).map((h) => h.id)
  const merged = new Set([...selectedHostIds.value, ...matched])
  selectedHostIds.value = Array.from(merged)
  ElMessage.info(`已追加该分组下 ${matched.length} 台主机`)
}

const applyTemplate = (tpl) => {
  if (tpl === 'java') {
    form.artifact_type = 'url'
    form.deploy_dir = '/opt/app/{{APP_NAME}}'
    form.deploy_script = `cd "{{DEPLOY_DIR}}"
pkill -f "{{APP_NAME}}.jar" || true
sleep 2
nohup java -Xms512m -Xmx1024m -jar *.jar --spring.profiles.active={{ENVIRONMENT}} > app.log 2>&1 &
echo "Started {{APP_NAME}} {{VERSION}}"`
    form.rollback_script = `cd "{{DEPLOY_DIR}}"
pkill -f "{{APP_NAME}}.jar" || true
sleep 2
nohup java -Xms512m -Xmx1024m -jar *.jar --spring.profiles.active={{ENVIRONMENT}} > app.log 2>&1 &`
    form.health_check_type = 'port'
    form.health_check_val = '8080'
  } else if (tpl === 'tomcat') {
    form.artifact_type = 'url'
    form.deploy_dir = '/opt/tomcat/webapps'
    form.deploy_script = `/opt/tomcat/bin/shutdown.sh || true
sleep 3
/opt/tomcat/bin/startup.sh
echo "Tomcat restarted for {{VERSION}}"`
    form.rollback_script = `/opt/tomcat/bin/shutdown.sh || true
sleep 3
/opt/tomcat/bin/startup.sh`
    form.health_check_type = 'port'
    form.health_check_val = '8080'
  } else if (tpl === 'docker') {
    form.artifact_type = 'docker'
    form.deploy_dir = ''
    form.backup_enabled = false
    form.deploy_script = `docker rm -f "{{APP_NAME}}" || true
docker run -d --name "{{APP_NAME}}" --restart=always -p 8080:8080 "{{ARTIFACT_URL}}:{{VERSION}}"`
    form.rollback_script = `echo "请填写回滚容器启动命令"`
    form.health_check_type = 'http'
    form.health_check_val = 'http://127.0.0.1:8080/health'
  } else if (tpl === 'nginx') {
    form.artifact_type = 'url'
    form.deploy_dir = '/var/www/html'
    form.deploy_script = `nginx -t && nginx -s reload
echo "Nginx reloaded for {{VERSION}}"`
    form.rollback_script = `nginx -t && nginx -s reload`
    form.health_check_type = 'http'
    form.health_check_val = 'http://127.0.0.1:80/'
  } else {
    form.artifact_type = 'script'
    form.deploy_dir = '/tmp/lazyops-release-demo'
    form.deploy_script = `mkdir -p "{{DEPLOY_DIR}}"
echo "release={{APP_NAME}} version={{VERSION}} host={{HOST_NAME}} at $(date '+%F %T')" > "{{DEPLOY_DIR}}/version.txt"
cat "{{DEPLOY_DIR}}/version.txt"`
    form.rollback_script = `cat "{{DEPLOY_DIR}}/version.txt" 2>/dev/null || echo "rolled back"`
    form.health_check_type = 'cmd'
    form.health_check_val = 'test -f /tmp/lazyops-release-demo/version.txt'
  }
}

const openCreate = async () => {
  await Promise.all([fetchPipelines(), fetchHostsAndGroups()])
  isEdit.value = false
  currentId.value = ''
  resetForm()
  dialogVisible.value = true
}

const openEdit = async (row) => {
  await Promise.all([fetchPipelines(), fetchHostsAndGroups()])
  isEdit.value = true
  currentId.value = row.id
  Object.assign(form, {
    ...row,
    deploy_mode: isHostMode(row) ? 'host' : 'pipeline'
  })
  selectedHostIds.value = parseHostIds(row.host_ids)
  dialogVisible.value = true
}

const handleDialogClosed = () => {
  isEdit.value = false
  currentId.value = ''
  resetForm()
}

const saveRelease = async (openExecAfter) => {
  if (!form.name.trim()) {
    ElMessage.warning('请填写发布名称')
    return
  }
  if (form.deploy_mode === 'host' && selectedHostIds.value.length === 0) {
    ElMessage.warning('请至少选择 1 台目标主机')
    return
  }
  if (form.deploy_mode === 'pipeline' && !form.pipeline_id) {
    ElMessage.warning('请选择关联流水线')
    return
  }
  saving.value = true
  try {
    const payload = {
      ...form,
      host_ids: JSON.stringify(selectedHostIds.value)
    }
    const url = isEdit.value ? `/api/v1/cicd/releases/${currentId.value}` : '/api/v1/cicd/releases'
    const method = isEdit.value ? 'put' : 'post'
    const res = await axios({ url, method, data: payload, headers: headers() })
    if (res.data?.code === 0) {
      ElMessage.success(isEdit.value ? '发布单已更新' : '发布单已创建')
      dialogVisible.value = false
      await fetchData()
      if (openExecAfter && res.data.data) {
        openDetailDrawer(res.data.data)
      }
    }
  } catch (error) {
    ElMessage.error(getErrorMessage(error, '保存失败'))
  } finally {
    saving.value = false
  }
}

const openDetailDrawer = async (row) => {
  activeRelease.value = row
  precheckResults.value = []
  detailVisible.value = true
  await refreshDetail()
}

const refreshDetail = async () => {
  if (!activeRelease.value?.id) return
  try {
    const res = await axios.get(`/api/v1/cicd/releases/${activeRelease.value.id}`, { headers: headers() })
    if (res.data?.code === 0 && res.data.data) {
      activeRelease.value = res.data.data.release
      hostLogs.value = res.data.data.host_logs || []
      if (activeRelease.value?.status === 4) {
        startPolling()
      } else {
        stopPolling()
        fetchData()
      }
    }
  } catch {}
}

const startPolling = () => {
  if (pollTimer) return
  pollTimer = setInterval(refreshDetail, 1500)
}

const stopPolling = () => {
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
}

const runPrecheck = async () => {
  if (!activeRelease.value?.id) return
  prechecking.value = true
  try {
    const res = await axios.post(`/api/v1/cicd/releases/${activeRelease.value.id}/precheck`, {}, { headers: headers(), timeout: 30000 })
    if (res.data?.code === 0) {
      precheckResults.value = res.data.data?.results || []
      ElMessage.success(res.data.message || '预检完成')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '预检失败'))
  } finally {
    prechecking.value = false
  }
}

const triggerDeploy = async (row) => {
  const isProd = (row.environment || '').toLowerCase() === 'prod'
  const hostCnt = row.host_count || parseHostIds(row.host_ids).length
  try {
    await ElMessageBox.confirm(
      `确认向 ${hostCnt} 台${isProd ? '【生产环境】' : ''}主机执行发布「${row.name} (${row.version || 'latest'})」？\n策略：${strategyLabel(row.strategy, row.batch_size)}${row.backup_enabled ? ' · 自动备份' : ''}${row.stop_on_error ? ' · 失败熔断' : ''}`,
      isProd ? '生产环境发布二次确认' : '执行发布确认',
      { confirmButtonText: '确认执行发布', cancelButtonText: '取消', type: isProd ? 'warning' : 'info' }
    )
    const res = await axios.post(`/api/v1/cicd/releases/${row.id}/deploy`, {}, { headers: headers() })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '发布已启动')
      activeRelease.value = row
      detailVisible.value = true
      await refreshDetail()
      startPolling()
    }
  } catch (e) {
    if (e !== 'cancel' && e !== 'close') {
      ElMessage.error(getErrorMessage(e, '触发发布失败'))
    }
  }
}

const handleRollback = async (row) => {
  try {
    await ElMessageBox.confirm(
      `确认对「${row.name} (${row.version || 'latest'})」执行真实回滚？系统将从备份目录还原并执行回滚脚本。`,
      '一键回滚确认',
      { confirmButtonText: '确认回滚', cancelButtonText: '取消', type: 'warning' }
    )
    const res = await axios.post(`/api/v1/cicd/releases/${row.id}/rollback`, {}, { headers: headers(), timeout: 60000 })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '回滚完成')
      await fetchData()
      if (detailVisible.value && activeRelease.value?.id === row.id) {
        await refreshDetail()
      }
    }
  } catch (e) {
    if (e !== 'cancel' && e !== 'close') {
      ElMessage.error(getErrorMessage(e, '回滚失败'))
    }
  }
}

const handleDelete = async (row) => {
  try {
    await ElMessageBox.confirm(`确定删除发布单「${row.name}」吗？`, '删除确认', { type: 'warning' })
    await axios.delete(`/api/v1/cicd/releases/${row.id}`, { headers: headers() })
    ElMessage.success('删除成功')
    await fetchData()
  } catch (error) {
    if (error !== 'cancel' && error !== 'close') {
      ElMessage.error(getErrorMessage(error, '删除失败'))
    }
  }
}

const statusLabel = (s) => ({ 0: '待发布', 1: '已发布', 2: '已回滚', 3: '失败', 4: '发布中', 5: '部分失败' }[s] || '未知')
const statusBadgeClass = (s) => ({ 0: 'is-idle', 1: 'is-ok', 2: 'is-warn', 3: 'is-fail', 4: 'is-run', 5: 'is-warn' }[s] || 'is-idle')
const strategyLabel = (st, bs) => ({ rolling: `滚动(${bs || 1}台/批)`, canary: '金丝雀灰度', parallel: '并行发布' }[st] || '滚动发布')
const healthLabel = (t) => ({ http: 'HTTP探测', port: '端口探测', cmd: '命令探测' }[t] || '')
const hostLogStatusLabel = (s) => ({ pending: '排队中', running: '执行中', success: '成功', failed: '失败', skipped: '熔断跳过', rolled_back: '已回滚' }[s] || s)

const formatTime = (val) => {
  if (!val) return '-'
  const d = new Date(val)
  if (Number.isNaN(d.getTime())) return String(val)
  const pad = (v) => String(v).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

onMounted(async () => {
  await Promise.all([fetchPipelines(), fetchHostsAndGroups(), fetchData()])
})

onUnmounted(() => {
  stopPolling()
})
</script>

<style scoped>
.release-page {
  max-width: 100%;
  margin: 0;
  border: 1px solid rgba(15, 23, 42, 0.08);
  background: #ffffff;
}
.page-header {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 16px;
  flex-wrap: wrap;
  padding-bottom: 16px;
  margin-bottom: 16px;
  border-bottom: 1px solid #f1f5f9;
}
.title-row { display: flex; align-items: center; gap: 10px; }
.title-row h2 { margin: 0; font-size: 18px; font-weight: 600; color: #09090b; letter-spacing: -0.02em; }
.sub-tag {
  font-size: 11.5px;
  font-weight: 500;
  color: #475569;
  background: #f1f5f9;
  padding: 2px 9px;
  border-radius: 6px;
}
.page-desc { color: #64748b; margin: 6px 0 0; font-size: 13px; }
.page-actions { display: flex; gap: 8px; flex-wrap: wrap; align-items: center; }

.stat-strip {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
  margin-bottom: 16px;
}
.stat-tile {
  background: #ffffff;
  border: 1px solid #e5e7eb;
  border-radius: 12px;
  padding: 13px 15px;
}
.tile-head { display: flex; justify-content: space-between; align-items: center; }
.tile-label { font-size: 12px; font-weight: 500; color: #64748b; }
.tile-ico { font-size: 14px; color: #94a3b8; }
.tile-dot { width: 7px; height: 7px; border-radius: 999px; }
.tile-dot.is-emerald { background: #059669; }
.tile-dot.is-blue { background: #2563eb; }
.tile-dot.is-amber { background: #d97706; }
.tile-value { font-size: 24px; font-weight: 600; color: #09090b; margin-top: 6px; font-variant-numeric: tabular-nums; }
.tile-sub { font-size: 11.5px; color: #94a3b8; margin-top: 3px; }

.table-frame { border: 1px solid #e5e7eb; border-radius: 12px; overflow-x: auto; background: #ffffff; }
.refined-table :deep(th.el-table__cell) {
  background: #f8fafc !important;
  color: #64748b !important;
  font-size: 12px;
  font-weight: 600;
  border-bottom: 1px solid #e5e7eb;
  padding: 10px 0;
}
.refined-table :deep(td.el-table__cell) { border-bottom: 1px solid #f1f5f9; padding: 11px 0; }
.refined-table :deep(.action-col-cell .cell) { overflow: visible; text-overflow: clip; padding: 0 8px; }

.rel-name { font-weight: 600; color: #09090b; font-size: 13.5px; }
.rel-meta { display: flex; align-items: center; gap: 6px; margin-top: 4px; }
.ver-pill {
  font-family: var(--font-mono);
  font-size: 11px;
  padding: 1px 7px;
  border-radius: 6px;
  background: #f4f4f5;
  color: #27272a;
}
.env-pill { font-size: 10.5px; font-weight: 600; padding: 1px 6px; border-radius: 5px; letter-spacing: 0.03em; }
.env-pill.env-prod { background: #fef2f2; color: #dc2626; }
.env-pill.env-pre { background: #fffbeb; color: #d97706; }
.env-pill.env-test { background: #eff6ff; color: #2563eb; }
.env-pill.env-dev { background: #f4f4f5; color: #52525b; }

.target-head { display: flex; align-items: center; gap: 5px; font-size: 12.5px; font-weight: 500; color: #0f172a; }
.target-ico { font-size: 13px; color: #64748b; }
.host-summary { font-size: 11.5px; color: #64748b; margin-top: 2px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; max-width: 220px; }

.guard-line { display: flex; gap: 5px; flex-wrap: wrap; }
.guard-chip { font-size: 11px; padding: 1px 7px; border-radius: 5px; background: #f1f5f9; color: #334155; }
.guard-chip.is-safe { background: #ecfdf5; color: #047857; }
.guard-sub { font-size: 11px; color: #94a3b8; margin-top: 3px; }

.status-badge {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11.5px;
  font-weight: 500;
  padding: 2px 9px;
  border-radius: 999px;
  white-space: nowrap;
}
.status-dot { width: 6px; height: 6px; border-radius: 999px; }
.status-badge.is-ok { background: #ecfdf5; color: #047857; }
.status-badge.is-ok .status-dot { background: #10b981; }
.status-badge.is-run { background: #eff6ff; color: #1d4ed8; }
.status-badge.is-run .status-dot { background: #2563eb; }
.status-badge.is-warn { background: #fffbeb; color: #b45309; }
.status-badge.is-warn .status-dot { background: #f59e0b; }
.status-badge.is-fail { background: #fef2f2; color: #dc2626; }
.status-badge.is-fail .status-dot { background: #ef4444; }
.status-badge.is-idle { background: #f4f4f5; color: #71717a; }
.status-badge.is-idle .status-dot { background: #a1a1aa; }

.summary-text { font-size: 12.5px; color: #334155; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; max-width: 220px; }
.time-sub { font-size: 11px; color: #94a3b8; margin-top: 2px; }
.muted-text { font-size: 12px; color: #94a3b8; }

.row-actions { display: inline-flex; gap: 5px; align-items: center; white-space: nowrap; }
.tbl-action {
  border: 1px solid #e2e8f0;
  border-radius: 999px;
  padding: 3px 9px;
  font-size: 11.5px;
  font-weight: 500;
  background: #ffffff;
  color: #334155;
  cursor: pointer;
  white-space: nowrap;
  transition: all 0.15s ease;
}
.tbl-action:disabled { opacity: 0.45; cursor: not-allowed; }
.tbl-action.is-primary { border-color: #2563eb; background: #2563eb; color: #ffffff; }
.tbl-action.is-primary:hover:not(:disabled) { background: #1d4ed8; }
.tbl-action.is-edit:hover { border-color: #2563eb; color: #2563eb; background: #eff6ff; }
.tbl-action.is-warn:hover:not(:disabled) { border-color: #d97706; color: #b45309; background: #fffbeb; }
.tbl-action.is-del:hover { border-color: #dc2626; color: #dc2626; background: #fef2f2; }

/* 表单与弹窗样式 */
.mode-segmented {
  display: inline-flex;
  padding: 3px;
  border-radius: 10px;
  background: #f1f5f9;
  border: 1px solid rgba(15, 23, 42, 0.06);
}
.mode-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  border: none;
  background: transparent;
  color: #64748b;
  font-size: 12.5px;
  font-weight: 500;
  padding: 5px 14px;
  border-radius: 7px;
  cursor: pointer;
}
.mode-btn.active { background: #ffffff; color: #09090b; font-weight: 600; box-shadow: 0 1px 2px rgba(15, 23, 42, 0.08); }

.two-col { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.host-picker-box { width: 100%; display: flex; flex-direction: column; gap: 8px; }
.host-picker-bar { display: flex; justify-content: space-between; align-items: center; gap: 8px; }
.picker-count { font-size: 12px; color: #64748b; font-variant-numeric: tabular-nums; }
.host-opt-row { display: flex; align-items: center; gap: 8px; }
.host-opt-dot { width: 6px; height: 6px; border-radius: 999px; }
.host-opt-dot.is-online { background: #10b981; }
.host-opt-dot.is-offline { background: #94a3b8; }
.host-opt-name { font-weight: 500; color: #09090b; }
.host-opt-ip { font-family: var(--font-mono); font-size: 11.5px; color: #64748b; }
.host-opt-grp { margin-left: auto; font-size: 11px; color: #475569; background: #f1f5f9; padding: 0 6px; border-radius: 4px; }

.tpl-bar { display: flex; gap: 6px; flex-wrap: wrap; }
.tpl-chip {
  border: 1px solid #e2e8f0;
  background: #f8fafc;
  color: #334155;
  font-size: 12px;
  padding: 4px 10px;
  border-radius: 6px;
  cursor: pointer;
  transition: all 0.15s ease;
}
.tpl-chip:hover { border-color: #2563eb; color: #2563eb; background: #eff6ff; }
.code-input :deep(textarea) { font-family: var(--font-mono); font-size: 12px; line-height: 1.5; }

.guardrail-panel {
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 12px;
  padding: 12px 14px 4px;
}
.panel-title { font-size: 12.5px; font-weight: 600; color: #0f172a; margin-bottom: 10px; }
.guard-switches { display: flex; gap: 18px; flex-wrap: wrap; margin: 0 0 12px 108px; }
.hc-grid { display: grid; grid-template-columns: 1.1fr 1.4fr 0.8fr; gap: 8px; }

/* 执行抽屉 */
.exec-drawer { display: flex; flex-direction: column; gap: 16px; }
.exec-summary-card {
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 12px;
  padding: 14px 16px;
}
.exec-top { display: flex; justify-content: space-between; align-items: center; gap: 10px; flex-wrap: wrap; margin-bottom: 10px; }
.exec-title-group { display: flex; align-items: center; gap: 8px; }
.exec-ver { font-family: var(--font-mono); font-weight: 600; font-size: 13px; color: #09090b; }
.exec-actions { display: flex; gap: 6px; flex-wrap: wrap; }
.exec-meta-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 6px 14px; font-size: 12.5px; color: #334155; }
.mk { color: #64748b; }

.section-head { display: flex; justify-content: space-between; align-items: center; font-size: 13px; font-weight: 600; color: #09090b; margin-bottom: 8px; }
.precheck-list { display: flex; flex-direction: column; gap: 6px; }
.precheck-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  padding: 8px 12px;
  border-radius: 8px;
  background: #ffffff;
  border: 1px solid #e2e8f0;
  font-size: 12.5px;
}
.pc-left { display: flex; align-items: center; gap: 7px; }
.dot-ok { background: #10b981; }
.dot-fail { background: #ef4444; }
.pc-msg.is-ok { color: #047857; font-size: 12px; }
.pc-msg.is-fail { color: #dc2626; font-size: 12px; }

.empty-logs {
  padding: 28px 16px;
  text-align: center;
  color: #64748b;
  font-size: 13px;
  background: #f8fafc;
  border: 1px dashed #cbd5e1;
  border-radius: 10px;
}
.host-log-list { display: flex; flex-direction: column; gap: 10px; }
.host-log-card {
  border: 1px solid #e2e8f0;
  border-radius: 10px;
  padding: 10px 12px;
  background: #ffffff;
}
.hl-head { display: flex; justify-content: space-between; align-items: center; gap: 8px; }
.hl-left { display: flex; align-items: center; gap: 8px; }
.hl-right { display: flex; align-items: center; gap: 8px; }
.batch-pill { font-size: 11px; font-weight: 600; padding: 1px 7px; border-radius: 5px; background: #eff6ff; color: #1d4ed8; }
.hl-name { font-size: 13px; color: #09090b; }
.mono-sub { font-family: var(--font-mono); font-size: 11.5px; color: #64748b; }
.dur-text { font-family: var(--font-mono); font-size: 11.5px; color: #64748b; }
.hl-status { font-size: 11px; font-weight: 600; padding: 2px 8px; border-radius: 999px; }
.hl-status.hs-success { background: #ecfdf5; color: #047857; }
.hl-status.hs-running { background: #eff6ff; color: #1d4ed8; }
.hl-status.hs-failed { background: #fef2f2; color: #dc2626; }
.hl-status.hs-rolled_back { background: #fffbeb; color: #b45309; }
.hl-status.hs-skipped, .hl-status.hs-pending { background: #f4f4f5; color: #71717a; }
.hl-backup { margin-top: 6px; font-size: 11.5px; color: #475569; }
.hl-err { margin-top: 6px; font-size: 12px; color: #dc2626; }
.hl-console {
  margin: 8px 0 0;
  padding: 10px 12px;
  border-radius: 8px;
  background: #0f172a;
  color: #e2e8f0;
  font-family: var(--font-mono);
  font-size: 11.5px;
  line-height: 1.55;
  white-space: pre-wrap;
  word-break: break-all;
  max-height: 240px;
  overflow-y: auto;
}

.w-32 { width: 130px; }
.w-56 { width: 230px; }
</style>
