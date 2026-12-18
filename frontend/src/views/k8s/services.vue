<template>
  <el-card class="page-card discovery-page">
    <!-- 顶部标题与双维度切换（单机/本地服务 vs K8s 集群服务） -->
    <div class="page-header">
      <div class="header-title-wrap">
        <div class="title-line">
          <h2>服务发现与关联</h2>
          <div class="scope-segmented">
            <button
              type="button"
              class="scope-pill"
              :class="{ active: scopeMode === 'host' }"
              @click="switchScope('host')"
            >
              <span>🖥️ 单机 / 本地服务</span>
              <span class="scope-count">{{ hostSummary.total }}</span>
            </button>
            <button
              type="button"
              class="scope-pill"
              :class="{ active: scopeMode === 'cluster' }"
              @click="switchScope('cluster')"
            >
              <span>☸️ K8s 集群服务</span>
              <span class="scope-count">{{ clusters.length }}</span>
            </button>
          </div>
        </div>
        <p class="page-desc">
          {{ scopeMode === 'host'
            ? '以单一主机或全部纳管主机为单位，通过只读 SSH 自动发现本地监听进程、容器与活跃依赖，并关联业务项目及服务拓扑。'
            : '以 Kubernetes 集群为单位管理 Service 与 Ingress 服务发现资源。' }}
        </p>
      </div>

      <!-- 单机模式工具栏 -->
      <div v-if="scopeMode === 'host'" class="page-actions">
        <el-select
          v-model="selectedHostId"
          placeholder="选择单一主机（默认全部）"
          clearable
          filterable
          class="w-56"
          @change="fetchHostServices"
        >
          <el-option label="全部纳管主机" value="" />
          <el-option
            v-for="h in hosts"
            :key="h.id"
            :label="`${h.name} (${h.ip}:${h.port || 22})`"
            :value="h.id"
          />
        </el-select>
        <el-button type="primary" :loading="discovering" @click="discoverHostServices">
          🔍 {{ selectedHostId ? '发现该主机服务' : '一键发现全部主机服务' }}
        </el-button>
        <el-button plain :loading="syncingTopology" @click="syncToTopology">
          🕸️ 同步到拓扑
        </el-button>
        <el-button plain @click="openManualDialog">+ 手动登记</el-button>
        <el-button v-if="selectedHostObj" type="success" plain @click="openHostWebSSH(selectedHostObj)">
          ⚡ WebSSH
        </el-button>
        <el-button icon="Refresh" @click="fetchHostServices">刷新</el-button>
      </div>

      <!-- K8s 集群模式工具栏 -->
      <div v-else class="page-actions">
        <el-select v-model="clusterId" placeholder="选择集群" class="w-52" @change="handleClusterChange">
          <el-option v-for="c in clusters" :key="c.id" :label="c.display_name || c.name" :value="c.id" />
        </el-select>
        <el-select v-model="namespace" placeholder="命名空间" class="w-52" @change="fetchK8sData">
          <el-option label="全部" value="" />
          <el-option v-for="ns in namespaces" :key="ns.name" :label="ns.name" :value="ns.name" />
        </el-select>
        <el-input v-model="keyword" placeholder="搜索名称/端口/Host" class="w-52" clearable />
        <el-button icon="Refresh" @click="fetchK8sData">刷新</el-button>
      </div>
    </div>

    <!-- ===================== 模式一：单机 / 本地服务发现 ===================== -->
    <div v-if="scopeMode === 'host'" class="mode-stage">
      <!-- 汇总指标条 -->
      <div class="stat-strip">
        <div class="stat-tile" :class="{ active: hostTypeFilter === 'all' }" @click="setHostTypeFilter('all')">
          <div class="tile-label">全部本地服务</div>
          <div class="tile-value">{{ hostSummary.total }}</div>
          <div class="tile-sub">覆盖 {{ hostSummary.hosts_count }} 台主机</div>
        </div>
        <div class="stat-tile" :class="{ active: hostTypeFilter === 'service' }" @click="setHostTypeFilter('service')">
          <div class="tile-label">业务应用服务</div>
          <div class="tile-value is-blue">{{ hostSummary.by_type?.service || 0 }}</div>
          <div class="tile-sub">Java / Go / Node / Python</div>
        </div>
        <div class="stat-tile" :class="{ active: hostTypeFilter === 'gateway' }" @click="setHostTypeFilter('gateway')">
          <div class="tile-label">网关 / 代理</div>
          <div class="tile-value is-teal">{{ hostSummary.by_type?.gateway || 0 }}</div>
          <div class="tile-sub">Nginx / HAProxy / Apache</div>
        </div>
        <div class="stat-tile" :class="{ active: hostTypeFilter === 'database' }" @click="setHostTypeFilter('database')">
          <div class="tile-label">数据库</div>
          <div class="tile-value is-amber">{{ hostSummary.by_type?.database || 0 }}</div>
          <div class="tile-sub">MySQL / PG / Mongo</div>
        </div>
        <div class="stat-tile" :class="{ active: hostTypeFilter === 'cache' }" @click="setHostTypeFilter('cache')">
          <div class="tile-label">缓存 / 消息队列</div>
          <div class="tile-value is-purple">{{ (hostSummary.by_type?.cache || 0) + (hostSummary.by_type?.mq || 0) }}</div>
          <div class="tile-sub">Redis / Kafka / MQ</div>
        </div>
        <div class="stat-tile" :class="{ active: hostTypeFilter === 'container' }" @click="setHostTypeFilter('container')">
          <div class="tile-label">容器 / 已入拓扑</div>
          <div class="tile-value is-green">{{ hostSummary.synced_topology_count }}</div>
          <div class="tile-sub">容器 {{ hostSummary.by_type?.container || 0 }} 项</div>
        </div>
      </div>

      <!-- 过滤条 -->
      <div class="filter-bar">
        <el-select v-model="hostTypeFilter" placeholder="服务分类" class="w-40" @change="fetchHostServices">
          <el-option label="全部分类" value="all" />
          <el-option label="业务服务" value="service" />
          <el-option label="网关 / 代理" value="gateway" />
          <el-option label="数据库" value="database" />
          <el-option label="缓存" value="cache" />
          <el-option label="消息队列" value="mq" />
          <el-option label="Docker 容器" value="container" />
        </el-select>
        <el-input
          v-model="hostKeyword"
          placeholder="搜索服务名 / 主机名 / IP / 端口 / 进程 / 项目"
          class="w-72"
          clearable
          @keyup.enter="fetchHostServices"
          @clear="fetchHostServices"
        />
        <el-button @click="fetchHostServices">查询</el-button>
        <span v-if="selectedHostServiceRows.length > 0" class="sel-hint">
          已勾选 {{ selectedHostServiceRows.length }} 项
        </span>
        <div class="filter-right">
          <el-button link type="primary" @click="router.push('/cmdb/topology')">查看服务拓扑图 →</el-button>
        </div>
      </div>

      <!-- 本地服务列表 -->
      <div class="table-scroll" v-loading="loadingHostServices">
        <el-table
          :data="hostServices"
          stripe
          style="width: 100%; min-width: 980px"
          @selection-change="selectedHostServiceRows = $event"
        >
          <el-table-column type="selection" width="44" />
          <el-table-column label="服务名称 / 进程" min-width="210">
            <template #default="{ row }">
              <div class="svc-name-main">{{ row.name }}</div>
              <el-tooltip :content="row.command_line || row.process_name || '-'" placement="top" :show-after="300" :disabled="!row.command_line">
                <div class="svc-name-sub">
                  <span>{{ row.process_name || row.source }}</span>
                  <span v-if="row.pid"> · PID {{ row.pid }}</span>
                </div>
              </el-tooltip>
            </template>
          </el-table-column>

          <el-table-column label="所属主机" min-width="175">
            <template #default="{ row }">
              <button type="button" class="host-chip" @click="filterBySingleHost(row.host_id)">
                {{ row.host_name || '-' }}
              </button>
              <div class="mono-sub">{{ row.host_ip || '-' }}</div>
            </template>
          </el-table-column>

          <el-table-column label="类型 / 来源" width="128">
            <template #default="{ row }">
              <div class="type-stack">
                <el-tag :type="hostSvcTypeTag(row.service_type)" size="small" effect="light">
                  {{ hostSvcTypeLabel(row.service_type) }}
                </el-tag>
                <span class="src-sub">{{ sourceLabel(row.source) }}</span>
              </div>
            </template>
          </el-table-column>

          <el-table-column label="监听端口" width="155">
            <template #default="{ row }">
              <div class="port-badge">
                <span>{{ row.listen_addr || '0.0.0.0' }}:<strong>{{ row.port || '-' }}</strong></span>
              </div>
              <div class="mono-sub">{{ (row.protocol || 'tcp').toUpperCase() }}</div>
            </template>
          </el-table-column>

          <el-table-column label="所属项目 / 关联应用" min-width="155">
            <template #default="{ row }">
              <div v-if="row.project" class="proj-pill">{{ row.project }}</div>
              <div v-else class="muted-text">未归属项目</div>
              <div v-if="row.linked_app" class="svc-name-sub">应用: {{ row.linked_app }}</div>
            </template>
          </el-table-column>

          <el-table-column label="上下游依赖关联" min-width="210">
            <template #default="{ row }">
              <div class="links-wrap">
                <el-tag
                  v-for="(lk, idx) in parseLinks(row.linked_targets).slice(0, 3)"
                  :key="idx"
                  size="small"
                  effect="plain"
                  :type="lk.auto ? 'success' : 'primary'"
                  class="link-chip"
                >
                  → {{ lk.name }}
                </el-tag>
                <span v-if="parseLinks(row.linked_targets).length > 3" class="more-link">
                  +{{ parseLinks(row.linked_targets).length - 3 }}
                </span>
                <button
                  v-if="parseLinks(row.linked_targets).length === 0"
                  type="button"
                  class="add-link-btn"
                  @click="openLinkDrawer(row)"
                >
                  + 关联依赖
                </button>
              </div>
            </template>
          </el-table-column>

          <el-table-column label="拓扑" width="88" align="center">
            <template #default="{ row }">
              <el-tag v-if="row.topology_node_id" type="success" size="small" effect="light">已同步</el-tag>
              <span v-else class="muted-text">未同步</span>
            </template>
          </el-table-column>

          <el-table-column label="操作" width="144" fixed="right" align="center">
            <template #default="{ row }">
              <div class="row-actions">
                <button type="button" class="tbl-action is-edit" @click="openLinkDrawer(row)">关联</button>
                <button type="button" class="tbl-action is-del" @click="deleteHostService(row)">删除</button>
              </div>
            </template>
          </el-table-column>

          <template #empty>
            <el-empty description="暂未发现本地服务，点击上方「一键发现全部主机服务」或选择单一主机扫描" :image-size="72">
              <el-button type="primary" :loading="discovering" @click="discoverHostServices">立即扫描主机服务</el-button>
            </el-empty>
          </template>
        </el-table>
      </div>
    </div>

    <!-- ===================== 模式二：K8s 集群服务发现 ===================== -->
    <div v-else class="mode-stage">
      <el-alert
        v-if="clusters.length === 0"
        type="info"
        :closable="false"
        show-icon
        title="当前尚未接入 Kubernetes 集群，你可以先切换到「🖥️ 单机 / 本地服务」发现并管理云主机/本地主机服务，或前往「集群管理」接入 K8s。"
        style="margin-bottom: 14px;"
      />
      <el-tabs v-model="activeTab">
        <el-tab-pane label="Services" name="services">
          <el-row :gutter="14" class="summary-row">
            <el-col :span="4"><el-card shadow="never"><div class="card-title">总数</div><div class="card-value">{{ serviceStats.total }}</div></el-card></el-col>
            <el-col :span="4"><el-card shadow="never"><div class="card-title">ClusterIP</div><div class="card-value">{{ serviceStats.clusterip }}</div></el-card></el-col>
            <el-col :span="4"><el-card shadow="never"><div class="card-title">NodePort</div><div class="card-value">{{ serviceStats.nodeport }}</div></el-card></el-col>
            <el-col :span="4"><el-card shadow="never"><div class="card-title">LoadBalancer</div><div class="card-value">{{ serviceStats.loadbalancer }}</div></el-card></el-col>
            <el-col :span="4"><el-card shadow="never"><div class="card-title">ExternalName</div><div class="card-value">{{ serviceStats.externalname }}</div></el-card></el-col>
          </el-row>
          <div class="tab-filters">
            <el-select v-model="serviceTypeFilter" placeholder="类型" class="w-40" clearable>
              <el-option label="ClusterIP" value="ClusterIP" />
              <el-option label="NodePort" value="NodePort" />
              <el-option label="LoadBalancer" value="LoadBalancer" />
              <el-option label="ExternalName" value="ExternalName" />
            </el-select>
          </div>
          <div class="table-scroll">
            <el-table :fit="true" :data="filteredServices" stripe style="width: 100%; min-width: 1120px">
              <el-table-column prop="namespace" label="命名空间" min-width="140" />
              <el-table-column prop="name" label="名称" min-width="200" />
              <el-table-column prop="type" label="类型" width="120" />
              <el-table-column prop="cluster_ip" label="ClusterIP" min-width="140" />
              <el-table-column label="端口" min-width="160">
                <template #default="scope">
                  <el-tag v-for="p in scope.row.ports" :key="p" size="small" class="mr-2">{{ p }}</el-tag>
                </template>
              </el-table-column>
              <el-table-column label="Selector" min-width="200">
                <template #default="scope">
                  <el-tag v-for="(v, k) in scope.row.selector" :key="k" size="small" class="mr-2">{{ k }}={{ v }}</el-tag>
                </template>
              </el-table-column>
              <el-table-column label="创建时间" min-width="180">
                <template #default="scope">
                  <div>{{ formatTime(scope.row.created_at) }}</div>
                  <div class="text-xs text-gray-400">{{ formatSince(scope.row.created_at) }}</div>
                </template>
              </el-table-column>
            </el-table>
          </div>
        </el-tab-pane>

        <el-tab-pane label="Ingresses" name="ingresses">
          <el-row :gutter="14" class="summary-row">
            <el-col :span="6"><el-card shadow="never"><div class="card-title">总数</div><div class="card-value">{{ ingressStats.total }}</div></el-card></el-col>
            <el-col :span="6"><el-card shadow="never"><div class="card-title">带 Host</div><div class="card-value">{{ ingressStats.withHosts }}</div></el-card></el-col>
            <el-col :span="6"><el-card shadow="never"><div class="card-title">Class 数</div><div class="card-value">{{ ingressStats.classes }}</div></el-card></el-col>
          </el-row>
          <div class="table-scroll">
            <el-table :fit="true" :data="filteredIngresses" stripe style="width: 100%; min-width: 1000px">
              <el-table-column prop="namespace" label="命名空间" min-width="140" />
              <el-table-column prop="name" label="名称" min-width="200" />
              <el-table-column prop="class_name" label="Class" width="160" />
              <el-table-column label="Hosts" min-width="220">
                <template #default="scope">
                  <el-tag v-for="h in scope.row.hosts" :key="h" size="small" class="mr-2">{{ h }}</el-tag>
                </template>
              </el-table-column>
              <el-table-column label="创建时间" min-width="180">
                <template #default="scope">
                  <div>{{ formatTime(scope.row.created_at) }}</div>
                  <div class="text-xs text-gray-400">{{ formatSince(scope.row.created_at) }}</div>
                </template>
              </el-table-column>
            </el-table>
          </div>
        </el-tab-pane>
      </el-tabs>
    </div>

    <!-- 抽屉：本地服务关联与依赖编排 -->
    <el-drawer
      v-model="linkDrawerVisible"
      :title="`服务关联配置 · ${linkForm.name || ''}`"
      size="520px"
      append-to-body
    >
      <div v-if="editingService" class="drawer-content">
        <div class="drawer-meta-card">
          <div><strong>所属主机：</strong>{{ editingService.host_name }} ({{ editingService.host_ip }}:{{ editingService.port }})</div>
          <div v-if="editingService.command_line" class="cmd-preview">{{ editingService.command_line }}</div>
        </div>

        <el-form :model="linkForm" label-position="top" size="default">
          <el-form-item label="服务显示名称">
            <el-input v-model="linkForm.name" />
          </el-form-item>
          <div class="two-col">
            <el-form-item label="服务分类">
              <el-select v-model="linkForm.service_type" style="width: 100%">
                <el-option label="业务服务" value="service" />
                <el-option label="网关 / 代理" value="gateway" />
                <el-option label="数据库" value="database" />
                <el-option label="缓存" value="cache" />
                <el-option label="消息队列" value="mq" />
                <el-option label="Docker 容器" value="container" />
              </el-select>
            </el-form-item>
            <el-form-item label="环境">
              <el-select v-model="linkForm.environment" clearable placeholder="选择环境" style="width: 100%">
                <el-option label="生产 (prod)" value="prod" />
                <el-option label="预发 (pre)" value="pre" />
                <el-option label="测试 (test)" value="test" />
                <el-option label="开发 (dev)" value="dev" />
              </el-select>
            </el-form-item>
          </div>
          <div class="two-col">
            <el-form-item label="所属业务 / 项目">
              <el-input v-model="linkForm.project" placeholder="如：微信商城、爱诗家" />
            </el-form-item>
            <el-form-item label="关联应用名">
              <el-input v-model="linkForm.linked_app" placeholder="如：wechatSrv" />
            </el-form-item>
          </div>

          <el-form-item label="关联下游依赖（RDS / Redis / 其他主机服务）">
            <div class="candidate-add-row">
              <el-select
                v-model="selectedCandidateKey"
                filterable
                clearable
                placeholder="从 CMDB 主机服务 / 数据库 / 云资源选择关联目标"
                style="flex: 1"
              >
                <el-option
                  v-for="(c, idx) in linkCandidates"
                  :key="idx"
                  :label="`${c.name} (${c.endpoint})`"
                  :value="`${c.type}|${c.id || ''}|${c.endpoint}`"
                />
              </el-select>
              <el-button type="primary" plain @click="addCandidateLink">添加</el-button>
            </div>

            <div v-if="linkForm.linked_targets.length > 0" class="linked-list">
              <div v-for="(lk, idx) in linkForm.linked_targets" :key="idx" class="linked-item">
                <div>
                  <span class="linked-name">{{ lk.name }}</span>
                  <span class="linked-ep">{{ lk.endpoint }}</span>
                  <el-tag v-if="lk.auto" size="small" type="success" effect="plain" style="margin-left: 6px;">自动发现</el-tag>
                </div>
                <el-button link type="danger" size="small" @click="removeLink(idx)">移除</el-button>
              </div>
            </div>
            <div v-else class="muted-text" style="margin-top: 6px;">暂无下游关联，可从上方选择或自动扫描识别。</div>
          </el-form-item>

          <el-form-item label="服务备注">
            <el-input v-model="linkForm.remark" type="textarea" :rows="3" placeholder="记录负责人、启动路径、配置文件位置等" />
          </el-form-item>
        </el-form>

        <div class="drawer-footer">
          <el-button @click="linkDrawerVisible = false">取消</el-button>
          <el-button type="primary" plain :loading="savingLink" @click="saveLinkDrawer(false)">保存关联</el-button>
          <el-button type="primary" :loading="savingLink" @click="saveLinkDrawer(true)">保存并同步拓扑</el-button>
        </div>
      </div>
    </el-drawer>

    <!-- 弹窗：手动登记单机本地服务 -->
    <el-dialog append-to-body v-model="manualDialogVisible" title="手动登记单机本地服务" width="520px">
      <el-form :model="manualForm" label-width="96px">
        <el-form-item label="所属主机" required>
          <el-select v-model="manualForm.host_id" filterable placeholder="选择 CMDB 主机" style="width: 100%">
            <el-option v-for="h in hosts" :key="h.id" :label="`${h.name} (${h.ip})`" :value="h.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="服务名称" required>
          <el-input v-model="manualForm.name" placeholder="如：wechatSrv / nginx / mysql" />
        </el-form-item>
        <el-form-item label="服务分类">
          <el-select v-model="manualForm.service_type" style="width: 100%">
            <el-option label="业务服务" value="service" />
            <el-option label="网关 / 代理" value="gateway" />
            <el-option label="数据库" value="database" />
            <el-option label="缓存" value="cache" />
            <el-option label="消息队列" value="mq" />
            <el-option label="Docker 容器" value="container" />
          </el-select>
        </el-form-item>
        <el-form-item label="协议 / 端口">
          <div class="two-col" style="width: 100%">
            <el-select v-model="manualForm.protocol">
              <el-option label="HTTP" value="http" />
              <el-option label="HTTPS" value="https" />
              <el-option label="TCP" value="tcp" />
              <el-option label="MySQL" value="mysql" />
              <el-option label="Redis" value="redis" />
              <el-option label="gRPC" value="grpc" />
            </el-select>
            <el-input-number v-model="manualForm.port" :min="1" :max="65535" style="width: 100%" />
          </div>
        </el-form-item>
        <el-form-item label="所属项目">
          <el-input v-model="manualForm.project" placeholder="可选：留空自动继承主机分组" />
        </el-form-item>
        <el-form-item label="备注">
          <el-input v-model="manualForm.remark" type="textarea" :rows="2" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="manualDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="savingManual" @click="submitManualService">确认登记</el-button>
      </template>
    </el-dialog>

    <!-- 站内 WebSSH 抽屉 -->
    <WebTerminalDrawer v-model="terminalDrawerVisible" :host-info="activeTerminalHost" />
  </el-card>
