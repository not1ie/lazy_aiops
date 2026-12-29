<template>
  <div class="esxi-page">
    <el-card class="page-card">
      <template #header>
        <div class="header">
          <div class="header-left">
            <div class="title">虚拟化中心 (ESXi)</div>
            <div class="desc">内置轻量级 vSphere 控制面 · 免部署 vCenter，统一纳管多台独立 ESXi 宿主机、虚拟机、快照与存储池</div>
          </div>
          <div class="actions">
            <el-button type="primary" icon="Plus" @click="openHostDialog()">接入 ESXi</el-button>
            <el-button type="success" plain icon="Monitor" :disabled="hosts.length === 0" @click="openCreateVMDialog">新建虚拟机</el-button>
            <el-button icon="Refresh" :loading="loading" @click="fetchOverview">刷新全量状态</el-button>
          </div>
        </div>
      </template>

      <!-- 顶部跨宿主机池化总览 -->
      <div class="kpi-grid">
        <div class="kpi-card">
          <div class="kpi-label">ESXi 宿主机</div>
          <div class="kpi-value">
            {{ summary.online_hosts || 0 }} <span class="kpi-sub">/ {{ summary.total_hosts || 0 }} 在线</span>
          </div>
          <div class="kpi-foot">聚合 CPU {{ summary.total_cpu_cores || 0 }} 物理核</div>
        </div>
        <div class="kpi-card">
          <div class="kpi-label">虚拟机实例</div>
          <div class="kpi-value is-blue">
            {{ summary.running_vms || 0 }} <span class="kpi-sub">/ {{ summary.total_vms || 0 }} 运行中</span>
          </div>
          <div class="kpi-foot">跨宿主机统一电源与快照控制</div>
        </div>
        <div class="kpi-card">
          <div class="kpi-label">聚合内存池</div>
          <div class="kpi-value">
            {{ formatMemGB(summary.used_mem_mb) }} <span class="kpi-sub">/ {{ formatMemGB(summary.total_mem_mb) }}</span>
          </div>
          <div class="kpi-bar">
            <div class="kpi-bar-fill" :class="levelClass(memUsagePct)" :style="{ width: `${memUsagePct}%` }"></div>
          </div>
        </div>
        <div class="kpi-card">
          <div class="kpi-label">聚合数据存储</div>
          <div class="kpi-value">
            {{ formatStorage(summary.used_storage_gb) }} <span class="kpi-sub">/ {{ formatStorage(summary.total_storage_gb) }}</span>
          </div>
          <div class="kpi-bar">
            <div class="kpi-bar-fill" :class="levelClass(storageUsagePct)" :style="{ width: `${storageUsagePct}%` }"></div>
          </div>
        </div>
      </div>

      <!-- 首次使用引导 -->
      <el-alert
        v-if="!loading && hosts.length === 0"
        title="尚未接入任何 ESXi 宿主机"
        type="info"
        show-icon
        :closable="false"
        style="margin-bottom: 16px;"
      >
        <template #default>
          点击右上角「接入 ESXi」，填写 ESXi 的 IP 地址（默认端口 443）与 root 账号密码即可直接接管，无需部署官方 vCenter。免费版 ESXi 如遇 API 写限制，系统会自动切换 SSH (vim-cmd) 兜底。
        </template>
      </el-alert>

      <el-tabs v-model="activeTab" class="esxi-tabs">
        <!-- 1. 虚拟机清单 -->
        <el-tab-pane :label="`虚拟机 (${filteredVMs.length})`" name="vms">
          <div class="filter-bar">
            <el-select v-model="vmFilter.host_id" placeholder="全部 ESXi 宿主机" clearable style="width: 200px;">
              <el-option v-for="h in hosts" :key="h.id" :label="`${h.name} (${h.host})`" :value="h.id" />
            </el-select>
            <el-select v-model="vmFilter.power" placeholder="电源状态" clearable style="width: 130px;">
              <el-option label="运行中" value="poweredOn" />
              <el-option label="已关机" value="poweredOff" />
              <el-option label="已挂起" value="suspended" />
            </el-select>
            <el-input
              v-model="vmFilter.keyword"
              placeholder="搜索虚拟机名称 / IP / 操作系统 / 备注"
              clearable
              prefix-icon="Search"
              style="width: 280px;"
            />
          </div>

          <el-table :data="filteredVMs" v-loading="loading" style="width: 100%" stripe>
            <el-table-column label="虚拟机名称" min-width="200" show-overflow-tooltip>
              <template #default="{ row }">
                <div class="cell-main">{{ row.name }}</div>
                <div class="cell-sub">
                  <span>ID: {{ row.moref }}</span>
                  <span v-if="row.annotation"> · {{ row.annotation }}</span>
                </div>
              </template>
            </el-table-column>
            <el-table-column label="电源状态" width="106">
              <template #default="{ row }">
                <span class="status-pill" :class="powerPillClass(row.power_state)">
                  <span class="dot" :class="powerDotClass(row.power_state)"></span>
                  <span>{{ powerLabel(row.power_state) }}</span>
                </span>
              </template>
            </el-table-column>
            <el-table-column label="IP 地址" width="146">
              <template #default="{ row }">
                <span
                  v-if="row.ip_address"
                  class="mono-copy"
                  title="点击复制 IP"
                  @click="copyText(row.ip_address, 'IP')"
                >{{ row.ip_address }}</span>
                <span v-else class="muted-cell">-</span>
              </template>
            </el-table-column>
            <el-table-column label="规格 / 实时占用" min-width="175">
              <template #default="{ row }">
                <div class="cell-main">{{ row.num_cpu }} vCPU · {{ formatMemGB(row.memory_mb) }}</div>
                <div class="cell-sub" v-if="row.power_state === 'poweredOn'">
                  CPU {{ row.cpu_usage_mhz || 0 }} MHz · 内存 {{ row.mem_usage_mb || 0 }} MB
                </div>
                <div class="cell-sub" v-else>已关机</div>
              </template>
            </el-table-column>
            <el-table-column label="磁盘占用" width="136">
              <template #default="{ row }">
                <div class="cell-main">{{ formatStorage(row.storage_used_gb) }}</div>
                <div class="cell-sub">置备 {{ formatStorage(row.storage_prov_gb) }}</div>
              </template>
            </el-table-column>
            <el-table-column label="操作系统 / 宿主机" min-width="190" show-overflow-tooltip>
              <template #default="{ row }">
                <div class="cell-main">{{ row.guest_os || '-' }}</div>
                <div class="cell-sub">{{ row.host_name }} ({{ row.host_addr }})</div>
              </template>
            </el-table-column>
            <el-table-column label="快照" width="74" align="center">
              <template #default="{ row }">
                <el-tag v-if="row.snapshot_count > 0" size="small" type="warning" effect="light">{{ row.snapshot_count }}</el-tag>
                <span v-else class="muted-cell">0</span>
              </template>
            </el-table-column>
            <el-table-column label="操作" width="336" fixed="right" align="center">
              <template #default="{ row }">
                <div class="row-actions">
                  <el-dropdown trigger="click" @command="(act) => handleVMPower(row, act)">
                    <button type="button" class="tbl-action is-primary">电源</button>
                    <template #dropdown>
                      <el-dropdown-menu>
                        <el-dropdown-item command="on" :disabled="row.power_state === 'poweredOn'">开机 (Power On)</el-dropdown-item>
                        <el-dropdown-item command="shutdown" :disabled="row.power_state !== 'poweredOn'">优雅关机 (Shutdown)</el-dropdown-item>
                        <el-dropdown-item command="reboot" :disabled="row.power_state !== 'poweredOn'">优雅重启 (Reboot)</el-dropdown-item>
                        <el-dropdown-item command="suspend" :disabled="row.power_state !== 'poweredOn'">挂起 (Suspend)</el-dropdown-item>
                        <el-dropdown-item command="reset" divided :disabled="row.power_state !== 'poweredOn'">强制重启 (Reset)</el-dropdown-item>
                        <el-dropdown-item command="off" :disabled="row.power_state === 'poweredOff'">强制断电 (Power Off)</el-dropdown-item>
                      </el-dropdown-menu>
                    </template>
                  </el-dropdown>
                  <button type="button" class="tbl-action" @click="openSnapshotDrawer(row)">快照</button>
                  <button type="button" class="tbl-action" @click="openIsoDialog(row)">光驱</button>
                  <button type="button" class="tbl-action" @click="openReconfigDialog(row)">配置</button>
                  <button type="button" class="tbl-action" @click="openConsoleDialog(row)">控制台</button>
                  <button
                    v-if="row.ip_address"
                    type="button"
                    class="tbl-action is-ok"
                    @click="adoptVMToCMDB(row)"
                  >纳管</button>
                </div>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>

        <!-- 2. ESXi 宿主机 -->
        <el-tab-pane :label="`ESXi 宿主机 (${hosts.length})`" name="hosts">
          <el-table :data="hosts" v-loading="loading" style="width: 100%" stripe>
            <el-table-column label="宿主机名称 / 地址" min-width="200">
              <template #default="{ row }">
                <div class="cell-main">{{ row.name }}</div>
                <div class="cell-sub">{{ row.host }}:{{ row.port || 443 }} ({{ row.username }})</div>
              </template>
            </el-table-column>
            <el-table-column label="状态" width="100">
              <template #default="{ row }">
                <span class="status-pill" :class="row.status === 1 ? 'pill-ok' : (row.status === 2 ? 'pill-err' : 'pill-off')">
                  <span class="dot" :class="row.status === 1 ? 'dot-ok' : (row.status === 2 ? 'dot-err' : 'dot-off')"></span>
                  <span>{{ row.status === 1 ? '在线' : (row.status === 2 ? '异常' : '禁用') }}</span>
                </span>
              </template>
            </el-table-column>
            <el-table-column label="版本 / 硬件型号" min-width="220" show-overflow-tooltip>
              <template #default="{ row }">
                <div class="cell-main">{{ row.version || '-' }}</div>
                <div class="cell-sub">{{ [row.vendor, row.model].filter(Boolean).join(' ') || row.status_reason || '-' }}</div>
              </template>
            </el-table-column>
            <el-table-column label="CPU / 内存水位" min-width="200">
              <template #default="{ row }">
                <div class="cell-main">{{ row.cpu_cores || 0 }} 核 · 内存 {{ formatMemGB(row.mem_used_mb) }} / {{ formatMemGB(row.mem_total_mb) }}</div>
                <el-progress
                  v-if="row.mem_total_mb > 0"
                  :percentage="Math.min(100, Math.round((row.mem_used_mb / row.mem_total_mb) * 100))"
                  :stroke-width="5"
                  :status="row.mem_used_mb / row.mem_total_mb >= 0.85 ? 'exception' : ''"
                  style="margin-top: 4px; max-width: 180px;"
                />
              </template>
            </el-table-column>
            <el-table-column label="虚拟机" width="110" align="center">
              <template #default="{ row }">
                <span class="cell-main">{{ row.running_vm_count || 0 }}</span>
                <span class="cell-sub"> / {{ row.vm_count || 0 }}</span>
              </template>
            </el-table-column>
            <el-table-column label="操作" width="210" fixed="right" align="center">
              <template #default="{ row }">
                <div class="row-actions">
                  <button type="button" class="tbl-action is-primary" @click="testHost(row)">测试</button>
                  <button type="button" class="tbl-action" @click="openHostDialog(row)">编辑</button>
                  <button type="button" class="tbl-action is-del" @click="deleteHost(row)">删除</button>
                </div>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>

        <!-- 3. 数据存储 -->
        <el-tab-pane :label="`数据存储 (${datastores.length})`" name="datastores">
          <el-table :data="datastores" v-loading="loading" style="width: 100%" stripe>
            <el-table-column prop="name" label="存储名称" min-width="180" />
            <el-table-column prop="host_name" label="所属宿主机" min-width="160" />
            <el-table-column prop="type" label="文件系统" width="100" />
            <el-table-column label="状态" width="90">
              <template #default="{ row }">
                <el-tag :type="row.accessible ? 'success' : 'danger'" size="small" effect="light">
                  {{ row.accessible ? '正常' : '不可用' }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column label="容量使用情况" min-width="240">
              <template #default="{ row }">
                <div style="display: flex; justify-content: space-between; font-size: 12px; margin-bottom: 4px;">
                  <span>已用 {{ formatStorage(row.used_gb) }} / {{ formatStorage(row.capacity_gb) }}</span>
                  <span :style="{ color: row.use_percent >= 85 ? '#ff3b30' : '#1f8a3c', fontWeight: 600 }">剩 {{ formatStorage(row.free_gb) }}</span>
                </div>
                <el-progress
                  :percentage="Math.min(100, Math.round(row.use_percent || 0))"
                  :status="row.use_percent >= 85 ? 'exception' : row.use_percent >= 70 ? 'warning' : 'success'"
                  :stroke-width="6"
                />
              </template>
            </el-table-column>
            <el-table-column label="操作" width="120" align="center">
              <template #default="{ row }">
                <button type="button" class="tbl-action" @click="browseDatastoreISOs(row)">浏览 ISO</button>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>

        <!-- 4. 虚拟网络 -->
        <el-tab-pane :label="`虚拟网络 (${networks.length})`" name="networks">
          <el-table :data="networks" v-loading="loading" style="width: 100%" stripe>
            <el-table-column prop="name" label="端口组 / 网络名称" min-width="220" />
            <el-table-column prop="host_name" label="所属宿主机" min-width="180" />
            <el-table-column prop="moref" label="对象标识" width="140" />
            <el-table-column prop="vm_count" label="关联虚拟机数" width="130" align="center" />
          </el-table>
        </el-tab-pane>
      </el-tabs>
    </el-card>

    <!-- 接入 / 编辑 ESXi 宿主机弹窗 -->
    <el-dialog v-model="hostDialogVisible" :title="hostForm.id ? '编辑 ESXi 宿主机' : '接入 ESXi 宿主机'" width="540px" append-to-body>
      <el-form :model="hostForm" label-width="108px">
        <el-form-item label="显示名称">
          <el-input v-model="hostForm.name" placeholder="如：机房-ESXi-01（留空默认用 IP）" />
        </el-form-item>
        <el-form-item label="ESXi 地址" required>
          <el-input v-model="hostForm.host" placeholder="如：192.168.31.10" />
        </el-form-item>
        <el-form-item label="端口配置">
          <div style="display: flex; gap: 10px; width: 100%;">
            <el-input-number v-model="hostForm.port" :min="1" :max="65535" controls-position="right" style="width: 140px;" />
            <span style="font-size: 12px; color: var(--el-text-color-secondary); align-self: center;">HTTPS API (443)</span>
            <el-input-number v-model="hostForm.ssh_port" :min="1" :max="65535" controls-position="right" style="width: 120px;" />
            <span style="font-size: 12px; color: var(--el-text-color-secondary); align-self: center;">SSH (22)</span>
          </div>
        </el-form-item>
        <el-form-item label="登录账号" required>
          <el-input v-model="hostForm.username" placeholder="root" />
        </el-form-item>
        <el-form-item label="登录密码" :required="!hostForm.id">
          <el-input v-model="hostForm.password" type="password" show-password :placeholder="hostForm.id ? '留空表示不修改密码' : '请输入 ESXi 登录密码'" />
        </el-form-item>
        <el-form-item label="TLS 证书">
          <el-checkbox v-model="hostForm.insecure">跳过自签名 HTTPS 证书校验（内网 ESXi 建议勾选）</el-checkbox>
        </el-form-item>
        <el-form-item label="备注">
          <el-input v-model="hostForm.description" placeholder="机柜位置、用途说明等" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="hostDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="savingHost" @click="submitHost">保存并同步</el-button>
      </template>
    </el-dialog>

    <!-- 调整虚拟机规格弹窗 -->
    <el-dialog v-model="reconfigVisible" :title="`调整规格 · ${activeVM?.name || ''}`" width="460px" append-to-body>
      <el-form :model="reconfigForm" label-width="96px">
        <el-form-item label="vCPU 核数">
          <el-input-number v-model="reconfigForm.num_cpu" :min="1" :max="128" />
        </el-form-item>
        <el-form-item label="内存 (GB)">
          <el-input-number v-model="reconfigForm.memory_gb" :min="1" :max="1024" />
        </el-form-item>
        <el-form-item label="备注">
          <el-input v-model="reconfigForm.annotation" type="textarea" :rows="3" placeholder="虚拟机业务用途与负责人备注" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="reconfigVisible = false">取消</el-button>
        <el-button type="primary" :loading="reconfigSaving" @click="submitReconfig">应用配置</el-button>
      </template>
    </el-dialog>

    <!-- 快照管理抽屉 -->
    <el-drawer v-model="snapDrawerVisible" :title="`快照管理 · ${activeVM?.name || ''}`" size="640px" append-to-body>
      <div style="display: flex; flex-direction: column; gap: 14px;">
        <div style="padding: 12px; border-radius: 12px; background: var(--el-fill-color-light); display: flex; flex-direction: column; gap: 10px;">
          <div style="font-size: 13px; font-weight: 600;">创建新快照</div>
          <div style="display: flex; gap: 8px;">
            <el-input v-model="snapForm.name" placeholder="快照名称（如：升级前备份）" style="flex: 1;" />
            <el-button type="primary" :loading="snapOperating" @click="createSnapshot">创建快照</el-button>
          </div>
          <el-input v-model="snapForm.description" placeholder="可选描述说明" size="small" />
          <div style="display: flex; gap: 16px;">
            <el-checkbox v-model="snapForm.memory">包含虚拟机内存状态</el-checkbox>
            <el-checkbox v-model="snapForm.quiesce">静默文件系统 (需 VMware Tools)</el-checkbox>
          </div>
        </div>

        <el-table :data="snapshots" v-loading="snapLoading" border size="small" style="width: 100%;">
          <el-table-column label="快照名称" min-width="180">
            <template #default="{ row }">
              <div :style="{ paddingLeft: `${(row.depth || 0) * 14}px`, fontWeight: row.is_current ? 600 : 400 }">
                {{ row.name }}
                <el-tag v-if="row.is_current" size="small" type="success" effect="light" style="margin-left: 6px;">当前位置</el-tag>
              </div>
              <div v-if="row.description" :style="{ paddingLeft: `${(row.depth || 0) * 14}px` }" class="cell-sub">{{ row.description }}</div>
            </template>
          </el-table-column>
          <el-table-column prop="create_time" label="创建时间" width="150" />
          <el-table-column label="操作" width="130" align="center">
            <template #default="{ row }">
              <el-button link size="small" type="primary" :disabled="snapOperating" @click="revertSnapshot(row)">恢复</el-button>
              <el-button link size="small" type="danger" :disabled="snapOperating" @click="removeSnapshot(row)">删除</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </el-drawer>

    <!-- 控制台票据与入口弹窗 -->
    <el-dialog v-model="consoleVisible" :title="`远程控制台 · ${activeVM?.name || ''}`" width="560px" append-to-body>
      <div v-loading="consoleLoading" style="display: flex; flex-direction: column; gap: 12px;">
        <el-alert
          v-if="consoleInfo?.ticket_supported"
          title="已获取 ESXi 原生 WebMKS 控制台临时票据"
          type="success"
          show-icon
          :closable="false"
        />
        <el-alert
          v-else-if="consoleInfo"
          :title="consoleInfo.hint || '可直接通过 ESXi 原生 Web 控制台打开'"
          type="warning"
          show-icon
          :closable="false"
        />
        <div v-if="consoleInfo?.wss_url" style="font-size: 12px; padding: 10px 12px; border-radius: 10px; background: var(--el-fill-color-light); word-break: break-all;">
          <div style="color: var(--el-text-color-secondary); margin-bottom: 4px;">WebMKS Ticket WSS 地址（一次性有效）：</div>
          <code>{{ consoleInfo.wss_url }}</code>
        </div>
        <div style="font-size: 12.5px; color: var(--el-text-color-secondary);">
          点击下方按钮可直接跳转到 ESXi 宿主机的对应虚拟机控制台页面（支持开机、进 BIOS、重装系统与无网络排障）。
        </div>
      </div>
      <template #footer>
        <el-button @click="consoleVisible = false">关闭</el-button>
        <el-button v-if="consoleInfo?.wss_url" @click="copyText(consoleInfo.wss_url, 'WebMKS 地址')">复制票据地址</el-button>
        <el-button type="primary" :disabled="!consoleInfo?.esxi_web_url" @click="openExternalConsole">打开 ESXi Web 控制台</el-button>
      </template>
    </el-dialog>

    <!-- 虚拟机光驱 ISO 挂载 / 浏览弹窗 -->
    <el-dialog v-model="isoDialogVisible" :title="isoDialogTitle" width="600px" append-to-body>
      <div v-loading="isoLoading" style="display: flex; flex-direction: column; gap: 12px;">
        <div v-if="isoMode === 'mount'" style="display: flex; gap: 8px; align-items: center;">
          <el-select v-model="selectedIsoPath" placeholder="选择 Datastore 中的 ISO 镜像（或手动输入）" filterable allow-create style="flex: 1;">
            <el-option v-for="iso in isoList" :key="iso.path" :label="`${iso.name} (${iso.size_mb} MB) · ${iso.datastore}`" :value="iso.path" />
          </el-select>
          <el-button type="warning" plain :loading="isoSaving" @click="submitMountIso(true)">弹出光盘</el-button>
        </div>
        <el-table :data="isoList" size="small" border max-height="320" style="width: 100%;">
          <el-table-column prop="name" label="ISO 镜像名称" min-width="200" show-overflow-tooltip />
          <el-table-column prop="datastore" label="所在存储" width="130" />
          <el-table-column label="大小" width="96" align="right">
            <template #default="{ row }">{{ row.size_mb }} MB</template>
          </el-table-column>
          <el-table-column v-if="isoMode === 'mount'" label="选择" width="76" align="center">
            <template #default="{ row }">
              <el-button link size="small" type="primary" @click="selectedIsoPath = row.path">选中</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>
      <template #footer>
        <el-button @click="isoDialogVisible = false">关闭</el-button>
        <el-button v-if="isoMode === 'mount'" type="primary" :loading="isoSaving" :disabled="!selectedIsoPath" @click="submitMountIso(false)">立即挂载 ISO</el-button>
      </template>
    </el-dialog>

    <!-- 一键新建虚拟机向导弹窗 -->
    <el-dialog v-model="createVMVisible" title="新建虚拟机 (ESXi)" width="580px" append-to-body>
      <el-form :model="createVMForm" label-width="108px">
        <el-form-item label="目标宿主机" required>
          <el-select v-model="createVMForm.host_id" placeholder="选择 ESXi 宿主机" style="width: 100%;" @change="onCreateVMHostChange">
            <el-option v-for="h in hosts" :key="h.id" :label="`${h.name} (${h.host})`" :value="h.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="虚拟机名称" required>
          <el-input v-model="createVMForm.name" placeholder="如：app-test-01" />
        </el-form-item>
        <el-form-item label="操作系统类型">
          <el-select v-model="createVMForm.guest_id" style="width: 100%;">
            <el-option label="CentOS 7 / 8 / Rocky (64-bit)" value="centos7_64Guest" />
            <el-option label="Ubuntu Linux (64-bit)" value="ubuntu64Guest" />
            <el-option label="Debian Linux (64-bit)" value="debian11_64Guest" />
            <el-option label="Windows Server 2019/2022 (64-bit)" value="windows2019srvNext_64Guest" />
            <el-option label="其他 Linux (64-bit)" value="otherLinux64Guest" />
          </el-select>
        </el-form-item>
        <el-form-item label="计算规格">
          <div style="display: flex; gap: 10px; align-items: center; flex-wrap: wrap;">
            <el-input-number v-model="createVMForm.num_cpu" :min="1" :max="64" controls-position="right" style="width: 110px;" />
            <span style="font-size: 12px; color: var(--el-text-color-secondary);">vCPU</span>
            <el-input-number v-model="createVMForm.memory_gb" :min="1" :max="512" controls-position="right" style="width: 110px;" />
            <span style="font-size: 12px; color: var(--el-text-color-secondary);">GB 内存</span>
            <el-input-number v-model="createVMForm.disk_gb" :min="10" :max="4096" controls-position="right" style="width: 110px;" />
            <span style="font-size: 12px; color: var(--el-text-color-secondary);">GB 磁盘</span>
          </div>
        </el-form-item>
        <el-form-item label="数据存储" required>
          <el-select v-model="createVMForm.datastore" placeholder="选择存储池" style="width: 100%;">
            <el-option
              v-for="ds in hostDatastoresForCreate"
              :key="ds.name"
              :label="`${ds.name} (剩 ${formatStorage(ds.free_gb)} / 总 ${formatStorage(ds.capacity_gb)})`"
              :value="ds.name"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="网络端口组">
          <el-select v-model="createVMForm.network" placeholder="选择虚拟网络" clearable style="width: 100%;">
            <el-option v-for="n in hostNetworksForCreate" :key="n.name" :label="n.name" :value="n.name" />
          </el-select>
        </el-form-item>
        <el-form-item label="安装 ISO 镜像">
          <el-select v-model="createVMForm.iso_path" placeholder="可选：挂载 ISO 装系统" clearable filterable allow-create :loading="isoLoading" style="width: 100%;">
            <el-option v-for="iso in isoList" :key="iso.path" :label="`${iso.name} (${iso.size_mb} MB)`" :value="iso.path" />
          </el-select>
        </el-form-item>
        <el-form-item label="启动选项">
          <el-checkbox v-model="createVMForm.power_on">创建完成后立即开机</el-checkbox>
        </el-form-item>
        <el-form-item label="备注">
          <el-input v-model="createVMForm.annotation" placeholder="用途或负责人说明" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createVMVisible = false">取消</el-button>
        <el-button type="primary" :loading="creatingVM" @click="submitCreateVM">立即创建</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { ref, reactive, computed, onMounted } from 'vue'
import axios from 'axios'
import { ElMessage, ElMessageBox } from 'element-plus'
import { getErrorMessage } from '@/utils/error'

const headers = () => ({ Authorization: `Bearer ${localStorage.getItem('token') || ''}` })

const loading = ref(false)
const activeTab = ref('vms')
const summary = ref({})
const hosts = ref([])
const vms = ref([])
const datastores = ref([])
const networks = ref([])

const vmFilter = reactive({ host_id: '', power: '', keyword: '' })

const memUsagePct = computed(() => {
  const total = Number(summary.value?.total_mem_mb || 0)
  const used = Number(summary.value?.used_mem_mb || 0)
  if (!total) return 0
  return Math.min(100, Math.round((used / total) * 100))
})

const storageUsagePct = computed(() => {
  const total = Number(summary.value?.total_storage_gb || 0)
  const used = Number(summary.value?.used_storage_gb || 0)
  if (!total) return 0
  return Math.min(100, Math.round((used / total) * 100))
})

const filteredVMs = computed(() => {
  const kw = vmFilter.keyword.trim().toLowerCase()
  return (vms.value || []).filter(v => {
    if (vmFilter.host_id && v.host_id !== vmFilter.host_id) return false
    if (vmFilter.power && v.power_state !== vmFilter.power) return false
    if (kw) {
      const hay = `${v.name} ${v.ip_address} ${v.guest_os} ${v.annotation} ${v.host_name}`.toLowerCase()
      if (!hay.includes(kw)) return false
    }
    return true
  })
})

const formatMemGB = (mb) => {
  const v = Number(mb || 0)
  if (v <= 0) return '0 GB'
  if (v >= 1024) return `${Number((v / 1024).toFixed(1))} GB`
  return `${v} MB`
}

const formatStorage = (gb) => {
  const v = Number(gb || 0)
  if (v >= 1024) return `${(v / 1024).toFixed(2)} TB`
  if (v >= 100) return `${Math.round(v)} GB`
  return `${Number(v.toFixed(1))} GB`
}

const levelClass = (pct) => (pct >= 85 ? 'is-danger' : pct >= 70 ? 'is-warn' : 'is-ok')
const powerLabel = (s) => ({ poweredOn: '运行中', poweredOff: '已关机', suspended: '已挂起' }[s] || s || '-')
const powerPillClass = (s) => (s === 'poweredOn' ? 'pill-ok' : s === 'suspended' ? 'pill-warn' : 'pill-off')
const powerDotClass = (s) => (s === 'poweredOn' ? 'dot-ok' : s === 'suspended' ? 'dot-warn' : 'dot-off')

const copyText = async (val, label = '内容') => {
  const text = String(val || '').trim()
  if (!text) return
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text)
    } else {
      const ta = document.createElement('textarea')
      ta.value = text
      ta.style.position = 'fixed'
      ta.style.opacity = '0'
      document.body.appendChild(ta)
      ta.select()
      document.execCommand('copy')
      document.body.removeChild(ta)
    }
    ElMessage.success(`已复制${label}：${text}`)
  } catch {
    ElMessage.warning('复制失败')
  }
}

