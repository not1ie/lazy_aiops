<template>
  <div class="layout-wrapper">
    <!-- Main Central App Window Frame (MANGOS Reference Style) -->
    <el-container class="layout-container" v-loading="loading">
      <!-- Integrated Left Sidebar (Linear / Cloudflare Sectioned Control Nav) -->
      <el-aside :width="isCollapsed ? '60px' : '228px'" class="aside" :class="{ 'is-collapsed': isCollapsed }">
        <!-- Brand Header -->
        <div class="logo" @click="router.push('/dashboard')" title="LazyOps 运行总览">
          <div class="brand-mark">
            <svg viewBox="0 0 28 28" fill="none" xmlns="http://www.w3.org/2000/svg" class="brand-svg">
              <rect width="28" height="28" rx="6" fill="currentColor" />
              <path d="M9.5 8.5V18.5H18.5" stroke="var(--brand-mark-fg)" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round" />
              <circle cx="17.5" cy="11" r="2.2" fill="#0066FF" />
            </svg>
          </div>
          <span v-show="!isCollapsed" class="logo-brand-title">LazyOps</span>
        </div>

        <nav class="nav-scroll" aria-label="主导航">
          <template v-for="menu in menuData" :key="menu.index">
            <!-- Top-level single item (Dashboard) -->
            <template v-if="!menu.children || menu.children.length === 0">
              <el-tooltip v-if="isCollapsed" :content="menu.title" placement="right">
                <button
                  type="button"
                  class="nav-item is-top"
                  :class="{ 'is-active': activeMenuIndex === menu.index }"
                  @click="handleSelect(menu.index)"
                >
                  <el-icon v-if="menu.icon"><component :is="menu.icon" /></el-icon>
                </button>
              </el-tooltip>
              <button
                v-else
                type="button"
                class="nav-item is-top"
                :class="{ 'is-active': activeMenuIndex === menu.index }"
                @click="handleSelect(menu.index)"
              >
                <el-icon v-if="menu.icon"><component :is="menu.icon" /></el-icon>
                <span class="nav-item-label">{{ menu.title }}</span>
              </button>
            </template>

            <!-- Sectioned group -->
            <div v-else class="nav-group">
              <el-popover
                v-if="isCollapsed"
                placement="right-start"
                trigger="hover"
                :width="176"
                :show-arrow="false"
                :offset="10"
                popper-class="nav-collapsed-popover"
              >
                <template #reference>
                  <button
                    type="button"
                    class="nav-item is-collapsed-group"
                    :class="{ 'is-group-active': isGroupActive(menu) }"
                  >
                    <el-icon v-if="menu.icon"><component :is="menu.icon" /></el-icon>
                  </button>
                </template>
                <div class="nav-pop-title">{{ menu.title }}</div>
                <button
                  v-for="child in menu.children"
                  :key="child.index"
                  type="button"
                  class="nav-pop-item"
                  :class="{ 'is-active': activeMenuIndex === child.index }"
                  @click="handleSelect(child.index)"
                >
                  {{ child.title }}
                </button>
              </el-popover>

              <template v-else>
                <button
                  type="button"
                  class="nav-group-header"
                  :class="{ 'is-open': isGroupOpen(menu.index), 'is-group-active': isGroupActive(menu) }"
                  @click="toggleGroup(menu.index)"
                >
                  <span class="nav-group-left">
                    <el-icon v-if="menu.icon" class="nav-group-icon"><component :is="menu.icon" /></el-icon>
                    <span>{{ menu.title }}</span>
                  </span>
                  <el-icon class="nav-group-arrow"><ArrowRight /></el-icon>
                </button>
                <div v-show="isGroupOpen(menu.index)" class="nav-group-list">
                  <button
                    v-for="child in menu.children"
                    :key="child.index"
                    type="button"
                    class="nav-item is-child"
                    :class="{ 'is-active': activeMenuIndex === child.index }"
                    @click="handleSelect(child.index)"
                  >
                    <span class="nav-item-label">{{ child.title }}</span>
                  </button>
                </div>
              </template>
            </div>
          </template>
        </nav>

        <!-- Bottom Command Palette Trigger -->
        <div class="sidebar-footer">
          <el-tooltip v-if="isCollapsed" content="快捷命令面板 (⌘K)" placement="right">
            <button type="button" class="sidebar-cmd-btn is-icon-only" @click="commandPaletteRef?.open()">
              <el-icon><Search /></el-icon>
            </button>
          </el-tooltip>
          <button v-else type="button" class="sidebar-cmd-btn" @click="commandPaletteRef?.open()">
            <span class="sidebar-cmd-left">
              <el-icon><Promotion /></el-icon>
              <span>快捷命令</span>
            </span>
            <kbd class="sidebar-cmd-kbd">⌘K</kbd>
          </button>
        </div>
      </el-aside>

      <!-- Main Container Right Panel -->
      <el-container class="right-panel">
        <el-header class="header">
          <div class="header-left">
            <el-button class="icon-btn collapse-btn" :icon="isCollapsed ? 'Expand' : 'Fold'" @click="isCollapsed = !isCollapsed" />
            <nav class="header-breadcrumb" aria-label="当前位置">
              <span v-if="currentParentTitle" class="bc-parent">{{ currentParentTitle }}</span>
              <span v-if="currentParentTitle" class="bc-sep">/</span>
              <transition name="title-fade" mode="out-in">
                <span class="page-title-label" :key="currentTitle">{{ currentTitle }}</span>
              </transition>
            </nav>
          </div>

          <div class="header-right">
            <!-- Global Command Search -->
            <button type="button" class="search-spotlight-btn" @click="commandPaletteRef?.open()">
              <el-icon><Search /></el-icon>
              <span class="spotlight-placeholder">搜索资产、命令或页面...</span>
              <kbd class="spotlight-kbd">⌘K</kbd>
            </button>

            <!-- AI Copilot Trigger -->
            <button
              type="button"
              class="ai-copilot-trigger"
              title="智能运维助手 (Alt+A)"
              @click="copilotDockRef?.toggleDrawer()"
            >
              <el-icon><MagicStick /></el-icon>
              <span class="ai-trigger-label">AI 助手</span>
              <kbd class="ai-trigger-kbd">⌥A</kbd>
            </button>

            <!-- Theme Toggle Button -->
            <button
              type="button"
              class="header-icon-btn"
              :title="isDark ? '切换至浅色模式' : '切换至深色模式'"
              :aria-label="isDark ? '切换至浅色模式' : '切换至深色模式'"
              @click="toggleTheme"
            >
              <el-icon class="theme-toggle-icon" :class="{ 'is-dark': isDark }">
                <Sunny v-if="isDark" />
                <Moon v-else />
              </el-icon>
            </button>

            <!-- Alert Center Button -->
            <button type="button" class="header-icon-btn" @click="router.push('/alert/events')" title="告警事件中心">
              <el-icon><Bell /></el-icon>
            </button>

            <el-dropdown trigger="click" @command="handleUserCommand">
              <div class="user-chip" :title="username">
                <span class="user-avatar-mono">{{ (username || 'A').slice(0, 1).toUpperCase() }}</span>
                <span class="user-name-label">{{ username }}</span>
              </div>
              <template #dropdown>
                <el-dropdown-menu>
                  <el-dropdown-item command="password">修改密码</el-dropdown-item>
                  <el-dropdown-item command="logout" divided>退出登录</el-dropdown-item>
                </el-dropdown-menu>
              </template>
            </el-dropdown>
          </div>
        </el-header>

        <el-main class="main">
          <router-view v-slot="{ Component, route }">
            <transition name="app-route-fade" mode="out-in">
              <div class="route-view-stage" :key="route.fullPath">
                <component :is="Component" />
              </div>
            </transition>
          </router-view>
        </el-main>
      </el-container>

      <el-dialog v-model="changePasswordVisible" title="修改密码" width="480px">
        <el-form :model="passwordForm" label-width="100px" label-position="top">
          <el-form-item label="旧密码">
            <el-input v-model="passwordForm.old" type="password" show-password />
          </el-form-item>
          <el-form-item label="新密码">
            <el-input v-model="passwordForm.new" type="password" show-password />
          </el-form-item>
          <el-form-item label="确认新密码">
            <el-input v-model="passwordForm.confirm" type="password" show-password />
          </el-form-item>
        </el-form>
        <template #footer>
          <el-button @click="changePasswordVisible = false">取消</el-button>
          <el-button type="primary" :loading="changePasswordSubmitting" @click="submitChangePassword">确认修改</el-button>
        </template>
      </el-dialog>

      <GlobalSearch v-model="globalSearchVisible" />
      <GlobalCommandPalette ref="commandPaletteRef" />
      <LazyCopilotDock ref="copilotDockRef" :hide-floating-button="true" />
    </el-container>
  </div>
