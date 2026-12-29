<template>
  <el-card class="page-card">
    <template #header>
      <div class="header">
        <div>
          <div class="title">黑盒业务拨测</div>
          <div class="desc">定时探测对外 HTTP/HTTPS 接口与 TCP 端口可用性、状态码、关键字断言、延迟与 TLS 证书有效期</div>
        </div>
        <div class="actions">
          <el-button type="primary" icon="Plus" @click="openDialog()">新增拨测</el-button>
          <el-button icon="Refresh" :loading="loading" @click="fetchList">刷新</el-button>
        </div>
      </div>
    </template>

    <div class="kpi-grid">
      <div class="kpi-card">
        <div class="kpi-label">拨测目标总数</div>
        <div class="kpi-val">{{ summary.total || 0 }}</div>
      </div>
      <div class="kpi-card">
        <div class="kpi-label">健康在线</div>
        <div class="kpi-val is-ok">{{ summary.up || 0 }}</div>
      </div>
      <div class="kpi-card">
        <div class="kpi-label">异常告警</div>
        <div class="kpi-val" :class="(summary.down || 0) > 0 ? 'is-danger' : ''">{{ summary.down || 0 }}</div>
      </div>
      <div class="kpi-card">
        <div class="kpi-label">平均响应延迟</div>
        <div class="kpi-val is-blue">{{ summary.avg_latency_ms || 0 }} ms</div>
      </div>
    </div>

    <el-table :data="list" v-loading="loading" stripe style="width: 100%">
      <el-table-column label="名称 / 目标" min-width="240" show-overflow-tooltip>
        <template #default="{ row }">
          <div class="cell-main">{{ row.name }}</div>
          <div class="cell-sub">{{ row.target }}</div>
        </template>
      </el-table-column>
      <el-table-column label="类型" width="84" align="center">
        <template #default="{ row }">
          <el-tag size="small" :type="row.type === 'tcp' ? 'warning' : 'primary'" effect="light">{{ (row.type || 'http').toUpperCase() }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="当前状态" width="106">
        <template #default="{ row }">
          <el-tag v-if="row.last_status === 'up'" type="success" size="small" effect="light">正常 UP</el-tag>
          <el-tag v-else-if="row.last_status === 'down'" type="danger" size="small" effect="light">异常 DOWN</el-tag>
          <el-tag v-else type="info" size="small" effect="plain">待检测</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="状态码 / 延迟" width="136">
        <template #default="{ row }">
          <div class="cell-main">{{ row.last_latency_ms || 0 }} ms</div>
          <div class="cell-sub" v-if="row.type !== 'tcp'">HTTP {{ row.last_status_code || '-' }}</div>
        </template>
      </el-table-column>
      <el-table-column label="TLS 证书剩余" width="120" align="center">
        <template #default="{ row }">
          <el-tag v-if="row.last_cert_days !== undefined && row.last_cert_days !== null" size="small" :type="row.last_cert_days <= 15 ? 'danger' : row.last_cert_days <= 30 ? 'warning' : 'success'" effect="light">
            {{ row.last_cert_days }} 天
          </el-tag>
          <span v-else class="cell-sub">-</span>
        </template>
      </el-table-column>
      <el-table-column label="最近异常 / 检查时间" min-width="200" show-overflow-tooltip>
        <template #default="{ row }">
          <div v-if="row.last_error" style="color: #ff3b30; font-size: 12px;">{{ row.last_error }}</div>
          <div class="cell-sub">{{ formatTime(row.last_checked_at) }}</div>
        </template>
      </el-table-column>
      <el-table-column label="操作" width="210" fixed="right" align="center">
        <template #default="{ row }">
          <el-button link size="small" type="primary" @click="runNow(row)">立即拨测</el-button>
          <el-button link size="small" @click="openHistory(row)">历史</el-button>
          <el-button link size="small" @click="openDialog(row)">编辑</el-button>
          <el-button link size="small" type="danger" @click="removeTarget(row)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>

    <el-dialog v-model="dialogVisible" :title="form.id ? '编辑拨测目标' : '新增拨测目标'" width="520px" append-to-body>
      <el-form :model="form" label-width="100px">
        <el-form-item label="任务名称" required>
          <el-input v-model="form.name" placeholder="如：官网首页 / 支付回调接口" />
        </el-form-item>
        <el-form-item label="探测协议">
          <el-radio-group v-model="form.type">
            <el-radio value="http">HTTP / HTTPS</el-radio>
            <el-radio value="tcp">TCP 端口</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="目标地址" required>
          <el-input v-model="form.target" :placeholder="form.type === 'tcp' ? '如：121.40.187.202:3306' : '如：https://api.example.com/health'" />
        </el-form-item>
        <template v-if="form.type === 'http'">
          <el-form-item label="期望状态码">
            <el-input-number v-model="form.expected_code" :min="100" :max="599" />
          </el-form-item>
          <el-form-item label="关键字断言">
            <el-input v-model="form.keyword" placeholder="可选：响应正文必须包含的文字（如 ok）" />
          </el-form-item>
        </template>
        <el-form-item label="检测间隔(秒)">
          <el-input-number v-model="form.interval_sec" :min="30" :max="3600" :step="30" />
        </el-form-item>
        <el-form-item label="启用状态">
          <el-switch v-model="form.enabled" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="submitForm">保存并首次拨测</el-button>
      </template>
    </el-dialog>

    <el-drawer v-model="historyVisible" :title="`拨测历史 · ${activeTarget?.name || ''}`" size="620px" append-to-body>
      <el-table :data="historyList" v-loading="historyLoading" size="small" border>
        <el-table-column label="时间" width="165">
          <template #default="{ row }">{{ formatTime(row.checked_at) }}</template>
        </el-table-column>
        <el-table-column label="状态" width="84">
          <template #default="{ row }">
            <el-tag :type="row.status === 'up' ? 'success' : 'danger'" size="small">{{ row.status === 'up' ? 'UP' : 'DOWN' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="status_code" label="HTTP" width="70" />
        <el-table-column label="延迟" width="82">
          <template #default="{ row }">{{ row.latency_ms }} ms</template>
        </el-table-column>
        <el-table-column prop="error" label="错误信息" show-overflow-tooltip />
      </el-table>
    </el-drawer>
  </el-card>
</template>

<script setup>
import { ref, reactive, onMounted } from 'vue'
import axios from 'axios'
import { ElMessage, ElMessageBox } from 'element-plus'
import { getErrorMessage } from '@/utils/error'

const headers = () => ({ Authorization: `Bearer ${localStorage.getItem('token') || ''}` })
const loading = ref(false)
const list = ref([])
const summary = ref({})
const dialogVisible = ref(false)
const saving = ref(false)
const form = reactive({ id: '', name: '', type: 'http', target: '', method: 'GET', expected_code: 200, keyword: '', timeout_sec: 8, interval_sec: 60, enabled: true })

const historyVisible = ref(false)
const historyLoading = ref(false)
const historyList = ref([])
const activeTarget = ref(null)

const formatTime = (val) => val ? String(val).slice(0, 19).replace('T', ' ') : '-'

const fetchList = async () => {
  loading.value = true
  try {
    const res = await axios.get('/api/v1/cmdb/blackbox/targets', { headers: headers() })
    if (res.data?.code === 0 && res.data.data) {
      list.value = res.data.data.list || []
      summary.value = res.data.data.summary || {}
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '加载拨测列表失败'))
  } finally {
    loading.value = false
  }
}

const openDialog = (row = null) => {
  if (row) {
    Object.assign(form, { ...row })
  } else {
    Object.assign(form, { id: '', name: '', type: 'http', target: '', method: 'GET', expected_code: 200, keyword: '', timeout_sec: 8, interval_sec: 60, enabled: true })
  }
  dialogVisible.value = true
}

const submitForm = async () => {
  if (!form.target.trim()) {
    ElMessage.warning('请填写拨测目标地址')
    return
  }
  saving.value = true
  try {
    const res = form.id
      ? await axios.put(`/api/v1/cmdb/blackbox/targets/${form.id}`, { ...form }, { headers: headers() })
      : await axios.post('/api/v1/cmdb/blackbox/targets', { ...form }, { headers: headers(), timeout: 25000 })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '保存成功')
      dialogVisible.value = false
      await fetchList()
    } else {
      ElMessage.error(res.data?.message || '保存失败')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '保存拨测目标失败'))
  } finally {
    saving.value = false
  }
}

