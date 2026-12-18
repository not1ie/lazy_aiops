<template>
  <el-card class="page-card">
    <div class="page-header">
      <div>
        <h2>集群管理</h2>
        <p class="page-desc">管理多集群接入、连接状态与基本信息。</p>
      </div>
      <div class="page-actions">
        <el-button type="primary" plain icon="Search" @click="openHostDiscoverDialog">从 CMDB 主机发现 K8s</el-button>
        <el-button type="primary" icon="Plus" @click="openCreate">新增集群</el-button>
        <el-button plain icon="Refresh" @click="fetchClusters">刷新</el-button>
      </div>
    </div>

    <div class="table-scroll">
      <el-table :fit="true" :data="clusters" v-loading="loading" stripe style="width: 100%">
      <el-table-column prop="name" label="名称" min-width="115" show-overflow-tooltip />
      <el-table-column prop="display_name" label="显示名" min-width="115" show-overflow-tooltip />
      <el-table-column prop="api_server" label="API Server" min-width="168" show-overflow-tooltip />
      <el-table-column prop="version" label="版本" width="96" />
      <el-table-column prop="status" label="状态" width="92" align="center">
        <template #default="scope">
          <el-tag :type="clusterStatusMeta(scope.row).type">
            {{ clusterStatusMeta(scope.row).text }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="最后检测" width="150" show-overflow-tooltip>
        <template #default="scope">{{ formatTime(scope.row.last_check_at) }}</template>
      </el-table-column>
      <el-table-column prop="status_reason" label="状态说明" min-width="130" show-overflow-tooltip />
      <el-table-column prop="description" label="描述" min-width="120" show-overflow-tooltip />
      <el-table-column label="操作" width="166" fixed="right" align="center">
        <template #default="scope">
          <el-button link size="small" type="primary" @click="openEdit(scope.row)">编辑</el-button>
          <el-button link size="small" type="success" :loading="testingId === scope.row.id" @click="testConnection(scope.row)">测试</el-button>
          <el-button link size="small" type="danger" @click="removeCluster(scope.row)">删除</el-button>
        </template>
      </el-table-column>
      </el-table>
    </div>

    <el-dialog append-to-body v-model="dialogVisible" :title="dialogTitle" width="680px">
      <el-alert
        type="info"
        :closable="false"
        show-icon
        style="margin-bottom: 16px"
        title="K8s 集群接入指南"
      >
        <template #default>
          <div style="font-size: 12px; line-height: 1.6; margin-top: 4px">
            <strong>推荐获取完整内嵌证书配置的 3 种方式：</strong><br />
            1. <strong>独立文件</strong>：复制 K8s Master 节点上的 <code>/etc/kubernetes/admin.conf</code> 内容并粘贴；<br />
            2. <strong>导出为内嵌证书 YAML</strong>：在节点执行 <code>kubectl config view --flatten</code> 导出包含证书数据的文本粘贴；<br />
            3. <strong>Token 模式</strong>：在 API Server 填入集群 URL（如 <code>https://192.168.10.100:6443</code>），并在 KubeConfig 框内直接粘贴 ServiceAccount 的 Bearer Token。
          </div>
        </template>
      </el-alert>
      <el-form :model="form" label-width="110px">
        <el-form-item label="名称">
          <el-input v-model="form.name" placeholder="例如: prod" />
        </el-form-item>
        <el-form-item label="显示名">
          <el-input v-model="form.display_name" placeholder="例如: 生产集群" />
        </el-form-item>
        <el-form-item label="API Server">
          <el-input v-model="form.api_server" placeholder="https://192.168.10.100:6443 (若配置中为 localhost 请务必在此填写)" />
        </el-form-item>
        <el-form-item label="KubeConfig">
          <el-input v-model="form.kubeconfig" type="textarea" :rows="7" placeholder="粘贴 admin.conf、flatten kubeconfig 内容或 Bearer Token" />
        </el-form-item>
        <el-form-item label="描述">
          <el-input v-model="form.description" type="textarea" :rows="2" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" @click="submitForm">保存</el-button>
      </template>
    </el-dialog>

    <!-- 从 CMDB 主机自动发现 K8s Master / Worker 节点并一键接入 -->
    <el-dialog append-to-body v-model="discoverVisible" title="从 CMDB 主机发现 K8s 节点与集群" width="840px">
      <div style="display: flex; gap: 8px; align-items: center; margin-bottom: 14px; flex-wrap: wrap;">
        <el-select
          v-model="discoverHostIds"
          multiple
          filterable
          collapse-tags
          collapse-tags-tooltip
          placeholder="选择指定主机（留空默认扫描全部已纳管主机）"
          style="flex: 1; min-width: 280px"
        >
          <el-option v-for="h in cmdbHosts" :key="h.id" :label="`${h.name} (${h.ip}:${h.port || 22})`" :value="h.id" />
        </el-select>
        <el-button type="primary" icon="Search" :loading="discovering" @click="runK8sHostDiscovery">
          识别 Master / Worker 节点
        </el-button>
      </div>

      <el-alert
        v-if="discoverSummary"
        type="info"
        :closable="false"
        show-icon
        :title="discoverSummary"
        style="margin-bottom: 12px;"
      />

      <el-table :data="discoverItems" v-loading="discovering" size="small" border max-height="380">
        <el-table-column label="主机 / IP" min-width="170">
          <template #default="{ row }">
            <div style="font-weight: 600;">{{ row.host_name }}</div>
            <div style="font-size: 11.5px; color: #64748b; font-family: var(--font-mono);">{{ row.host_ip }}:{{ row.host_port || 22 }}</div>
          </template>
        </el-table-column>
        <el-table-column label="识别角色" min-width="165">
          <template #default="{ row }">
            <el-tag
              :type="row.node_role === 'master' ? 'danger' : row.node_role === 'worker' ? 'warning' : 'info'"
              size="small"
              effect="light"
            >
              {{ row.node_role_label }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="K8s 版本 / 运行时" min-width="150">
          <template #default="{ row }">
            <div>{{ row.k8s_version || '-' }}</div>
            <div style="font-size: 11.5px; color: #64748b;">Runtime: {{ row.runtime || 'none' }}</div>
          </template>
        </el-table-column>
        <el-table-column label="集群信息 / 诊断" min-width="170">
          <template #default="{ row }">
            <span v-if="row.error" style="color: #dc2626; font-size: 12px;">{{ row.error }}</span>
            <span v-else-if="row.node_role === 'master'" style="font-size: 12px; color: #047857;">
              {{ row.has_kubeconfig ? `可读 KubeConfig（集群节点 ${row.cluster_nodes || '-'}）` : '未找到可读 admin.conf' }}
            </span>
            <span v-else-if="row.node_role === 'worker'" style="font-size: 12px; color: #b45309;">kubelet 运行中（工作节点）</span>
            <span v-else style="font-size: 12px; color: #94a3b8;">未运行 kubelet / apiserver</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="120" align="center">
          <template #default="{ row }">
            <el-button
              v-if="row.node_role === 'master' && row.has_kubeconfig"
              size="small"
              type="primary"
              :loading="importingHostId === row.host_id"
              @click="importClusterFromHost(row)"
            >
              一键接入集群
            </el-button>
            <span v-else style="color: #94a3b8; font-size: 12px;">-</span>
          </template>
        </el-table-column>
      </el-table>

      <template #footer>
        <el-button @click="discoverVisible = false">关闭</el-button>
      </template>
    </el-dialog>
  </el-card>
</template>

<script setup>
import { ref, onBeforeUnmount, onMounted } from 'vue'
import axios from 'axios'
import { ElMessage, ElMessageBox } from 'element-plus'
import { k8sClusterStatusMeta } from '@/utils/status'

const clusters = ref([])
const loading = ref(false)
const dialogVisible = ref(false)
const dialogTitle = ref('')
const isEdit = ref(false)
const currentId = ref('')
let autoRefreshTimer = null
const form = ref({
  name: '',
  display_name: '',
  api_server: '',
  kubeconfig: '',
  description: ''
})
const testingId = ref('')
const discoverVisible = ref(false)
const cmdbHosts = ref([])
const discoverHostIds = ref([])
const discovering = ref(false)
const discoverItems = ref([])
const discoverSummary = ref('')
const importingHostId = ref('')

const openHostDiscoverDialog = async () => {
  discoverVisible.value = true
  discoverItems.value = []
  discoverSummary.value = ''
  try {
    const res = await axios.get('/api/v1/cmdb/hosts', { headers: authHeaders() })
    cmdbHosts.value = res.data?.data || []
  } catch {}
}

const runK8sHostDiscovery = async () => {
  discovering.value = true
  try {
    const res = await axios.post('/api/v1/k8s/clusters/discover-hosts', { host_ids: discoverHostIds.value }, { headers: authHeaders(), timeout: 90000 })
    if (res.data?.code === 0) {
      discoverItems.value = res.data.data?.items || []
      discoverSummary.value = res.data.message || '探测完成'
    }
  } catch (e) {
    ElMessage.error(getErrorMessage(e, '扫描 K8s 主机节点失败'))
  } finally {
    discovering.value = false
  }
}

const importClusterFromHost = async (row) => {
  importingHostId.value = row.host_id
  try {
    const res = await axios.post('/api/v1/k8s/clusters/import-from-host', {
      host_id: row.host_id,
      name: `k8s-${row.host_name}`,
      display_name: `${row.host_name} 集群`,
      description: `从 CMDB Master 主机 ${row.host_name}(${row.host_ip}) 自动导入`
    }, { headers: authHeaders(), timeout: 30000 })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '集群导入成功')
      discoverVisible.value = false
      await fetchClusters()
    }
  } catch (e) {
    ElMessage.error(getErrorMessage(e, '导入 K8s 集群失败'))
  } finally {
    importingHostId.value = ''
  }
}

