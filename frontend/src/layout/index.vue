<template>
  <div class="ops-shell" v-loading="loading">
    <!-- Left Navigation Sidebar (Linear / Supabase Style) -->
    <aside
      class="ops-sidebar"
      :class="{ 'is-collapsed': isCollapsed }"
      aria-label="主导航"
    >
      <!-- Brand Header -->
      <div class="sidebar-brand" @click="router.push('/dashboard')" title="LazyOps 运行总览">
        <span class="brand-logo" aria-hidden="true">
          <svg viewBox="0 0 24 24" fill="none" class="brand-svg">
            <rect width="24" height="24" rx="6" fill="currentColor" />
            <path d="M8 7.5V16.5H16" stroke="var(--accent-fg)" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" />
            <circle cx="15.5" cy="9.5" r="1.8" fill="var(--accent-fg)" />
          </svg>
        </span>
        <div v-show="!isCollapsed" class="brand-text">
          <span class="brand-name">LazyOps</span>
          <span class="brand-badge font-mono">OPS</span>
        </div>
      </div>

      <!-- Navigation Sections -->
      <nav class="sidebar-nav">
        <template v-for="group in navGroups" :key="group.key">
          <!-- Single Top Item (Overview -> Dashboard) -->
          <template v-if="group.standalone">
            <div v-if="!isCollapsed" class="nav-section-label">
              <span>{{ group.label }}</span>
            </div>
            <el-tooltip
              v-for="item in group.items"
              :key="item.index"
              :disabled="!isCollapsed"
              :content="item.title"
              placement="right"
            >
              <button
                type="button"
                class="nav-link"
                :class="{ 'is-active': activeMenuIndex === item.index }"
                @click="handleSelect(item.index)"
              >
                <component :is="item.icon" class="nav-icon" :size="16" :stroke-width="1.75" />
                <span v-show="!isCollapsed" class="nav-label">{{ item.title }}</span>
              </button>
            </el-tooltip>
          </template>

          <!-- Grouped Section -->
          <div v-else class="nav-section">
            <!-- Collapsed Icon Rail with Popover -->
            <el-popover
              v-if="isCollapsed"
              placement="right-start"
              trigger="hover"
              :width="196"
              :show-arrow="false"
              :offset="10"
              popper-class="ops-nav-popover"
            >
              <template #reference>
                <button
                  type="button"
                  class="nav-link is-rail-group"
                  :class="{ 'is-group-active': isGroupActive(group) }"
                  :aria-label="group.label"
                >
                  <component :is="group.icon" class="nav-icon" :size="16" :stroke-width="1.75" />
                </button>
              </template>
              <div class="nav-popover-header">{{ group.label }}</div>
              <div class="nav-popover-list">
                <button
                  v-for="item in group.items"
                  :key="item.index"
                  type="button"
                  class="nav-popover-item"
                  :class="{ 'is-active': activeMenuIndex === item.index }"
                  @click="handleSelect(item.index)"
                >
                  <component :is="item.icon" class="nav-popover-icon" :size="14" :stroke-width="1.75" />
                  <span>{{ item.title }}</span>
                </button>
              </div>
            </el-popover>

            <!-- Expanded Section Header + Items -->
            <template v-else>
              <button
                type="button"
                class="nav-section-trigger"
                :class="{ 'is-open': isGroupOpen(group.key), 'is-group-active': isGroupActive(group) }"
                @click="toggleGroup(group.key)"
              >
                <span class="nav-section-title">{{ group.label }}</span>
                <ChevronRight class="nav-section-chevron" :size="13" :stroke-width="1.75" />
              </button>
              <div v-show="isGroupOpen(group.key)" class="nav-section-items">
                <button
                  v-for="item in group.items"
                  :key="item.index"
                  type="button"
                  class="nav-link"
                  :class="{ 'is-active': activeMenuIndex === item.index }"
                  @click="handleSelect(item.index)"
                >
                  <component :is="item.icon" class="nav-icon" :size="16" :stroke-width="1.75" />
                  <span class="nav-label">{{ item.title }}</span>
                </button>
              </div>
            </template>
          </div>
        </template>
      </nav>

      <!-- Sidebar Footer: Quick Search / Collapse -->
      <div class="sidebar-footer">
        <el-tooltip :disabled="!isCollapsed" content="快捷命令面板 (⌘K)" placement="right">
          <button
            type="button"
            class="sidebar-cmd-trigger"
            :class="{ 'is-compact': isCollapsed }"
            @click="commandPaletteRef?.open()"
          >
            <span class="sidebar-cmd-left">
              <Search :size="15" :stroke-width="1.75" />
              <span v-show="!isCollapsed">快捷命令</span>
            </span>
            <kbd v-show="!isCollapsed" class="ops-kbd">⌘K</kbd>
          </button>
        </el-tooltip>
      </div>
    </aside>

    <!-- Main Right Workspace -->
    <div class="ops-workspace">
      <!-- Top Header (54px) -->
      <header class="ops-header">
        <div class="header-left">
          <button
            type="button"
            class="header-icon-btn"
            :title="isCollapsed ? '展开侧边栏' : '折叠侧边栏'"
            :aria-label="isCollapsed ? '展开侧边栏' : '折叠侧边栏'"
            @click="toggleSidebar"
          >
            <PanelLeftOpen v-if="isCollapsed" :size="17" :stroke-width="1.75" />
            <PanelLeftClose v-else :size="17" :stroke-width="1.75" />
          </button>

          <span class="header-divider" aria-hidden="true"></span>

          <!-- Minimalist Breadcrumb -->
          <nav class="header-breadcrumb" aria-label="当前位置">
            <span v-if="currentParentTitle" class="bc-parent">{{ currentParentTitle }}</span>
            <ChevronRight v-if="currentParentTitle" class="bc-sep" :size="13" :stroke-width="1.75" />
            <transition name="title-fade" mode="out-in">
              <span class="bc-current" :key="currentTitle">{{ currentTitle }}</span>
            </transition>
          </nav>
        </div>

        <div class="header-right">
          <!-- Prominent Global Quick Search Trigger (Cmd + K) -->
          <button
            type="button"
            class="header-search-btn"
            @click="commandPaletteRef?.open()"
          >
            <Search :size="14" :stroke-width="1.75" class="search-icon" />
            <span class="search-placeholder">搜索主机、容器、页面...</span>
            <kbd class="ops-kbd">⌘K</kbd>
          </button>

          <!-- Restrained AI Copilot Trigger -->
          <button
            type="button"
            class="header-ghost-btn"
            title="智能运维助手 (Alt+A)"
            @click="copilotDockRef?.toggleDrawer()"
          >
            <Sparkles :size="15" :stroke-width="1.75" />
            <span class="ghost-label">AI 助手</span>
          </button>

          <!-- Theme Switcher -->
          <button
            type="button"
            class="header-icon-btn"
            :title="isDark ? '切换至浅色模式' : '切换至暗黑模式'"
            :aria-label="isDark ? '切换至浅色模式' : '切换至暗黑模式'"
            @click="toggleTheme"
          >
            <Sun v-if="isDark" :size="16" :stroke-width="1.75" />
            <Moon v-else :size="16" :stroke-width="1.75" />
          </button>

          <!-- Alert Notification Entry -->
          <button
            type="button"
            class="header-icon-btn"
            title="告警事件中心"
            aria-label="告警事件中心"
            @click="router.push('/alert/events')"
          >
            <Bell :size="16" :stroke-width="1.75" />
          </button>

          <span class="header-divider" aria-hidden="true"></span>

          <!-- User Avatar Dropdown -->
          <el-dropdown trigger="click" @command="handleUserCommand">
            <button type="button" class="user-menu-trigger" :title="username">
              <span class="user-avatar">{{ (username || 'A').slice(0, 1).toUpperCase() }}</span>
              <span class="user-name">{{ username }}</span>
            </button>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item command="password">
                  <span class="dropdown-item-inner">
                    <Key :size="14" :stroke-width="1.75" />
                    <span>修改密码</span>
                  </span>
                </el-dropdown-item>
                <el-dropdown-item command="logout" divided>
                  <span class="dropdown-item-inner is-danger">
                    <LogOut :size="14" :stroke-width="1.75" />
                    <span>退出登录</span>
                  </span>
                </el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </div>
      </header>

      <!-- Main Viewport Canvas (24px Padding) -->
      <main class="ops-main">
        <router-view v-slot="{ Component, route }">
          <transition name="app-route-fade" mode="out-in">
            <div class="route-view-stage" :key="route.fullPath">
              <component :is="Component" />
            </div>
          </transition>
        </router-view>
      </main>
    </div>

    <!-- Change Password Modal (Preserved 100%) -->
    <el-dialog v-model="changePasswordVisible" title="修改密码" width="460px">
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
  </div>