</template>

<script setup>
import { ref, reactive, onMounted, computed } from 'vue'
import { useRouter } from 'vue-router'
import axios from 'axios'
import { ElMessage, ElMessageBox } from 'element-plus'
import { getErrorMessage } from '@/utils/error'
import WebTerminalDrawer from '@/components/common/WebTerminalDrawer.vue'

const router = useRouter()
const authHeaders = () => ({ Authorization: `Bearer ${localStorage.getItem('token')}` })

// 视图模式：host (单机/本地服务) | cluster (K8s 集群)
const scopeMode = ref('host')

// ================= 单机 / 本地服务状态 =================
const hosts = ref([])
const selectedHostId = ref('')
const hostServices = ref([])
const loadingHostServices = ref(false)
const discovering = ref(false)
const syncingTopology = ref(false)
const hostTypeFilter = ref('all')
const hostKeyword = ref('')
const selectedHostServiceRows = ref([])
const hostSummary = reactive({
  total: 0,
  hosts_count: 0,
  running_count: 0,
  synced_topology_count: 0,
  by_type: { service: 0, gateway: 0, database: 0, cache: 0, mq: 0, container: 0, system: 0 }
})

const selectedHostObj = computed(() => hosts.value.find((h) => h.id === selectedHostId.value) || null)

