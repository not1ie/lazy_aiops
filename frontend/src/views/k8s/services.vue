<template>
  <el-card class="page-card discovery-page" shadow="never">
    <!-- 顶部标题与双维度切换（Linear / Vercel 风格克制排版） -->
    <div class="page-header">
      <div class="header-title-wrap">
        <div class="title-line">
          <h2>服务发现与关联</h2>
          <div class="scope-segmented" role="tablist">
            <button
              type="button"
              class="scope-pill"
              :class="{ active: scopeMode === 'host' }"
              @click="switchScope('host')"
            >
              <el-icon class="pill-ico"><Monitor /></el-icon>
              <span>单机 / 本地服务</span>
              <span class="scope-count">{{ hostSummary.total }}</span>
            </button>
            <button
              type="button"
              class="scope-pill"
              :class="{ active: scopeMode === 'cluster' }"
              @click="switchScope('cluster')"
            >
              <el-icon class="pill-ico"><Grid /></el-icon>
              <span>K8s 集群服务</span>
              <span class="scope-count">{{ clusters.length }}</span>
            </button>
          </div>
        </div>
        <p class="page-desc">
          {{ scopeMode === 'host'
            ? '以单一主机或全部纳管主机为单位，通过只读 SSH 自动发现监听服务、容器与活跃依赖，并关联业务项目及服务拓扑。'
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
        <el-button type="primary" icon="Search" :loading="discovering" @click="discoverHostServices">
          {{ selectedHostId ? '发现该主机服务' : '一键发现全部主机服务' }}
        </el-button>
        <el-button plain icon="Share" :loading="syncingTopology" @click="syncToTopology">
          同步到拓扑
        </el-button>
        <el-button plain icon="Plus" @click="openManualDialog">手动登记</el-button>
        <el-button v-if="selectedHostObj" plain icon="Connection" @click="openHostWebSSH(selectedHostObj)">
          WebSSH
        </el-button>
        <el-button plain icon="Refresh" @click="fetchHostServices">刷新</el-button>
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
        <el-input v-model="keyword" placeholder="搜索名称 / 端口 / Host" prefix-icon="Search" class="w-52" clearable />
        <el-button plain icon="Refresh" @click="fetchK8sData">刷新</el-button>
      </div>
    </div>

    <!-- ===================== 模式一：单机 / 本地服务发现 ===================== -->
    <div v-if="scopeMode === 'host'" class="mode-stage">
      <!-- Stripe / Linear 风格 KPI 指标带 -->
      <div class="stat-strip">
        <div class="stat-tile" :class="{ active: hostTypeFilter === 'all' }" @click="setHostTypeFilter('all')">
          <div class="tile-head">
            <span class="tile-label">全部本地服务</span>
            <el-icon class="tile-ico"><Menu /></el-icon>
          </div>
          <div class="tile-value">{{ hostSummary.total }}</div>
          <div class="tile-sub">覆盖 {{ hostSummary.hosts_count }} 台主机</div>
        </div>
        <div class="stat-tile" :class="{ active: hostTypeFilter === 'service' }" @click="setHostTypeFilter('service')">
          <div class="tile-head">
            <span class="tile-label">业务应用服务</span>
            <span class="tile-dot is-blue"></span>
          </div>
          <div class="tile-value">{{ hostSummary.by_type?.service || 0 }}</div>
          <div class="tile-sub">Java / Go / Node / Python</div>
        </div>
        <div class="stat-tile" :class="{ active: hostTypeFilter === 'gateway' }" @click="setHostTypeFilter('gateway')">
          <div class="tile-head">
            <span class="tile-label">网关 / 代理</span>
            <span class="tile-dot is-teal"></span>
          </div>
          <div class="tile-value">{{ hostSummary.by_type?.gateway || 0 }}</div>
          <div class="tile-sub">Nginx / HAProxy / Apache</div>
        </div>
        <div class="stat-tile" :class="{ active: hostTypeFilter === 'database' }" @click="setHostTypeFilter('database')">
          <div class="tile-head">
            <span class="tile-label">数据库</span>
            <span class="tile-dot is-amber"></span>
          </div>
          <div class="tile-value">{{ hostSummary.by_type?.database || 0 }}</div>
          <div class="tile-sub">MySQL / PG / Mongo</div>
        </div>
        <div class="stat-tile" :class="{ active: hostTypeFilter === 'cache' }" @click="setHostTypeFilter('cache')">
          <div class="tile-head">
            <span class="tile-label">缓存 / 消息队列</span>
            <span class="tile-dot is-indigo"></span>
          </div>
          <div class="tile-value">{{ (hostSummary.by_type?.cache || 0) + (hostSummary.by_type?.mq || 0) }}</div>
          <div class="tile-sub">Redis / Kafka / MQ</div>
        </div>
        <div class="stat-tile" :class="{ active: hostTypeFilter === 'container' }" @click="setHostTypeFilter('container')">
          <div class="tile-head">
            <span class="tile-label">已同步拓扑</span>
            <span class="tile-dot is-emerald"></span>
          </div>
          <div class="tile-value">{{ hostSummary.synced_topology_count }}</div>
          <div class="tile-sub">容器服务 {{ hostSummary.by_type?.container || 0 }} 项</div>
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
          prefix-icon="Search"
          class="w-72"
          clearable
          @keyup.enter="fetchHostServices"
          @clear="fetchHostServices"
        />
        <el-button plain @click="fetchHostServices">查询</el-button>
        <span v-if="selectedHostServiceRows.length > 0" class="sel-hint">
          已选 {{ selectedHostServiceRows.length }} 项
        </span>
        <div class="filter-right">
          <button type="button" class="topo-link-btn" @click="router.push('/cmdb/topology')">
            <el-icon><Share /></el-icon>
            <span>查看服务拓扑图</span>
            <el-icon><ArrowRight /></el-icon>
          </button>
        </div>
      </div>

      <!-- 本地服务列表 -->
      <div class="table-frame" v-loading="loadingHostServices">
        <el-table
          :data="hostServices"
          class="refined-table"
          style="width: 100%; min-width: 980px"
          @selection-change="selectedHostServiceRows = $event"
        >
          <el-table-column type="selection" width="44" />
          <el-table-column label="服务名称 / 进程" min-width="190">
            <template #default="{ row }">
              <div class="svc-name-main">{{ row.name }}</div>
              <el-tooltip :content="row.command_line || row.process_name || '-'" placement="top" :show-after="300" :disabled="!row.command_line">
                <div class="svc-name-sub">
                  <span>{{ row.process_name || row.source }}</span>
                  <span v-if="row.pid" class="mono-inline"> · PID {{ row.pid }}</span>
                </div>
              </el-tooltip>
            </template>
          </el-table-column>

          <el-table-column label="所属主机" min-width="160">
            <template #default="{ row }">
              <button type="button" class="host-chip" @click="filterBySingleHost(row.host_id)">
                <el-icon class="chip-ico"><Monitor /></el-icon>
                <span>{{ row.host_name || '-' }}</span>
              </button>
              <div class="mono-sub">{{ row.host_ip || '-' }}</div>
            </template>
          </el-table-column>

          <el-table-column label="类型 / 来源" width="124">
            <template #default="{ row }">
              <div class="type-stack">
                <span class="type-badge" :class="`t-${row.service_type || 'service'}`">
                  {{ hostSvcTypeLabel(row.service_type) }}
                </span>
                <span class="src-sub">{{ sourceLabel(row.source) }}</span>
              </div>
            </template>
          </el-table-column>

          <el-table-column label="监听端口" width="148">
            <template #default="{ row }">
              <div class="port-chip">
                <span class="port-addr">{{ row.listen_addr || '0.0.0.0' }}</span>
                <span class="port-sep">:</span>
                <span class="port-num">{{ row.port || '-' }}</span>
              </div>
              <div class="proto-sub">{{ (row.protocol || 'tcp').toUpperCase() }}</div>
            </template>
          </el-table-column>

          <el-table-column label="所属项目 / 应用" min-width="150">
            <template #default="{ row }">
              <div v-if="row.project" class="proj-pill">{{ row.project }}</div>
              <div v-else class="muted-text">未归属项目</div>
              <div v-if="row.linked_app" class="svc-name-sub">{{ row.linked_app }}</div>
            </template>
          </el-table-column>

          <el-table-column label="上下游依赖关联" min-width="200">
            <template #default="{ row }">
              <div class="links-wrap">
                <span
                  v-for="(lk, idx) in parseLinks(row.linked_targets).slice(0, 2)"
                  :key="idx"
                  class="dep-chip"
                  :class="{ 'is-auto': lk.auto }"
                >
                  <el-icon class="dep-ico"><Link /></el-icon>
                  <span class="dep-text">{{ lk.name }}</span>
                </span>
                <span v-if="parseLinks(row.linked_targets).length > 2" class="more-link">
                  +{{ parseLinks(row.linked_targets).length - 2 }}
                </span>
                <button
                  v-if="parseLinks(row.linked_targets).length === 0"
                  type="button"
                  class="add-link-btn"
                  @click="openLinkDrawer(row)"
                >
                  <el-icon><Plus /></el-icon>
                  <span>关联依赖</span>
                </button>
              </div>
            </template>
          </el-table-column>

          <el-table-column label="拓扑" width="94" align="center">
            <template #default="{ row }">
              <span v-if="row.topology_node_id" class="status-badge is-synced">
                <span class="status-dot"></span>已同步
              </span>
              <span v-else class="status-badge is-idle">
                <span class="status-dot"></span>未同步
              </span>
            </template>
          </el-table-column>

          <el-table-column label="操作" width="148" fixed="right" align="center" class-name="action-col-cell">
            <template #default="{ row }">
              <div class="row-actions">
                <button type="button" class="tbl-action is-edit" @click="openLinkDrawer(row)">关联</button>
                <button type="button" class="tbl-action is-del" @click="deleteHostService(row)">删除</button>
              </div>
            </template>
          </el-table-column>

          <template #empty>
            <el-empty description="暂未发现本地服务，点击上方「一键发现全部主机服务」或选择单一主机扫描" :image-size="68">
              <el-button type="primary" icon="Search" :loading="discovering" @click="discoverHostServices">立即扫描主机服务</el-button>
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
        title="当前尚未接入 Kubernetes 集群，你可以切换到「单机 / 本地服务」发现并管理云主机/本地主机服务，或前往「集群管理」接入 K8s。"
        style="margin-bottom: 14px;"
      />
      <el-tabs v-model="activeTab">
        <el-tab-pane label="Services" name="services">
          <div class="stat-strip stat-strip-5">
            <div class="stat-tile"><div class="tile-label">总数</div><div class="tile-value">{{ serviceStats.total }}</div></div>
            <div class="stat-tile"><div class="tile-label">ClusterIP</div><div class="tile-value">{{ serviceStats.clusterip }}</div></div>
            <div class="stat-tile"><div class="tile-label">NodePort</div><div class="tile-value">{{ serviceStats.nodeport }}</div></div>
            <div class="stat-tile"><div class="tile-label">LoadBalancer</div><div class="tile-value">{{ serviceStats.loadbalancer }}</div></div>
            <div class="stat-tile"><div class="tile-label">ExternalName</div><div class="tile-value">{{ serviceStats.externalname }}</div></div>
          </div>
          <div class="filter-bar">
            <el-select v-model="serviceTypeFilter" placeholder="服务类型" class="w-40" clearable>
              <el-option label="ClusterIP" value="ClusterIP" />
              <el-option label="NodePort" value="NodePort" />
              <el-option label="LoadBalancer" value="LoadBalancer" />
              <el-option label="ExternalName" value="ExternalName" />
            </el-select>
          </div>
          <div class="table-frame">
            <el-table :fit="true" :data="filteredServices" class="refined-table" style="width: 100%; min-width: 1040px">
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
                  <div class="svc-name-sub">{{ formatSince(scope.row.created_at) }}</div>
                </template>
              </el-table-column>
            </el-table>
          </div>
        </el-tab-pane>

        <el-tab-pane label="Ingresses" name="ingresses">
          <div class="stat-strip stat-strip-3">
            <div class="stat-tile"><div class="tile-label">总数</div><div class="tile-value">{{ ingressStats.total }}</div></div>
            <div class="stat-tile"><div class="tile-label">带 Host</div><div class="tile-value">{{ ingressStats.withHosts }}</div></div>
            <div class="stat-tile"><div class="tile-label">Class 数</div><div class="tile-value">{{ ingressStats.classes }}</div></div>
          </div>
          <div class="table-frame">
            <el-table :fit="true" :data="filteredIngresses" class="refined-table" style="width: 100%; min-width: 960px">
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
                  <div class="svc-name-sub">{{ formatSince(scope.row.created_at) }}</div>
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
          <div class="meta-row">
            <span class="meta-k">所属主机</span>
            <span class="meta-v">{{ editingService.host_name }} ({{ editingService.host_ip }}:{{ editingService.port }})</span>
          </div>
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
              <el-button type="primary" plain icon="Plus" @click="addCandidateLink">添加</el-button>
            </div>

            <div v-if="linkForm.linked_targets.length > 0" class="linked-list">
              <div v-for="(lk, idx) in linkForm.linked_targets" :key="idx" class="linked-item">
                <div class="linked-info">
                  <span class="linked-name">{{ lk.name }}</span>
                  <span class="linked-ep">{{ lk.endpoint }}</span>
                  <span v-if="lk.auto" class="auto-badge">自动发现</span>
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
.discovery-page {
  max-width: 100%;
  margin: 0;
  border: 1px solid rgba(15, 23, 42, 0.08);
  background: #ffffff;
}

.page-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  flex-wrap: wrap;
  padding-bottom: 16px;
  margin-bottom: 18px;
  border-bottom: 1px solid #f1f5f9;
}
.title-line {
  display: flex;
  align-items: center;
  gap: 14px;
  flex-wrap: wrap;
}
.title-line h2 {
  margin: 0;
  font-size: 18px;
  font-weight: 600;
  letter-spacing: -0.02em;
  color: #09090b;
}
.page-desc {
  color: #64748b;
  margin: 6px 0 0;
  font-size: 13px;
  line-height: 1.5;
}
.page-actions {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  align-items: center;
}

/* Vercel / Linear 风格分段切换器 */
.scope-segmented {
  display: inline-flex;
  padding: 3px;
  border-radius: 10px;
  background: #f1f5f9;
  border: 1px solid rgba(15, 23, 42, 0.06);
}
.scope-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  border: none;
  background: transparent;
  color: #64748b;
  font-size: 12.5px;
  font-weight: 500;
  padding: 5px 12px;
  border-radius: 7px;
  cursor: pointer;
  transition: all 0.16s ease;
}
.scope-pill:hover {
  color: #0f172a;
}
.scope-pill.active {
  background: #ffffff;
  color: #0f172a;
  font-weight: 600;
  box-shadow: 0 1px 2px rgba(15, 23, 42, 0.08), 0 0 0 1px rgba(15, 23, 42, 0.04);
}
.pill-ico {
  font-size: 14px;
  color: inherit;
}
.scope-count {
  font-size: 11px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  padding: 0 6px;
  height: 18px;
  line-height: 18px;
  border-radius: 999px;
  background: rgba(15, 23, 42, 0.06);
  color: #475569;
}
.scope-pill.active .scope-count {
  background: rgba(37, 99, 235, 0.1);
  color: #2563eb;
}

