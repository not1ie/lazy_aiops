<template>
  <el-drawer
    v-model="visible"
    :title="`服务与发包中心 · ${host?.name || ''} (${host?.ip || ''})`"
    size="920px"
    append-to-body
    destroy-on-close
  >
    <el-tabs v-model="activeTab">
      <!-- Tab 1: Systemd / SysVinit 服务可视化管理 -->
      <el-tab-pane :label="`系统服务管理 (${svcStats.total})`" name="systemd">
        <div class="svc-top-bar">
          <div class="svc-kpi-pills">
            <span class="pill is-info">管理器：{{ svcStats.manager || 'systemd' }}</span>
            <span class="pill is-ok">运行中 {{ svcStats.active }}</span>
            <span v-if="svcStats.failed > 0" class="pill is-err">失败 {{ svcStats.failed }}</span>
            <span class="pill">业务/自定义 {{ svcStats.custom }}</span>
          </div>
          <div class="svc-filters">
            <el-radio-group v-model="svcScope" size="small">
              <el-radio-button value="custom">常用/业务服务</el-radio-button>
              <el-radio-button value="active">仅运行中</el-radio-button>
              <el-radio-button value="failed">仅异常</el-radio-button>
              <el-radio-button value="all">全部</el-radio-button>
            </el-radio-group>
            <el-input v-model="svcKeyword" size="small" placeholder="搜索服务名/描述" clearable style="width: 180px;" />
            <el-button size="small" icon="Refresh" :loading="svcLoading" @click="fetchServices">刷新</el-button>
          </div>
        </div>

        <el-table :data="filteredServices" v-loading="svcLoading" size="small" stripe max-height="540" style="width: 100%;">
          <el-table-column label="服务名称" min-width="190" show-overflow-tooltip>
            <template #default="{ row }">
              <div class="cell-main">
                <span>{{ row.name }}</span>
                <el-tag v-if="row.is_custom" size="small" type="primary" effect="plain" style="margin-left: 6px;">业务</el-tag>
              </div>
              <div class="cell-sub">{{ row.description || '-' }}</div>
            </template>
          </el-table-column>
          <el-table-column label="运行状态" width="118">
            <template #default="{ row }">
              <el-tag :type="row.active_state === 'active' ? 'success' : row.active_state === 'failed' ? 'danger' : 'info'" size="small" effect="light">
                {{ row.active_state }} / {{ row.sub_state }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column label="开机自启" width="96" align="center">
            <template #default="{ row }">
              <el-tag :type="row.enabled === 'enabled' ? 'success' : 'info'" size="small" effect="plain">
                {{ row.enabled === 'enabled' ? '已开启' : row.enabled === 'disabled' ? '已关闭' : row.enabled }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="290" fixed="right" align="center">
            <template #default="{ row }">
              <div class="svc-ops">
                <el-button v-if="row.active_state !== 'active'" link size="small" type="success" @click="controlService(row, 'start')">启动</el-button>
                <el-button v-else link size="small" type="danger" @click="controlService(row, 'stop')">停止</el-button>
                <el-button link size="small" type="primary" @click="controlService(row, 'restart')">重启</el-button>
                <el-button link size="small" @click="controlService(row, 'reload')">重载</el-button>
                <el-button link size="small" type="warning" @click="openServiceDetail(row)">日志/配置</el-button>
                <el-button
                  v-if="row.enabled !== 'enabled'"
                  link
                  size="small"
                  @click="controlService(row, 'enable')"
                >设自启</el-button>
                <el-button
                  v-else
                  link
                  size="small"
                  @click="controlService(row, 'disable')"
                >关自启</el-button>
              </div>
            </template>
          </el-table-column>
        </el-table>
      </el-tab-pane>

      <!-- Tab 2: 极简直传发包（JAR / WAR / 前端包）+ 一键回滚 -->
      <el-tab-pane label="传包更新 (JAR / WAR / 前端)" name="deploy">
        <div class="deploy-box">
          <el-form :model="deployForm" label-width="112px" size="default">
            <el-form-item label="发布类型">
              <el-radio-group v-model="deployForm.pkg_type" @change="onPkgTypeChange">
                <el-radio-button value="jar">后端 JAR 包 (.jar)</el-radio-button>
                <el-radio-button value="war">Tomcat WAR 包 (.war)</el-radio-button>
                <el-radio-button value="frontend">前端静态包 (.zip / .tar.gz)</el-radio-button>
              </el-radio-group>
            </el-form-item>

            <el-form-item label="选择发布包" required>
              <div style="display: flex; align-items: center; gap: 10px; width: 100%;">
                <input
                  ref="pkgInputRef"
                  type="file"
                  :accept="pkgAccept"
                  style="display: none;"
                  @change="onPkgFileChange"
                />
                <el-button type="primary" plain icon="Upload" @click="pkgInputRef?.click()">
                  {{ pkgFile ? `${pkgFile.name} (${formatFileMB(pkgFile.size)})` : '选择本地发布包 (支持最大 256MB)' }}
                </el-button>
                <span style="font-size: 12px; color: var(--el-text-color-secondary);">走 SFTP 流式直传，旧版本自动备份保留最近 5 份</span>
              </div>
            </el-form-item>

            <el-form-item :label="deployForm.pkg_type === 'frontend' ? '前端站点目录' : '目标部署路径'" required>
              <el-input
                v-model="deployForm.target_path"
                :placeholder="targetPathPlaceholder"
              />
            </el-form-item>

            <el-form-item label="重启方式">
              <el-radio-group v-model="deployForm.restart_mode">
                <el-radio value="service">自动重启 Systemd/Service 服务</el-radio>
                <el-radio value="command">执行自定义重载命令</el-radio>
                <el-radio value="none">仅覆盖备份不重启</el-radio>
              </el-radio-group>
            </el-form-item>

            <el-form-item v-if="deployForm.restart_mode === 'service'" label="关联服务名">
              <el-select
                v-model="deployForm.service_name"
                placeholder="选择或输入要重启的服务名（如 nginx / tomcat / my-api）"
                filterable
                allow-create
                clearable
                style="width: 100%;"
              >
                <el-option
                  v-for="s in services"
                  :key="s.name"
                  :label="`${s.name} (${s.active_state})`"
                  :value="s.name"
                />
              </el-select>
            </el-form-item>

            <el-form-item v-if="deployForm.restart_mode === 'command'" label="自定义命令">
              <el-input
                v-model="deployForm.restart_command"
                placeholder="如：nginx -t && nginx -s reload 或 sh /opt/app/restart.sh"
              />
            </el-form-item>

            <el-form-item>
              <el-button type="primary" :loading="deploying" :disabled="!pkgFile || !deployForm.target_path.trim()" @click="submitDeployPackage">
                {{ deploying ? '正在 SFTP 上传并部署...' : '立即备份旧版并发布更新' }}
              </el-button>
            </el-form-item>
          </el-form>

          <div v-if="deployOutput" class="deploy-log-box">
            <div class="deploy-log-title">部署与服务启动输出</div>
            <pre class="deploy-log-pre">{{ deployOutput }}</pre>
          </div>

          <!-- 历史备份与一键回滚 -->
          <el-divider style="margin: 16px 0 12px;" />
          <div style="display: flex; align-items: center; justify-content: space-between; margin-bottom: 8px;">
            <span style="font-size: 13px; font-weight: 600;">该主机保留的历史备份包（一键秒级回滚）</span>
            <el-button size="small" link type="primary" :loading="backupsLoading" @click="fetchDeployBackups">刷新备份列表</el-button>
          </div>
          <el-table :data="deployBackups" v-loading="backupsLoading" size="small" border max-height="220">
            <el-table-column prop="name" label="备份文件" min-width="200" show-overflow-tooltip />
            <el-table-column prop="size_human" label="大小" width="88" align="right" />
            <el-table-column prop="mod_time" label="备份时间" width="155" />
            <el-table-column label="操作" width="100" align="center">
              <template #default="{ row }">
                <el-button link size="small" type="warning" @click="rollbackBackup(row)">回滚此版</el-button>
              </template>
            </el-table-column>
          </el-table>
        </div>
      </el-tab-pane>

      <!-- Tab 3: Nginx 站点配置可视化管理 -->
      <el-tab-pane :label="`Nginx 配置 (${nginxConfigs.length})`" name="nginx">
        <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 10px; flex-wrap: wrap; gap: 8px;">
          <span style="font-size: 12px; color: var(--el-text-color-secondary);">{{ nginxVersion || '自动扫描 /etc/nginx 与 /usr/local/nginx 配置' }}</span>
          <div style="display: flex; gap: 8px;">
            <el-button size="small" type="primary" plain icon="Plus" @click="openNewNginxConfig">新建站点配置</el-button>
            <el-button size="small" icon="Refresh" :loading="nginxLoading" @click="fetchNginxConfigs">重新扫描</el-button>
          </div>
        </div>
        <el-table :data="nginxConfigs" v-loading="nginxLoading" size="small" stripe max-height="240" style="width: 100%; margin-bottom: 12px;">
          <el-table-column prop="name" label="配置文件" min-width="150" show-overflow-tooltip />
          <el-table-column label="域名 (server_name)" min-width="170" show-overflow-tooltip>
            <template #default="{ row }">{{ (row.server_names || []).join(', ') || '-' }}</template>
          </el-table-column>
          <el-table-column label="监听 / 反代" min-width="180" show-overflow-tooltip>
            <template #default="{ row }">
              <div>{{ (row.listens || []).join(', ') || '-' }}</div>
              <div v-if="(row.proxy_passes || []).length" class="cell-sub">{{ row.proxy_passes.join(', ') }}</div>
            </template>
          </el-table-column>
          <el-table-column label="SSL" width="66" align="center">
            <template #default="{ row }">
              <el-tag v-if="row.has_ssl" size="small" type="success" effect="light">HTTPS</el-tag>
              <span v-else class="cell-sub">-</span>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="90" align="center">
            <template #default="{ row }">
              <el-button link size="small" type="primary" @click="editNginxFile(row.path)">编辑</el-button>
            </template>
          </el-table-column>
        </el-table>

        <div v-if="editingNginxPath" style="display: flex; flex-direction: column; gap: 8px; padding: 12px; border-radius: 10px; background: var(--el-fill-color-lighter); border: 1px solid var(--el-border-color-lighter);">
          <div style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap;">
            <span style="font-size: 12px; font-weight: 600;">配置路径：</span>
            <el-input v-model="editingNginxPath" size="small" style="flex: 1; min-width: 240px;" />
            <el-checkbox v-model="nginxAutoReload" size="small">预检通过后自动 reload</el-checkbox>
            <el-button size="small" type="primary" :loading="nginxSaving" @click="saveNginxConfig">预检并保存 (nginx -t)</el-button>
          </div>
          <el-input
            v-model="editingNginxContent"
            type="textarea"
            :rows="12"
            style="font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12px;"
            placeholder="server { listen 80; server_name example.com; ... }"
          />
        </div>
      </el-tab-pane>

      <!-- Tab 4: Linux Crontab 定时任务可视化管理 -->
      <el-tab-pane :label="`定时任务 Crontab (${cronItems.length})`" name="crontab">
        <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 10px; flex-wrap: wrap; gap: 8px;">
          <span style="font-size: 12px; color: var(--el-text-color-secondary);">可视化管理当前主机 crontab，修改前自动备份原配置，支持一键暂停与试跑</span>
          <div style="display: flex; gap: 8px;">
            <el-button size="small" type="primary" plain icon="Plus" @click="addCronRow">新增任务</el-button>
            <el-button size="small" type="success" :loading="cronSaving" @click="saveCrontab">保存生效</el-button>
            <el-button size="small" icon="Refresh" :loading="cronLoading" @click="fetchCrontab">刷新</el-button>
          </div>
        </div>
        <el-table :data="cronItems" v-loading="cronLoading" size="small" border max-height="420" style="width: 100%;">
          <el-table-column label="启用" width="66" align="center">
            <template #default="{ row }">
              <el-switch v-model="row.enabled" size="small" />
            </template>
          </el-table-column>
          <el-table-column label="Cron 表达式 (分 时 日 月 周)" width="176">
            <template #default="{ row }">
              <el-input v-model="row.schedule" size="small" placeholder="0 3 * * *" />
            </template>
          </el-table-column>
          <el-table-column label="执行命令" min-width="240">
            <template #default="{ row }">
              <el-input v-model="row.command" size="small" placeholder="/usr/bin/sh /opt/backup.sh >> /tmp/bak.log 2>&1" />
            </template>
          </el-table-column>
          <el-table-column label="说明" width="140">
            <template #default="{ row }">
              <el-input v-model="row.comment" size="small" placeholder="备注用途" />
            </template>
          </el-table-column>
          <el-table-column label="操作" width="110" align="center">
            <template #default="{ row, $index }">
              <el-button link size="small" type="primary" @click="runCronOnce(row)">试跑</el-button>
              <el-button link size="small" type="danger" @click="cronItems.splice($index, 1)">删除</el-button>
            </template>
          </el-table-column>
        </el-table>
        <div v-if="cronRunOutput" style="margin-top: 10px;">
          <div style="font-size: 12px; font-weight: 600; margin-bottom: 4px;">试跑输出：</div>
          <pre class="code-pre" style="max-height: 160px;">{{ cronRunOutput }}</pre>
        </div>
      </el-tab-pane>
    </el-tabs>

    <!-- 单个服务详细状态 / 单元配置 / 日志弹窗 -->
    <el-dialog v-model="detailVisible" :title="`服务详情 · ${detailServiceName}`" width="780px" append-to-body>
      <div v-loading="detailLoading">
        <el-tabs v-model="detailTab">
          <el-tab-pane label="最近日志 (journalctl)" name="logs">
            <pre class="code-pre">{{ detailData?.logs || '暂无日志输出' }}</pre>
          </el-tab-pane>
          <el-tab-pane label="运行状态 (status)" name="status">
            <pre class="code-pre">{{ detailData?.status_text || '-' }}</pre>
          </el-tab-pane>
          <el-tab-pane label="Unit 配置文件" name="unit">
            <pre class="code-pre">{{ detailData?.unit_file || '-' }}</pre>
          </el-tab-pane>
        </el-tabs>
      </div>
    </el-dialog>
  </el-drawer>
</template>

<script setup>
import { ref, reactive, computed, watch } from 'vue'
import axios from 'axios'
import { ElMessage, ElMessageBox } from 'element-plus'
import { getErrorMessage } from '@/utils/error'

const props = defineProps({
  modelValue: { type: Boolean, default: false },
  host: { type: Object, default: null },
  initialTab: { type: String, default: 'systemd' }
})
const emit = defineEmits(['update:modelValue'])

const visible = computed({
  get: () => props.modelValue,
  set: (v) => emit('update:modelValue', v)
})

const headers = () => ({ Authorization: `Bearer ${localStorage.getItem('token') || ''}` })

const activeTab = ref('systemd')
const svcLoading = ref(false)
const services = ref([])
const svcStats = reactive({ manager: 'systemd', total: 0, active: 0, failed: 0, custom: 0 })
const svcScope = ref('custom')
const svcKeyword = ref('')

const filteredServices = computed(() => {
  const kw = svcKeyword.value.trim().toLowerCase()
  return (services.value || []).filter(s => {
    if (svcScope.value === 'custom' && !s.is_custom) return false
    if (svcScope.value === 'active' && s.active_state !== 'active') return false
    if (svcScope.value === 'failed' && s.active_state !== 'failed') return false
    if (kw && !`${s.name} ${s.description}`.toLowerCase().includes(kw)) return false
    return true
  })
})

const fetchServices = async () => {
  if (!props.host?.id) return
  svcLoading.value = true
  try {
    const res = await axios.get(`/api/v1/cmdb/hosts/${props.host.id}/systemd/services`, { headers: headers(), timeout: 30000 })
    if (res.data?.code === 0 && res.data.data) {
      const d = res.data.data
      services.value = d.services || []
      svcStats.manager = d.manager || 'systemd'
      svcStats.total = d.total || 0
      svcStats.active = d.active_count || 0
      svcStats.failed = d.failed_count || 0
      svcStats.custom = d.custom_count || 0
      if (svcStats.custom === 0) svcScope.value = 'active'
    } else {
      ElMessage.error(res.data?.message || '获取服务列表失败')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '获取主机服务列表失败'))
  } finally {
    svcLoading.value = false
  }
}

const controlService = async (row, action) => {
  const map = { start: '启动', stop: '停止', restart: '重启', reload: '重载', enable: '开启开机自启', disable: '关闭开机自启' }
  if (action === 'stop' || action === 'restart' || action === 'disable') {
    try {
      await ElMessageBox.confirm(`确认对主机 ${props.host?.name} 的服务「${row.name}」执行 ${map[action]} 吗？`, '服务操作确认', { type: 'warning' })
    } catch {
      return
    }
  }
  try {
    const res = await axios.post(`/api/v1/cmdb/hosts/${props.host.id}/systemd/action`, {
      service: row.name,
      action
    }, { headers: headers(), timeout: 35000 })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '操作成功')
      await fetchServices()
    } else {
      ElMessage.error(res.data?.message || '操作失败')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '服务控制失败'))
  }
}