// 关联抽屉状态
const linkDrawerVisible = ref(false)
const editingService = ref(null)
const savingLink = ref(false)
const linkCandidates = ref([])
const selectedCandidateKey = ref('')
const linkForm = reactive({
  name: '',
  service_type: 'service',
  environment: '',
  project: '',
  linked_app: '',
  linked_targets: [],
  remark: ''
})

// 手动登记弹窗
const manualDialogVisible = ref(false)
const savingManual = ref(false)
const manualForm = reactive({
  host_id: '',
  name: '',
  service_type: 'service',
  protocol: 'http',
  port: 8080,
  project: '',
  remark: ''
})

// WebSSH 抽屉
const terminalDrawerVisible = ref(false)
const activeTerminalHost = ref(null)

// ================= K8s 集群状态 =================
const clusters = ref([])
const namespaces = ref([])
const clusterId = ref('')
const namespace = ref('')
const activeTab = ref('services')
const services = ref([])
const ingresses = ref([])
const keyword = ref('')
const serviceTypeFilter = ref('')

const switchScope = (mode) => {
  scopeMode.value = mode
  if (mode === 'host') {
    fetchHostServices()
  } else if (clusterId.value) {
    fetchK8sData()
  }
}

const fetchHosts = async () => {
  try {
    const res = await axios.get('/api/v1/cmdb/hosts', { headers: authHeaders() })
    hosts.value = res.data?.data || []
  } catch {}
}