const fetchOverview = async () => {
  loading.value = true
  try {
    const res = await axios.get('/api/v1/cmdb/esxi/overview', { headers: headers(), timeout: 45000 })
    if (res.data?.code === 0 && res.data.data) {
      summary.value = res.data.data.summary || {}
      hosts.value = res.data.data.hosts || []
      vms.value = res.data.data.vms || []
      datastores.value = res.data.data.datastores || []
      networks.value = res.data.data.networks || []
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '加载虚拟化资源失败'))
  } finally {
    loading.value = false
  }
}

// 宿主机增删改测
const hostDialogVisible = ref(false)
const savingHost = ref(false)
const hostForm = reactive({
  id: '',
  name: '',
  host: '',
  port: 443,
  ssh_port: 22,
  username: 'root',
  password: '',
  insecure: true,
  description: ''
})

const openHostDialog = (row = null) => {
  if (row) {
    Object.assign(hostForm, {
      id: row.id,
      name: row.name || '',
      host: row.host || '',
      port: row.port || 443,
      ssh_port: row.ssh_port || 22,
      username: row.username || 'root',
      password: '',
      insecure: row.insecure !== false,
      description: row.description || ''
    })
  } else {
    Object.assign(hostForm, {
      id: '',
      name: '',
      host: '',
      port: 443,
      ssh_port: 22,
      username: 'root',
      password: '',
      insecure: true,
      description: ''
    })
  }
  hostDialogVisible.value = true
}