</template>

<script setup>
import { computed, onMounted, ref, reactive, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import axios from 'axios'
import {
  Activity,
  Archive,
  Bell,
  BellRing,
  Blocks,
  BookOpen,
  Boxes,
  CalendarClock,
  ChevronRight,
  ClipboardList,
  Clock,
  Cloud,
  Container,
  Cpu,
  Database,
  FileCheck2,
  FileCode2,
  FileSearch,
  GitBranch,
  GitCommitHorizontal,
  GitFork,
  Globe,
  HardDrive,
  History,
  Key,
  KeyRound,
  KeySquare,
  Layers,
  LayoutDashboard,
  Lock,
  LogOut,
  Moon,
  Network,
  PanelLeftClose,
  PanelLeftOpen,
  Radar,
  Rocket,
  ScrollText,
  Search,
  Send,
  Server,
  Settings2,
  Shield,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
  Stethoscope,
  Sun,
  Terminal,
  TriangleAlert,
  UserCog,
  Users,
  Wallet,
  Workflow,
  Wrench
} from 'lucide-vue-next'
import { useTheme } from '@/utils/theme'
import GlobalCommandPalette from '@/components/GlobalCommandPalette.vue'
import LazyCopilotDock from '@/components/LazyCopilotDock.vue'
import GlobalSearch from '@/components/common/GlobalSearch.vue'

const SIDEBAR_STORAGE_KEY = 'lazy_sidebar_collapsed'

const route = useRoute()
const router = useRouter()
const { isDark, toggleTheme } = useTheme()

const isCollapsed = ref(localStorage.getItem(SIDEBAR_STORAGE_KEY) === '1')
const globalSearchVisible = ref(false)
const commandPaletteRef = ref(null)
const copilotDockRef = ref(null)
const loading = ref(false)
const changePasswordVisible = ref(false)
const changePasswordSubmitting = ref(false)
const passwordForm = reactive({ old: '', new: '', confirm: '' })

const username = ref('Admin')
const roleCode = ref(localStorage.getItem('role_code') || '')

const toggleSidebar = () => {
  isCollapsed.value = !isCollapsed.value
  localStorage.setItem(SIDEBAR_STORAGE_KEY, isCollapsed.value ? '1' : '0')
}

const currentTitle = computed(() => route.meta?.title || '仪表盘')

const rawGroups = [
  {
    key: 'overview',
    label: '概览',
    icon: LayoutDashboard,
    standalone: true,
    items: [
      { index: '/dashboard', title: '仪表盘', icon: LayoutDashboard, perm: 'dashboard' }
    ]
  },
  {
    key: 'infra',
    label: '资产与网络',
    icon: Server,
    items: [
      { index: '/host', title: '主机管理', icon: Server, perm: 'cmdb' },
      { index: '/cmdb/cloud', title: '云资源', icon: Cloud, perm: 'cmdb' },
      { index: '/cmdb/database', title: '数据库资产', icon: Database, perm: 'cmdb' },
      { index: '/esxi', title: '虚拟化 (ESXi)', icon: HardDrive, perm: 'cmdb' },
      { index: '/cmdb/network-devices', title: '网络与防火墙', icon: Network, perm: 'cmdb' },
      { index: '/cmdb/topology', title: '服务拓扑', icon: GitFork, perm: 'cmdb' },
      { index: '/cmdb/credential', title: '凭据管理', icon: KeyRound, perm: 'cmdb' }
    ]
  },
  {
    key: 'containers',
    label: '容器与编排',
    icon: Boxes,
    items: [
      { index: '/k8s/clusters', title: 'K8s 集群', icon: Boxes, perm: 'k8s' },
      { index: '/docker', title: 'Docker 容器', icon: Container, perm: 'docker' },
      { index: '/k8s/workloads', title: '工作负载', icon: Layers, perm: 'k8s' },
      { index: '/k8s/pods', title: 'Pods', icon: Cpu, perm: 'k8s' },
      { index: '/k8s/services', title: '服务发现', icon: Globe, perm: 'k8s' },
      { index: '/cicd/pipelines', title: '流水线', icon: GitBranch, perm: 'cicd' },
      { index: '/cicd/releases', title: '发布管理', icon: Rocket, perm: 'cicd' }
    ]
  },
  {
    key: 'observability',
    label: '可观测性',
    icon: Activity,
    items: [
      { index: '/monitor/hosts', title: '主机监控', icon: Activity, perm: 'monitor' },
      { index: '/ops/blackbox', title: '业务拨测', icon: Radar, perm: 'cmdb' },
      { index: '/alert/events', title: '告警事件', icon: BellRing, perm: 'alert' },
      { index: '/alert/history', title: '告警复盘', icon: History, perm: 'alert' },
      { index: '/remediation/logs', title: '故障自愈', icon: Wrench, perm: 'remediation' },
      { index: '/oncall/schedules', title: '值班排班', icon: CalendarClock, perm: 'oncall' },
      { index: '/notify/channels', title: '通知渠道', icon: Send, perm: 'notify' },
      { index: '/domain/ssl', title: '域名证书', icon: ShieldCheck, perm: 'domain' },
      { index: '/monitor/metrics', title: '数据源配置', icon: SlidersHorizontal, perm: 'monitor' },
      { index: '/log/query', title: '日志查询', icon: FileSearch, perm: 'log' },
      { index: '/log/library', title: '日志库', icon: ScrollText, perm: 'log' },
      { index: '/log/alerts', title: '日志告警', icon: TriangleAlert, perm: 'log' },
      { index: '/log/permissions', title: '日志权限', icon: Lock, perm: 'log' }
    ]
  },
  {
    key: 'automation',
    label: '自动化与 AI',
    icon: Terminal,
    items: [
      { index: '/executor', title: '批量执行', icon: Terminal, perm: 'executor' },
      { index: '/task/schedules', title: '任务调度', icon: Clock, perm: 'task' },
      { index: '/ops/backups', title: '自动备份', icon: Archive, perm: 'cmdb' },
      { index: '/ops/timeline', title: '变更时间线', icon: GitCommitHorizontal, perm: 'cmdb' },
      { index: '/workorder/orders', title: '运维工单', icon: ClipboardList, perm: 'workorder' },
      { index: '/workflow/workflows', title: '运维编排', icon: Workflow, perm: 'workflow' },
      { index: '/ansible/playbooks', title: 'Ansible 管理', icon: FileCode2, perm: 'ansible' },
      { index: '/ai/assistant', title: 'AI 智能助手', icon: Sparkles, perm: 'ai' },
      { index: '/ai/ops', title: '故障诊断', icon: Stethoscope, perm: 'ai' },
      { index: '/knowledge/docs', title: 'AI 知识库', icon: BookOpen, perm: 'knowledge' },
      { index: '/ai-skills', title: 'AI 技能管理', icon: Blocks, perm: 'ai' },
      { index: '/ai/config', title: '模型接入配置', icon: Settings2, perm: 'ai' }
    ]
  },
  {
    key: 'security',
    label: '安全与审计',
    icon: Shield,
    items: [
      { index: '/jump/assets', title: '堡垒机接入', icon: Shield, perm: 'jump:asset' },
      { index: '/sqlaudit/requests', title: 'SQL 审计', icon: FileCheck2, perm: 'sqlaudit' },
      { index: '/system/users', title: '用户管理', icon: Users, perm: 'system:user' },
      { index: '/system/roles', title: '角色管理', icon: UserCog, perm: 'system:role' },
      { index: '/system/menus', title: '权限管理', icon: KeySquare, perm: 'system:permission' },
      { index: '/cost/overview', title: '成本分析', icon: Wallet, perm: 'cost' }
    ]
  }
]

const navGroups = computed(() => {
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

  return rawGroups
    .map((group) => ({
      ...group,
      items: group.items.filter((item) => hasPerm(item.perm))
    }))
    .filter((group) => group.items.length > 0)
})

const currentParentTitle = computed(() => {
  const path = route.path
  for (const group of navGroups.value) {
    if (group.standalone) continue
    if (group.items.some((item) => item.index === path)) {
      return group.label
    }
  }
  return ''
})

const activeMenuIndex = computed(() => route.path)

const openGroups = ref(new Set(['infra', 'containers']))

const isGroupActive = (group) => group.items.some((item) => item.index === route.path)
const isGroupOpen = (key) => openGroups.value.has(key)

const toggleGroup = (key) => {
  const next = new Set(openGroups.value)
  if (next.has(key)) next.delete(key)
  else next.add(key)
  openGroups.value = next
}

watch(
  () => route.path,
  (path) => {
    for (const group of navGroups.value) {
      if (!group.standalone && group.items.some((item) => item.index === path)) {
        if (!openGroups.value.has(group.key)) {
          const next = new Set(openGroups.value)
          next.add(group.key)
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

const handleUserCommand = (cmd) => {
  if (cmd === 'password') {
    changePasswordVisible.value = true
    return
  }
  if (cmd === 'theme') {
    toggleTheme()
    return
  }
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
    await axios.post(
      '/api/v1/system/user/password',
      { old_password: passwordForm.old, new_password: passwordForm.new },
      { headers: authHeaders }
    )
    ElMessage.success('修改成功，请重新登录')
    localStorage.clear()
    router.push('/login')
  } catch (e) {
    ElMessage.error(e?.response?.data?.message || '修改失败')
  } finally {
    changePasswordSubmitting.value = false
  }
}
</script>

<style scoped>
/* ── Root Application Shell ── */
.ops-shell {
  display: flex;
  width: 100vw;
  height: 100vh;
  overflow: hidden;
  background-color: var(--bg-canvas);
  color: var(--text-primary);
}

/* ── Left Sidebar (220px / 60px Collapsed · Seamless Databricks/WorkOS Shell) ── */
.ops-sidebar {
  width: var(--layout-sidebar-width);
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  background-color: var(--bg-sidebar);
  border-right: 1px solid var(--border-subtle);
  transition: width 0.2s var(--ease-standard);
  overflow: hidden;
  z-index: 30;
}

.ops-sidebar.is-collapsed {
  width: var(--layout-sidebar-collapsed);
}

/* Brand Header */
.sidebar-brand {
  height: var(--layout-header-height);
  padding: 0 16px;
  display: flex;
  align-items: center;
  gap: 10px;
  border-bottom: 1px solid var(--border-subtle);
  cursor: pointer;
  user-select: none;
  flex-shrink: 0;
}

.ops-sidebar.is-collapsed .sidebar-brand {
  justify-content: center;
  padding: 0;
}

.brand-logo {
  width: 24px;
  height: 24px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: var(--cta-bg);
  flex-shrink: 0;
}

.brand-svg {
  width: 24px;
  height: 24px;
  display: block;
}

.brand-text {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.brand-name {
  font-size: 15px;
  font-weight: 600;
  letter-spacing: -0.02em;
  color: var(--text-primary);
  white-space: nowrap;
}

.brand-badge {
  font-size: 10px;
  font-weight: 600;
  letter-spacing: 0.04em;
  padding: 1px 5px;
  border-radius: 4px;
  background-color: var(--bg-muted);
  border: 1px solid var(--border-subtle);
  color: var(--text-muted);
}

/* Navigation Scroll Region */
.sidebar-nav {
  flex: 1;
  overflow-y: auto;
  overflow-x: hidden;
  padding: 12px 10px;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.ops-sidebar.is-collapsed .sidebar-nav {
  padding: 12px 10px;
  align-items: center;
  gap: 6px;
}

.nav-section {
  margin-top: 10px;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.ops-sidebar.is-collapsed .nav-section {
  margin-top: 0;
  width: 100%;
  align-items: center;
}

.nav-section-label {
  padding: 2px 10px 4px;
  font-size: 11px;
  font-weight: 600;
  letter-spacing: 0.06em;
  text-transform: uppercase;
  color: var(--text-muted);
  user-select: none;
}

.nav-section-trigger {
  width: 100%;
  height: 26px;
  padding: 0 10px;
  border: none;
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--text-muted);
  display: flex;
  align-items: center;
  justify-content: space-between;
  cursor: pointer;
  transition: color 0.14s var(--ease-standard), background-color 0.14s var(--ease-standard);
}

.nav-section-trigger:hover {
  color: var(--text-primary);
  background-color: var(--bg-hover);
}

.nav-section-trigger.is-group-active {
  color: var(--text-primary);
}

.nav-section-title {
  font-size: 11px;
  font-weight: 600;
  letter-spacing: 0.06em;
  text-transform: uppercase;
}

.nav-section-chevron {
  opacity: 0.6;
  transition: transform 0.16s var(--ease-standard);
}

.nav-section-trigger.is-open .nav-section-chevron {
  transform: rotate(90deg);
}

.nav-section-items {
  display: flex;
  flex-direction: column;
  gap: 1px;
  margin-top: 2px;
}

/* Nav Link Item (Translucent Active + Left 2px Accent Indicator) */
.nav-link {
  position: relative;
  width: 100%;
  height: 32px;
  padding: 0 10px;
  border: none;
  border-radius: var(--radius-control);
  background: transparent;
  color: var(--text-secondary);
  font-size: 13px;
  font-weight: 500;
  display: flex;
  align-items: center;
  gap: 9px;
  text-align: left;
  cursor: pointer;
  transition: background-color 0.14s var(--ease-standard), color 0.14s var(--ease-standard);
}

.nav-link:hover {
  background-color: var(--bg-hover);
  color: var(--text-primary);
}

.nav-link.is-active {
  background-color: var(--bg-active);
  color: var(--text-primary);
  font-weight: 600;
  box-shadow: var(--shadow-xs), inset 0 0 0 1px var(--border-subtle);
}

.nav-link.is-active::before {
  content: '';
  position: absolute;
  left: 0;
  top: 7px;
  bottom: 7px;
  width: 2.5px;
  border-radius: 0 2px 2px 0;
  background-color: var(--text-primary);
}

.nav-icon {
  flex-shrink: 0;
  opacity: 0.85;
}

.nav-link.is-active .nav-icon {
  opacity: 1;
}

.nav-label {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

/* Collapsed 64px Icon Rail */
.ops-sidebar.is-collapsed .nav-link {
  width: 40px;
  height: 38px;
  padding: 0;
  justify-content: center;
}

.ops-sidebar.is-collapsed .nav-link.is-group-active {
  background-color: var(--bg-active);
  color: var(--accent);
}

.ops-sidebar.is-collapsed .nav-link.is-group-active::before {
  content: '';
  position: absolute;
  left: 0;
  top: 8px;
  bottom: 8px;
  width: 2px;
  border-radius: 0 2px 2px 0;
  background-color: var(--accent);
}

/* Collapsed Popover Menu */
.nav-popover-header {
  padding: 6px 10px 8px;
  font-size: 11px;
  font-weight: 600;
  letter-spacing: 0.06em;
  text-transform: uppercase;
  color: var(--text-muted);
  border-bottom: 1px solid var(--border-subtle);
  margin-bottom: 4px;
}

.nav-popover-list {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.nav-popover-item {
  width: 100%;
  height: 30px;
  padding: 0 10px;
  border: none;
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--text-secondary);
  font-size: 12.5px;
  font-weight: 500;
  display: flex;
  align-items: center;
  gap: 8px;
  text-align: left;
  cursor: pointer;
  transition: background-color 0.12s ease, color 0.12s ease;
}

.nav-popover-item:hover {
  background-color: var(--bg-hover);
  color: var(--text-primary);
}

.nav-popover-item.is-active {
  background-color: var(--bg-active);
  color: var(--accent);
  font-weight: 600;
}

.nav-popover-icon {
  flex-shrink: 0;
}

/* Sidebar Footer */
.sidebar-footer {
  padding: 10px;
  border-top: 1px solid var(--border-subtle);
  flex-shrink: 0;
  display: flex;
  justify-content: center;
}

.sidebar-cmd-trigger {
  width: 100%;
  height: 34px;
  padding: 0 10px;
  border-radius: var(--radius-control);
  background-color: var(--bg-muted);
  border: 1px solid var(--border-subtle);
  color: var(--text-muted);
  font-size: 12.5px;
  font-weight: 500;
  display: flex;
  align-items: center;
  justify-content: space-between;
  cursor: pointer;
  transition: border-color 0.14s ease, color 0.14s ease, background-color 0.14s ease;
}

.sidebar-cmd-trigger:hover {
  border-color: var(--border-strong);
  color: var(--text-primary);
}

.sidebar-cmd-trigger.is-compact {
  width: 40px;
  height: 36px;
  padding: 0;
  justify-content: center;
}

.sidebar-cmd-left {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

/* ── Right Workspace ── */
.ops-workspace {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  background-color: var(--bg-canvas);
}

/* ── Top Header (Slim 48px · Canvas-Matched Shell) ── */
.ops-header {
  height: var(--layout-header-height);
  padding: 0 24px 0 16px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  background-color: var(--bg-canvas);
  border-bottom: 1px solid var(--border-subtle);
  flex-shrink: 0;
  z-index: 20;
}

.header-left {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.header-divider {
  width: 1px;
  height: 16px;
  background-color: var(--border-subtle);
  flex-shrink: 0;
}

.header-breadcrumb {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.bc-parent {
  font-size: 13px;
  font-weight: 500;
  color: var(--text-muted);
  white-space: nowrap;
}

.bc-sep {
  color: var(--text-faint);
  flex-shrink: 0;
}

.bc-current {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--text-primary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.header-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

/* Global Quick Search Button (Cmd + K) */
.header-search-btn {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  height: 30px;
  min-width: 224px;
  padding: 0 7px 0 10px;
  border-radius: var(--radius-control);
  background-color: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  box-shadow: var(--shadow-xs);
  color: var(--text-muted);
  font-size: 12.5px;
  cursor: pointer;
}

.header-search-btn:hover {
  border-color: var(--border-strong);
  color: var(--text-primary);
}

.search-icon {
  flex-shrink: 0;
}

.search-placeholder {
  flex: 1;
  text-align: left;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.ops-kbd {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  height: 20px;
  padding: 0 5px;
  border-radius: 4px;
  background-color: var(--bg-surface);
  border: 1px solid var(--border-default);
  color: var(--text-muted);
  font-size: 10.5px;
  font-weight: 500;
  line-height: 1;
  flex-shrink: 0;
}

.header-ghost-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 32px;
  padding: 0 10px;
  border-radius: var(--radius-control);
  background-color: transparent;
  border: 1px solid var(--border-subtle);
  color: var(--text-secondary);
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
  transition: background-color 0.14s ease, color 0.14s ease, border-color 0.14s ease;
}

.header-ghost-btn:hover {
  background-color: var(--bg-hover);
  border-color: var(--border-strong);
  color: var(--text-primary);
}

.header-icon-btn {
  width: 32px;
  height: 32px;
  border-radius: var(--radius-control);
  background: transparent;
  border: 1px solid transparent;
  color: var(--text-muted);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 0;
  cursor: pointer;
  transition: background-color 0.14s ease, color 0.14s ease, border-color 0.14s ease;
}

.header-icon-btn:hover {
  background-color: var(--bg-hover);
  color: var(--text-primary);
}

/* User Avatar Menu */
.user-menu-trigger {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  height: 32px;
  padding: 0 8px 0 4px;
  border-radius: var(--radius-control);
  background: transparent;
  border: 1px solid transparent;
  color: var(--text-primary);
  cursor: pointer;
  transition: background-color 0.14s ease, border-color 0.14s ease;
}

.user-menu-trigger:hover {
  background-color: var(--bg-hover);
}

.user-avatar {
  width: 24px;
  height: 24px;
  border-radius: 6px;
  background-color: var(--accent-soft);
  border: 1px solid var(--accent-border);
  color: var(--accent);
  font-size: 11.5px;
  font-weight: 600;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.user-name {
  font-size: 13px;
  font-weight: 500;
  max-width: 96px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dropdown-item-inner {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.dropdown-item-inner.is-danger {
  color: var(--status-danger);
}

/* ── Main Content Canvas (24px Padding) ── */
.ops-main {
  flex: 1;
  min-width: 0;
  padding: var(--layout-main-padding);
  overflow: auto;
}

.route-view-stage {
  min-height: 100%;
}

/* Transitions */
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

/* Responsive Header Adaptation */
@media (max-width: 960px) {
  .ops-header {
    padding: 0 14px;
  }
  .header-search-btn {
    min-width: auto;
    padding: 0 8px;
  }
  .search-placeholder,
  .ghost-label,
  .user-name {
    display: none;
  }
  .ops-main {
    padding: 16px;
  }
}
</style>