// 服务详情弹窗
const detailVisible = ref(false)
const detailLoading = ref(false)
const detailServiceName = ref('')
const detailTab = ref('logs')
const detailData = ref(null)

const openServiceDetail = async (row) => {
  detailServiceName.value = row.name
  detailData.value = null
  detailTab.value = 'logs'
  detailVisible.value = true
  detailLoading.value = true
  try {
    const res = await axios.get(`/api/v1/cmdb/hosts/${props.host.id}/systemd/detail`, {
      headers: headers(),
      params: { service: row.name },
      timeout: 25000
    })
    if (res.data?.code === 0) {
      detailData.value = res.data.data
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '获取服务详情失败'))
  } finally {
    detailLoading.value = false
  }
}

// 传包发版
const pkgInputRef = ref(null)
const pkgFile = ref(null)
const deploying = ref(false)
const deployOutput = ref('')
const deployForm = reactive({
  pkg_type: 'jar',
  target_path: '/opt/app/app.jar',
  restart_mode: 'service',
  service_name: '',
  restart_command: ''
})

const pkgAccept = computed(() => {
  if (deployForm.pkg_type === 'jar') return '.jar'
  if (deployForm.pkg_type === 'war') return '.war'
  return '.zip,.tar.gz,.tgz'
})

const targetPathPlaceholder = computed(() => {
  if (deployForm.pkg_type === 'jar') return '如：/opt/app/app.jar（或填目录 /opt/app/ 自动沿用上传文件名）'
  if (deployForm.pkg_type === 'war') return '如：/opt/tomcat/webapps/ROOT.war 或 /opt/tomcat/webapps/'
  return '如：/usr/share/nginx/html 或 /var/www/html（自动识别压缩包内 dist/ 层）'
})