const authHeaders = () => ({ Authorization: `Bearer ${localStorage.getItem('token')}` })
const getErrorMessage = (err, fallback = '操作失败') => err?.response?.data?.message || err?.message || fallback
const clusterStatusMeta = (row) => k8sClusterStatusMeta(row, { staleMinutes: 5 })
const formatTime = (value) => {
  if (!value) return '-'
  const ts = new Date(value).getTime()
  if (Number.isNaN(ts)) return '-'
  return new Date(ts).toLocaleString()
}

const fetchClusters = async () => {
  if (loading.value) return
  loading.value = true
  try {
    const res = await axios.get('/api/v1/k8s/clusters', { headers: authHeaders(), params: { live: 1 } })
    clusters.value = res.data.data || []
  } catch (e) {
    ElMessage.error(getErrorMessage(e, '加载集群失败'))
  } finally {
    loading.value = false
  }
}

const openCreate = () => {
  isEdit.value = false
  dialogTitle.value = '新增集群'
  form.value = { name: '', display_name: '', api_server: '', kubeconfig: '', description: '' }
  dialogVisible.value = true
}

const openEdit = (row) => {
  isEdit.value = true
  dialogTitle.value = '编辑集群'
  currentId.value = row.id
  form.value = {
    name: row.name,
    display_name: row.display_name,
    api_server: row.api_server,
    kubeconfig: '',
    description: row.description
  }
  dialogVisible.value = true
}