const submitHost = async () => {
  if (!hostForm.host.trim()) {
    ElMessage.warning('请填写 ESXi 主机地址')
    return
  }
  savingHost.value = true
  try {
    const payload = { ...hostForm }
    const res = hostForm.id
      ? await axios.put(`/api/v1/cmdb/esxi/hosts/${hostForm.id}`, payload, { headers: headers() })
      : await axios.post('/api/v1/cmdb/esxi/hosts', payload, { headers: headers(), timeout: 35000 })
    if (res.data?.code === 0) {
      ElMessage.success(hostForm.id ? '宿主机配置已更新' : 'ESXi 宿主机已接入')
      hostDialogVisible.value = false
      await fetchOverview()
    } else {
      ElMessage.error(res.data?.message || '保存失败')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '保存 ESXi 宿主机失败'))
  } finally {
    savingHost.value = false
  }
}

const testHost = async (row) => {
  try {
    const res = await axios.post(`/api/v1/cmdb/esxi/hosts/${row.id}/test`, {}, { headers: headers(), timeout: 30000 })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '连接成功')
      await fetchOverview()
    } else {
      ElMessage.error(res.data?.message || '测试失败')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '连接 ESXi 失败'))
  }
}

const deleteHost = async (row) => {
  try {
    await ElMessageBox.confirm(`确认移除 ESXi 宿主机「${row.name}」吗？（不会影响宿主机上的虚拟机）`, '确认移除', { type: 'warning' })
    const res = await axios.delete(`/api/v1/cmdb/esxi/hosts/${row.id}`, { headers: headers() })
    if (res.data?.code === 0) {
      ElMessage.success('已移除')
      await fetchOverview()
    }
  } catch {}
}