const fetchHostServices = async () => {
  loadingHostServices.value = true
  try {
    const res = await axios.get('/api/v1/cmdb/host-services', {
      headers: authHeaders(),
      params: {
        host_id: selectedHostId.value || '',
        service_type: hostTypeFilter.value || 'all',
        keyword: hostKeyword.value.trim()
      }
    })
    const data = res.data?.data || {}
    hostServices.value = data.items || []
    if (data.summary) {
      hostSummary.total = data.summary.total || 0
      hostSummary.hosts_count = data.summary.hosts_count || 0
      hostSummary.running_count = data.summary.running_count || 0
      hostSummary.synced_topology_count = data.summary.synced_topology_count || 0
      hostSummary.by_type = data.summary.by_type || hostSummary.by_type
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '获取单机本地服务失败'))
  } finally {
    loadingHostServices.value = false
  }
}

const setHostTypeFilter = (t) => {
  hostTypeFilter.value = t
  fetchHostServices()
}

const filterBySingleHost = (hostId) => {
  if (!hostId) return
  selectedHostId.value = selectedHostId.value === hostId ? '' : hostId
  fetchHostServices()
}

const discoverHostServices = async () => {
  discovering.value = true
  try {
    const payload = selectedHostId.value ? { host_id: selectedHostId.value } : {}
    const res = await axios.post('/api/v1/cmdb/host-services/discover', payload, {
      headers: authHeaders(),
      timeout: 90000
    })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '服务发现完成')
      await fetchHostServices()
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '扫描本地服务失败'))
  } finally {
    discovering.value = false
  }
}

