<template>
  <div class="layout-wrapper">
    <!-- Main Central App Window Frame (MANGOS Reference Style) -->
    <el-container class="layout-container" v-loading="loading">
      <!-- Integrated Left Sidebar -->
      <el-aside :width="isCollapsed ? '72px' : '230px'" class="aside" :class="{ 'is-collapsed': isCollapsed }">
        <!-- Brand Header (Linear / Vercel Minimalist Geometric Mark) -->
        <div class="logo" @click="router.push('/dashboard')" title="LazyOps 仪表盘">
          <div class="brand-mark">
            <svg viewBox="0 0 28 28" fill="none" xmlns="http://www.w3.org/2000/svg" class="brand-svg">
              <rect width="28" height="28" rx="8" fill="url(#lazyops-grad)" />
              <path d="M9.5 8.5V18.5H18.5" stroke="#FFFFFF" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round" />
              <circle cx="17.5" cy="11" r="2.6" fill="#93C5FD" />
              <defs>
                <linearGradient id="lazyops-grad" x1="0" y1="0" x2="28" y2="28" gradientUnits="userSpaceOnUse">
                  <stop stop-color="#3B82F6" />
                  <stop offset="1" stop-color="#4F46E5" />
                </linearGradient>
              </defs>
            </svg>
          </div>
          <transition name="brand-text-fade">
            <span v-show="!isCollapsed" class="logo-brand-title">LazyOps</span>
          </transition>
        </div>

        <el-menu
          :default-active="activeMenuIndex"
          class="sider-menu"
          :collapse="isCollapsed"
          :collapse-transition="false"
          @select="handleSelect"
          unique-opened
        >
          <template v-for="menu in menuData" :key="menu.index">
            <el-sub-menu v-if="menu.children && menu.children.length > 0" :index="menu.index">
              <template #title>
                <el-icon v-if="menu.icon"><component :is="menu.icon" /></el-icon>
                <span>{{ menu.title }}</span>
              </template>
              <el-menu-item v-for="child in menu.children" :key="child.index" :index="child.index">
                <el-icon v-if="child.icon"><component :is="child.icon" /></el-icon>
                <span>{{ child.title }}</span>
              </el-menu-item>
            </el-sub-menu>
            <el-menu-item v-else :index="menu.index">
              <el-icon v-if="menu.icon"><component :is="menu.icon" /></el-icon>
              <template #title>{{ menu.title }}</template>
            </el-menu-item>
          </template>
        </el-menu>

        <!-- Bottom Primary Action Button (+ Create Task / Release) -->
        <div class="sidebar-footer">
          <el-tooltip v-if="isCollapsed" content="新建运维任务 (⌘K)" placement="right">
            <el-button class="sidebar-create-btn is-icon-only" type="primary" icon="Plus" @click="commandPaletteRef?.open()" />
          </el-tooltip>
          <el-button v-else class="sidebar-create-btn" type="primary" icon="Plus" @click="commandPaletteRef?.open()">
            新建运维任务
          </el-button>
        </div>
      </el-aside>

      <!-- Main Container Right Panel -->
      <el-container class="right-panel">
        <el-header class="header">
          <div class="header-left">
            <el-button class="icon-btn collapse-btn" :icon="isCollapsed ? 'Expand' : 'Fold'" @click="isCollapsed = !isCollapsed" />
            <transition name="title-fade" mode="out-in">
              <div class="page-title-label" :key="currentTitle">{{ currentTitle }}</div>
            </transition>
          </div>

          <div class="header-right">
            <!-- Apple Spotlight Search Pill -->
            <div class="search-spotlight-btn" @click="commandPaletteRef?.open()">
              <el-icon><Search /></el-icon>
              <span class="spotlight-placeholder">Search anything...</span>
              <span class="spotlight-kbd">⌘K</span>
            </div>

            <!-- Liquid Glass AI Copilot Header Trigger (never blocks tables) -->
            <button
              type="button"
              class="ai-copilot-trigger"
              title="Lazy Copilot 智能运维助手 (Alt+A)"
              @click="copilotDockRef?.toggleDrawer()"
            >
              <span class="ai-trigger-dot"></span>
              <span class="ai-trigger-label">AI 助手</span>
              <span class="ai-trigger-kbd">⌥A</span>
            </button>

            <!-- Theme Toggle Circle Button (next to Notification Bell) -->
            <button
              type="button"
              class="theme-toggle-btn"
              :title="isDark ? '切换至浅色模式' : '切换至深色模式'"
              :aria-label="isDark ? '切换至浅色模式' : '切换至深色模式'"
              @click="toggleTheme"
            >
              <el-icon class="theme-toggle-icon" :class="{ 'is-dark': isDark }">
                <Sunny v-if="isDark" />
                <Moon v-else />
              </el-icon>
            </button>

            <!-- Notification Icon Button -->
            <div class="notification-btn-box" @click="router.push('/alert/events')" title="查看告警通知">
              <el-icon><Bell /></el-icon>
              <span class="notification-red-dot"></span>
            </div>

            <el-dropdown trigger="click" @command="handleUserCommand">
              <div class="user-chip">
                <el-avatar :size="32" src="https://images.unsplash.com/photo-1534528741775-53994a69daeb?q=80&w=256&auto=format&fit=crop" />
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
      <WelcomeSplash ref="welcomeSplashRef" />
    </el-container>
  </div>