</template>

<script setup>
import { computed, onMounted, ref, reactive, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { useTheme } from '@/utils/theme'
import axios from 'axios'
import GlobalCommandPalette from '@/components/GlobalCommandPalette.vue'
import LazyCopilotDock from '@/components/LazyCopilotDock.vue'
import GlobalSearch from '@/components/common/GlobalSearch.vue'

const route = useRoute()
const router = useRouter()
const { isDark, toggleTheme } = useTheme()

const isCollapsed = ref(false)
const globalSearchVisible = ref(false)
const commandPaletteRef = ref(null)
const copilotDockRef = ref(null)
const loading = ref(false)
const changePasswordVisible = ref(false)
const changePasswordSubmitting = ref(false)
const passwordForm = reactive({ old: '', new: '', confirm: '' })

const username = ref('Admin')
const roleCode = ref(localStorage.getItem('role_code') || '')

const currentTitle = computed(() => {
  return route.meta?.title || '仪表盘'
})

const currentParentTitle = computed(() => {
  const path = route.path
  for (const menu of menuData.value) {
    if (menu.children && menu.children.some((c) => c.index === path)) {
      return menu.title
    }
  }
  return ''
})

const menuData = computed(() => {
  const allMenus = [
    { index: '/dashboard', title: '仪表盘', icon: 'Menu', perm: 'dashboard' },
    { 
      index: 'asset', title: '资产管理', icon: 'Coin', perm: 'cmdb',
      children: [
        { index: '/host', title: '主机管理', perm: 'cmdb' },
        { index: '/cmdb/credential', title: '凭据管理', perm: 'cmdb' },
        { index: '/cmdb/database', title: '数据库资产', perm: 'cmdb' },
        { index: '/cmdb/cloud', title: '云资源', perm: 'cmdb' },
        { index: '/esxi', title: '虚拟化 (ESXi)', perm: 'cmdb' },
        { index: '/cmdb/network-devices', title: '网络与防火墙', perm: 'cmdb' },
        { index: '/cmdb/topology', title: '服务拓扑', perm: 'cmdb' },
        { index: '/jump/assets', title: '堡垒机接入', perm: 'jump:asset' }
      ]
    },
    {
      index: 'k8s', title: '集群管理', icon: 'Platform', perm: 'k8s',
      children: [
        { index: '/k8s/clusters', title: 'K8s集群', perm: 'k8s' },
        { index: '/docker', title: 'Docker容器', perm: 'docker' },
        { index: '/k8s/workloads', title: '工作负载', perm: 'k8s' },
        { index: '/k8s/pods', title: 'Pods', perm: 'k8s' },
        { index: '/k8s/services', title: '服务发现', perm: 'k8s' }
      ]
    },
    {
      index: 'delivery', title: '应用发布', icon: 'Position', perm: 'cicd',
      children: [
        { index: '/cicd/pipelines', title: '流水线', perm: 'cicd' },
        { index: '/cicd/releases', title: '发布管理', perm: 'cicd' }
      ]
    },
    {
      index: 'monitor', title: '监控中心', icon: 'Histogram', perm: 'monitor',
      children: [
        { index: '/monitor/hosts', title: '主机监控', perm: 'monitor' },
        { index: '/ops/blackbox', title: '业务拨测', perm: 'cmdb' },
        { index: '/monitor/metrics', title: '数据源配置', perm: 'monitor' },
        { index: '/alert/events', title: '告警事件', perm: 'alert' },
        { index: '/alert/history', title: '告警复盘', perm: 'alert' },
        { index: '/remediation/logs', title: '故障自愈', perm: 'remediation' },
        { index: '/oncall/schedules', title: '值班排班', perm: 'oncall' },
        { index: '/notify/channels', title: '通知渠道', perm: 'notify' },
        { index: '/domain/ssl', title: '域名证书', perm: 'domain' }
      ]
    },
    {
      index: 'log', title: '日志中心', icon: 'Document', perm: 'log',
      children: [
        { index: '/log/query', title: '日志查询', perm: 'log' },
        { index: '/log/library', title: '日志库', perm: 'log' },
        { index: '/log/alerts', title: '日志告警', perm: 'log' },
        { index: '/log/permissions', title: '日志权限', perm: 'log' }
      ]
    },
    {
      index: 'task', title: '作业任务', icon: 'Cpu', perm: 'task',
      children: [
        { index: '/executor', title: '批量执行', perm: 'executor' },
        { index: '/task/schedules', title: '任务调度', perm: 'task' },
        { index: '/ops/backups', title: '自动备份', perm: 'cmdb' },
        { index: '/ops/timeline', title: '变更时间线', perm: 'cmdb' },
        { index: '/workorder/orders', title: '运维工单', perm: 'workorder' },
        { index: '/workflow/workflows', title: '运维编排', perm: 'workflow' },
        { index: '/ansible/playbooks', title: 'Ansible管理', perm: 'ansible' },
        { index: '/sqlaudit/requests', title: 'SQL审计', perm: 'sqlaudit' }
      ]
    },
    {
      index: 'ai', title: 'AIOps智能', icon: 'MagicStick', perm: 'ai',
      children: [
        { index: '/ai/assistant', title: 'AI智能助手', perm: 'ai' },
        { index: '/ai/config', title: '模型接入配置', perm: 'ai' },
        { index: '/ai/ops', title: '故障诊断', perm: 'ai' },
        { index: '/knowledge/docs', title: 'AI知识库', perm: 'knowledge' },
        { index: '/ai-skills', title: 'AI技能管理', perm: 'ai' }
      ]
    },
    {
      index: 'system', title: '系统管理', icon: 'Setting', perm: 'system',
      children: [
        { index: '/system/users', title: '用户管理', perm: 'system:user' },
        { index: '/system/roles', title: '角色管理', perm: 'system:role' },
        { index: '/system/menus', title: '权限管理', perm: 'system:permission' },
        { index: '/cost/overview', title: '成本分析', perm: 'cost' }
      ]
    }
  ]

  let perms = []
  try {
    perms = JSON.parse(localStorage.getItem('permissions') || '[]')
    if (!Array.isArray(perms)) perms = []
  } catch (e) {
    perms = []
  }
  
  const hasPerm = (code) => {
    if (!code) return true
    if (roleCode.value === 'admin') return true
    try {
      const userStr = localStorage.getItem('user_info')
      if (userStr) {
        const user = JSON.parse(userStr)
        if (user?.role === 'admin' || user?.username === 'admin') return true
      }
    } catch (e) {}
    if (perms.includes('*') || perms.includes('all') || perms.includes(code)) return true
    const parts = code.split(':')
    while (parts.length > 1) {
      parts.pop()
      if (perms.includes(parts.join(':'))) return true
    }
    return false
  }

  const filterMenu = (list) => {
    return list.map(item => {
      const copy = { ...item }
      if (copy.children) {
        copy.children = filterMenu(copy.children)
      }
      return copy
    }).filter(item => {
      if (item.children && item.children.length === 0) return false
      return hasPerm(item.perm)
    })
  }

  return filterMenu(allMenus)
})

const activeMenuIndex = computed(() => {
  return route.path
})

const openGroups = ref(new Set(['asset']))

const isGroupActive = (menu) => {
  if (!menu?.children) return false
  return menu.children.some((c) => c.index === route.path)
}

const isGroupOpen = (groupKey) => openGroups.value.has(groupKey)

const toggleGroup = (groupKey) => {
  const next = new Set(openGroups.value)
  if (next.has(groupKey)) next.delete(groupKey)
  else next.add(groupKey)
  openGroups.value = next
}

watch(
  () => route.path,
  (path) => {
    for (const menu of menuData.value) {
      if (menu.children && menu.children.some((c) => c.index === path)) {
        if (!openGroups.value.has(menu.index)) {
          const next = new Set(openGroups.value)
          next.add(menu.index)
          openGroups.value = next
        }
        break
      }
    }
  },
  { immediate: true }
)

const handleSelect = (index) => {
  router.push(index)
}

const go = (path) => router.push(path)

const handleUserCommand = (cmd) => {
  if (cmd === 'password') { changePasswordVisible.value = true; return }
  if (cmd === 'theme') { toggleTheme(); return }
  if (cmd === 'logout') {
    localStorage.clear()
    router.push('/login')
  }
}

onMounted(() => {
  let userInfo = {}
  try {
    userInfo = JSON.parse(localStorage.getItem('user_info') || '{}')
  } catch (e) {
    userInfo = {}
  }
  if (userInfo && userInfo.nickname) username.value = userInfo.nickname
})

const submitChangePassword = async () => {
  if (!passwordForm.old) return ElMessage.error('请输入旧密码')
  if (!passwordForm.new) return ElMessage.error('请输入新密码')
  if (passwordForm.new.length < 6) return ElMessage.error('新密码长度不能小于 6 位')
  if (passwordForm.new === passwordForm.old) return ElMessage.error('新密码不能与旧密码相同')
  if (passwordForm.new === 'admin123') return ElMessage.error('密码过于简单，系统不允许使用 admin123')
  if (passwordForm.new !== passwordForm.confirm) return ElMessage.error('两次输入密码不一致')
  changePasswordSubmitting.value = true
  try {
    const authHeaders = { Authorization: 'Bearer ' + localStorage.getItem('token') }
    await axios.post('/api/v1/system/user/password', { old_password: passwordForm.old, new_password: passwordForm.new }, { headers: authHeaders })
    ElMessage.success('修改成功，请重新登录')
    localStorage.clear()
    router.push('/login')
  } catch (e) {
    ElMessage.error(e?.response?.data?.message || '修改失败')
  } finally { changePasswordSubmitting.value = false }
}
</script>

<style scoped>
/* Direct Viewport Fill (NO outer margin or outer gradient) */
.layout-wrapper {
  position: relative;
  width: 100vw;
  height: 100vh;
  overflow: hidden;
  background: var(--page-bg) !important;
  padding: 0 !important;
  margin: 0 !important;
  box-sizing: border-box;
}

/* Full Viewport App Window */
.layout-container {
  height: 100vh !important;
  width: 100vw !important;
  margin: 0 !important;
  border-radius: 0 !important;
  background: var(--page-bg) !important;
  box-shadow: none !important;
  overflow: hidden;
  position: relative;
  z-index: 10;
}

/* ── Precision Sidebar (Linear / Vercel style) ── */
.aside {
  margin: 0;
  border-radius: 0 !important;
  background: var(--sidebar-bg) !important;
  box-shadow: none !important;
  border-right: 1px solid var(--border-default) !important;
  display: flex;
  flex-direction: column;
  z-index: 100;
  overflow: hidden;
  padding: 0;
  transition: width 0.2s var(--ease-apple);
}

/* Logo Header */
.logo {
  height: 52px;
  display: flex;
  align-items: center;
  justify-content: flex-start;
  gap: 10px;
  padding: 0 16px;
  border-bottom: 1px solid var(--border-subtle);
  cursor: pointer;
  user-select: none;
  flex-shrink: 0;
}
.aside.is-collapsed .logo {
  justify-content: center;
  padding: 0;
  gap: 0;
}
.brand-mark {
  width: 26px;
  height: 26px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  color: #18181b;
  --brand-mark-fg: #ffffff;
}
html[data-theme='dark'] .brand-mark {
  color: #f4f4f5;
  --brand-mark-fg: #09090b;
}
.brand-svg {
  width: 26px;
  height: 26px;
  display: block;
}
.logo-brand-title {
  font-family: var(--font-display);
  font-size: 15.5px;
  font-weight: 700;
  letter-spacing: -0.025em;
  color: var(--el-text-color-primary);
  white-space: nowrap;
}
.brand-text-fade-enter-active,
.brand-text-fade-leave-active {
  transition: opacity 0.14s ease;
}
.brand-text-fade-enter-from,
.brand-text-fade-leave-to {
  opacity: 0;
}

/* ── Sectioned Control Plane Navigation ── */
.nav-scroll {
  flex: 1;
  overflow-y: auto;
  overflow-x: hidden;
  padding: 10px 8px;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.aside.is-collapsed .nav-scroll {
  padding: 10px 8px;
  align-items: center;
}

.nav-group {
  margin-top: 2px;
}

.nav-group-header {
  width: 100%;
  height: 30px;
  padding: 0 8px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--el-text-color-secondary);
  font-size: 12px;
  font-weight: 500;
  display: flex;
  align-items: center;
  justify-content: space-between;
  cursor: pointer;
  transition: background-color 0.12s ease, color 0.12s ease;
}
.nav-group-header:hover {
  background: rgba(17, 17, 19, 0.04);
  color: var(--el-text-color-primary);
}
html[data-theme='dark'] .nav-group-header:hover {
  background: rgba(255, 255, 255, 0.05);
}
.nav-group-header.is-group-active {
  color: var(--el-text-color-primary);
  font-weight: 600;
}
.nav-group-left {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.nav-group-icon {
  font-size: 14px;
  opacity: 0.8;
}
.nav-group-arrow {
  font-size: 11px;
  opacity: 0.55;
  transition: transform 0.15s ease;
}
.nav-group-header.is-open .nav-group-arrow {
  transform: rotate(90deg);
}

.nav-group-list {
  display: flex;
  flex-direction: column;
  gap: 1px;
  margin: 2px 0 4px 14px;
  padding-left: 10px;
  border-left: 1px solid var(--border-default);
}

.nav-item {
  position: relative;
  width: 100%;
  height: 30px;
  padding: 0 9px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--sidebar-text-muted);
  font-size: 13px;
  font-weight: 450;
  display: flex;
  align-items: center;
  gap: 8px;
  text-align: left;
  cursor: pointer;
  transition: background-color 0.1s ease, color 0.1s ease;
}
.nav-item:hover {
  background: rgba(17, 17, 19, 0.045);
  color: var(--el-text-color-primary);
}
html[data-theme='dark'] .nav-item:hover {
  background: rgba(255, 255, 255, 0.055);
}
.nav-item.is-top {
  height: 32px;
  margin-bottom: 4px;
  font-weight: 500;
}
.nav-item.is-active {
  background: var(--surface-card);
  color: var(--el-text-color-primary);
  font-weight: 600;
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.06), 0 0 0 1px var(--border-default);
}
html[data-theme='dark'] .nav-item.is-active {
  background: #1a1a20;
  color: #ffffff;
  box-shadow: 0 0 0 1px rgba(255, 255, 255, 0.1);
}
.nav-item-label {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.aside.is-collapsed .nav-item.is-top,
.aside.is-collapsed .nav-item.is-collapsed-group {
  width: 36px;
  height: 36px;
  padding: 0;
  justify-content: center;
  margin-bottom: 2px;
}
.aside.is-collapsed .nav-item.is-group-active {
  background: var(--surface-card);
  color: var(--el-text-color-primary);
  box-shadow: 0 0 0 1px var(--border-default);
}
html[data-theme='dark'] .aside.is-collapsed .nav-item.is-group-active {
  background: #1a1a20;
  color: #ffffff;
  box-shadow: 0 0 0 1px rgba(255, 255, 255, 0.1);
}

.nav-pop-title {
  font-size: 11.5px;
  font-weight: 600;
  color: var(--el-text-color-secondary);
  padding: 4px 8px 6px;
  border-bottom: 1px solid var(--border-subtle);
  margin-bottom: 4px;
}
.nav-pop-item {
  width: 100%;
  height: 30px;
  padding: 0 8px;
  border: none;
  border-radius: 5px;
  background: transparent;
  color: var(--el-text-color-regular);
  font-size: 12.5px;
  text-align: left;
  cursor: pointer;
  display: block;
}
.nav-pop-item:hover {
  background: var(--surface-subtle);
  color: var(--el-text-color-primary);
}
.nav-pop-item.is-active {
  background: var(--surface-subtle);
  color: var(--el-text-color-primary);
  font-weight: 600;
}

/* Sidebar Footer Subtle Command Trigger */
.sidebar-footer {
  padding: 10px 10px 12px;
  border-top: 1px solid var(--border-subtle);
  margin-top: auto;
  display: flex;
  justify-content: center;
}
.sidebar-cmd-btn {
  width: 100%;
  height: 34px;
  padding: 0 10px;
  border-radius: 7px;
  background: var(--surface-subtle);
  border: 1px solid var(--border-default);
  color: var(--el-text-color-secondary);
  font-size: 12.5px;
  font-weight: 500;
  display: flex;
  align-items: center;
  justify-content: space-between;
  cursor: pointer;
  transition: background-color 0.14s ease, border-color 0.14s ease, color 0.14s ease;
}
.sidebar-cmd-btn:hover {
  color: var(--el-text-color-primary);
  border-color: var(--border-strong);
}
.sidebar-cmd-btn.is-icon-only {
  width: 36px;
  padding: 0;
  justify-content: center;
}
.sidebar-cmd-left {
  display: inline-flex;
  align-items: center;
  gap: 7px;
}
.sidebar-cmd-kbd {
  font-size: 10.5px;
  font-family: var(--font-mono);
  padding: 1px 5px;
  border-radius: 4px;
  background: var(--surface-card);
  border: 1px solid var(--border-default);
  color: var(--el-text-color-secondary);
}

/* ── Right Panel Container ── */
.right-panel {
  flex: 1;
  display: flex;
  flex-direction: column;
  min-width: 0;
  overflow: hidden;
}

/* ── Crisp Sticky Header Toolbar (52px height, unified 32px controls) ── */
.header {
  height: 52px;
  padding: 0 24px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  background: var(--surface-card) !important;
  border-bottom: 1px solid var(--border-default) !important;
  box-shadow: none !important;
  flex-shrink: 0;
  z-index: 20;
}

.header-left {
  display: flex;
  align-items: center;
  gap: 12px;
}

.collapse-btn {
  border: 1px solid var(--border-default) !important;
  background: var(--surface-card) !important;
  box-shadow: none !important;
  color: var(--el-text-color-secondary) !important;
  width: 32px !important;
  height: 32px !important;
  border-radius: 7px !important;
  padding: 0 !important;
}
.collapse-btn:hover {
  color: var(--el-text-color-primary) !important;
  background: var(--surface-subtle) !important;
  border-color: var(--border-strong) !important;
}

.header-breadcrumb {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
}
.bc-parent {
  font-size: 13px;
  font-weight: 500;
  color: var(--el-text-color-secondary);
  white-space: nowrap;
}
.bc-sep {
  font-size: 12px;
  color: var(--el-text-color-placeholder);
  user-select: none;
}
.page-title-label {
  font-size: 14px;
  font-weight: 600;
  letter-spacing: -0.015em;
  color: var(--el-text-color-primary);
  white-space: nowrap;
}

.header-right {
  display: flex;
  align-items: center;
  gap: 8px;
}

/* Command Search Input Button */
.search-spotlight-btn {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  height: 32px;
  padding: 0 10px;
  border-radius: 7px;
  background: var(--surface-subtle);
  border: 1px solid var(--border-default);
  color: var(--el-text-color-secondary);
  font-size: 12.5px;
  cursor: pointer;
  transition: border-color 0.14s ease, color 0.14s ease, background-color 0.14s ease;
}
.search-spotlight-btn:hover {
  color: var(--el-text-color-primary);
  border-color: var(--border-strong);
}
.spotlight-placeholder {
  font-size: 12.5px;
  padding-right: 12px;
}
.spotlight-kbd,
.ai-trigger-kbd {
  font-size: 10.5px;
  font-weight: 500;
  padding: 1px 5px;
  border-radius: 4px;
  background: var(--surface-card);
  border: 1px solid var(--border-default);
  color: var(--el-text-color-secondary);
  font-family: var(--font-mono);
}

/* Restrained AI Copilot Topbar Trigger */
.ai-copilot-trigger {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 32px;
  padding: 0 10px;
  border-radius: 7px;
  border: 1px solid var(--border-default);
  background: var(--surface-card);
  color: var(--el-text-color-primary);
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
  transition: background-color 0.14s ease, border-color 0.14s ease;
  white-space: nowrap;
}
.ai-copilot-trigger:hover {
  background: var(--surface-subtle);
  border-color: var(--border-strong);
}
.ai-copilot-trigger .el-icon {
  color: var(--brand-blue);
  font-size: 14px;
}

/* Header Icon Buttons (Theme + Alert) */
.header-icon-btn {
  width: 32px;
  height: 32px;
  border-radius: 7px;
  background: var(--surface-card);
  border: 1px solid var(--border-default);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  padding: 0;
  color: var(--el-text-color-secondary);
  transition: background-color 0.14s ease, border-color 0.14s ease, color 0.14s ease;
}
.header-icon-btn:hover {
  color: var(--el-text-color-primary);
  background: var(--surface-subtle);
  border-color: var(--border-strong);
}
.theme-toggle-icon {
  font-size: 15px;
}
.theme-toggle-icon.is-dark {
  color: #f59e0b;
}

/* User Chip (Clean Monochrome Initial + Username) */
.user-chip {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  height: 32px;
  padding: 0 10px 0 4px;
  cursor: pointer;
  border-radius: 7px;
  border: 1px solid var(--border-default);
  background: var(--surface-card);
  transition: background-color 0.14s ease, border-color 0.14s ease;
}
.user-chip:hover {
  background: var(--surface-subtle);
  border-color: var(--border-strong);
}
.user-avatar-mono {
  width: 22px;
  height: 22px;
  border-radius: 5px;
  background: #18181b;
  color: #ffffff;
  font-size: 11px;
  font-weight: 600;
  display: inline-flex;
  align-items: center;
  justify-content: center;
}
html[data-theme='dark'] .user-avatar-mono {
  background: #f4f4f5;
  color: #09090b;
}
.user-name-label {
  font-size: 12.5px;
  font-weight: 500;
  color: var(--el-text-color-primary);
  max-width: 88px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

/* Main View Container (Symmetric clean padding) */
.main {
  flex: 1;
  padding: 18px 24px 24px !important;
  overflow: auto;
  box-sizing: border-box;
}
.route-view-stage {
  min-height: 100%;
}

/* Clean Module Transitions */
.app-route-fade-enter-active {
  transition: opacity 0.14s ease;
}
.app-route-fade-leave-active {
  transition: opacity 0.08s ease;
}
.app-route-fade-enter-from,
.app-route-fade-leave-to {
  opacity: 0;
}

.title-fade-enter-active,
.title-fade-leave-active {
  transition: opacity 0.12s ease;
}
.title-fade-enter-from,
.title-fade-leave-to {
  opacity: 0;
}
</style>