const syncToTopology = async () => {
  syncingTopology.value = true
  try {
    const payload = {}
    if (selectedHostServiceRows.value.length > 0) {
      payload.service_ids = selectedHostServiceRows.value.map((r) => r.id)
    } else if (selectedHostId.value) {
      payload.host_id = selectedHostId.value
    }
    const res = await axios.post('/api/v1/cmdb/host-services/sync-topology', payload, { headers: authHeaders() })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '已同步到服务拓扑')
      await fetchHostServices()
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '同步到服务拓扑失败'))
  } finally {
    syncingTopology.value = false
  }
}

const parseLinks = (raw) => {
  if (!raw) return []
  try {
    const arr = JSON.parse(raw)
    return Array.isArray(arr) ? arr : []
  } catch {
    return []
  }
}

const openLinkDrawer = async (row) => {
  editingService.value = row
  linkForm.name = row.name || ''
  linkForm.service_type = row.service_type || 'service'
  linkForm.environment = row.environment || ''
  linkForm.project = row.project || ''
  linkForm.linked_app = row.linked_app || ''
  linkForm.linked_targets = parseLinks(row.linked_targets)
  linkForm.remark = row.remark || ''
  selectedCandidateKey.value = ''
  linkDrawerVisible.value = true
  try {
    const res = await axios.get('/api/v1/cmdb/host-services/link-candidates', { headers: authHeaders() })
    linkCandidates.value = (res.data?.data || []).filter((c) => c.id !== row.id)
  } catch {}
}