</template>

<script setup>
import { computed, onMounted, ref, reactive } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { useTheme } from '@/utils/theme'
import axios from 'axios'
import GlobalCommandPalette from '@/components/GlobalCommandPalette.vue'
import LazyCopilotDock from '@/components/LazyCopilotDock.vue'
import GlobalSearch from '@/components/common/GlobalSearch.vue'
import WelcomeSplash from '@/components/WelcomeSplash.vue'

const route = useRoute()
const router = useRouter()
const { isDark, toggleTheme } = useTheme()

const isCollapsed = ref(false)
const globalSearchVisible = ref(false)
const commandPaletteRef = ref(null)
const copilotDockRef = ref(null)
const welcomeSplashRef = ref(null)
const loading = ref(false)
const changePasswordVisible = ref(false)
const changePasswordSubmitting = ref(false)
const passwordForm = reactive({ old: '', new: '', confirm: '' })

const username = ref('Admin')
const roleCode = ref(localStorage.getItem('role_code') || '')

const currentTitle = computed(() => {
  return route.meta?.title || 'Dashboard'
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

/* ── macOS Finder / System Settings Translucent Sidebar ── */
.aside {
  margin: 0;
  border-radius: 0 !important;
  background: var(--sidebar-bg) !important;
  backdrop-filter: blur(28px) saturate(180%);
  -webkit-backdrop-filter: blur(28px) saturate(180%);
  box-shadow: none !important;
  border-right: 1px solid var(--glass-hairline) !important;
  display: flex;
  flex-direction: column;
  z-index: 100;
  overflow: hidden;
  padding: 14px 0 14px 0;
  transition: width 0.28s cubic-bezier(0.22, 1, 0.36, 1);
}
html[data-theme='dark'] .aside {
  background: var(--sidebar-bg) !important;
  border-color: var(--glass-border) !important;
}

/* Logo Header */
.logo {
  height: 52px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 0 16px;
  margin-bottom: 10px;
  cursor: pointer;
  user-select: none;
  transition: padding 0.28s cubic-bezier(0.22, 1, 0.36, 1);
}
.aside.is-collapsed .logo {
  padding: 0;
  gap: 0;
}
.brand-mark {
  width: 30px;
  height: 30px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  border-radius: 9px;
  box-shadow: 0 4px 12px rgba(37, 99, 235, 0.28);
  transition: transform 0.25s cubic-bezier(0.22, 1, 0.36, 1), box-shadow 0.25s ease;
}
.logo:hover .brand-mark {
  transform: scale(1.06) rotate(-2deg);
  box-shadow: 0 6px 16px rgba(37, 99, 235, 0.38);
}
.brand-svg {
  width: 30px;
  height: 30px;
  display: block;
}
.logo-brand-title {
  font-family: 'Outfit', sans-serif !important;
  font-size: 20px !important;
  font-weight: 800 !important;
  letter-spacing: -0.03em !important;
  color: #0f172a !important;
  white-space: nowrap;
}
html[data-theme='dark'] .logo-brand-title {
  color: #f8fafc !important;
}
.brand-text-fade-enter-active,
.brand-text-fade-leave-active {
  transition: opacity 0.18s ease, transform 0.2s cubic-bezier(0.22, 1, 0.36, 1);
}
.brand-text-fade-enter-from,
.brand-text-fade-leave-to {
  opacity: 0;
  transform: translateX(-6px);
}

/* ── Menu Navigation ── */
.sider-menu {
  flex: 1;
  border-right: none;
  background: transparent;
  --el-menu-bg-color: transparent;
  --el-menu-hover-bg-color: rgba(0, 0, 0, 0.03);
  padding: 4px 0;
  overflow-y: auto;
}

.sider-menu :deep(.el-menu) {
  background-color: transparent !important;
}

.sider-menu :deep(.el-menu--inline) {
  background-color: transparent !important;
  padding: 2px 0 !important;
}

.sider-menu :deep(.el-menu-item) {
  height: 36px !important;
  line-height: 36px !important;
  margin: 2px 10px !important;
  border-radius: 10px !important;
  color: var(--sidebar-text-muted) !important;
  font-size: 13px !important;
  font-weight: 500 !important;
  background: transparent !important;
  box-shadow: none !important;
  transition: background-color 0.16s ease, color 0.16s ease !important;
}

.sider-menu :deep(.el-menu-item:hover) {
  color: var(--sidebar-text) !important;
  background: rgba(0, 0, 0, 0.04) !important;
}
html[data-theme='dark'] .sider-menu :deep(.el-menu-item:hover) {
  background: rgba(255, 255, 255, 0.06) !important;
}

/* macOS Neutral Translucent Active Pill */
.sider-menu :deep(.el-menu-item.is-active) {
  background: rgba(0, 0, 0, 0.068) !important;
  box-shadow: none !important;
  color: #1d1d1f !important;
  font-weight: 600 !important;
  border-left: none !important;
  border-radius: 10px !important;
}
html[data-theme='dark'] .sider-menu :deep(.el-menu-item.is-active) {
  background: rgba(255, 255, 255, 0.12) !important;
  color: #ffffff !important;
  box-shadow: none !important;
}

.sider-menu :deep(.el-sub-menu__title) {
  height: 36px !important;
  line-height: 36px !important;
  margin: 2px 10px !important;
  border-radius: 10px !important;
  color: var(--sidebar-text-muted) !important;
  font-size: 13px !important;
  font-weight: 500 !important;
  transition: background-color 0.16s ease, color 0.16s ease !important;
}

.sider-menu :deep(.el-sub-menu__title:hover) {
  color: var(--sidebar-text) !important;
  background: rgba(0, 0, 0, 0.04) !important;
}
html[data-theme='dark'] .sider-menu :deep(.el-sub-menu__title:hover) {
  background: rgba(255, 255, 255, 0.06) !important;
}

.sider-menu :deep(.el-sub-menu.is-active > .el-sub-menu__title) {
  color: #0f172a !important;
  font-weight: 700 !important;
}

.sider-menu :deep(.el-icon) {
  font-size: 16px !important;
  margin-right: 10px !important;
  transition: transform 0.2s cubic-bezier(0.22, 1, 0.36, 1), color 0.2s ease;
}

/* 收缩态图标严格居中对齐（消除 el-menu--collapse 64px 默认宽与滚动条造成的 3px 偏移） */
.aside.is-collapsed .sider-menu {
  width: 100% !important;
  scrollbar-width: none;
}
.aside.is-collapsed .sider-menu::-webkit-scrollbar {
  width: 0;
  height: 0;
}
.aside.is-collapsed .sider-menu.el-menu--collapse,
.aside.is-collapsed .sider-menu :deep(.el-menu--collapse) {
  width: 100% !important;
}
.aside.is-collapsed .sider-menu :deep(.el-menu-item),
.aside.is-collapsed .sider-menu :deep(.el-sub-menu__title) {
  width: 44px !important;
  height: 42px !important;
  margin: 4px auto !important;
  padding: 0 !important;
  display: flex !important;
  align-items: center !important;
  justify-content: center !important;
  border-left: none !important;
  border-radius: 12px !important;
}
.aside.is-collapsed .sider-menu :deep(.el-menu-tooltip__trigger) {
  width: 100% !important;
  height: 100% !important;
  padding: 0 !important;
  display: flex !important;
  align-items: center !important;
  justify-content: center !important;
  position: static !important;
}
.aside.is-collapsed .sider-menu :deep(.el-menu-item:hover) {
  transform: scale(1.04);
}
.aside.is-collapsed .sider-menu :deep(.el-menu-item.is-active),
.aside.is-collapsed .sider-menu :deep(.el-sub-menu.is-active > .el-sub-menu__title) {
  background: rgba(37, 99, 235, 0.12) !important;
  color: #2563eb !important;
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.65) !important;
  border-left: none !important;
}
.aside.is-collapsed .sider-menu :deep(.el-icon) {
  margin-right: 0 !important;
  margin-left: 0 !important;
}
.aside.is-collapsed .sider-menu :deep(.el-sub-menu__icon-arrow) {
  display: none !important;
}

/* Sidebar Footer Primary Action Button */
.sidebar-footer {
  padding: 12px 14px 4px 14px;
  margin-top: auto;
  display: flex;
  justify-content: center;
}
.sidebar-create-btn {
  width: 100% !important;
  height: 38px !important;
  border-radius: 10px !important;
  background: var(--apple-blue) !important;
  color: #ffffff !important;
  font-size: 13px !important;
  font-weight: 600 !important;
  border: 1px solid rgba(0, 113, 227, 0.16) !important;
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.22), 0 2px 8px rgba(0, 113, 227, 0.2) !important;
  transition: all 0.2s cubic-bezier(0.22, 1, 0.36, 1) !important;
}
.sidebar-create-btn.is-icon-only {
  width: 40px !important;
  height: 40px !important;
  padding: 0 !important;
  border-radius: 50% !important;
}

