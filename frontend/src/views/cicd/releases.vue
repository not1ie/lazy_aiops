<template>
  <el-card class="page-card">
    <template #header>
      <div class="header">
        <div>
          <div class="title">发布管理</div>
          <div class="desc">发布计划与记录</div>
        </div>
        <div class="actions">
          <el-button type="primary" icon="Plus" @click="openCreate">新增发布</el-button>
          <el-button icon="Refresh" @click="fetchData">刷新</el-button>
        </div>
      </div>
    </template>

    <el-table :fit="true" :data="releases" v-loading="loading" stripe style="width: 100%">
      <el-table-column prop="name" label="名称" min-width="130" show-overflow-tooltip />
      <el-table-column prop="pipeline_name" label="流水线" min-width="130" show-overflow-tooltip />
      <el-table-column prop="version" label="版本" width="104" show-overflow-tooltip />
      <el-table-column prop="environment" label="环境" width="84" />
      <el-table-column prop="status" label="状态" width="96">
        <template #default="{ row }">
          <StatusBadge v-bind="releaseStatusBadge(row)" />
        </template>
      </el-table-column>
      <el-table-column prop="release_at" label="发布时间" width="156" show-overflow-tooltip />
      <el-table-column prop="operator" label="操作人" width="96" show-overflow-tooltip />
      <el-table-column label="操作" width="190" fixed="right" align="center" class-name="action-col">
        <template #default="{ row }">
          <div class="release-row-actions">
            <el-button link size="small" type="warning" @click="handleRollback(row)">一键回滚</el-button>
            <el-button link size="small" type="primary" @click="openEdit(row)">编辑</el-button>
            <el-button link size="small" type="danger" @click="handleDelete(row)">删除</el-button>
          </div>
        </template>
      </el-table-column>
    </el-table>
  </el-card>

  <el-dialog append-to-body v-model="dialogVisible" :title="isEdit ? '编辑发布' : '新增发布'" width="600px" @closed="handleDialogClosed">
    <el-form :model="form" label-width="100px">
      <el-form-item label="名称" required>
        <el-input v-model="form.name" />
      </el-form-item>
      <el-form-item label="流水线" required>
        <el-select v-model="form.pipeline_id" style="width: 100%" @change="syncPipelineName">
          <el-option v-for="pipe in pipelines" :key="pipe.id" :label="pipe.name" :value="pipe.id" />
        </el-select>
      </el-form-item>
      <el-form-item label="版本">
        <el-input v-model="form.version" placeholder="v1.0.0" />
      </el-form-item>
      <el-form-item label="环境">
        <el-select v-model="form.environment" style="width: 100%">
          <el-option label="开发" value="dev" />
          <el-option label="测试" value="test" />
          <el-option label="生产" value="prod" />
        </el-select>
      </el-form-item>
      <el-form-item label="状态">
        <el-select v-model="form.status" style="width: 100%">
          <el-option label="待发布" :value="0" />
          <el-option label="已发布" :value="1" />
          <el-option label="已回滚" :value="2" />
          <el-option label="失败" :value="3" />
        </el-select>
      </el-form-item>
      <el-form-item label="备注">
        <el-input v-model="form.notes" type="textarea" :rows="3" />
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="dialogVisible = false">取消</el-button>
      <el-button type="primary" :loading="saving" @click="saveRelease">保存</el-button>
    </template>
  </el-dialog>
</template>

<script setup>
import { ref, reactive, onMounted } from 'vue'
import axios from 'axios'
import { ElMessage, ElMessageBox } from 'element-plus'
import StatusBadge from '@/components/common/StatusBadge.vue'

const releases = ref([])
const pipelines = ref([])
const loading = ref(false)
const saving = ref(false)
const dialogVisible = ref(false)
const isEdit = ref(false)
const currentId = ref('')

const form = reactive({
  name: '',
  pipeline_id: '',
  pipeline_name: '',
  version: '',
  environment: 'dev',
  status: 0,
  notes: ''
})

const resetForm = () => {
  Object.assign(form, {
    name: '',
    pipeline_id: '',
    pipeline_name: '',
    version: '',
    environment: 'dev',
    status: 0,
    notes: ''
  })
}

const headers = () => ({ Authorization: `Bearer ${localStorage.getItem('token')}` })

const getErrorMessage = (error, fallback) => {
  if (error?.response?.data?.message) return error.response.data.message
  if (error?.message) return error.message
  return fallback
}