const addCandidateLink = () => {
  if (!selectedCandidateKey.value) return
  const found = linkCandidates.value.find(
    (c) => `${c.type}|${c.id || ''}|${c.endpoint}` === selectedCandidateKey.value
  )
  if (!found) return
  const exists = linkForm.linked_targets.some((t) => t.endpoint === found.endpoint && t.name === found.name)
  if (!exists) {
    linkForm.linked_targets.push({ ...found, auto: false })
  }
  selectedCandidateKey.value = ''
}

const removeLink = (idx) => {
  linkForm.linked_targets.splice(idx, 1)
}

const saveLinkDrawer = async (andSync) => {
  if (!editingService.value) return
  savingLink.value = true
  try {
    const res = await axios.put(
      `/api/v1/cmdb/host-services/${editingService.value.id}`,
      {
        name: linkForm.name,
        service_type: linkForm.service_type,
        environment: linkForm.environment,
        project: linkForm.project,
        linked_app: linkForm.linked_app,
        linked_targets: linkForm.linked_targets,
        remark: linkForm.remark
      },
      { headers: authHeaders() }
    )
    if (res.data?.code === 0) {
      if (andSync) {
        await axios.post(
          '/api/v1/cmdb/host-services/sync-topology',
          { service_ids: [editingService.value.id] },
          { headers: authHeaders() }
        )
        ElMessage.success('已保存服务关联并同步到服务拓扑')
      } else {
        ElMessage.success('已保存服务关联')
      }
      linkDrawerVisible.value = false
      await fetchHostServices()
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '保存关联失败'))
  } finally {
    savingLink.value = false
  }
}

const deleteHostService = async (row) => {
  try {
    await ElMessageBox.confirm(`确认删除本地服务「${row.name} (${row.host_name}:${row.port})」？`, '删除确认', {
      type: 'warning'
    })
    await axios.delete(`/api/v1/cmdb/host-services/${row.id}`, { headers: authHeaders() })
    ElMessage.success('已删除')
    await fetchHostServices()
  } catch {}
}

const openManualDialog = () => {
  manualForm.host_id = selectedHostId.value || (hosts.value[0]?.id || '')
  manualForm.name = ''
  manualForm.service_type = 'service'
  manualForm.protocol = 'http'
  manualForm.port = 8080
  manualForm.project = ''
  manualForm.remark = ''
  manualDialogVisible.value = true
}

const submitManualService = async () => {
  if (!manualForm.host_id || !manualForm.name.trim()) {
    ElMessage.warning('请选择所属主机并填写服务名称')
    return
  }
  savingManual.value = true
  try {
    const res = await axios.post('/api/v1/cmdb/host-services', manualForm, { headers: authHeaders() })
    if (res.data?.code === 0) {
      ElMessage.success('已登记本地服务')
      manualDialogVisible.value = false
      await fetchHostServices()
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '登记本地服务失败'))
  } finally {
    savingManual.value = false
  }
}

const openHostWebSSH = (host) => {
  if (!host) return
  activeTerminalHost.value = {
    id: host.id,
    name: host.name,
    hostname: host.name,
    ip: host.ip,
    port: host.port || 22,
    username: host.credential?.username || 'root',
    os: host.os || ''
  }
  terminalDrawerVisible.value = true
}

const hostSvcTypeLabel = (t) => ({
  service: '业务服务',
  gateway: '网关代理',
  database: '数据库',
  cache: '缓存',
  mq: '消息队列',
  container: '容器',
  system: '系统'
}[t] || t || '服务')

const hostSvcTypeTag = (t) => ({
  service: 'primary',
  gateway: 'success',
  database: 'warning',
  cache: 'danger',
  mq: 'info',
  container: ''
}[t] || 'info')

const sourceLabel = (s) => ({
  listen_port: '端口发现',
  docker: 'Docker',
  manual: '手动登记'
}[s] || s || '-')

// ================= K8s 集群方法 =================
const fetchClusters = async () => {
  try {
    const res = await axios.get('/api/v1/k8s/clusters', { headers: authHeaders() })
    clusters.value = res.data?.data || []
    if (!clusterId.value && clusters.value.length > 0) {
      clusterId.value = clusters.value[0].id
    }
  } catch {}
}