// 虚拟机电源控制
const handleVMPower = async (vm, action) => {
  const dangerActions = { off: '强制断电', reset: '强制重启', shutdown: '优雅关机', reboot: '优雅重启', suspend: '挂起' }
  if (dangerActions[action]) {
    try {
      await ElMessageBox.confirm(`确认对虚拟机「${vm.name}」执行 ${dangerActions[action]} 操作？`, '电源操作确认', { type: 'warning' })
    } catch {
      return
    }
  }
  try {
    const res = await axios.post(`/api/v1/cmdb/esxi/hosts/${vm.host_id}/vms/${encodeURIComponent(vm.moref)}/power`, { action }, { headers: headers(), timeout: 45000 })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '操作成功')
      await fetchOverview()
    } else {
      ElMessage.error(res.data?.message || '电源操作失败')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '电源操作失败'))
  }
}

// 规格调整
const activeVM = ref(null)
const reconfigVisible = ref(false)
const reconfigSaving = ref(false)
const reconfigForm = reactive({ num_cpu: 2, memory_gb: 4, annotation: '' })

const openReconfigDialog = (vm) => {
  activeVM.value = vm
  reconfigForm.num_cpu = Number(vm.num_cpu || 2)
  reconfigForm.memory_gb = Math.max(1, Math.round(Number(vm.memory_mb || 2048) / 1024))
  reconfigForm.annotation = vm.annotation || ''
  reconfigVisible.value = true
}