/* ── Right Panel Container ── */
.right-panel {
  flex: 1;
  display: flex;
  flex-direction: column;
  min-width: 0;
  overflow: hidden;
}

/* ── macOS Translucent Sticky Header Toolbar ── */
.header {
  height: 58px;
  padding: 0 24px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  background: rgba(245, 245, 247, 0.74) !important;
  backdrop-filter: blur(24px) saturate(180%);
  -webkit-backdrop-filter: blur(24px) saturate(180%);
  border-bottom: 1px solid var(--glass-hairline) !important;
  box-shadow: none !important;
  flex-shrink: 0;
  z-index: 20;
}
html[data-theme='dark'] .header {
  background: rgba(0, 0, 0, 0.72) !important;
}

.header-left {
  display: flex;
  align-items: center;
  gap: 14px;
}

.collapse-btn {
  border: 1px solid var(--glass-border) !important;
  background: var(--glass-bg) !important;
  backdrop-filter: blur(16px) saturate(170%);
  -webkit-backdrop-filter: blur(16px) saturate(170%);
  box-shadow: var(--glass-specular), var(--shadow-xs) !important;
  color: var(--el-text-color-secondary) !important;
  width: 34px !important;
  height: 34px !important;
  border-radius: 999px !important;
  padding: 0 !important;
}
.collapse-btn:hover {
  color: #0a7aff !important;
  border-color: rgba(10, 122, 255, 0.34) !important;
}

