<template>
  <el-card class="page-card">
    <template #header>
      <div class="header">
        <div>
          <div class="title">自动备份中心</div>
          <div class="desc">统一编排 MySQL 数据库与 Linux 主机关键目录的每日定时备份，自动压缩归档并滚动保留最近 N 份</div>
        </div>
        <div class="actions">
          <el-button type="primary" icon="Plus" @click="openCreate">新增备份策略</el-button>
          <el-button icon="Refresh" :loading="loading" @click="fetchAll">刷新</el-button>
        </div>
      </div>
    </template>

    <el-tabs v-model="activeTab">
      <el-tab-pane :label="`备份策略 (${jobs.length})`" name="jobs">
        <el-table :data="jobs" v-loading="loading" stripe style="width: 100%">
          <el-table-column prop="name" label="策略名称" min-width="180" />
          <el-table-column label="类型" width="110">
            <template #default="{ row }">
              <el-tag size="small" :type="row.type === 'mysql' ? 'success' : 'primary'" effect="light">
                {{ row.type === 'mysql' ? 'MySQL 数据库' : '主机目录' }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="source_path" label="源路径 / 库名" min-width="180" show-overflow-tooltip />
          <el-table-column prop="backup_dir" label="归档目录" min-width="160" show-overflow-tooltip />
          <el-table-column label="计划 / 保留" width="130">
            <template #default="{ row }">每日 {{ row.daily_time || '03:00' }} · 留 {{ row.keep_count || 7 }} 份</template>
          </el-table-column>
          <el-table-column label="最近状态" width="130">
            <template #default="{ row }">
              <el-tag v-if="row.last_status === 'success'" type="success" size="small" effect="light">成功 ({{ row.last_file_size || '-' }})</el-tag>
              <el-tag v-else-if="row.last_status === 'failed'" type="danger" size="small" effect="light">失败</el-tag>
              <span v-else class="muted">尚未执行</span>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="160" fixed="right" align="center">
            <template #default="{ row }">
              <el-button link size="small" type="primary" :loading="runningId === row.id" @click="runNow(row)">立即备份</el-button>
              <el-button link size="small" type="danger" @click="deleteJob(row)">删除</el-button>
            </template>
          </el-table-column>
        </el-table>
      </el-tab-pane>

      <el-tab-pane :label="`执行历史 (${records.length})`" name="records">
        <el-table :data="records" v-loading="loading" stripe style="width: 100%">
          <el-table-column prop="job_name" label="策略名称" min-width="150" />
          <el-table-column prop="target" label="备份目标" min-width="180" show-overflow-tooltip />
          <el-table-column label="状态" width="84">
            <template #default="{ row }">
              <el-tag :type="row.status === 'success' ? 'success' : 'danger'" size="small">{{ row.status === 'success' ? '成功' : '失败' }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="file_size" label="大小" width="84" />
          <el-table-column prop="file_path" label="归档文件" min-width="220" show-overflow-tooltip />
          <el-table-column label="耗时" width="84">
            <template #default="{ row }">{{ row.duration_ms }} ms</template>
          </el-table-column>
          <el-table-column label="执行时间" width="160">
            <template #default="{ row }">{{ String(row.executed_at || '').slice(0, 19).replace('T', ' ') }}</template>
          </el-table-column>
        </el-table>
      </el-tab-pane>
    </el-tabs>

    <el-dialog v-model="dialogVisible" title="新增自动备份策略" width="540px" append-to-body>
      <el-form :model="form" label-width="104px">
        <el-form-item label="策略名称" required>
          <el-input v-model="form.name" placeholder="如：生产 Nginx 配置每日备份" />
        </el-form-item>
        <el-form-item label="备份类型">
          <el-radio-group v-model="form.type">
            <el-radio value="host_dir">Linux 主机目录 (tar.gz)</el-radio>
            <el-radio value="mysql">MySQL 数据库 (mysqldump)</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="执行主机" required>
          <el-select v-model="form.host_id" placeholder="选择主机" filterable style="width: 100%;">
            <el-option v-for="h in hosts" :key="h.id" :label="`${h.name} (${h.ip})`" :value="h.id" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="form.type === 'mysql'" label="数据库资产" required>
          <el-select v-model="form.database_id" placeholder="选择已纳管数据库" filterable style="width: 100%;">
            <el-option v-for="d in databases" :key="d.id" :label="`${d.name} (${d.host})`" :value="d.id" />
          </el-select>
        </el-form-item>
        <el-form-item :label="form.type === 'mysql' ? '数据库名' : '源目录路径'" required>
          <el-input v-model="form.source_path" :placeholder="form.type === 'mysql' ? '留空默认备份实例全部库' : '如：/etc/nginx 或 /opt/app/config'" />
        </el-form-item>
        <el-form-item label="备份归档目录">
          <el-input v-model="form.backup_dir" placeholder="/tmp/lazyops-backups" />
        </el-form-item>
        <el-form-item label="每日时间/保留">
          <div style="display: flex; gap: 10px; align-items: center;">
            <el-input v-model="form.daily_time" placeholder="03:00" style="width: 110px;" />
            <span style="font-size: 12px; color: var(--el-text-color-secondary);">保留份数</span>
            <el-input-number v-model="form.keep_count" :min="1" :max="90" style="width: 110px;" />
          </div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="submitCreate">保存策略</el-button>
      </template>
    </el-dialog>
  </el-card>
</template>

<script setup>
import { ref, reactive, onMounted } from 'vue'
import axios from 'axios'
import { ElMessage, ElMessageBox } from 'element-plus'
import { getErrorMessage } from '@/utils/error'

const headers = () => ({ Authorization: `Bearer ${localStorage.getItem('token') || ''}` })
const activeTab = ref('jobs')
const loading = ref(false)
const jobs = ref([])
const records = ref([])
const hosts = ref([])
const databases = ref([])
const runningId = ref('')
const dialogVisible = ref(false)
const saving = ref(false)

const form = reactive({
  name: '',
  type: 'host_dir',
  host_id: '',
  database_id: '',
  source_path: '/etc/nginx',
  backup_dir: '/tmp/lazyops-backups',
  daily_time: '03:00',
  keep_count: 7,
  enabled: true
})

const fetchAll = async () => {
  loading.value = true
  try {
    const [jRes, rRes, hRes, dRes] = await Promise.all([
      axios.get('/api/v1/cmdb/backups/jobs', { headers: headers() }),
      axios.get('/api/v1/cmdb/backups/records', { headers: headers() }),
      axios.get('/api/v1/cmdb/hosts', { headers: headers() }),
      axios.get('/api/v1/cmdb/databases', { headers: headers() })
    ])
    jobs.value = jRes.data?.data || []
    records.value = rRes.data?.data || []
    hosts.value = Array.isArray(hRes.data?.data) ? hRes.data.data : (hRes.data?.data?.list || [])
    databases.value = Array.isArray(dRes.data?.data) ? dRes.data.data : (dRes.data?.data?.list || [])
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '加载备份中心数据失败'))
  } finally {
    loading.value = false
  }
}