const submitReconfig = async () => {
  if (!activeVM.value) return
  reconfigSaving.value = true
  try {
    const res = await axios.post(
      `/api/v1/cmdb/esxi/hosts/${activeVM.value.host_id}/vms/${encodeURIComponent(activeVM.value.moref)}/reconfig`,
      { num_cpu: reconfigForm.num_cpu, memory_mb: reconfigForm.memory_gb * 1024, annotation: reconfigForm.annotation },
      { headers: headers(), timeout: 45000 }
    )
    if (res.data?.code === 0) {
      ElMessage.success('虚拟机配置已更新')
      reconfigVisible.value = false
      await fetchOverview()
    } else {
      ElMessage.error(res.data?.message || '修改配置失败')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '修改虚拟机配置失败'))
  } finally {
    reconfigSaving.value = false
  }
}

// 快照管理
const snapDrawerVisible = ref(false)
const snapLoading = ref(false)
const snapOperating = ref(false)
const snapshots = ref([])
const snapForm = reactive({ name: '', description: '', memory: false, quiesce: false })

const loadSnapshots = async () => {
  if (!activeVM.value) return
  snapLoading.value = true
  try {
    const res = await axios.get(`/api/v1/cmdb/esxi/hosts/${activeVM.value.host_id}/vms/${encodeURIComponent(activeVM.value.moref)}/snapshots`, { headers: headers(), timeout: 30000 })
    if (res.data?.code === 0) {
      snapshots.value = res.data.data || []
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '获取快照列表失败'))
  } finally {
    snapLoading.value = false
  }
}