/* Stripe / Linear 风格 KPI 指标卡片 */
.stat-strip {
  display: grid;
  grid-template-columns: repeat(6, minmax(0, 1fr));
  gap: 10px;
  margin-bottom: 16px;
}
.stat-strip-5 { grid-template-columns: repeat(5, minmax(0, 1fr)); }
.stat-strip-3 { grid-template-columns: repeat(3, minmax(0, 1fr)); }

.stat-tile {
  position: relative;
  background: #ffffff;
  border: 1px solid #e5e7eb;
  border-radius: 12px;
  padding: 13px 15px;
  cursor: pointer;
  transition: border-color 0.16s ease, box-shadow 0.16s ease, transform 0.16s ease;
  overflow: hidden;
}
.stat-tile:hover {
  border-color: #cbd5e1;
  box-shadow: 0 4px 12px rgba(15, 23, 42, 0.04);
}
.stat-tile.active {
  border-color: #2563eb;
  box-shadow: 0 0 0 1px rgba(37, 99, 235, 0.16), 0 4px 12px rgba(37, 99, 235, 0.06);
}
.stat-tile.active::before {
  content: '';
  position: absolute;
  top: 0;
  left: 0;
  right: 0;
  height: 2px;
  background: #2563eb;
}
.tile-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
}
.tile-label {
  font-size: 12px;
  font-weight: 500;
  color: #64748b;
}
.tile-ico {
  font-size: 13px;
  color: #94a3b8;
}
.tile-dot {
  width: 7px;
  height: 7px;
  border-radius: 999px;
}
.tile-dot.is-blue { background: #2563eb; }
.tile-dot.is-teal { background: #0d9488; }
.tile-dot.is-amber { background: #d97706; }
.tile-dot.is-indigo { background: #6366f1; }
.tile-dot.is-emerald { background: #059669; }
.tile-value {
  font-size: 24px;
  font-weight: 600;
  letter-spacing: -0.02em;
  margin-top: 6px;
  color: #09090b;
  font-variant-numeric: tabular-nums;
  line-height: 1.2;
}
.tile-sub {
  font-size: 11.5px;
  color: #94a3b8;
  margin-top: 4px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.filter-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  margin-bottom: 12px;
}
.filter-right { margin-left: auto; }
.sel-hint { font-size: 12px; color: #2563eb; font-weight: 500; }

.topo-link-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  border: 1px solid #e2e8f0;
  background: #f8fafc;
  color: #334155;
  font-size: 12.5px;
  font-weight: 500;
  padding: 6px 12px;
  border-radius: 999px;
  cursor: pointer;
  transition: all 0.16s ease;
}
.topo-link-btn:hover {
  border-color: #cbd5e1;
  background: #ffffff;
  color: #2563eb;
  box-shadow: 0 1px 3px rgba(15, 23, 42, 0.06);
}

/* 精致细边框表格容器 */
.table-frame {
  border: 1px solid #e5e7eb;
  border-radius: 12px;
  overflow-x: auto;
  background: #ffffff;
}
.refined-table :deep(th.el-table__cell) {
  background: #f8fafc !important;
  color: #64748b !important;
  font-size: 12px;
  font-weight: 600;
  letter-spacing: 0.01em;
  border-bottom: 1px solid #e5e7eb;
  padding: 10px 0;
}
.refined-table :deep(td.el-table__cell) {
  border-bottom: 1px solid #f1f5f9;
  padding: 11px 0;
}
.refined-table :deep(.action-col-cell .cell) {
  overflow: visible;
  text-overflow: clip;
  padding: 0 8px;
}

.svc-name-main {
  font-weight: 600;
  color: #09090b;
  font-size: 13.5px;
  line-height: 1.35;
}
.svc-name-sub {
  font-size: 11.5px;
  color: #64748b;
  margin-top: 2px;
}
.mono-inline { font-family: var(--font-mono); }
.mono-sub {
  font-family: var(--font-mono);
  font-size: 11.5px;
  color: #64748b;
  margin-top: 3px;
}

.host-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  border: 1px solid #e2e8f0;
  background: #f8fafc;
  color: #0f172a;
  font-size: 12px;
  font-weight: 500;
  padding: 2px 9px;
  border-radius: 6px;
  cursor: pointer;
  transition: all 0.15s ease;
}
.host-chip:hover {
  border-color: #2563eb;
  color: #2563eb;
  background: rgba(37, 99, 235, 0.05);
}
.chip-ico { font-size: 12px; color: #64748b; }
.host-chip:hover .chip-ico { color: #2563eb; }

.type-stack { display: flex; flex-direction: column; align-items: flex-start; gap: 3px; }
.type-badge {
  display: inline-flex;
  align-items: center;
  font-size: 11.5px;
  font-weight: 500;
  padding: 2px 8px;
  border-radius: 6px;
  border: 1px solid transparent;
}
.type-badge.t-service { color: #1d4ed8; background: #eff6ff; border-color: #dbeafe; }
.type-badge.t-gateway { color: #0f766e; background: #f0fdfa; border-color: #ccfbf1; }
.type-badge.t-database { color: #b45309; background: #fffbeb; border-color: #fef3c7; }
.type-badge.t-cache { color: #6d28d9; background: #f5f3ff; border-color: #ede9fe; }
.type-badge.t-mq { color: #4338ca; background: #eef2ff; border-color: #e0e7ff; }
.type-badge.t-container { color: #334155; background: #f1f5f9; border-color: #e2e8f0; }
.src-sub { font-size: 11px; color: #94a3b8; }

.port-chip {
  display: inline-flex;
  align-items: center;
  font-family: var(--font-mono);
  font-size: 12px;
  padding: 2px 8px;
  border-radius: 6px;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  color: #334155;
}
.port-sep { color: #94a3b8; margin: 0 1px; }
.port-num { font-weight: 600; color: #09090b; }
.proto-sub {
  font-family: var(--font-mono);
  font-size: 10.5px;
  color: #94a3b8;
  margin-top: 3px;
  letter-spacing: 0.04em;
}

.proj-pill {
  display: inline-block;
  font-size: 12px;
  font-weight: 500;
  padding: 2px 8px;
  border-radius: 6px;
  background: #f4f4f5;
  color: #27272a;
}
.muted-text { font-size: 12px; color: #94a3b8; }

.links-wrap { display: flex; flex-wrap: wrap; gap: 5px; align-items: center; }
.dep-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  max-width: 145px;
  font-size: 11.5px;
  padding: 2px 7px;
  border-radius: 6px;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  color: #334155;
}
.dep-chip.is-auto {
  background: #f0fdf4;
  border-color: #dcfce7;
  color: #15803d;
}
.dep-ico { font-size: 11px; flex-shrink: 0; }
.dep-text { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.more-link {
  font-size: 11px;
  font-weight: 600;
  color: #64748b;
  padding: 2px 6px;
  border-radius: 6px;
  background: #f1f5f9;
}
.add-link-btn {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  border: 1px dashed #cbd5e1;
  background: transparent;
  color: #64748b;
  font-size: 11.5px;
  padding: 2px 8px;
  border-radius: 6px;
  cursor: pointer;
  transition: all 0.15s ease;
}
.add-link-btn:hover { border-color: #2563eb; color: #2563eb; }

.status-badge {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11.5px;
  font-weight: 500;
  padding: 2px 8px;
  border-radius: 999px;
  white-space: nowrap;
}
.status-badge .status-dot {
  width: 6px;
  height: 6px;
  border-radius: 999px;
}
.status-badge.is-synced {
  background: #ecfdf5;
  color: #047857;
}
.status-badge.is-synced .status-dot { background: #10b981; }
.status-badge.is-idle {
  background: #f4f4f5;
  color: #71717a;
}
.status-badge.is-idle .status-dot { background: #a1a1aa; }

.row-actions {
  display: inline-flex;
  gap: 6px;
  align-items: center;
  white-space: nowrap;
}
.tbl-action {
  border: 1px solid #e2e8f0;
  border-radius: 999px;
  padding: 3px 11px;
  font-size: 12px;
  font-weight: 500;
  white-space: nowrap;
  flex-shrink: 0;
  background: #ffffff;
  color: #334155;
  cursor: pointer;
  transition: all 0.15s ease;
}
.tbl-action.is-edit:hover {
  border-color: #2563eb;
  color: #2563eb;
  background: #eff6ff;
}
.tbl-action.is-del:hover {
  border-color: #dc2626;
  color: #dc2626;
  background: #fef2f2;
}

.drawer-content { display: flex; flex-direction: column; gap: 14px; }
.drawer-meta-card {
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 10px;
  padding: 12px 14px;
  font-size: 12.5px;
}
.meta-row { display: flex; justify-content: space-between; align-items: center; gap: 8px; }
.meta-k { color: #64748b; font-weight: 500; }
.meta-v { color: #09090b; font-weight: 600; font-family: var(--font-mono); font-size: 12px; }
.cmd-preview {
  margin-top: 8px;
  padding-top: 8px;
  border-top: 1px solid #e2e8f0;
  font-family: var(--font-mono);
  font-size: 11px;
  color: #64748b;
  word-break: break-all;
}
.two-col { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.candidate-add-row { display: flex; gap: 8px; width: 100%; }
.linked-list { margin-top: 8px; display: flex; flex-direction: column; gap: 6px; width: 100%; }
.linked-item {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 7px 10px;
  border-radius: 8px;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  font-size: 12.5px;
}
.linked-info { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.linked-name { font-weight: 600; color: #09090b; }
.linked-ep { font-family: var(--font-mono); font-size: 11.5px; color: #64748b; }
.auto-badge {
  font-size: 10.5px;
  padding: 1px 6px;
  border-radius: 999px;
  background: #ecfdf5;
  color: #047857;
}
.drawer-footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 8px;
  padding-top: 12px;
  border-top: 1px solid #f1f5f9;
}

.w-40 { width: 150px; }
.w-52 { width: 200px; }
.w-56 { width: 240px; }
.w-72 { width: 280px; }
.mr-2 { margin-right: 6px; margin-bottom: 6px; }

@media (max-width: 1180px) {
  .stat-strip { grid-template-columns: repeat(3, minmax(0, 1fr)); }
}
@media (max-width: 640px) {
  .stat-strip { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
</style>