const openCreate = () => {
  Object.assign(form, { name: '', type: 'host_dir', host_id: hosts.value[0]?.id || '', database_id: databases.value[0]?.id || '', source_path: '/etc/nginx', backup_dir: '/tmp/lazyops-backups', daily_time: '03:00', keep_count: 7, enabled: true })
  dialogVisible.value = true
}

const submitCreate = async () => {
  if (!form.name.trim() || !form.host_id) {
    ElMessage.warning('请填写策略名称并选择执行主机')
    return
  }
  saving.value = true
  try {
    const res = await axios.post('/api/v1/cmdb/backups/jobs', { ...form }, { headers: headers() })
    if (res.data?.code === 0) {
      ElMessage.success('备份策略已创建')
      dialogVisible.value = false
      await fetchAll()
    } else {
      ElMessage.error(res.data?.message || '创建失败')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '创建备份策略失败'))
  } finally {
    saving.value = false
  }
}

const runNow = async (row) => {
  runningId.value = row.id
  try {
    const res = await axios.post(`/api/v1/cmdb/backups/jobs/${row.id}/run`, {}, { headers: headers(), timeout: 180000 })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '备份成功')
      await fetchAll()
    } else {
      ElMessage.error(res.data?.message || '备份失败')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '立即备份失败'))
  } finally {
    runningId.value = false
  }
}

const deleteJob = async (row) => {
  try {
    await ElMessageBox.confirm(`确认删除备份策略「${row.name}」吗？`, '确认删除', { type: 'warning' })
    await axios.delete(`/api/v1/cmdb/backups/jobs/${row.id}`, { headers: headers() })
    ElMessage.success('已删除')
    await fetchAll()
  } catch {}
}

onMounted(fetchAll)
</script>

<style scoped>
.header { display: flex; justify-content: space-between; align-items: center; gap: 12px; flex-wrap: wrap; }
.title { font-size: 18px; font-weight: 700; color: var(--el-text-color-primary); }
.desc { font-size: 12.5px; color: var(--el-text-color-secondary); margin-top: 3px; }
.actions { display: flex; gap: 8px; }
.muted { font-size: 12px; color: var(--el-text-color-secondary); }
</style>