const onPkgTypeChange = (t) => {
  pkgFile.value = null
  if (t === 'jar') {
    deployForm.target_path = '/opt/app/app.jar'
    deployForm.restart_mode = 'service'
    deployForm.restart_command = ''
  } else if (t === 'war') {
    deployForm.target_path = '/opt/tomcat/webapps/'
    deployForm.restart_mode = 'service'
    deployForm.restart_command = ''
  } else {
    deployForm.target_path = '/usr/share/nginx/html'
    deployForm.restart_mode = 'command'
    deployForm.restart_command = 'nginx -t && nginx -s reload'
  }
}

const onPkgFileChange = (e) => {
  const f = e?.target?.files?.[0]
  if (f) pkgFile.value = f
}

const formatFileMB = (bytes) => {
  if (bytes >= 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(2)} MB`
  return `${(bytes / 1024).toFixed(1)} KB`
}

const submitDeployPackage = async () => {
  if (!props.host?.id || !pkgFile.value) return
  deploying.value = true
  deployOutput.value = ''
  try {
    const fd = new FormData()
    fd.append('file', pkgFile.value)
    fd.append('pkg_type', deployForm.pkg_type)
    fd.append('target_path', deployForm.target_path.trim())
    if (deployForm.restart_mode === 'service') {
      fd.append('service_name', deployForm.service_name)
    } else if (deployForm.restart_mode === 'command') {
      fd.append('restart_command', deployForm.restart_command)
    }
    const res = await axios.post(`/api/v1/cmdb/hosts/${props.host.id}/deploy-package`, fd, {
      headers: { ...headers(), 'Content-Type': 'multipart/form-data' },
      timeout: 300000
    })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '发布更新成功')
      deployOutput.value = [res.data.data?.stdout, res.data.data?.stderr].filter(Boolean).join('\n')
      await fetchDeployBackups()
      if (deployForm.restart_mode === 'service') await fetchServices()
    } else {
      deployOutput.value = [res.data?.data?.stdout, res.data?.data?.stderr, res.data?.message].filter(Boolean).join('\n')
      ElMessage.error(res.data?.message || '发布更新失败')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '上传发包失败'))
  } finally {
    deploying.value = false
  }
}

// 历史备份与一键回滚
const backupsLoading = ref(false)
const deployBackups = ref([])

const fetchDeployBackups = async () => {
  if (!props.host?.id) return
  backupsLoading.value = true
  try {
    const res = await axios.get(`/api/v1/cmdb/hosts/${props.host.id}/deploy-backups`, { headers: headers(), timeout: 20000 })
    if (res.data?.code === 0) {
      deployBackups.value = res.data.data || []
    }
  } catch {
  } finally {
    backupsLoading.value = false
  }
}

const rollbackBackup = async (bak) => {
  try {
    const { value: targetPath } = await ElMessageBox.prompt(
      `确认将备份「${bak.name}」还原到以下路径并重启服务？`,
      '一键回滚确认',
      {
        inputValue: deployForm.target_path,
        confirmButtonText: '确认回滚',
        cancelButtonText: '取消',
        type: 'warning'
      }
    )
    if (!targetPath || !targetPath.trim()) return
    const res = await axios.post(`/api/v1/cmdb/hosts/${props.host.id}/deploy-rollback`, {
      backup_path: bak.path,
      target_path: targetPath.trim(),
      pkg_type: bak.name.endsWith('_frontend.tar.gz') ? 'frontend' : 'jar',
      service_name: deployForm.restart_mode === 'service' ? deployForm.service_name : '',
      restart_command: deployForm.restart_mode === 'command' ? deployForm.restart_command : ''
    }, { headers: headers(), timeout: 65000 })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '回滚成功')
      deployOutput.value = res.data.data?.output || '回滚完成'
    } else {
      ElMessage.error(res.data?.message || '回滚失败')
    }
  } catch {}
}

watch(() => props.modelValue, (open) => {
  if (open && props.host?.id) {
    activeTab.value = props.initialTab || 'systemd'
    deployOutput.value = ''
    pkgFile.value = null
    editingNginxPath.value = ''
    editingNginxContent.value = ''
    cronRunOutput.value = ''
    fetchServices()
    fetchDeployBackups()
    fetchNginxConfigs()
    fetchCrontab()
  }
})

// Nginx 配置可视化管理
const nginxLoading = ref(false)
const nginxSaving = ref(false)
const nginxVersion = ref('')
const nginxConfigs = ref([])
const editingNginxPath = ref('')
const editingNginxContent = ref('')
const nginxAutoReload = ref(true)

const fetchNginxConfigs = async () => {
  if (!props.host?.id) return
  nginxLoading.value = true
  try {
    const res = await axios.get(`/api/v1/cmdb/hosts/${props.host.id}/nginx/configs`, { headers: headers(), timeout: 25000 })
    if (res.data?.code === 0 && res.data.data) {
      nginxVersion.value = res.data.data.version || ''
      nginxConfigs.value = res.data.data.configs || []
    }
  } catch {
  } finally {
    nginxLoading.value = false
  }
}

const editNginxFile = async (filePath) => {
  editingNginxPath.value = filePath
  editingNginxContent.value = '正在加载...'
  try {
    const res = await axios.get(`/api/v1/cmdb/hosts/${props.host.id}/nginx/file`, {
      headers: headers(),
      params: { path: filePath },
      timeout: 20000
    })
    if (res.data?.code === 0) {
      editingNginxContent.value = res.data.data?.content || ''
    } else {
      ElMessage.error(res.data?.message || '读取配置失败')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '读取 Nginx 配置失败'))
  }
}

const openNewNginxConfig = () => {
  editingNginxPath.value = '/etc/nginx/conf.d/new_site.conf'
  editingNginxContent.value = `server {\n    listen 80;\n    server_name example.com;\n\n    location / {\n        proxy_pass http://127.0.0.1:8080;\n        proxy_set_header Host $host;\n        proxy_set_header X-Real-IP $remote_addr;\n    }\n}\n`
}

const saveNginxConfig = async () => {
  if (!editingNginxPath.value.trim()) return
  nginxSaving.value = true
  try {
    const res = await axios.post(`/api/v1/cmdb/hosts/${props.host.id}/nginx/save`, {
      path: editingNginxPath.value.trim(),
      content: editingNginxContent.value,
      reload: nginxAutoReload.value
    }, { headers: headers(), timeout: 35000 })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || 'Nginx 配置已保存')
      await fetchNginxConfigs()
    } else {
      ElMessage.error(res.data?.message || 'Nginx 语法预检未通过')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '保存 Nginx 配置失败'))
  } finally {
    nginxSaving.value = false
  }
}