const submitForm = async () => {
  try {
    const payload = {
      name: form.value.name,
      display_name: form.value.display_name,
      api_server: form.value.api_server,
      kube_config: form.value.kubeconfig,
      description: form.value.description
    }

    if (isEdit.value) {
      await axios.put(`/api/v1/k8s/clusters/${currentId.value}`, payload, { headers: authHeaders() })
      ElMessage.success('更新成功')
    } else {
      await axios.post('/api/v1/k8s/clusters', payload, { headers: authHeaders() })
      ElMessage.success('创建成功')
    }

    dialogVisible.value = false
    await fetchClusters()
  } catch (e) {
    ElMessage.error(getErrorMessage(e, '保存失败'))
  }
}

const testConnection = async (row) => {
  testingId.value = row.id
  try {
    const res = await axios.post(`/api/v1/k8s/clusters/${row.id}/test`, {}, { headers: authHeaders() })
    ElMessage.success(`连接成功: ${res.data.data.version}`)
  } catch (e) {
    const msg = e?.response?.data?.message || '测试失败，请检查 kubeconfig / API Server'
    ElMessage.error(msg)
  } finally {
    testingId.value = ''
    await fetchClusters()
  }
}

const removeCluster = async (row) => {
  try {
    await ElMessageBox.confirm(`确认删除集群 ${row.name} 吗？`, '提示', { type: 'warning' })
    await axios.delete(`/api/v1/k8s/clusters/${row.id}`, { headers: authHeaders() })
    ElMessage.success('删除成功')
    await fetchClusters()
  } catch (e) {
    if (e !== 'cancel') ElMessage.error(getErrorMessage(e, '删除失败'))
  }
}

onMounted(() => {
  fetchClusters()
  autoRefreshTimer = window.setInterval(() => {
    if (document.hidden || loading.value) return
    fetchClusters()
  }, 60 * 1000)
})

onBeforeUnmount(() => {
  if (autoRefreshTimer) {
    window.clearInterval(autoRefreshTimer)
    autoRefreshTimer = null
  }
})
</script>

<style scoped>
.page-card { max-width: 100%; margin: 0; }
.page-header { display: flex; align-items: flex-start; justify-content: space-between; margin-bottom: 16px; }
.page-desc { color: #606266; margin: 4px 0 0; }
.page-actions { display: flex; gap: 8px; }
.table-scroll { overflow-x: auto; }
</style>