const runNow = async (row) => {
  try {
    const res = await axios.post(`/api/v1/cmdb/blackbox/targets/${row.id}/run`, {}, { headers: headers(), timeout: 25000 })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '拨测完成')
      await fetchList()
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '拨测失败'))
  }
}

const removeTarget = async (row) => {
  try {
    await ElMessageBox.confirm(`确认删除拨测目标「${row.name}」吗？`, '确认删除', { type: 'warning' })
    await axios.delete(`/api/v1/cmdb/blackbox/targets/${row.id}`, { headers: headers() })
    ElMessage.success('已删除')
    await fetchList()
  } catch {}
}

const openHistory = async (row) => {
  activeTarget.value = row
  historyVisible.value = true
  historyLoading.value = true
  try {
    const res = await axios.get(`/api/v1/cmdb/blackbox/targets/${row.id}/results`, { headers: headers() })
    historyList.value = res.data?.data || []
  } finally {
    historyLoading.value = false
  }
}

onMounted(fetchList)
</script>

<style scoped>
.header { display: flex; justify-content: space-between; align-items: center; gap: 12px; flex-wrap: wrap; }
.title { font-size: 18px; font-weight: 700; color: var(--el-text-color-primary); }
.desc { font-size: 12.5px; color: var(--el-text-color-secondary); margin-top: 3px; }
.actions { display: flex; gap: 8px; }
.kpi-grid { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 12px; margin-bottom: 16px; }
.kpi-card { padding: 14px 16px; border-radius: 14px; background: var(--el-fill-color-lighter); border: 1px solid var(--el-border-color-lighter); }
.kpi-label { font-size: 12px; color: var(--el-text-color-secondary); }
.kpi-val { font-size: 22px; font-weight: 700; margin-top: 4px; font-variant-numeric: tabular-nums; }
.kpi-val.is-ok { color: #34c759; }
.kpi-val.is-danger { color: #ff3b30; }
.kpi-val.is-blue { color: var(--el-color-primary); }
.cell-main { font-size: 13px; font-weight: 500; }
.cell-sub { font-size: 11.5px; color: var(--el-text-color-secondary); margin-top: 2px; }
</style>