// Crontab 定时任务管理
const cronLoading = ref(false)
const cronSaving = ref(false)
const cronItems = ref([])
const cronRunOutput = ref('')

const fetchCrontab = async () => {
  if (!props.host?.id) return
  cronLoading.value = true
  try {
    const res = await axios.get(`/api/v1/cmdb/hosts/${props.host.id}/crontab`, { headers: headers(), timeout: 20000 })
    if (res.data?.code === 0 && res.data.data) {
      cronItems.value = res.data.data.items || []
    }
  } catch {
  } finally {
    cronLoading.value = false
  }
}

const addCronRow = () => {
  cronItems.value.push({ enabled: true, schedule: '0 3 * * *', command: '', comment: '' })
}

const saveCrontab = async () => {
  cronSaving.value = true
  try {
    const res = await axios.post(`/api/v1/cmdb/hosts/${props.host.id}/crontab`, { items: cronItems.value }, { headers: headers(), timeout: 25000 })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || 'Crontab 已保存')
      await fetchCrontab()
    } else {
      ElMessage.error(res.data?.message || '保存失败')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '保存 Crontab 失败'))
  } finally {
    cronSaving.value = false
  }
}

const runCronOnce = async (row) => {
  if (!row.command?.trim()) {
    ElMessage.warning('请先填写执行命令')
    return
  }
  cronRunOutput.value = '正在试跑...'
  try {
    const res = await axios.post(`/api/v1/cmdb/hosts/${props.host.id}/crontab/run-once`, { command: row.command.trim() }, { headers: headers(), timeout: 50000 })
    if (res.data?.code === 0 && res.data.data) {
      const d = res.data.data
      cronRunOutput.value = `[状态: ${d.status}, 耗时: ${d.duration_ms}ms]\n${d.stdout || ''}${d.stderr ? '\n[STDERR]\n' + d.stderr : ''}`
      ElMessage.success(res.data.message || '试跑完成')
    } else {
      cronRunOutput.value = res.data?.message || '试跑失败'
      ElMessage.error(res.data?.message || '试跑失败')
    }
  } catch (err) {
    cronRunOutput.value = getErrorMessage(err, '试跑失败')
    ElMessage.error(cronRunOutput.value)
  }
}
</script>