const fetchNamespaces = async () => {
  if (!clusterId.value) return
  try {
    const res = await axios.get(`/api/v1/k8s/clusters/${clusterId.value}/namespaces`, { headers: authHeaders() })
    namespaces.value = res.data?.data || []
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '获取命名空间失败'))
  }
}

const fetchK8sData = async () => {
  if (!clusterId.value) return
  const params = { namespace: namespace.value || '' }
  try {
    const [svcRes, ingRes] = await Promise.all([
      axios.get(`/api/v1/k8s/clusters/${clusterId.value}/services`, { headers: authHeaders(), params }),
      axios.get(`/api/v1/k8s/clusters/${clusterId.value}/ingresses`, { headers: authHeaders(), params })
    ])
    services.value = svcRes.data?.data || []
    ingresses.value = ingRes.data?.data || []
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '获取服务与 Ingress 失败'))
  }
}

const handleClusterChange = async () => {
  await fetchNamespaces()
  namespace.value = ''
  await fetchK8sData()
}

const filteredServices = computed(() => {
  const key = keyword.value.trim().toLowerCase()
  return services.value.filter((s) => {
    if (serviceTypeFilter.value && s.type !== serviceTypeFilter.value) return false
    if (!key) return true
    const ports = (s.ports || []).join(',')
    return `${s.name || ''} ${ports}`.toLowerCase().includes(key)
  })
})

const filteredIngresses = computed(() => {
  const key = keyword.value.trim().toLowerCase()
  return ingresses.value.filter((i) => {
    if (!key) return true
    const hostsStr = (i.hosts || []).join(',')
    return `${i.name || ''} ${hostsStr}`.toLowerCase().includes(key)
  })
})

const serviceStats = computed(() => {
  const stats = { total: filteredServices.value.length, clusterip: 0, nodeport: 0, loadbalancer: 0, externalname: 0 }
  filteredServices.value.forEach((s) => {
    const t = (s.type || '').toLowerCase()
    if (t === 'clusterip') stats.clusterip += 1
    if (t === 'nodeport') stats.nodeport += 1
    if (t === 'loadbalancer') stats.loadbalancer += 1
    if (t === 'externalname') stats.externalname += 1
  })
  return stats
})

const ingressStats = computed(() => {
  const classes = new Set()
  let withHosts = 0
  filteredIngresses.value.forEach((i) => {
    if (i.class_name) classes.add(i.class_name)
    if (i.hosts && i.hosts.length > 0) withHosts += 1
  })
  return { total: filteredIngresses.value.length, withHosts, classes: classes.size }
})

const formatTime = (value) => {
  if (!value) return '-'
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return String(value)
  const pad = (v) => String(v).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}

const formatSince = (value) => {
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return '-'
  const diff = Date.now() - d.getTime()
  const min = Math.floor(diff / 60000)
  if (min < 1) return '刚刚'
  if (min < 60) return `${min}m`
  const h = Math.floor(min / 60)
  if (h < 24) return `${h}h`
  return `${Math.floor(h / 24)}d`
}

onMounted(async () => {
  await Promise.all([fetchHosts(), fetchHostServices(), fetchClusters()])
  if (clusters.value.length > 0) {
    await fetchNamespaces()
    await fetchK8sData()
  }
})
</script>

<style scoped>
.page-card { max-width: 100%; margin: 0; }
.page-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  flex-wrap: wrap;
  margin-bottom: 16px;
}
.title-line {
  display: flex;
  align-items: center;
  gap: 14px;
  flex-wrap: wrap;
}
.title-line h2 { margin: 0; font-size: 19px; font-weight: 700; }
.page-desc { color: var(--el-text-color-secondary); margin: 6px 0 0; font-size: 13px; }
.page-actions { display: flex; gap: 8px; flex-wrap: wrap; align-items: center; }

.scope-segmented {
  display: inline-flex;
  padding: 3px;
  border-radius: 999px;
  background: rgba(148, 163, 184, 0.14);
  border: 1px solid rgba(148, 163, 184, 0.24);
}
.scope-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  border: none;
  background: transparent;
  color: var(--el-text-color-regular);
  font-size: 12.5px;
  font-weight: 500;
  padding: 5px 12px;
  border-radius: 999px;
  cursor: pointer;
  transition: all 0.2s ease;
}
.scope-pill.active {
  background: #ffffff;
  color: #1d4ed8;
  font-weight: 600;
  box-shadow: 0 2px 8px rgba(37, 99, 235, 0.14);
}
.scope-count {
  font-size: 11px;
  padding: 0 6px;
  border-radius: 999px;
  background: rgba(37, 99, 235, 0.1);
  color: #1d4ed8;
}