const openSnapshotDrawer = async (vm) => {
  activeVM.value = vm
  snapForm.name = ''
  snapForm.description = ''
  snapForm.memory = false
  snapForm.quiesce = false
  snapshots.value = []
  snapDrawerVisible.value = true
  await loadSnapshots()
}

const createSnapshot = async () => {
  if (!snapForm.name.trim()) {
    ElMessage.warning('请输入快照名称')
    return
  }
  snapOperating.value = true
  try {
    const res = await axios.post(
      `/api/v1/cmdb/esxi/hosts/${activeVM.value.host_id}/vms/${encodeURIComponent(activeVM.value.moref)}/snapshots`,
      { ...snapForm },
      { headers: headers(), timeout: 65000 }
    )
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '快照创建成功')
      snapForm.name = ''
      snapForm.description = ''
      await loadSnapshots()
      await fetchOverview()
    } else {
      ElMessage.error(res.data?.message || '创建快照失败')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '创建快照失败'))
  } finally {
    snapOperating.value = false
  }
}

const revertSnapshot = async (snap) => {
  try {
    await ElMessageBox.confirm(`确认将「${activeVM.value?.name}」恢复到快照「${snap.name}」吗？当前未保存状态将丢失。`, '恢复快照确认', { type: 'warning' })
  } catch {
    return
  }
  snapOperating.value = true
  try {
    const res = await axios.post(
      `/api/v1/cmdb/esxi/hosts/${activeVM.value.host_id}/vms/${encodeURIComponent(activeVM.value.moref)}/snapshots/revert`,
      { snap_ref: snap.moref, snap_id: snap.id },
      { headers: headers(), timeout: 65000 }
    )
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '已恢复快照')
      await loadSnapshots()
    } else {
      ElMessage.error(res.data?.message || '恢复快照失败')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '恢复快照失败'))
  } finally {
    snapOperating.value = false
  }
}