.page-title-label {
  font-size: 17px;
  font-weight: 600;
  letter-spacing: -0.025em;
  color: var(--el-text-color-primary);
  font-family: var(--font-display);
}

.header-right {
  display: flex;
  align-items: center;
  gap: 12px;
}

/* Liquid Glass Spotlight Search Pill */
.search-spotlight-btn {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 7px 13px;
  border-radius: 999px;
  background: var(--glass-bg);
  backdrop-filter: blur(18px) saturate(170%);
  -webkit-backdrop-filter: blur(18px) saturate(170%);
  border: 1px solid var(--glass-border);
  box-shadow: var(--glass-specular), var(--shadow-xs);
  color: var(--el-text-color-secondary);
  font-size: 13px;
  cursor: pointer;
  transition: all 0.2s cubic-bezier(0.22, 1, 0.36, 1);
}
.search-spotlight-btn:hover {
  color: var(--el-text-color-primary);
  border-color: rgba(37, 99, 235, 0.32);
  transform: translateY(-0.5px);
}
.spotlight-placeholder {
  font-size: 12px;
}
.spotlight-kbd {
  font-size: 10px;
  font-weight: 700;
  padding: 2px 6px;
  border-radius: 6px;
  background: rgba(15, 23, 42, 0.06);
  color: var(--el-text-color-secondary);
  font-family: var(--font-mono);
}
html[data-theme='dark'] .spotlight-kbd {
  background: rgba(255, 255, 255, 0.08);
}