.stat-strip {
  display: grid;
  grid-template-columns: repeat(6, minmax(0, 1fr));
  gap: 10px;
  margin-bottom: 14px;
}
.stat-tile {
  background: rgba(248, 250, 252, 0.78);
  border: 1px solid rgba(148, 163, 184, 0.22);
  border-radius: 14px;
  padding: 12px 14px;
  cursor: pointer;
  transition: all 0.18s ease;
}
.stat-tile:hover {
  border-color: rgba(37, 99, 235, 0.36);
  transform: translateY(-1px);
}
.stat-tile.active {
  border-color: #2563eb;
  background: rgba(37, 99, 235, 0.06);
}
.tile-label { font-size: 12px; color: var(--el-text-color-secondary); }
.tile-value { font-size: 22px; font-weight: 700; margin-top: 4px; color: var(--el-text-color-primary); font-variant-numeric: tabular-nums; }
.tile-value.is-blue { color: #2563eb; }
.tile-value.is-teal { color: #0d9488; }
.tile-value.is-amber { color: #d97706; }
.tile-value.is-purple { color: #7c3aed; }
.tile-value.is-green { color: #059669; }
.tile-sub { font-size: 11.5px; color: var(--el-text-color-secondary); margin-top: 2px; }

.filter-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  margin-bottom: 12px;
}
.filter-right { margin-left: auto; }
.sel-hint { font-size: 12px; color: #2563eb; font-weight: 500; }

.svc-name-main { font-weight: 600; color: var(--el-text-color-primary); font-size: 13.5px; }
.svc-name-sub { font-size: 11.5px; color: var(--el-text-color-secondary); margin-top: 2px; }
.mono-sub { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11.5px; color: var(--el-text-color-secondary); margin-top: 2px; }

.host-chip {
  border: 1px solid rgba(37, 99, 235, 0.22);
  background: rgba(37, 99, 235, 0.08);
  color: #1d4ed8;
  font-size: 12px;
  font-weight: 600;
  padding: 2px 9px;
  border-radius: 999px;
  cursor: pointer;
  transition: all 0.15s ease;
}
.host-chip:hover { background: #2563eb; color: #fff; }

.type-stack { display: flex; flex-direction: column; align-items: flex-start; gap: 3px; }
.src-sub { font-size: 11px; color: var(--el-text-color-secondary); }

.port-badge {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 12.5px;
  color: var(--el-text-color-primary);
}
.proj-pill {
  display: inline-block;
  font-size: 12px;
  font-weight: 500;
  padding: 2px 8px;
  border-radius: 999px;
  background: rgba(15, 23, 42, 0.06);
  color: var(--el-text-color-primary);
}
.muted-text { font-size: 12px; color: var(--el-text-color-placeholder); }

.links-wrap { display: flex; flex-wrap: wrap; gap: 4px; align-items: center; }
.link-chip { max-width: 170px; overflow: hidden; text-overflow: ellipsis; }
.more-link { font-size: 11.5px; color: var(--el-text-color-secondary); }
.add-link-btn {
  border: 1px dashed rgba(148, 163, 184, 0.6);
  background: transparent;
  color: var(--el-text-color-secondary);
  font-size: 11.5px;
  padding: 2px 8px;
  border-radius: 999px;
  cursor: pointer;
}
.add-link-btn:hover { border-color: #2563eb; color: #2563eb; }

.row-actions { display: inline-flex; gap: 6px; align-items: center; white-space: nowrap; }
.tbl-action {
  border: 1px solid transparent;
  border-radius: 999px;
  padding: 3px 10px;
  font-size: 12px;
  white-space: nowrap;
  flex-shrink: 0;
  cursor: pointer;
  transition: all 0.15s ease;
}
.tbl-action.is-edit {
  color: #1d4ed8;
  background: rgba(37, 99, 235, 0.1);
  border-color: rgba(37, 99, 235, 0.22);
}
.tbl-action.is-edit:hover { background: #2563eb; color: #fff; }
.tbl-action.is-del {
  color: #dc2626;
  background: rgba(239, 68, 68, 0.08);
  border-color: rgba(239, 68, 68, 0.2);
}
.tbl-action.is-del:hover { background: #dc2626; color: #fff; }

.drawer-content { display: flex; flex-direction: column; gap: 12px; }
.drawer-meta-card {
  background: rgba(241, 245, 249, 0.8);
  border: 1px solid rgba(148, 163, 184, 0.24);
  border-radius: 12px;
  padding: 10px 12px;
  font-size: 12.5px;
}
.cmd-preview {
  margin-top: 6px;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 11px;
  color: var(--el-text-color-secondary);
  word-break: break-all;
}
.two-col { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.candidate-add-row { display: flex; gap: 8px; width: 100%; }
.linked-list { margin-top: 8px; display: flex; flex-direction: column; gap: 6px; width: 100%; }
.linked-item {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 6px 10px;
  border-radius: 10px;
  background: rgba(248, 250, 252, 0.9);
  border: 1px solid rgba(148, 163, 184, 0.22);
  font-size: 12.5px;
}
.linked-name { font-weight: 600; margin-right: 8px; }
.linked-ep { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11.5px; color: var(--el-text-color-secondary); }
.drawer-footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 8px;
  padding-top: 12px;
  border-top: 1px solid var(--el-border-color-lighter);
}

.summary-row { margin-bottom: 12px; }
.card-title { color: #909399; font-size: 12px; }
.card-value { font-size: 20px; font-weight: 600; margin-top: 6px; }
.tab-filters { margin-bottom: 10px; display: flex; gap: 8px; }
.w-40 { width: 150px; }
.w-52 { width: 200px; }
.w-56 { width: 240px; }
.w-72 { width: 280px; }
.mr-2 { margin-right: 6px; margin-bottom: 6px; }
.table-scroll { overflow-x: auto; }

@media (max-width: 1180px) {
  .stat-strip { grid-template-columns: repeat(3, minmax(0, 1fr)); }
}
@media (max-width: 640px) {
  .stat-strip { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
</style>