const removeSnapshot = async (snap) => {
  try {
    await ElMessageBox.confirm(`确认删除快照「${snap.name}」吗？`, '删除快照确认', { type: 'warning' })
  } catch {
    return
  }
  snapOperating.value = true
  try {
    const res = await axios.post(
      `/api/v1/cmdb/esxi/hosts/${activeVM.value.host_id}/vms/${encodeURIComponent(activeVM.value.moref)}/snapshots/remove`,
      { snap_ref: snap.moref, snap_id: snap.id, remove_children: false },
      { headers: headers(), timeout: 65000 }
    )
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '快照已删除')
      await loadSnapshots()
      await fetchOverview()
    } else {
      ElMessage.error(res.data?.message || '删除快照失败')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '删除快照失败'))
  } finally {
    snapOperating.value = false
  }
}

// 控制台
const consoleVisible = ref(false)
const consoleLoading = ref(false)
const consoleInfo = ref(null)

const openConsoleDialog = async (vm) => {
  activeVM.value = vm
  consoleInfo.value = null
  consoleVisible.value = true
  consoleLoading.value = true
  try {
    const res = await axios.post(
      `/api/v1/cmdb/esxi/hosts/${vm.host_id}/vms/${encodeURIComponent(vm.moref)}/console`,
      {},
      { headers: headers(), timeout: 25000 }
    )
    if (res.data?.code === 0) {
      consoleInfo.value = res.data.data
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '获取控制台信息失败'))
  } finally {
    consoleLoading.value = false
  }
}

const openExternalConsole = () => {
  if (consoleInfo.value?.esxi_web_url) {
    window.open(consoleInfo.value.esxi_web_url, '_blank', 'noopener')
  }
}

// 光驱 ISO 浏览与挂载
const isoDialogVisible = ref(false)
const isoDialogTitle = ref('')
const isoMode = ref('mount') // mount | browse
const isoLoading = ref(false)
const isoSaving = ref(false)
const isoList = ref([])
const selectedIsoPath = ref('')

const fetchHostISOs = async (hostId, dsName = '') => {
  isoLoading.value = true
  isoList.value = []
  try {
    const res = await axios.get(`/api/v1/cmdb/esxi/hosts/${hostId}/isos`, {
      headers: headers(),
      params: dsName ? { datastore: dsName } : {},
      timeout: 30000
    })
    if (res.data?.code === 0) {
      isoList.value = res.data.data || []
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '扫描 ISO 镜像失败'))
  } finally {
    isoLoading.value = false
  }
}

const openIsoDialog = async (vm) => {
  activeVM.value = vm
  isoMode.value = 'mount'
  isoDialogTitle.value = `虚拟光驱 (ISO) · ${vm.name}`
  selectedIsoPath.value = ''
  isoDialogVisible.value = true
  await fetchHostISOs(vm.host_id)
}

const browseDatastoreISOs = async (ds) => {
  isoMode.value = 'browse'
  isoDialogTitle.value = `ISO 镜像库 · ${ds.name}`
  isoDialogVisible.value = true
  await fetchHostISOs(ds.host_id, ds.name)
}

const submitMountIso = async (eject = false) => {
  if (!activeVM.value) return
  isoSaving.value = true
  try {
    const res = await axios.post(
      `/api/v1/cmdb/esxi/hosts/${activeVM.value.host_id}/vms/${encodeURIComponent(activeVM.value.moref)}/iso`,
      { iso_path: eject ? '' : selectedIsoPath.value, eject },
      { headers: headers(), timeout: 40000 }
    )
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || (eject ? '已弹出光盘' : '已挂载 ISO'))
      isoDialogVisible.value = false
    } else {
      ElMessage.error(res.data?.message || '光驱操作失败')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '光驱操作失败'))
  } finally {
    isoSaving.value = false
  }
}

// 一键新建虚拟机
const createVMVisible = ref(false)
const creatingVM = ref(false)
const createVMForm = reactive({
  host_id: '',
  name: '',
  guest_id: 'centos7_64Guest',
  num_cpu: 2,
  memory_gb: 4,
  disk_gb: 40,
  datastore: '',
  network: '',
  iso_path: '',
  power_on: true,
  annotation: ''
})

const hostDatastoresForCreate = computed(() => (datastores.value || []).filter(d => d.host_id === createVMForm.host_id))
const hostNetworksForCreate = computed(() => (networks.value || []).filter(n => n.host_id === createVMForm.host_id))

const onCreateVMHostChange = async (hid) => {
  createVMForm.datastore = hostDatastoresForCreate.value[0]?.name || ''
  createVMForm.network = hostNetworksForCreate.value[0]?.name || ''
  createVMForm.iso_path = ''
  if (hid) await fetchHostISOs(hid)
}

const openCreateVMDialog = async () => {
  const firstOnline = hosts.value.find(h => h.status === 1) || hosts.value[0]
  if (!firstOnline) return
  Object.assign(createVMForm, {
    host_id: firstOnline.id,
    name: '',
    guest_id: 'centos7_64Guest',
    num_cpu: 2,
    memory_gb: 4,
    disk_gb: 40,
    datastore: '',
    network: '',
    iso_path: '',
    power_on: true,
    annotation: ''
  })
  createVMVisible.value = true
  await onCreateVMHostChange(firstOnline.id)
}