/* Liquid Glass AI Copilot Topbar Trigger */
.ai-copilot-trigger {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  height: 34px;
  padding: 0 13px;
  border-radius: 999px;
  border: 1px solid rgba(59, 130, 246, 0.26);
  background: linear-gradient(135deg, rgba(37, 99, 235, 0.11) 0%, rgba(79, 70, 229, 0.11) 100%);
  backdrop-filter: blur(16px) saturate(170%);
  -webkit-backdrop-filter: blur(16px) saturate(170%);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.7), 0 2px 8px rgba(37, 99, 235, 0.1);
  color: #1d4ed8;
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
  transition: all 0.2s cubic-bezier(0.22, 1, 0.36, 1);
  white-space: nowrap;
}
.ai-copilot-trigger:hover {
  background: linear-gradient(135deg, rgba(37, 99, 235, 0.18) 0%, rgba(79, 70, 229, 0.18) 100%);
  border-color: rgba(37, 99, 235, 0.44);
  transform: translateY(-0.5px);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.8), 0 6px 16px rgba(37, 99, 235, 0.18);
}
.ai-copilot-trigger:active {
  transform: scale(0.97);
}
html[data-theme='dark'] .ai-copilot-trigger {
  color: #93c5fd;
  border-color: rgba(96, 165, 250, 0.3);
  background: linear-gradient(135deg, rgba(37, 99, 235, 0.22) 0%, rgba(79, 70, 229, 0.22) 100%);
  box-shadow: none;
}
.ai-trigger-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #06b6d4;
  box-shadow: 0 0 8px rgba(6, 182, 212, 0.8);
  animation: aiDotPulse 2.2s ease-in-out infinite;
}
@keyframes aiDotPulse {
  0%, 100% { transform: scale(0.92); opacity: 0.8; }
  50% { transform: scale(1.22); opacity: 1; }
}
.ai-trigger-kbd {
  font-size: 10px;
  font-weight: 700;
  padding: 1px 5px;
  border-radius: 5px;
  background: rgba(37, 99, 235, 0.1);
  color: #2563eb;
  font-family: var(--font-mono);
}
html[data-theme='dark'] .ai-trigger-kbd {
  background: rgba(147, 197, 253, 0.16);
  color: #bfdbfe;
}

/* Green Status Check-in Badge */
.checkin-badge {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 6px 13px;
  border-radius: 999px;
  background: rgba(16, 185, 129, 0.12);
  border: 1px solid rgba(16, 185, 129, 0.24);
  color: #059669;
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
  transition: all 0.2s cubic-bezier(0.22, 1, 0.36, 1);
}
.checkin-badge:hover {
  background: rgba(16, 185, 129, 0.18);
}
html[data-theme='dark'] .checkin-badge {
  color: #34d399;
}
.checkin-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #10b981;
  box-shadow: 0 0 6px rgba(16, 185, 129, 0.7);
}

/* Theme Toggle & Notification Circle Buttons */
.theme-toggle-btn,
.notification-btn-box {
  width: 34px;
  height: 34px;
  border-radius: 50%;
  background: var(--glass-bg);
  border: 1px solid var(--glass-border);
  box-shadow: var(--glass-specular), var(--shadow-xs);
  display: flex;
  align-items: center;
  justify-content: center;
  position: relative;
  cursor: pointer;
  padding: 0;
  color: var(--el-text-color-secondary);
  transition: all 0.2s cubic-bezier(0.22, 1, 0.36, 1);
}
.theme-toggle-btn:hover,
.notification-btn-box:hover {
  color: var(--el-text-color-primary);
  transform: translateY(-0.5px);
}
.theme-toggle-btn:active {
  transform: scale(0.94);
}
.theme-toggle-icon {
  font-size: 15px;
  transition: transform 0.32s cubic-bezier(0.34, 1.56, 0.64, 1), color 0.2s ease;
}
.theme-toggle-btn:hover .theme-toggle-icon {
  transform: rotate(18deg) scale(1.06);
}
.theme-toggle-icon.is-dark {
  color: #fbbf24;
}
.notification-red-dot {
  position: absolute;
  top: 7px;
  right: 7px;
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #ef4444;
  border: 1.5px solid #ffffff;
}

/* User Chip */
.user-chip {
  display: flex;
  align-items: center;
  cursor: pointer;
  border-radius: 50%;
  padding: 2px;
  border: 1px solid var(--glass-border);
  box-shadow: var(--shadow-xs);
  transition: transform 0.2s cubic-bezier(0.22, 1, 0.36, 1);
}
.user-chip:hover { transform: scale(1.04); }

/* Main View Container */
.main {
  flex: 1;
  padding: 0 16px 18px 12px !important;
  overflow: auto;
  box-sizing: border-box;
}
.route-view-stage {
  min-height: 100%;
  will-change: opacity, transform;
}

/* Crisp Apple Spring Module Transitions (zero overlap flicker) */
.app-route-fade-enter-active {
  transition: opacity 0.2s cubic-bezier(0.22, 1, 0.36, 1), transform 0.22s cubic-bezier(0.22, 1, 0.36, 1);
}
.app-route-fade-leave-active {
  transition: opacity 0.1s ease-out;
}
.app-route-fade-enter-from {
  opacity: 0;
  transform: translateY(6px);
}
.app-route-fade-leave-to {
  opacity: 0;
}

.title-fade-enter-active,
.title-fade-leave-active {
  transition: opacity 0.16s ease, transform 0.18s cubic-bezier(0.22, 1, 0.36, 1);
}
.title-fade-enter-from {
  opacity: 0;
  transform: translateY(4px);
}
.title-fade-leave-to {
  opacity: 0;
  transform: translateY(-4px);
}
</style>