<style scoped>
.svc-top-bar { display: flex; justify-content: space-between; align-items: center; gap: 10px; flex-wrap: wrap; margin-bottom: 12px; }
.svc-kpi-pills { display: flex; gap: 6px; flex-wrap: wrap; }
.pill { font-size: 11.5px; padding: 3px 9px; border-radius: 999px; background: var(--el-fill-color-light); color: var(--el-text-color-regular); font-weight: 500; }
.pill.is-ok { background: rgba(52, 199, 89, 0.14); color: #1f8a3c; }
.pill.is-err { background: rgba(255, 59, 48, 0.14); color: #d70015; }
.pill.is-info { background: rgba(0, 113, 227, 0.1); color: var(--el-color-primary); }
.svc-filters { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.cell-main { font-size: 13px; font-weight: 500; }
.cell-sub { font-size: 11.5px; color: var(--el-text-color-secondary); margin-top: 2px; }
.svc-ops { display: inline-flex; align-items: center; gap: 4px; flex-wrap: nowrap; }
.deploy-box { padding: 4px 2px; }
.deploy-log-box { margin-top: 12px; }
.deploy-log-title { font-size: 12px; font-weight: 600; margin-bottom: 6px; color: var(--el-text-color-secondary); }
.deploy-log-pre, .code-pre {
  margin: 0;
  padding: 12px;
  border-radius: 10px;
  background: #1c1c1e;
  color: #e5e5ea;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 12px;
  line-height: 1.5;
  max-height: 360px;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-all;
}
</style>