const submitCreateVM = async () => {
  if (!createVMForm.host_id || !createVMForm.name.trim() || !createVMForm.datastore) {
    ElMessage.warning('请填写虚拟机名称并选择宿主机与数据存储')
    return
  }
  creatingVM.value = true
  try {
    const res = await axios.post(`/api/v1/cmdb/esxi/hosts/${createVMForm.host_id}/vms`, {
      name: createVMForm.name.trim(),
      datastore: createVMForm.datastore,
      network: createVMForm.network,
      guest_id: createVMForm.guest_id,
      num_cpu: createVMForm.num_cpu,
      memory_mb: createVMForm.memory_gb * 1024,
      disk_gb: createVMForm.disk_gb,
      iso_path: createVMForm.iso_path,
      power_on: createVMForm.power_on,
      annotation: createVMForm.annotation
    }, { headers: headers(), timeout: 95000 })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '虚拟机创建成功')
      createVMVisible.value = false
      await fetchOverview()
    } else {
      ElMessage.error(res.data?.message || '创建虚拟机失败')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '创建虚拟机失败'))
  } finally {
    creatingVM.value = false
  }
}

// 一键纳管到 CMDB 主机
const adoptVMToCMDB = async (vm) => {
  try {
    const res = await axios.post('/api/v1/cmdb/esxi/adopt-vm', {
      name: vm.name,
      ip: vm.ip_address,
      os: vm.guest_os,
      cpu: vm.num_cpu,
      memory: vm.memory_mb,
      description: `来源: ESXi(${vm.host_name}) 虚拟机`
    }, { headers: headers() })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '已纳管到主机管理')
    } else {
      ElMessage.error(res.data?.message || '纳管失败')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '纳管到 CMDB 失败'))
  }
}

onMounted(() => {
  fetchOverview()
})
</script>

<style scoped>
.esxi-page { padding: 0; }
.header { display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: 12px; }
.title { font-size: 18px; font-weight: 700; color: var(--el-text-color-primary); letter-spacing: -0.01em; }
.desc { font-size: 12.5px; color: var(--el-text-color-secondary); margin-top: 3px; }
.actions { display: flex; gap: 8px; flex-wrap: wrap; }

.kpi-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
  margin-bottom: 16px;
}
@media (max-width: 1024px) {
  .kpi-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
.kpi-card {
  padding: 14px 16px;
  border-radius: 14px;
  background: var(--el-fill-color-lighter);
  border: 1px solid var(--el-border-color-lighter);
}
.kpi-label { font-size: 12px; color: var(--el-text-color-secondary); font-weight: 500; }
.kpi-value { font-size: 22px; font-weight: 700; color: var(--el-text-color-primary); margin-top: 6px; font-variant-numeric: tabular-nums; }
.kpi-value.is-blue { color: var(--el-color-primary); }
.kpi-sub { font-size: 12.5px; font-weight: 500; color: var(--el-text-color-secondary); }
.kpi-foot { font-size: 11.5px; color: var(--el-text-color-secondary); margin-top: 6px; }
.kpi-bar { height: 5px; border-radius: 999px; background: rgba(142, 142, 147, 0.2); margin-top: 10px; overflow: hidden; }
.kpi-bar-fill { height: 100%; border-radius: 999px; transition: width 0.25s ease; }
.kpi-bar-fill.is-ok { background: #34c759; }
.kpi-bar-fill.is-warn { background: #ff9500; }
.kpi-bar-fill.is-danger { background: #ff3b30; }

.filter-bar { display: flex; gap: 10px; flex-wrap: wrap; margin-bottom: 12px; }
.cell-main { font-size: 13px; font-weight: 500; color: var(--el-text-color-primary); line-height: 1.4; }
.cell-sub { font-size: 11.5px; color: var(--el-text-color-secondary); margin-top: 2px; }
.muted-cell { font-size: 12.5px; color: var(--el-text-color-secondary); }
.mono-copy { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12.5px; cursor: pointer; padding: 2px 6px; border-radius: 6px; transition: background 0.15s; }
.mono-copy:hover { background: rgba(0, 113, 227, 0.1); color: var(--el-color-primary); }

.status-pill { display: inline-flex; align-items: center; gap: 6px; padding: 2px 9px; border-radius: 999px; font-size: 12px; font-weight: 500; }
.pill-ok { background: rgba(52, 199, 89, 0.14); color: #1f8a3c; }
.pill-warn { background: rgba(255, 149, 0, 0.14); color: #b45309; }
.pill-err { background: rgba(255, 59, 48, 0.14); color: #d70015; }
.pill-off { background: rgba(142, 142, 147, 0.14); color: #6e6e73; }
.dot { width: 6px; height: 6px; border-radius: 50%; }
.dot-ok { background: #34c759; }
.dot-warn { background: #ff9500; }
.dot-err { background: #ff3b30; }
.dot-off { background: #8e8e93; }

.row-actions { display: inline-flex; align-items: center; gap: 6px; flex-wrap: nowrap; }
.tbl-action {
  appearance: none;
  border: 1px solid var(--el-border-color);
  background: var(--el-bg-color);
  color: var(--el-text-color-primary);
  font-size: 12px;
  padding: 3px 9px;
  border-radius: 999px;
  cursor: pointer;
  transition: all 0.15s ease;
  white-space: nowrap;
}
.tbl-action:hover { border-color: var(--el-color-primary); color: var(--el-color-primary); }
.tbl-action.is-primary { background: rgba(0, 113, 227, 0.1); border-color: rgba(0, 113, 227, 0.25); color: var(--el-color-primary); }
.tbl-action.is-ok { background: rgba(52, 199, 89, 0.1); border-color: rgba(52, 199, 89, 0.25); color: #1f8a3c; }
.tbl-action.is-del { color: #ff3b30; border-color: rgba(255, 59, 48, 0.25); }
.tbl-action.is-del:hover { background: rgba(255, 59, 48, 0.1); }
</style>