const fetchPipelines = async () => {
  try {
    const res = await axios.get('/api/v1/cicd/pipelines', { headers: headers() })
    if (res.data.code === 0) {
      pipelines.value = res.data.data
    }
  } catch (error) {
    ElMessage.error(getErrorMessage(error, '加载流水线失败'))
  }
}

const fetchData = async () => {
  loading.value = true
  try {
    const res = await axios.get('/api/v1/cicd/releases', { headers: headers() })
    if (res.data.code === 0) {
      releases.value = res.data.data
    }
  } catch (error) {
    ElMessage.error(getErrorMessage(error, '加载失败'))
  } finally {
    loading.value = false
  }
}

const syncPipelineName = () => {
  const pipe = pipelines.value.find((item) => item.id === form.pipeline_id)
  form.pipeline_name = pipe ? pipe.name : ''
}

const openCreate = async () => {
  await fetchPipelines()
  isEdit.value = false
  currentId.value = ''
  resetForm()
  dialogVisible.value = true
}

const openEdit = async (row) => {
  await fetchPipelines()
  isEdit.value = true
  currentId.value = row.id
  Object.assign(form, row)
  dialogVisible.value = true
}

const handleDialogClosed = () => {
  isEdit.value = false
  currentId.value = ''
  resetForm()
}

const saveRelease = async () => {
  if (!form.name || !form.pipeline_id) {
    ElMessage.warning('请填写名称和流水线')
    return
  }
  saving.value = true
  try {
    const url = isEdit.value ? `/api/v1/cicd/releases/${currentId.value}` : '/api/v1/cicd/releases'
    const method = isEdit.value ? 'put' : 'post'
    const res = await axios({ url, method, data: form, headers: headers() })
    if (res.data.code === 0) {
      ElMessage.success(isEdit.value ? '更新成功' : '创建成功')
      dialogVisible.value = false
      await fetchData()
    }
  } catch (error) {
    ElMessage.error(getErrorMessage(error, '保存失败'))
  } finally {
    saving.value = false
  }
}

const handleDelete = async (row) => {
  try {
    await ElMessageBox.confirm(`确定删除“${row.name}”吗？`, '提示', { type: 'warning' })
    await axios.delete(`/api/v1/cicd/releases/${row.id}`, { headers: headers() })
    ElMessage.success('删除成功')
    await fetchData()
  } catch (error) {
    if (error !== 'cancel' && error !== 'close') {
      ElMessage.error(getErrorMessage(error, '删除失败'))
    }
  }
}

const handleRollback = async (row) => {
  try {
    await ElMessageBox.confirm(`确认要将 [${row.name || row.version}] 一键秒级回滚至上一个稳定版本吗？`, '一键回滚确认', {
      confirmButtonText: '确认回滚',
      cancelButtonText: '取消',
      type: 'warning'
    })
    const res = await axios.post(`/api/v1/cicd/releases/${row.id}/rollback`, {}, { headers: headers() })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '已成功触发回滚')
      await fetchData()
    }
  } catch (e) {
    if (e !== 'cancel' && e !== 'close') {
      ElMessage.error(e?.response?.data?.message || '触发回滚失败')
    }
  }
}

const statusLabel = (status) => {
  const map = { 0: '待发布', 1: '已发布', 2: '已回滚', 3: '失败' }
  return map[status] || '未知'
}

const statusType = (status) => {
  if (status === 1) return 'success'
  if (status === 0) return 'warning'
  if (status === 2) return 'info'
  return 'danger'
}

const releaseStatusBadge = (row) => ({
  text: statusLabel(row?.status),
  type: statusType(row?.status),
  source: '发布中心',
  checkAt: row?.release_at || row?.updated_at || row?.created_at || '',
  reason: row?.environment ? `环境: ${row.environment}` : '发布状态'
})

onMounted(async () => {
  await fetchPipelines()
  await fetchData()
})
</script>

<style scoped>
.page-card { max-width: 100%; margin: 0; }
.header { display: flex; justify-content: space-between; align-items: center; }
.title { font-size: 18px; font-weight: 600; }
.desc { color: #909399; margin-top: 4px; }
.actions { display: flex; gap: 8px; }
.release-row-actions { display: inline-flex; align-items: center; justify-content: center; gap: 4px; white-space: nowrap; }
:deep(.action-col .cell) { padding: 0 4px !important; overflow: visible !important; text-overflow: clip !important; }
</style>
