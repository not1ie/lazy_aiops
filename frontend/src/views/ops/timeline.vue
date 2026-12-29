<template>
  <el-card class="page-card">
    <template #header>
      <div class="header">
        <div>
          <div class="title">全局运维变更时间线</div>
          <div class="desc">自动汇聚应用发布、DNS 变更、云资源续费、ESXi 虚拟化、主机与数据库操作，故障时 10 秒定位「刚才谁动过什么」</div>
        </div>
        <div class="actions">
          <el-select v-model="filters.category" placeholder="全部分类" clearable style="width: 132px;" @change="fetchTimeline">
            <el-option label="应用发布" value="release" />
            <el-option label="DNS 解析" value="dns" />
            <el-option label="云资源与续费" value="renewal" />
            <el-option label="主机操作" value="host" />
            <el-option label="ESXi 虚拟化" value="esxi" />
            <el-option label="数据库变更" value="database" />
          </el-select>
          <el-select v-model="filters.days" style="width: 112px;" @change="fetchTimeline">
            <el-option label="近 1 天" :value="1" />
            <el-option label="近 7 天" :value="7" />
            <el-option label="近 30 天" :value="30" />
          </el-select>
          <el-input v-model="filters.keyword" placeholder="搜索操作人 / 目标 / 动作" clearable style="width: 220px;" @clear="fetchTimeline" @keyup.enter="fetchTimeline" />
          <el-button icon="Refresh" :loading="loading" @click="fetchTimeline">刷新</el-button>
        </div>
      </div>
    </template>

    <div v-loading="loading">
      <el-empty v-if="!loading && items.length === 0" description="所选时间范围内暂无变更记录" />
      <el-timeline v-else>
        <el-timeline-item
          v-for="ev in items"
          :key="ev.id"
          :timestamp="ev.time_str"
          :type="ev.status === 'failed' ? 'danger' : ev.status === 'success' ? 'primary' : 'info'"
          placement="top"
        >
          <div class="tl-card">
            <div class="tl-top">
              <el-tag size="small" :type="catTag(ev.category)" effect="light">{{ catLabel(ev.category) }}</el-tag>
              <span class="tl-action">{{ ev.action }}</span>
              <span class="tl-op">操作人：{{ ev.operator }}</span>
              <el-tag v-if="ev.status === 'failed'" size="small" type="danger" effect="plain">异常</el-tag>
            </div>
            <div class="tl-target">目标：<code>{{ ev.target }}</code></div>
            <div v-if="ev.detail" class="tl-detail">{{ ev.detail }}</div>
          </div>
        </el-timeline-item>
      </el-timeline>
    </div>
  </el-card>
</template>

<script setup>
import { ref, reactive, onMounted } from 'vue'
import axios from 'axios'
import { ElMessage } from 'element-plus'
import { getErrorMessage } from '@/utils/error'

const headers = () => ({ Authorization: `Bearer ${localStorage.getItem('token') || ''}` })
const loading = ref(false)
const items = ref([])
const filters = reactive({ category: '', days: 7, keyword: '' })

const catLabel = (c) => ({ release: '应用发布', dns: 'DNS 解析', renewal: '云资源', host: '主机管理', esxi: 'ESXi 虚拟化', database: '数据库', system: '系统操作' }[c] || c)
const catTag = (c) => ({ release: 'primary', dns: 'success', renewal: 'warning', host: 'info', esxi: 'primary', database: 'danger' }[c] || 'info')

const fetchTimeline = async () => {
  loading.value = true
  try {
    const res = await axios.get('/api/v1/cmdb/change-timeline', { headers: headers(), params: { ...filters } })
    if (res.data?.code === 0 && res.data.data) {
      items.value = res.data.data.items || []
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '加载变更时间线失败'))
  } finally {
    loading.value = false
  }
}

onMounted(fetchTimeline)
</script>

<style scoped>
.header { display: flex; justify-content: space-between; align-items: center; gap: 12px; flex-wrap: wrap; }
.title { font-size: 18px; font-weight: 700; color: var(--el-text-color-primary); }
.desc { font-size: 12.5px; color: var(--el-text-color-secondary); margin-top: 3px; }
.actions { display: flex; gap: 8px; flex-wrap: wrap; align-items: center; }
.tl-card { padding: 10px 14px; border-radius: 12px; background: var(--el-fill-color-lighter); border: 1px solid var(--el-border-color-lighter); }
.tl-top { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.tl-action { font-size: 13.5px; font-weight: 600; color: var(--el-text-color-primary); }
.tl-op { font-size: 12px; color: var(--el-text-color-secondary); margin-left: auto; }
.tl-target { font-size: 12px; color: var(--el-text-color-regular); margin-top: 6px; }
.tl-detail { font-size: 12px; color: var(--el-text-color-secondary); margin-top: 4px; word-break: break-word; }
</style>
