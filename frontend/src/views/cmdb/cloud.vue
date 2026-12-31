<template>
  <div>
    <el-card class="page-card">
      <template #header>
        <div class="header">
          <div class="header-left">
            <div class="title">云资源管理</div>
            <div class="desc">多云账号接入、全品类资产分类与到期预警</div>
          </div>
          <div class="actions">
            <el-button
              v-if="activeTab === 'resources' && selectedECSResources.length > 0"
              plain
              @click="openAdoptDialog(selectedECSResources)"
            >
              纳管主机 ({{ selectedECSResources.length }})
            </el-button>
            <el-button
              v-if="activeTab === 'resources' && selectedResources.length > 0"
              plain
              @click="openBatchAutoRenewDialog"
            >
              批量续费 ({{ selectedResources.length }})
            </el-button>
            <el-button
              v-if="activeSelectedCount > 0"
              type="danger"
              plain
              @click="handleBatchDelete"
            >
              删除 ({{ activeSelectedCount }})
            </el-button>
            <el-button
              plain
              :loading="batchSyncing"
              :disabled="accounts.length === 0"
              @click="handleBatchSync"
            >
              {{ activeTab === 'accounts' && selectedAccounts.length > 0 ? `同步 (${selectedAccounts.length})` : '同步全部' }}
            </el-button>
            <el-dropdown trigger="click">
              <el-button plain>
                更多操作
                <ChevronDownIcon :size="14" :stroke-width="1.75" style="margin-left: 4px;" />
              </el-button>
              <template #dropdown>
                <el-dropdown-menu>
                  <el-dropdown-item v-if="activeTab === 'resources'" @click="openNotifyDialog">到期预警推送</el-dropdown-item>
                  <el-dropdown-item v-if="activeTab === 'accounts'" :disabled="accounts.length === 0" @click="handleBatchDetectCompanies">识别公司主体</el-dropdown-item>
                  <el-dropdown-item @click="openImport">批量导入</el-dropdown-item>
                  <el-dropdown-item @click="exportCSV">导出 CSV</el-dropdown-item>
                  <el-dropdown-item divided @click="refreshActive">刷新云端最新状态</el-dropdown-item>
                </el-dropdown-menu>
              </template>
            </el-dropdown>
            <el-button type="primary" @click="openCreate(activeTab === 'accounts' ? 'accounts' : 'resources')">+ 新增</el-button>
          </div>
        </div>
      </template>

      <el-tabs v-model="activeTab" class="cloud-tabs">
        <!-- 云账号 Tab -->
        <el-tab-pane :label="`云账号 (${accounts.length})`" name="accounts">
          <div class="tab-panel-stage">
            <div class="table-container">
              <el-table :data="accounts" v-loading="loadingAccounts" style="width: 100%" @selection-change="selectedAccounts = $event">
                <el-table-column type="selection" width="44" />
                <el-table-column prop="name" label="账号名称" min-width="230" show-overflow-tooltip>
                  <template #default="{ row }">
                    <span class="account-name">{{ row.name }}</span>
                  </template>
                </el-table-column>
                <el-table-column prop="company" label="公司主体" min-width="180" show-overflow-tooltip>
                  <template #default="{ row }">
                    <span v-if="row.company" class="account-company">{{ row.company }}</span>
                    <span v-else class="muted-cell">-</span>
                  </template>
                </el-table-column>
                <el-table-column prop="provider" label="云厂商" width="108">
                  <template #default="{ row }">
                    <span class="soft-badge" :class="`badge-${providerTagType(row.provider)}`">
                      {{ providerMap[row.provider] || row.provider }}
                    </span>
                  </template>
                </el-table-column>
                <el-table-column prop="region" label="同步范围" width="115">
                  <template #default="{ row }">
                    <span class="muted-cell nowrap">{{ row.region || '全地域' }}</span>
                  </template>
                </el-table-column>
                <el-table-column prop="status" label="状态" width="112">
                  <template #default="{ row }">
                    <span class="status-pill" :class="row.status === 1 ? 'pill-ok' : (row.status === 2 ? 'pill-warn' : 'pill-off')">
                      <span class="dot" :class="row.status === 1 ? 'dot-ok' : (row.status === 2 ? 'dot-warn' : 'dot-off')"></span>
                      <span>{{ row.status === 1 ? '正常' : (row.status === 2 ? '异常' : '禁用') }}</span>
                    </span>
                  </template>
                </el-table-column>
                <el-table-column label="最近同步" width="160">
                  <template #default="{ row }">
                    <span class="time-text nowrap">{{ formatDateTime(row.last_sync_at) || '尚未同步' }}</span>
                  </template>
                </el-table-column>
                <el-table-column label="备注 / 提示" min-width="150" show-overflow-tooltip>
                  <template #default="{ row }">
                    <span v-if="row.status_reason" class="warn-hint">{{ row.status_reason }}</span>
                    <span v-else class="muted-cell">{{ row.description || '-' }}</span>
                  </template>
                </el-table-column>
                <el-table-column label="操作" width="124" fixed="right" align="center">
                  <template #default="{ row }">
                    <div class="cloud-op-cell" @click.stop>
                      <button type="button" class="cloud-op-main" :disabled="row.syncing" @click="handleSyncAccount(row)">
                        {{ row.syncing ? '同步中' : '同步' }}
                      </button>
                      <el-dropdown trigger="click">
                        <button type="button" class="cloud-op-more" aria-label="更多账号操作">
                          <MoreHorizontalIcon :size="15" :stroke-width="1.75" />
                        </button>
                        <template #dropdown>
                          <el-dropdown-menu>
                            <el-dropdown-item @click="openTest(row)">测试连通性</el-dropdown-item>
                            <el-dropdown-item @click="openEdit('accounts', row)">编辑账号</el-dropdown-item>
                            <el-dropdown-item divided @click="handleDelete('accounts', row)">
                              <span style="color: var(--status-danger);">删除账号</span>
                            </el-dropdown-item>
                          </el-dropdown-menu>
                        </template>
                      </el-dropdown>
                    </div>
                  </template>
                </el-table-column>
              </el-table>
            </div>
          </div>
        </el-tab-pane>

        <!-- 云资源 Tab -->
        <el-tab-pane :label="`云资源 (${resourceSummary.total})`" name="resources">
          <div class="tab-panel-stage">
          <!-- Mobbin Vercel/Neon Compact Horizontal Category Pill Strip -->
          <div class="cloud-pill-strip">
            <button type="button" class="cloud-cat-pill" :class="{ active: resourceFilters.category === 'all' && !resourceFilters.expire_status }" @click="selectCategoryCard('all')">
              全部 <span class="cat-num font-mono">{{ resourceSummary.total }}</span>
            </button>
            <button type="button" class="cloud-cat-pill" :class="{ active: resourceFilters.category === 'ecs' }" @click="selectCategoryCard('ecs')">
              ECS <span class="cat-num font-mono">{{ resourceSummary.by_category.ecs || 0 }}</span>
            </button>
            <button type="button" class="cloud-cat-pill" :class="{ active: resourceFilters.category === 'rds' }" @click="selectCategoryCard('rds')">
              RDS <span class="cat-num font-mono">{{ resourceSummary.by_category.rds || 0 }}</span>
            </button>
            <button type="button" class="cloud-cat-pill" :class="{ active: resourceFilters.category === 'oss' }" @click="selectCategoryCard('oss')">
              OSS <span class="cat-num font-mono">{{ resourceSummary.by_category.oss || 0 }}</span>
            </button>
            <button type="button" class="cloud-cat-pill" :class="{ active: resourceFilters.category === 'domain' }" @click="selectCategoryCard('domain')">
              域名 <span class="cat-num font-mono">{{ resourceSummary.by_category.domain || 0 }}</span>
            </button>
            <button type="button" class="cloud-cat-pill" :class="{ active: resourceFilters.category === 'redis' }" @click="selectCategoryCard('redis')">
              Redis <span class="cat-num font-mono">{{ resourceSummary.by_category.redis || 0 }}</span>
            </button>
            <button type="button" class="cloud-cat-pill" :class="{ active: resourceFilters.category === 'slb' }" @click="selectCategoryCard('slb')">
              SLB <span class="cat-num font-mono">{{ resourceSummary.by_category.slb || 0 }}</span>
            </button>
            <button type="button" class="cloud-cat-pill" :class="{ active: resourceFilters.category === 'ssl' }" @click="selectCategoryCard('ssl')">
              SSL <span class="cat-num font-mono">{{ resourceSummary.by_category.ssl || 0 }}</span>
            </button>
            <span class="cat-sep" aria-hidden="true"></span>
            <button type="button" class="cloud-cat-pill is-warn" :class="{ active: resourceFilters.expire_status === 'alert' && !resourceFilters.auto_renew }" @click="selectExpireAlertCard">
              <span class="cat-dot is-danger"></span>临期/过期 <span class="cat-num font-mono">{{ resourceSummary.alert_count }}</span>
            </button>
            <button type="button" class="cloud-cat-pill is-warn" :class="{ active: resourceFilters.expire_status === 'alert' && resourceFilters.auto_renew === 'manual' }" @click="selectManualAlertCard">
              <span class="cat-dot is-amber"></span>待续费 <span class="cat-num font-mono">{{ resourceSummary.manual_alert_count || 0 }}</span>
            </button>
          </div>

          <!-- Single-Row Compact Filter Bar (Search + Popover Filters) -->
          <div class="cloud-single-filter">
            <el-input
              v-model="resourceFilters.keyword"
              placeholder="搜索名称 / ID / IP / 域名 / 规格 / 备注..."
              clearable
              prefix-icon="Search"
              class="cloud-search-flex"
              @clear="fetchResources"
              @keyup.enter="fetchResources"
            />
            <el-select v-model="resourceFilters.project" placeholder="项目" clearable filterable style="width: 148px;">
              <el-option v-for="p in projectList" :key="p.project" :label="`${p.project} (${p.total})`" :value="p.is_unassigned ? '__unassigned__' : p.project" />
            </el-select>
            <el-select v-model="resourceFilters.expire_status" placeholder="过期状态" clearable style="width: 140px;">
              <el-option label="临期 + 已过期" value="alert" />
              <el-option label="已过期" value="expired" />
              <el-option label="7天内到期" value="expiring_7" />
              <el-option label="30天内到期" value="expiring_30" />
              <el-option label="90天内到期" value="expiring_90" />
              <el-option label="正常 (>30天)" value="normal" />
              <el-option label="按量 / 无到期" value="none" />
            </el-select>
            <el-popover placement="bottom-end" :width="300" trigger="click">
              <template #reference>
                <el-button plain>
                  <SlidersIcon :size="14" :stroke-width="1.75" style="margin-right: 5px;" />
                  更多筛选
                </el-button>
              </template>
              <div class="cloud-pop-filters">
                <div class="pop-f-item">
                  <label>公司主体</label>
                  <el-select v-model="resourceFilters.company" placeholder="全部公司主体" clearable style="width: 100%;">
                    <el-option v-for="c in companyOptions" :key="c" :label="c" :value="c" />
                    <el-option label="未归属主体" value="__unassigned__" />
                  </el-select>
                </div>
                <div class="pop-f-item">
                  <label>云账号</label>
                  <el-select v-model="resourceFilters.account_id" placeholder="全部云账号" clearable style="width: 100%;">
                    <el-option v-for="acc in accounts" :key="acc.id" :label="`${acc.name} (${providerMap[acc.provider] || acc.provider})`" :value="acc.id" />
                  </el-select>
                </div>
                <div class="pop-f-item">
                  <label>续费方式</label>
                  <el-select v-model="resourceFilters.auto_renew" placeholder="全部续费方式" clearable style="width: 100%;">
                    <el-option label="仅看手动续费" value="manual" />
                    <el-option label="已开自动续费" value="auto" />
                  </el-select>
                </div>
                <div class="pop-f-item">
                  <label>排序方式</label>
                  <el-select v-model="resourceFilters.sort" placeholder="排序方式" style="width: 100%;">
                    <el-option label="预警优先" value="" />
                    <el-option label="最快到期优先" value="expired_asc" />
                    <el-option label="最晚到期优先" value="expired_desc" />
                  </el-select>
                </div>
              </div>
            </el-popover>
            <el-button v-if="hasActiveResourceFilters" link type="primary" size="small" @click="resetResourceFilters">重置</el-button>
          </div>

          <!-- 云资源列表 -->
          <div class="table-container">
            <el-table :data="resources" v-loading="loadingResources" style="width: 100%" @selection-change="selectedResources = $event">
              <el-table-column type="selection" width="40" />
              <el-table-column label="分类" width="96">
                <template #default="{ row }">
                  <el-tag :type="categoryTagType(row.category || row.type)" effect="light" size="small">
                    {{ categoryLabel(row.category || row.type) }}
                  </el-tag>
                </template>
              </el-table-column>
              <el-table-column label="资源名称 / ID" min-width="172" show-overflow-tooltip>
                <template #default="{ row }">
                  <div class="res-name is-clickable" title="点击查看详情抽屉与快捷操作" @click="openDetailDrawer(row)">
                    {{ row.name }}
                  </div>
                  <div class="res-id">
                    <span class="copyable-text" title="点击复制实例 ID" @click.stop="copyQuickText(row.resource_id, '实例 ID')">{{ row.resource_id }}</span>
                    <span v-if="row.project" class="res-proj-chip">{{ row.project }}</span>
                  </div>
                </template>
              </el-table-column>

              <!-- 动态核心字段：IP / 连接地址 / 域名 -->
              <el-table-column :label="endpointColumnLabel" min-width="168" show-overflow-tooltip>
                <template #default="{ row }">
                  <template v-if="(row.category || row.type) === 'ecs'">
                    <div v-if="row.public_ip" class="ip-line copyable-text" title="点击复制公网 IP" @click.stop="copyQuickText(row.public_ip, '公网 IP')"><span class="ip-badge pub">公</span>{{ row.public_ip }}</div>
                    <div v-if="row.private_ip" class="ip-line copyable-text" title="点击复制内网 IP" @click.stop="copyQuickText(row.private_ip, '内网 IP')"><span class="ip-badge priv">内</span>{{ row.private_ip }}</div>
                    <span v-if="!row.public_ip && !row.private_ip" class="muted-cell">{{ row.ip || '-' }}</span>
                  </template>
                  <template v-else>
                    <span
                      v-if="row.endpoint || row.ip"
                      class="mono-text copyable-text"
                      title="点击复制连接地址"
                      @click.stop="copyQuickText(row.endpoint || row.ip, '访问端点')"
                    >{{ row.endpoint || row.ip }}</span>
                    <span v-else class="muted-cell">-</span>
                  </template>
                </template>
              </el-table-column>

              <!-- 规格 / 引擎 / 存储类型 -->
              <el-table-column :label="specColumnLabel" min-width="196" show-overflow-tooltip>
                <template #default="{ row }">
                  <div class="spec-main">{{ row.spec || '-' }}</div>
                  <div v-if="row.os_or_engine" class="spec-sub">{{ row.os_or_engine }}</div>
                  <el-tooltip
                    v-if="parseRDSStorage(row)"
                    placement="top"
                    :show-after="200"
                  >
                    <template #content>
                      <div style="line-height: 1.65; font-size: 12px;">
                        <div>购买容量：{{ formatStorageGB(parseRDSStorage(row).total) }}</div>
                        <div>已使用：{{ formatStorageGB(parseRDSStorage(row).used) }}（{{ parseRDSStorage(row).pct }}%）</div>
                        <div>剩余可用：{{ formatStorageGB(parseRDSStorage(row).free) }}</div>
                        <div v-if="parseRDSStorage(row).data > 0 || parseRDSStorage(row).log > 0">
                          明细：数据 {{ formatStorageGB(parseRDSStorage(row).data) }} / 日志 {{ formatStorageGB(parseRDSStorage(row).log) }}
                        </div>
                        <div v-if="parseRDSStorage(row).backup > 0">
                          备份占用：{{ formatStorageGB(parseRDSStorage(row).backup) }}
                        </div>
                        <div v-if="parseRDSStorage(row).type">存储类型：{{ parseRDSStorage(row).type }}</div>
                      </div>
                    </template>
                    <div class="rds-storage-box">
                      <div class="rds-storage-text">
                        <span>已用 {{ formatStorageGB(parseRDSStorage(row).used) }} / {{ formatStorageGB(parseRDSStorage(row).total) }}</span>
                        <span class="rds-storage-free" :class="rdsStorageLevel(parseRDSStorage(row).pct)">剩 {{ formatStorageGB(parseRDSStorage(row).free) }}</span>
                      </div>
                      <div class="rds-storage-bar">
                        <div
                          class="rds-storage-fill"
                          :class="rdsStorageLevel(parseRDSStorage(row).pct)"
                          :style="{ width: `${Math.min(100, Math.max(2, parseRDSStorage(row).pct))}%` }"
                        ></div>
                      </div>
                    </div>
                  </el-tooltip>
                </template>
              </el-table-column>

              <el-table-column label="地域 / 可用区" width="118" show-overflow-tooltip>
                <template #default="{ row }">
                  <div class="spec-main">{{ row.region || '-' }}</div>
                  <div v-if="row.zone" class="spec-sub">{{ row.zone }}</div>
                </template>
              </el-table-column>

              <el-table-column prop="status" label="状态" width="104">
                <template #default="{ row }">
                  <span class="status-pill" :class="`pill-${statusTagType(row.status)}`">
                    <span class="dot" :class="`dot-${statusTagType(row.status)}`"></span>
                    <span>{{ row.status || '-' }}</span>
                  </span>
                </template>
              </el-table-column>

              <el-table-column label="计费" width="94">
                <template #default="{ row }">
                  <span class="charge-text nowrap">{{ chargeLabel(row.charge_type) }}</span>
                </template>
              </el-table-column>

              <!-- 过期时间与倒计时预警 -->
              <el-table-column label="过期时间" width="144">
                <template #default="{ row }">
                  <div v-if="row.expired_at" class="expire-cell">
                    <span class="expire-date">{{ formatDate(row.expired_at) }}</span>
                    <div class="expire-badges">
                      <span v-if="row.renew_status === 'renewed'" class="expire-pill exp-normal">已续费</span>
                      <span v-else-if="row.renew_status === 'ignored'" class="expire-pill exp-none">已忽略</span>
                      <span v-else class="expire-pill" :class="`exp-${row.expire_status || 'none'}`">
                        {{ formatExpireBadge(row) }}
                      </span>
                      <el-tooltip
                        v-if="row.auto_renew === true"
                        :content="row.auto_renew_period ? `已开启自动续费（每 ${row.auto_renew_period} 个月）` : '已开启自动续费'"
                        placement="top"
                      >
                        <span class="auto-renew-tag is-on">自动续费</span>
                      </el-tooltip>
                      <el-tooltip
                        v-else-if="row.auto_renew === false"
                        content="未开启自动续费（到期需手动续费）"
                        placement="top"
                      >
                        <span class="auto-renew-tag is-off">手动续费</span>
                      </el-tooltip>
                    </div>
                  </div>
                  <span v-else class="expire-none nowrap">
                    {{ row.charge_type === 'PostPaid' ? '按量计费' : '长期有效' }}
                  </span>
                </template>
              </el-table-column>

              <el-table-column label="实例备注" min-width="160">
                <template #default="{ row }">
                  <div v-if="editingRemarkId === row.id" class="remark-edit-box">
                    <el-input
                      v-model="editingRemarkValue"
                      size="small"
                      placeholder="输入业务用途/负责人"
                      maxlength="200"
                      @keyup.enter="saveInlineRemark(row)"
                      @keyup.esc="cancelInlineRemark"
                    />
                    <div class="remark-edit-actions">
                      <el-button size="small" link type="primary" :loading="savingRemark" @click="saveInlineRemark(row)">保存</el-button>
                      <el-button size="small" link @click="cancelInlineRemark">取消</el-button>
                    </div>
                  </div>
                  <el-tooltip v-else :content="row.remark || '点击添加实例备注（同步不覆盖）'" placement="top" :show-after="350" :disabled="!row.remark">
                    <div class="remark-display" @click="startInlineRemark(row)">
                      <span v-if="row.remark" class="remark-text">{{ row.remark }}</span>
                      <span v-else class="remark-placeholder">+ 备注</span>
                      <el-icon class="remark-edit-icon"><EditPen /></el-icon>
                    </div>
                  </el-tooltip>
                </template>
              </el-table-column>

              <el-table-column label="所属账号" width="236">
                <template #default="{ row }">
                  <el-tooltip :content="row.account?.name || '-'" placement="top" :show-after="250" :disabled="!row.account?.name">
                    <div class="spec-main account-name-ellipsis">{{ row.account?.name || '-' }}</div>
                  </el-tooltip>
                  <div v-if="row.account?.company || row.provider || row.account?.provider" class="spec-sub account-name-ellipsis">
                    <span v-if="row.account?.company">{{ row.account.company }} · </span>{{ providerMap[row.provider || row.account?.provider] || row.provider || row.account?.provider }}
                  </div>
                </template>
              </el-table-column>

              <el-table-column label="操作" width="124" fixed="right" align="center" class-name="action-col-cell">
                <template #default="{ row }">
                  <div class="cloud-op-cell" @click.stop>
                    <button
                      v-if="(row.category || row.type) === 'ecs' && findAdoptedHost(row)"
                      type="button"
                      class="cloud-op-main"
                      @click="openCloudWebSSH(row)"
                    >直连</button>
                    <button
                      v-else-if="canControlResource(row)"
                      type="button"
                      class="cloud-op-main"
                      @click="openControlDialog(row)"
                    >管理</button>
                    <button
                      v-else
                      type="button"
                      class="cloud-op-main"
                      @click="openDetailDrawer(row)"
                    >详情</button>
                    <el-dropdown trigger="click">
                      <button type="button" class="cloud-op-more" aria-label="更多操作">
                        <MoreHorizontalIcon :size="15" :stroke-width="1.75" />
                      </button>
                      <template #dropdown>
                        <el-dropdown-menu>
                          <el-dropdown-item @click="openDetailDrawer(row)">查看详情抽屉</el-dropdown-item>
                          <el-dropdown-item v-if="(row.category || row.type) === 'domain'" @click="openInspectDrawer('dns', row)">域名解析记录</el-dropdown-item>
                          <el-dropdown-item v-if="(row.category || row.type) === 'ecs'" @click="openECSLogDrawer(row)">查看实时日志</el-dropdown-item>
                          <el-dropdown-item v-if="(row.category || row.type) === 'ecs'" @click="openInspectDrawer('sg', row)">安全组审计</el-dropdown-item>
                          <el-dropdown-item v-if="(row.category || row.type) === 'slb'" @click="openInspectDrawer('slb', row)">监听与后端节点</el-dropdown-item>
                          <el-dropdown-item v-if="canControlResource(row)" @click="openControlDialog(row)">续费与实例控制</el-dropdown-item>
                          <el-dropdown-item v-else-if="canRenewResource(row)" @click="openRenewDialog(row)">在线续费</el-dropdown-item>
                          <el-dropdown-item divided @click="openEdit('resources', row)">编辑资源</el-dropdown-item>
                          <el-dropdown-item @click="handleDelete('resources', row)">
                            <span style="color: var(--status-danger);">删除资源</span>
                          </el-dropdown-item>
                        </el-dropdown-menu>
                      </template>
                    </el-dropdown>
                  </div>
                </template>
              </el-table-column>
            </el-table>
          </div>

          <div class="pagination-wrapper">
            <el-pagination
              v-model:current-page="currentPage"
              v-model:page-size="pageSize"
              :page-sizes="[10, 20, 50, 100]"
              layout="total, sizes, prev, pager, next, jumper"
              :total="totalResources"
              @size-change="fetchResources"
              @current-change="fetchResources"
            />
          </div>
          </div>
        </el-tab-pane>

        <!-- 项目维度全栈视图 Tab (Feature 3) -->
        <el-tab-pane :label="`项目视图 (${projectList.length})`" name="projects">
          <div class="tab-panel-stage" v-loading="loadingProjects">
            <div class="project-toolbar">
              <div class="project-toolbar-left">
                <span class="muted-cell">按业务/项目维度俯瞰全栈资产全家桶（ECS / RDS / SLB / OSS / Redis / 域名）与到期风险</span>
              </div>
              <div class="project-toolbar-right">
                <el-button type="primary" plain size="small" icon="MagicStick" :loading="extractingProjects" @click="autoExtractProjects">
                  从备注自动识别项目
                </el-button>
                <el-button size="small" icon="Download" @click="exportProjectsCSV">导出项目汇总</el-button>
                <el-button size="small" icon="Refresh" @click="fetchProjects">刷新</el-button>
              </div>
            </div>

            <div v-if="projectList.length === 0" style="padding: 36px 0;">
              <el-empty description="暂无项目归类数据，点击上方「从备注自动识别项目」即可一键生成" />
            </div>
            <div v-else class="project-grid">
              <div
                v-for="proj in projectList"
                :key="proj.project"
                class="project-card"
                :class="{ 'has-risk': proj.expired_count > 0 || proj.expiring_7_count > 0 }"
                @click="enterProjectResources(proj)"
              >
                <div class="project-card-head">
                  <div class="project-name-wrap">
                    <span class="project-dot" :class="proj.is_unassigned ? 'is-muted' : 'is-brand'"></span>
                    <span class="project-name" :title="proj.project">{{ proj.project }}</span>
                  </div>
                  <span class="project-total-pill">{{ proj.total }} 项</span>
                </div>

                <div class="project-cats">
                  <span v-if="proj.ecs" class="pcat-pill is-ecs">ECS {{ proj.ecs }}</span>
                  <span v-if="proj.rds" class="pcat-pill is-rds">RDS {{ proj.rds }}</span>
                  <span v-if="proj.slb" class="pcat-pill is-slb">SLB {{ proj.slb }}</span>
                  <span v-if="proj.oss" class="pcat-pill is-oss">OSS {{ proj.oss }}</span>
                  <span v-if="proj.redis" class="pcat-pill is-redis">Redis {{ proj.redis }}</span>
                  <span v-if="proj.domain" class="pcat-pill is-domain">域名 {{ proj.domain }}</span>
                  <span v-if="proj.other" class="pcat-pill">其他 {{ proj.other }}</span>
                </div>

                <div class="project-card-foot">
                  <div class="project-risk-wrap">
                    <span v-if="proj.expired_count > 0 || proj.expiring_7_count > 0" class="prisk-badge is-red">
                      高危临期 {{ proj.expired_count + proj.expiring_7_count }}
                    </span>
                    <span v-else-if="proj.expiring_30_count > 0" class="prisk-badge is-amber">
                      30天内临期 {{ proj.expiring_30_count }}
                    </span>
                    <span v-else class="prisk-badge is-ok">续费健康</span>
                  </div>
                  <span class="project-link-cta">查看资产 →</span>
                </div>
              </div>
            </div>
          </div>
        </el-tab-pane>

        <!-- 账单与余额分析 Tab -->
        <el-tab-pane label="账单与余额分析" name="billing">
          <div class="tab-panel-stage" v-loading="loadingBilling">
            <div class="billing-toolbar">
              <div class="billing-toolbar-left">
                <el-select v-model="billingFilters.cycle" size="small" style="width: 136px;" @change="fetchBillingAnalysis(false)">
                  <el-option v-for="cyc in billingData.available_cycles || []" :key="cyc" :label="`账期 ${cyc}`" :value="cyc" />
                </el-select>
                <el-select v-model="billingFilters.account_id" size="small" clearable placeholder="全部云账号" style="width: 220px;" @change="fetchBillingAnalysis(false)">
                  <el-option label="全部云账号" value="" />
                  <el-option v-for="acc in accounts" :key="acc.id" :label="acc.name" :value="acc.id" />
                </el-select>
                <span class="muted-cell">
                  已对接官方 BSS {{ billingData.official_accounts || 0 }} / {{ billingData.total_accounts || 0 }} 个账号
                </span>
              </div>
              <div class="billing-toolbar-right">
                <el-button size="small" plain icon="AlarmClock" @click="openInspectionSchedule">每日自动巡检</el-button>
                <el-button size="small" plain icon="Download" @click="exportBillingCSV">导出账单 CSV</el-button>
                <el-button type="primary" plain size="small" icon="Refresh" :loading="loadingBilling" @click="fetchBillingAnalysis(true)">
                  刷新账单与余额
                </el-button>
              </div>
            </div>

            <!-- 4 项核心财务指标（Apple Card 财务数字排版 + 首次加载骨架屏） -->
            <div v-if="loadingBilling && !(billingData.accounts || []).length" class="billing-kpi-grid">
              <div v-for="i in 4" :key="i" class="billing-kpi-card">
                <div class="apple-shimmer" style="height: 14px; width: 45%; margin-bottom: 12px;"></div>
                <div class="apple-shimmer" style="height: 28px; width: 75%; margin-bottom: 10px;"></div>
                <div class="apple-shimmer" style="height: 12px; width: 60%;"></div>
              </div>
            </div>
            <div v-else class="billing-kpi-grid">
              <div class="billing-kpi-card">
                <div class="bk-label">云账号总可用余额</div>
                <div class="bk-value apple-money">
                  <span class="am-cur">¥</span>
                  <span class="am-int">{{ splitMoney(billingData.total_balance).int }}</span>
                  <span class="am-dec">{{ splitMoney(billingData.total_balance).dec }}</span>
                </div>
                <div class="bk-sub">
                  按月均消费预计可用 <strong>{{ formatRunway(billingData.total_runway_months) }}</strong>
                </div>
              </div>
              <div class="billing-kpi-card">
                <div class="bk-label">当前账期消费 ({{ billingData.current_cycle || '-' }})</div>
                <div class="bk-value is-blue apple-money">
                  <span class="am-cur">¥</span>
                  <span class="am-int">{{ splitMoney(billingData.current_month_total).int }}</span>
                  <span class="am-dec">{{ splitMoney(billingData.current_month_total).dec }}</span>
                </div>
                <div class="bk-sub">
                  环比上月
                  <span :class="(billingData.mom_pct || 0) > 0 ? 'mom-up' : 'mom-down'">
                    {{ (billingData.mom_pct || 0) > 0 ? '+' : '' }}{{ billingData.mom_pct || 0 }}%
                  </span>
                  （上月 ¥{{ formatMoney(billingData.last_month_total) }}）
                </div>
              </div>
              <div class="billing-kpi-card">
                <div class="bk-label">近 6 个月月均消费</div>
                <div class="bk-value apple-money">
                  <span class="am-cur">¥</span>
                  <span class="am-int">{{ splitMoney(billingData.avg_monthly_spend).int }}</span>
                  <span class="am-dec">{{ splitMoney(billingData.avg_monthly_spend).dec }}</span>
                </div>
                <div class="bk-sub">官方月度账单滚动均值</div>
              </div>
              <div class="billing-kpi-card">
                <div class="bk-label">未来 30 天续费预算预估</div>
                <div class="bk-value is-amber apple-money">
                  <span class="am-cur">¥</span>
                  <span class="am-int">{{ splitMoney(billingData.renewal_30d_estimate).int }}</span>
                  <span class="am-dec">{{ splitMoney(billingData.renewal_30d_estimate).dec }}</span>
                </div>
                <div class="bk-sub">涉及临期 / 已过期资产 {{ billingData.expiring_30_total || 0 }} 项</div>
              </div>
            </div>

            <!-- ECharts 双图可视化：6个月趋势 + 产品消费占比 -->
            <div class="billing-charts-grid">
              <div class="billing-chart-card">
                <div class="chart-card-head">
                  <span class="chart-card-title">近 6 个月云消费趋势 (CNY)</span>
                  <span class="chart-card-sub">月度官方账单走势</span>
                </div>
                <div ref="billingTrendChartRef" class="billing-chart-canvas"></div>
              </div>
              <div class="billing-chart-card">
                <div class="chart-card-head">
                  <span class="chart-card-title">当前账期产品消费占比</span>
                  <span class="chart-card-sub">Top 云产品分布</span>
                </div>
                <div ref="billingProductChartRef" class="billing-chart-canvas"></div>
              </div>
            </div>

            <!-- 按公司主体汇总财务概览 -->
            <template v-if="(billingData.companies || []).length > 0">
              <div class="billing-section-title">按公司主体财务汇总</div>
              <el-table :data="billingData.companies || []" stripe border style="width: 100%; margin-bottom: 18px;">
                <el-table-column prop="company" label="公司主体" min-width="200" show-overflow-tooltip>
                  <template #default="{ row }">
                    <div class="spec-main">{{ row.company }}</div>
                    <div class="spec-sub">{{ row.account_count }} 个账号 · {{ row.resource_count }} 项资产</div>
                  </template>
                </el-table-column>
                <el-table-column label="总可用余额" width="142" align="right">
                  <template #default="{ row }">
                    <span class="mono-num">¥ {{ formatMoney(row.available_amount) }}</span>
                  </template>
                </el-table-column>
                <el-table-column label="本月消费" width="136" align="right">
                  <template #default="{ row }">
                    <span class="mono-num">¥ {{ formatMoney(row.current_month_spend) }}</span>
                  </template>
                </el-table-column>
                <el-table-column label="上月消费" width="136" align="right">
                  <template #default="{ row }">
                    <span class="mono-num muted-cell">¥ {{ formatMoney(row.last_month_spend) }}</span>
                  </template>
                </el-table-column>
                <el-table-column label="30天续费预算" width="146" align="right">
                  <template #default="{ row }">
                    <span class="mono-num" :style="row.renewal_30d_estimate > 0 ? 'color:#d97706;font-weight:600;' : ''">¥ {{ formatMoney(row.renewal_30d_estimate) }}</span>
                  </template>
                </el-table-column>
                <el-table-column label="临期资产" width="96" align="center">
                  <template #default="{ row }">
                    <el-tag v-if="row.expiring_30_count > 0" type="danger" size="small" effect="light">{{ row.expiring_30_count }} 项</el-tag>
                    <span v-else class="muted-cell">0</span>
                  </template>
                </el-table-column>
                <el-table-column label="预计可用" width="108" align="center">
                  <template #default="{ row }">
                    <span class="mono-num">{{ formatRunway(row.runway_months) }}</span>
                  </template>
                </el-table-column>
              </el-table>
            </template>

            <!-- 分账号账单、余额与可用月数明细表 -->
            <div class="billing-section-title">分账号余额与月度账单明细</div>
            <el-table :data="billingData.accounts || []" stripe border style="width: 100%;">
              <el-table-column label="云账号" min-width="200">
                <template #default="{ row }">
                  <div class="spec-main">{{ row.account_name }}</div>
                  <div class="spec-sub"><span v-if="row.company">{{ row.company }} · </span>{{ providerMap[row.provider] || row.provider }} · 资产 {{ row.resource_count }} 项</div>
                </template>
              </el-table-column>
              <el-table-column label="数据源" width="102" align="center">
                <template #default="{ row }">
                  <el-tag v-if="row.billing_source === 'official_bss'" type="success" size="small" effect="light">官方 BSS</el-tag>
                  <el-tag v-else type="info" size="small" effect="plain">规格估算</el-tag>
                </template>
              </el-table-column>
              <el-table-column label="账户可用余额" width="142" align="right">
                <template #default="{ row }">
                  <template v-if="row.balance_supported">
                    <div class="mono-num">¥ {{ formatMoney(row.available_amount) }}</div>
                    <div class="spec-sub">现金 ¥{{ formatMoney(row.available_cash_amount) }}</div>
                  </template>
                  <span v-else class="muted-cell">需 BSS 权限</span>
                </template>
              </el-table-column>
              <el-table-column label="余额可用预测" width="124" align="center">
                <template #default="{ row }">
                  <el-tag v-if="row.low_balance_alert" type="danger" size="small" effect="light">
                    预警 · {{ formatRunway(row.runway_months) }}
                  </el-tag>
                  <el-tag v-else-if="row.balance_supported" type="success" size="small" effect="plain">
                    {{ formatRunway(row.runway_months) }}
                  </el-tag>
                  <span v-else class="muted-cell">-</span>
                </template>
              </el-table-column>
              <el-table-column label="本月 / 上月 / 环比" width="168" align="right">
                <template #default="{ row }">
                  <div class="mono-num">¥ {{ formatMoney(row.current_month_spend) }}</div>
                  <div class="spec-sub">
                    上月 ¥{{ formatMoney(row.last_month_spend) }}
                    <span :class="(row.mom_pct || 0) > 0 ? 'mom-up' : 'mom-down'">
                      ({{ (row.mom_pct || 0) > 0 ? '+' : '' }}{{ row.mom_pct || 0 }}%)
                    </span>
                  </div>
                </template>
              </el-table-column>
              <el-table-column label="30天续费预估" width="124" align="right">
                <template #default="{ row }">
                  <div class="mono-num" :style="{ color: row.expiring_30_count + row.expired_count > 0 ? '#d97706' : '' }">
                    ¥ {{ formatMoney(row.renewal_30d_estimate) }}
                  </div>
                  <div class="spec-sub">临期 {{ row.expiring_30_count + row.expired_count }} 项</div>
                </template>
              </el-table-column>
              <el-table-column label="Top 产品消费" min-width="230">
                <template #default="{ row }">
                  <div class="billing-prod-chips">
                    <span v-for="p in (row.product_list || []).slice(0, 4)" :key="p.name" class="prod-chip">
                      {{ p.name }}: ¥{{ formatMoney(p.amount) }}
                    </span>
                  </div>
                  <div v-if="row.bss_hint" class="bss-hint-line">{{ row.bss_hint }}</div>
                </template>
              </el-table-column>
              <el-table-column label="明细" width="84" align="center" fixed="right">
                <template #default="{ row }">
                  <button type="button" class="tbl-action is-edit" @click="openAccountBillingDrawer(row)">详情</button>
                </template>
              </el-table-column>
            </el-table>

            <!-- 未来 30 天续费资产清单 -->
            <div v-if="(billingData.expiring_items || []).length > 0" class="billing-expiring-block">
              <div class="billing-section-title">
                未来 30 天临期续费清单 ({{ billingData.expiring_items.length }} 项 · 预估 ¥{{ formatMoney(billingData.renewal_30d_estimate) }})
              </div>
              <el-table :data="billingData.expiring_items" size="small" border max-height="260">
                <el-table-column prop="name" label="资源名称" min-width="170" />
                <el-table-column label="分类" width="84" align="center">
                  <template #default="{ row }">
                    <el-tag size="small" effect="plain">{{ String(row.category || '').toUpperCase() }}</el-tag>
                  </template>
                </el-table-column>
                <el-table-column prop="project" label="所属项目" min-width="140" />
                <el-table-column prop="account_name" label="所属账号" min-width="180" show-overflow-tooltip />
                <el-table-column label="到期日 / 剩余" width="150">
                  <template #default="{ row }">
                    <span class="mono-text">{{ formatDate(row.expired_at) }}</span>
                    <span style="margin-left: 6px; font-size: 11.5px; color: #d97706;">
                      {{ row.expire_days < 0 ? `已过期 ${Math.abs(row.expire_days)}天` : `剩 ${row.expire_days}天` }}
                    </span>
                  </template>
                </el-table-column>
                <el-table-column label="预估月续费" width="115" align="right">
                  <template #default="{ row }">
                    <span class="mono-num">¥ {{ formatMoney(row.estimated_monthly_cost) }}</span>
                  </template>
                </el-table-column>
                <el-table-column label="操作" width="96" align="center" fixed="right">
                  <template #default="{ row }">
                    <button
                      v-if="canRenewResource(row)"
                      type="button"
                      class="tbl-action is-renew"
                      @click="openRenewDialog(row)"
                    >在线续费</button>
                    <span v-else class="muted-cell">-</span>
                  </template>
                </el-table-column>
              </el-table>
            </div>
          </div>
        </el-tab-pane>
      </el-tabs>
    </el-card>

    <!-- 新增 / 编辑弹窗 -->
    <el-dialog append-to-body v-model="batchAutoRenewVisible" title="批量设置自动续费" width="460px">
      <el-form label-width="108px">
        <el-form-item label="已选实例">
          <span>{{ selectedResources.length }} 项（仅对阿里云包年包月 ECS/RDS/Redis/SLB 生效）</span>
        </el-form-item>
        <el-form-item label="自动续费开关">
          <el-radio-group v-model="batchAutoRenewForm.enabled">
            <el-radio :label="true">开启自动续费</el-radio>
            <el-radio :label="false">关闭（改为手动续费）</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item v-if="batchAutoRenewForm.enabled" label="续费周期">
          <el-select v-model="batchAutoRenewForm.duration" style="width: 180px">
            <el-option label="每 1 个月" :value="1" />
            <el-option label="每 3 个月" :value="3" />
            <el-option label="每 6 个月" :value="6" />
            <el-option label="每 12 个月" :value="12" />
          </el-select>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="batchAutoRenewVisible = false">取消</el-button>
        <el-button type="primary" :loading="batchAutoRenewSaving" @click="submitBatchAutoRenew">确认执行</el-button>
      </template>
    </el-dialog>

    <el-dialog append-to-body v-model="dialogVisible" :title="dialogTitle" width="620px">
      <el-form v-if="activeDialog === 'accounts'" :model="accountForm" label-width="110px">
        <el-form-item label="账号名称" required>
          <el-input v-model="accountForm.name" placeholder="如：生产环境-阿里云" />
        </el-form-item>
        <el-form-item label="公司主体">
          <div style="display: flex; gap: 8px; width: 100%; align-items: center;">
            <el-input v-model="accountForm.company" placeholder="如：某某科技有限公司（支持从阿里云自动获取）" clearable style="flex: 1" />
            <el-button
              v-if="isEdit && accountForm.provider === 'aliyun'"
              :loading="detectingSingleCompany"
              @click="handleDetectSingleCompany"
            >自动获取</el-button>
          </div>
        </el-form-item>
        <el-form-item label="云厂商" required>
          <el-select v-model="accountForm.provider" style="width: 100%">
            <el-option label="阿里云" value="aliyun" />
            <el-option label="腾讯云" value="tencent" />
            <el-option label="华为云" value="huawei" />
            <el-option label="百度云" value="baidu" />
            <el-option label="AWS" value="aws" />
          </el-select>
        </el-form-item>
        <el-form-item label="认证模式" required>
          <el-radio-group v-model="accountForm.auth_type">
            <el-radio label="ak_sk">AK/SK 密钥 (RAM只读)</el-radio>
            <el-radio label="sts_role">RAM Role 跨账号信任 (STS)</el-radio>
            <el-radio label="instance_role">ECS 实例免密角色</el-radio>
          </el-radio-group>
        </el-form-item>

        <template v-if="accountForm.auth_type === 'ak_sk'">
          <el-form-item label="AccessKey">
            <el-input v-model="accountForm.access_key" placeholder="LTAI5t... / AKID..." />
            <div v-if="isEdit" class="helper-row">已加载 AccessKey，留空或保持不变则不修改。</div>
          </el-form-item>
          <el-form-item label="SecretKey">
            <el-input v-model="accountForm.secret_key" type="password" show-password placeholder="输入 AccessKey Secret" />
            <div v-if="isEdit" class="helper-row">已加载 SecretKey 密文。</div>
          </el-form-item>
        </template>

        <template v-else-if="accountForm.auth_type === 'sts_role'">
          <el-form-item label="Role ARN">
            <el-input v-model="accountForm.role_arn" placeholder="acs:ram::123456789:role/LazyOpsRole" />
            <div class="helper-row text-primary">无需保存私钥！向云厂商申请临时 15 分钟 STS 令牌，随时在云控制台撤销。</div>
          </el-form-item>
        </template>

        <template v-else-if="accountForm.auth_type === 'instance_role'">
          <el-alert type="success" :closable="false" show-icon class="mb-12">
            免密模式：如果 LazyOps 部署在当前云的 ECS 上，只需给该 ECS 绑定 RAM 实例角色，无需输入任何密钥。
          </el-alert>
        </template>

        <el-form-item label="默认区域">
          <el-input v-model="accountForm.region" placeholder="留空或填 all 表示同步全部地域，如 cn-hangzhou" />
          <div class="helper-row">自动同步默认并发发现所有地域下的 ECS / RDS / OSS / 域名 / Redis / SLB。</div>
        </el-form-item>
        <el-form-item label="状态">
          <el-switch v-model="accountForm.status" :active-value="1" :inactive-value="0" />
        </el-form-item>
        <el-form-item label="描述">
          <el-input v-model="accountForm.description" type="textarea" :rows="3" placeholder="账号用途说明及安全备份备注" />
        </el-form-item>
      </el-form>

      <el-form v-else :model="resourceForm" label-width="110px">
        <el-form-item label="所属账号" required>
          <el-select v-model="resourceForm.account_id" style="width: 100%">
            <el-option v-for="acc in accounts" :key="acc.id" :label="acc.name" :value="acc.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="资源分类" required>
          <el-select v-model="resourceForm.type" style="width: 100%">
            <el-option label="ECS 云服务器" value="ecs" />
            <el-option label="RDS 数据库" value="rds" />
            <el-option label="OSS 对象存储" value="oss" />
            <el-option label="域名 (Domain)" value="domain" />
            <el-option label="Redis 缓存" value="redis" />
            <el-option label="SLB 负载均衡" value="slb" />
            <el-option label="VPC 网络" value="vpc" />
            <el-option label="其他" value="other" />
          </el-select>
        </el-form-item>
        <el-form-item label="资源ID" required>
          <el-input v-model="resourceForm.resource_id" placeholder="实例 ID / Bucket 标识 / 域名 ID" />
        </el-form-item>
        <el-form-item label="资源名称" required>
          <el-input v-model="resourceForm.name" placeholder="实例名称 / Bucket 名称 / 域名" />
        </el-form-item>
        <el-form-item label="计费方式">
          <el-select v-model="resourceForm.charge_type" clearable style="width: 100%" placeholder="选择计费方式">
            <el-option label="包年包月 (PrePaid)" value="PrePaid" />
            <el-option label="按量付费 (PostPaid)" value="PostPaid" />
            <el-option label="域名注册 (Domain)" value="Domain" />
            <el-option label="抢占式 (Spot)" value="Spot" />
          </el-select>
        </el-form-item>
        <el-form-item label="过期时间">
          <el-date-picker
            v-model="resourceForm.expired_at"
            type="datetime"
            placeholder="选择资源到期时间（按量资源可留空）"
            value-format="YYYY-MM-DDTHH:mm:ss+08:00"
            style="width: 100%"
            clearable
          />
        </el-form-item>
        <el-form-item label="区域 / 可用区">
          <div style="display: flex; gap: 8px; width: 100%">
            <el-input v-model="resourceForm.region" placeholder="地域如 cn-hangzhou" />
            <el-input v-model="resourceForm.zone" placeholder="可用区如 cn-hangzhou-a" />
          </div>
        </el-form-item>
        <el-form-item label="公网 / 内网 IP">
          <div style="display: flex; gap: 8px; width: 100%">
            <el-input v-model="resourceForm.public_ip" placeholder="公网 IP" />
            <el-input v-model="resourceForm.private_ip" placeholder="内网 IP" />
          </div>
        </el-form-item>
        <el-form-item label="连接端点 / 域名">
          <el-input v-model="resourceForm.endpoint" placeholder="RDS 连接串 / OSS Endpoint / 域名" />
        </el-form-item>
        <el-form-item label="状态">
          <el-input v-model="resourceForm.status" placeholder="Running / Active / 正常" />
        </el-form-item>
        <el-form-item label="规格">
          <el-input v-model="resourceForm.spec" placeholder="如 ecs.c7.2xlarge (8核16G)" />
        </el-form-item>
        <el-form-item label="系统 / 引擎">
          <el-input v-model="resourceForm.os_or_engine" placeholder="如 Ubuntu 22.04 / MySQL 8.0 / Standard" />
        </el-form-item>
        <el-form-item label="标签">
          <el-input v-model="resourceForm.tags" placeholder="逗号分隔，如 env=prod,owner=ops" />
        </el-form-item>
        <el-form-item label="实例备注">
          <el-input v-model="resourceForm.remark" type="textarea" :rows="2" placeholder="记录业务归属、负责人、续费计划等（自动同步时保留不覆盖）" />
        </el-form-item>
      </el-form>

      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="saveDialog">保存</el-button>
      </template>
    </el-dialog>

    <!-- 同步结果详情弹窗 -->
    <el-dialog append-to-body v-model="syncResultVisible" :title="syncResultData?.is_batch ? '批量云资产同步结果' : '云资产同步结果'" width="680px">
      <div v-if="syncResultData" class="sync-result-box">
        <el-alert
          :type="syncResultData.failed_accounts > 0 ? 'warning' : 'success'"
          :closable="false"
          show-icon
          :title="syncResultData.is_batch
            ? `批量同步完成：成功 ${syncResultData.success_accounts || 0}/${syncResultData.total_accounts || 0} 个账号，共发现 ${syncResultData.total_synced || 0} 项资产（新增 ${syncResultData.created_count || 0}、变更更新 ${syncResultData.updated_count || 0}、无变化 ${syncResultData.unchanged_count || 0}，0 重复${syncResultData.removed_count > 0 ? `、清理已释放 ${syncResultData.removed_count}` : ''}）`
            : `共扫描 ${syncResultData.scanned_regions || 0} 个地域，发现 ${syncResultData.total_synced || 0} 项资产（新增 ${syncResultData.created_count || 0}、变更更新 ${syncResultData.updated_count || 0}、无变化 ${syncResultData.unchanged_count || 0}，0 重复${syncResultData.removed_count > 0 ? `、清理已释放 ${syncResultData.removed_count}` : ''}）`"
        />
        <div class="sync-counts-grid">
          <div class="sync-count-item"><span>ECS 云服务器</span><strong>{{ syncResultData.counts_by_type?.ecs || 0 }}</strong></div>
          <div class="sync-count-item"><span>RDS 数据库</span><strong>{{ syncResultData.counts_by_type?.rds || 0 }}</strong></div>
          <div class="sync-count-item"><span>OSS 对象存储</span><strong>{{ syncResultData.counts_by_type?.oss || 0 }}</strong></div>
          <div class="sync-count-item"><span>域名 Domain</span><strong>{{ syncResultData.counts_by_type?.domain || 0 }}</strong></div>
          <div class="sync-count-item"><span>Redis 缓存</span><strong>{{ syncResultData.counts_by_type?.redis || 0 }}</strong></div>
          <div class="sync-count-item"><span>SLB 负载均衡</span><strong>{{ syncResultData.counts_by_type?.slb || 0 }}</strong></div>
        </div>

        <el-table
          v-if="syncResultData.is_batch && Array.isArray(syncResultData.results) && syncResultData.results.length > 0"
          :data="syncResultData.results"
          size="small"
          border
          stripe
          max-height="220"
          class="mt-12"
        >
          <el-table-column prop="account_name" label="云账号" min-width="180" show-overflow-tooltip />
          <el-table-column label="结果" width="80">
            <template #default="{ row }">
              <el-tag :type="row.success ? 'success' : 'danger'" size="small">{{ row.success ? '成功' : '失败' }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="total_synced" label="发现" width="65" align="center" />
          <el-table-column label="新增 / 更新 / 无变化" width="150" align="center">
            <template #default="{ row }">
              <span v-if="row.success">{{ row.created_count }} / {{ row.updated_count }} / {{ row.unchanged_count }}</span>
              <span v-else class="text-danger">-</span>
            </template>
          </el-table-column>
          <el-table-column label="说明" min-width="160" show-overflow-tooltip>
            <template #default="{ row }">
              <span v-if="!row.success" class="text-danger">{{ row.error }}</span>
              <span v-else-if="row.warnings && row.warnings.length" class="warn-hint">{{ row.warnings.join('；') }}</span>
              <span v-else class="text-success">全部同步正常</span>
            </template>
          </el-table-column>
        </el-table>

        <el-alert
          v-if="syncResultData.warnings && syncResultData.warnings.length > 0"
          type="warning"
          :closable="false"
          show-icon
          class="mt-12"
          title="部分产品或账号提示："
        >
          <ul class="warn-list">
            <li v-for="(w, idx) in syncResultData.warnings" :key="idx">{{ w }}</li>
          </ul>
        </el-alert>
      </div>
      <template #footer>
        <el-button @click="syncResultVisible = false">关闭</el-button>
        <el-button type="primary" @click="goToSyncedResources">查看同步后的云资源</el-button>
      </template>
    </el-dialog>

    <el-dialog append-to-body v-model="importVisible" :title="activeTab === 'accounts' ? '智能批量导入云账号' : '批量导入云资源'" width="880px" top="6vh">
      <template v-if="activeTab === 'accounts'">
        <el-alert type="info" :closable="false" show-icon>
          <template #title>支持多格式自动识别（直接粘贴即可，自动提取账号名、AK、SK 并识别云厂商）</template>
          <div class="import-tips">
            <div>1. <strong>阿里云 RAM 控制台复制文本</strong>：<code>登录名称 xxx@xxx.onaliyun.com 登录密码 AccessKey ID LTAI... AccessKey Secret ...</code></div>
            <div>2. <strong>各云厂商官方导出 CSV</strong>：阿里云 <code>AccessKey.csv</code>、腾讯云 <code>SecretKey.csv</code>、AWS <code>accessKeys.csv</code>（支持下方直接上传文件）</div>
            <div>3. <strong>多行键值对 / 简写格式</strong>：<code>名称,AK,SK</code> 或 <code>name,provider,access_key,secret_key,region,status,description</code></div>
          </div>
        </el-alert>

        <div class="import-toolbar">
          <div class="import-toolbar-left">
            <el-button size="small" icon="UploadFilled" @click="triggerImportFile">从 CSV/TXT 文件读取</el-button>
            <input ref="importFileInput" type="file" accept=".csv,.txt,.tsv,.log" style="display: none" @change="handleImportFileChange" />
            <el-button size="small" icon="Download" @click="downloadImportTemplate">下载模板</el-button>
            <el-button size="small" plain @click="fillImportExample">填入示例</el-button>
          </div>
          <div class="import-toolbar-right">
            <span class="toolbar-label">默认厂商:</span>
            <el-select v-model="importOptions.defaultProvider" size="small" style="width: 115px">
              <el-option label="自动识别" value="auto" />
              <el-option label="阿里云" value="aliyun" />
              <el-option label="腾讯云" value="tencent" />
              <el-option label="华为云" value="huawei" />
              <el-option label="AWS" value="aws" />
              <el-option label="百度云" value="baidu" />
            </el-select>
            <span class="toolbar-label">默认区域:</span>
            <el-input v-model="importOptions.defaultRegion" size="small" placeholder="留空=全地域" style="width: 115px" />
            <span class="toolbar-label">同名账号:</span>
            <el-select v-model="importOptions.duplicateMode" size="small" style="width: 115px">
              <el-option label="跳过已存在" value="skip" />
              <el-option label="更新密钥" value="update" />
            </el-select>
          </div>
        </div>

        <el-input
          v-model="importText"
          type="textarea"
          :rows="6"
          class="mt-12 import-textarea"
          placeholder="直接粘贴阿里云 RAM 信息、官方 CSV 内容、键值对文本，或点击上方「从 CSV/TXT 文件读取」..."
        />

        <!-- 实时解析预览表 -->
        <div v-if="importText.trim()" class="import-preview-section">
          <div class="preview-header">
            <span>
              解析预览：共识别 <strong>{{ parsedAccountPreview.length }}</strong> 条，
              可导入 <strong class="text-success">{{ validImportAccountCount }}</strong> 条
              <span v-if="skippedDuplicateCount > 0" class="text-muted">（跳过已存在 {{ skippedDuplicateCount }} 条）</span>
              <span v-if="invalidImportAccountCount > 0" class="text-danger">（格式异常 {{ invalidImportAccountCount }} 条）</span>
            </span>
            <el-checkbox v-model="importOptions.autoSync">导入成功后自动同步云资产</el-checkbox>
          </div>

          <el-table :data="parsedAccountPreview" size="small" max-height="240" border stripe>
            <el-table-column label="账号名称" min-width="200">
              <template #default="{ row }">
                <el-input v-model="row.name" size="small" placeholder="账号名称" />
              </template>
            </el-table-column>
            <el-table-column label="云厂商" width="115">
              <template #default="{ row }">
                <el-select v-model="row.provider" size="small">
                  <el-option label="阿里云" value="aliyun" />
                  <el-option label="腾讯云" value="tencent" />
                  <el-option label="华为云" value="huawei" />
                  <el-option label="AWS" value="aws" />
                  <el-option label="百度云" value="baidu" />
                </el-select>
              </template>
            </el-table-column>
            <el-table-column label="AccessKey ID" min-width="150">
              <template #default="{ row }">
                <span class="mono-text">{{ maskKey(row.access_key) }}</span>
              </template>
            </el-table-column>
            <el-table-column label="SecretKey" width="115">
              <template #default="{ row }">
                <el-tag v-if="row.secret_key" type="success" size="small">已提取 ({{ row.secret_key.length }}位)</el-tag>
                <el-tag v-else type="danger" size="small">缺失</el-tag>
              </template>
            </el-table-column>
            <el-table-column label="区域" width="105">
              <template #default="{ row }">
                <span>{{ row.region || '全地域' }}</span>
              </template>
            </el-table-column>
            <el-table-column label="导入状态" width="135">
              <template #default="{ row }">
                <el-tag v-if="!row.valid" type="danger" size="small">{{ row.error }}</el-tag>
                <el-tag v-else-if="row.existingId && importOptions.duplicateMode === 'skip'" type="info" size="small">已存在 · 跳过</el-tag>
                <el-tag v-else-if="row.existingId && importOptions.duplicateMode === 'update'" type="warning" size="small">已存在 · 更新</el-tag>
                <el-tag v-else type="success" size="small">新增</el-tag>
              </template>
            </el-table-column>
            <el-table-column label="移除" width="60" align="center">
              <template #default="{ $index }">
                <el-button link type="danger" size="small" @click="removePreviewRow($index)">删除</el-button>
              </template>
            </el-table-column>
          </el-table>
        </div>
      </template>

      <template v-else>
        <el-alert type="info" :closable="false" show-icon>
          支持 CSV / TSV（带中文或英文表头均可）：<br />
          <code>account_id,resource_id,name,type,region,zone,ip,status,spec,charge_type,expired_at,remark,tags</code>
        </el-alert>
        <div class="import-toolbar">
          <div class="import-toolbar-left">
            <el-button size="small" icon="UploadFilled" @click="triggerImportFile">从 CSV/TXT 文件读取</el-button>
            <input ref="importFileInput" type="file" accept=".csv,.txt,.tsv" style="display: none" @change="handleImportFileChange" />
            <el-button size="small" icon="Download" @click="downloadImportTemplate">下载资源模板</el-button>
          </div>
        </div>
        <el-input v-model="importText" type="textarea" :rows="10" class="mt-12" placeholder="粘贴云资源 CSV/TSV 数据..." />
      </template>

      <div class="import-actions">
        <el-button @click="importVisible = false">取消</el-button>
        <el-button
          type="primary"
          :loading="importLoading"
          :disabled="activeTab === 'accounts' ? validImportAccountCount === 0 : !importText.trim()"
          @click="submitImport"
        >
          {{ activeTab === 'accounts' ? `开始导入 (${validImportAccountCount} 条)` : '开始导入' }}
        </el-button>
      </div>
    </el-dialog>

    <el-dialog append-to-body v-model="testVisible" title="云账号测试" width="560px">
      <el-alert v-if="testError" type="error" :closable="false" show-icon>{{ testError }}</el-alert>
      <el-alert v-if="testSuccess" type="success" :closable="false" show-icon>{{ testSuccess }}</el-alert>
      <div class="test-tip">系统将真实向云厂商 OpenAPI 发起签名与连通性校验，实时测试凭证可用性与账号状态。</div>
      <template #footer>
        <el-button @click="testVisible = false">关闭</el-button>
        <el-button type="primary" :loading="testLoading" @click="submitTest">测试</el-button>
      </template>
    </el-dialog>

    <!-- Feature 4: 液态玻璃云资源详情抽屉 & 生命周期轻量动作 -->
    <el-drawer
      v-model="detailDrawerVisible"
      :title="`资产详情 · ${detailResource?.name || ''}`"
      direction="rtl"
      size="520px"
      append-to-body
    >
      <div v-if="detailResource" class="detail-drawer-body">
        <div class="detail-hero">
          <div class="detail-hero-top">
            <el-tag :type="categoryTagType(detailResource.category || detailResource.type)" size="small">
              {{ categoryLabel(detailResource.category || detailResource.type) }}
            </el-tag>
            <span class="status-pill" :class="`pill-${statusTagType(detailResource.status)}`">
              <span class="dot" :class="`dot-${statusTagType(detailResource.status)}`"></span>
              <span>{{ detailResource.status || '-' }}</span>
            </span>
            <span v-if="detailResource.expired_at" class="expire-pill" :class="`exp-${detailResource.expire_status || 'none'}`">
              {{ formatExpireBadge(detailResource) }}
            </span>
          </div>
          <div class="detail-hero-name">{{ detailResource.name }}</div>
          <div class="detail-hero-id">{{ detailResource.resource_id }}</div>

          <!-- 一键复制 & 快捷动作 -->
          <div class="detail-quick-bar">
            <el-button
              v-if="(detailResource.category || detailResource.type) === 'ecs' && findAdoptedHost(detailResource)"
              size="small"
              type="primary"
              icon="Connection"
              @click="openCloudWebSSH(detailResource)"
            >
              WebSSH 直连
            </el-button>
            <el-button
              v-if="(detailResource.category || detailResource.type) === 'ecs'"
              size="small"
              type="success"
              plain
              icon="Document"
              @click="openECSLogDrawer(detailResource)"
            >
              查看服务器日志
            </el-button>
            <el-button
              v-if="(detailResource.category || detailResource.type) === 'ecs'"
              size="small"
              type="warning"
              plain
              @click="openECSHostOps(detailResource, 'systemd')"
            >
              服务管理 / 传包发版
            </el-button>
            <el-button v-if="(detailResource.category || detailResource.type) === 'ecs'" size="small" type="primary" plain @click="copyQuickConn(detailResource, 'ssh')">
              复制 SSH 命令
            </el-button>
            <el-button v-else size="small" type="primary" plain @click="copyQuickConn(detailResource, 'endpoint')">
              复制连接串 / 地址
            </el-button>
            <el-button
              v-if="(detailResource.category || detailResource.type) === 'domain'"
              size="small"
              type="primary"
              icon="Link"
              @click="openInspectDrawer('dns', detailResource)"
            >
              解析记录管理
            </el-button>
            <el-button
              v-if="(detailResource.category || detailResource.type) === 'ecs'"
              size="small"
              plain
              icon="Lock"
              @click="openInspectDrawer('sg', detailResource)"
            >
              安全组规则
            </el-button>
            <el-button
              v-if="(detailResource.category || detailResource.type) === 'slb'"
              size="small"
              type="primary"
              icon="Share"
              @click="openInspectDrawer('slb', detailResource)"
            >
              监听与后端 ECS
            </el-button>
            <el-button v-if="(detailResource.category || detailResource.type) === 'ecs'" size="small" type="success" plain @click="openAdoptDialog([detailResource])">
              {{ findAdoptedHost(detailResource) ? '免密 SSH 配置' : '一键纳管 + 免密' }}
            </el-button>
            <el-button
              v-if="(detailResource.category || detailResource.type) === 'ecs'"
              size="small"
              type="danger"
              plain
              :loading="rebooting"
              @click="handleRebootResource(detailResource)"
            >
              受控重启
            </el-button>
          </div>
        </div>

        <el-descriptions :column="2" border size="small" class="detail-desc-table">
          <el-descriptions-item label="公网 IP / 端点" :span="2">
            <span class="mono-text">{{ detailResource.public_ip || detailResource.endpoint || '-' }}</span>
          </el-descriptions-item>
          <el-descriptions-item v-if="detailResource.private_ip" label="内网 IP" :span="2">
            <span class="mono-text">{{ detailResource.private_ip }}</span>
          </el-descriptions-item>
          <el-descriptions-item label="规格">{{ detailResource.spec || '-' }}</el-descriptions-item>
          <el-descriptions-item label="系统 / 引擎">{{ detailResource.os_or_engine || '-' }}</el-descriptions-item>
          <el-descriptions-item label="地域">{{ detailResource.region || '-' }}</el-descriptions-item>
          <el-descriptions-item label="可用区">{{ detailResource.zone || '-' }}</el-descriptions-item>
          <el-descriptions-item label="计费方式">{{ chargeLabel(detailResource.charge_type) }}</el-descriptions-item>
          <el-descriptions-item label="到期日期">{{ detailResource.expired_at ? formatDate(detailResource.expired_at) : '按量/长期' }}</el-descriptions-item>
          <el-descriptions-item label="所属云账号" :span="2">
            {{ detailResource.account?.name || '-' }} ({{ providerMap[detailResource.provider || detailResource.account?.provider] || detailResource.provider || '-' }})
          </el-descriptions-item>
          <el-descriptions-item label="云标签" :span="2">{{ detailResource.tags || '-' }}</el-descriptions-item>
        </el-descriptions>

        <!-- 续费闭环标记 -->
        <div v-if="detailResource.expired_at" class="detail-section">
          <div class="detail-section-title">续费闭环跟进状态</div>
          <div class="renew-btn-group">
            <el-button size="small" :type="!detailResource.renew_status ? 'primary' : 'default'" @click="setRenewStatus(detailResource, '')">待跟进</el-button>
            <el-button size="small" :type="detailResource.renew_status === 'renewed' ? 'success' : 'default'" @click="setRenewStatus(detailResource, 'renewed')">已续费</el-button>
            <el-button size="small" :type="detailResource.renew_status === 'ignored' ? 'info' : 'default'" @click="setRenewStatus(detailResource, 'ignored')">忽略下线</el-button>
          </div>
        </div>

        <!-- 项目归属与备注编辑 -->
        <div class="detail-section">
          <div class="detail-section-title">项目归属与实例备注（同步不覆盖）</div>
          <el-form label-position="top" size="small">
            <el-form-item label="所属项目 / 业务线">
              <el-input v-model="drawerProject" placeholder="如：微信商城、爱诗家、JIRA..." />
            </el-form-item>
            <el-form-item label="实例用途备注">
              <el-input v-model="drawerRemark" type="textarea" :rows="3" placeholder="输入业务用途、负责人、关联域名等" />
            </el-form-item>
            <el-button type="primary" size="small" :loading="savingDrawerMeta" @click="saveDrawerMeta">保存项目与备注</el-button>
          </el-form>
        </div>
      </div>
    </el-drawer>

    <!-- Feature 1: 一键纳管云主机 + 自动配置免密 SSH 到主机管理 / 堡垒机弹窗 -->
    <el-dialog append-to-body v-model="adoptDialogVisible" title="一键纳管云主机与自动免密 SSH 接入" width="700px">
      <!-- 阶段一：配置表单 -->
      <template v-if="adoptResultRows.length === 0">
        <el-alert
          type="info"
          :closable="false"
          show-icon
          :title="`已选中 ${adoptTargets.length} 台 ECS 云主机，将自动写入主机名、IP、规格、操作系统与项目分组（按 IP 幂等防重）。`"
          style="margin-bottom: 12px;"
        />

        <!-- 实时预检状态条 -->
        <div class="ssh-precheck-bar" v-loading="adoptPrecheckLoading">
          <div class="precheck-chips">
            <span class="precheck-chip" :class="adoptPrecheck.cloud_assistant_online > 0 ? 'is-ok' : 'is-warn'">
              <el-icon><Cloudy /></el-icon>
              <span>云助手在线 {{ adoptPrecheck.cloud_assistant_online }} / {{ adoptPrecheck.total || adoptTargets.length }} 台</span>
            </span>
            <span class="precheck-chip is-info">
              <el-icon><Key /></el-icon>
              <span>{{ adoptPrecheck.managed_credential?.exists ? '复用统一免密 RSA 密钥' : '自动生成统一免密 RSA 密钥' }}</span>
            </span>
            <span v-if="adoptPrecheck.egress_ip" class="precheck-chip is-neutral">
              <el-icon><Position /></el-icon>
              <span>本机出口 IP: {{ adoptPrecheck.egress_ip }}</span>
            </span>
          </div>
          <div v-if="adoptPrecheck.cloud_assistant_offline > 0" class="precheck-hint">
            有 {{ adoptPrecheck.cloud_assistant_offline }} 台未运行云助手（如老旧 CentOS 6.5），可在下方选填「一次性引导密码」自动写入公钥，密码绝不落库。
          </div>
        </div>

        <el-form :model="adoptForm" label-width="116px" size="default">
          <el-form-item label="自动免密 SSH">
            <el-switch
              v-model="adoptForm.auto_setup_ssh"
              active-text="开启（自动下发统一公钥并验证连通，纳管后直接 WebSSH）"
            />
          </el-form-item>

          <!-- 自动免密配置卡片 -->
          <div v-if="adoptForm.auto_setup_ssh" class="ssh-bootstrap-panel">
            <el-form-item label="免密注入方式">
              <el-select v-model="adoptForm.auth_method" style="width: 100%">
                <el-option label="智能自动（优先阿里云云助手免重启，离线则用引导密码）" value="auto" />
                <el-option label="仅阿里云云助手（零密码、免重启）" value="cloud_assistant" />
                <el-option label="一次性密码 / 旧私钥引导注入（密码不落库）" value="password" />
                <el-option label="绑定阿里云密钥对（需重启 ECS 后生效）" value="attach_keypair" />
              </el-select>
            </el-form-item>

            <div class="adopt-inline-grid">
              <el-form-item label="SSH 登录用户">
                <el-input v-model="adoptForm.ssh_user" placeholder="root" />
              </el-form-item>
              <el-form-item label="默认 SSH 端口">
                <el-input-number v-model="adoptForm.ssh_port" :min="1" :max="65535" style="width: 100%" />
              </el-form-item>
            </div>

            <el-form-item label="自动探测端口">
              <el-switch
                v-model="adoptForm.auto_detect_port"
                active-text="自动识别 sshd 真实监听端口并回填 CMDB（解决非 22 端口）"
              />
            </el-form-item>

            <el-form-item label="安全组单 IP 放行">
              <div class="sg-row">
                <el-switch
                  v-model="adoptForm.allow_security_group"
                  active-text="仅放行 LazyOps 单出口 IP/32（绝不放 0.0.0.0/0）"
                />
                <el-input
                  v-if="adoptForm.allow_security_group"
                  v-model="adoptForm.egress_ip"
                  size="small"
                  :placeholder="adoptPrecheck.egress_ip ? `默认 ${adoptPrecheck.egress_ip}` : '填写本机公网出口 IPv4'"
                  style="margin-top: 8px;"
                />
              </div>
            </el-form-item>

            <el-form-item
              v-if="adoptForm.auth_method === 'password' || (adoptForm.auth_method === 'auto' && adoptPrecheck.cloud_assistant_offline > 0)"
              label="一次性引导密码"
            >
              <el-input
                v-model="adoptForm.bootstrap_password"
                type="password"
                show-password
                autocomplete="new-password"
                placeholder="选填：仅本次 SSH 写入公钥使用，绝不保存到数据库"
              />
            </el-form-item>
          </div>

          <div class="adopt-inline-grid" style="margin-top: 10px;">
            <el-form-item label="首选接入 IP">
              <el-radio-group v-model="adoptForm.ip_prefer">
                <el-radio label="public">优先公网 IP</el-radio>
                <el-radio label="private">优先内网 IP</el-radio>
              </el-radio-group>
            </el-form-item>
            <el-form-item v-if="!adoptForm.auto_setup_ssh" label="SSH 端口">
              <el-input-number v-model="adoptForm.ssh_port" :min="1" :max="65535" style="width: 100%" />
            </el-form-item>
          </div>

          <el-form-item label="绑定 SSH 凭据">
            <el-select
              v-model="adoptForm.credential_id"
              :placeholder="adoptForm.auto_setup_ssh ? '留空自动生成/复用 LazyOps 统一免密 RSA 密钥' : '可选：选择已有凭据，纳管后可直接 WebSSH'"
              clearable
              style="width: 100%"
            >
              <el-option v-for="cred in hostCredentials" :key="cred.id" :label="`${cred.name} (${cred.username || cred.type})`" :value="cred.id" />
            </el-select>
          </el-form-item>

          <el-form-item label="分配主机分组">
            <el-select v-model="adoptForm.group_id" placeholder="留空按实例所属项目自动创建/归组" clearable style="width: 100%">
              <el-option v-for="grp in hostGroups" :key="grp.id" :label="grp.name" :value="grp.id" />
            </el-select>
          </el-form-item>

          <el-form-item label="同步堡垒机">
            <el-switch v-model="adoptForm.sync_jump" active-text="同步写入堡垒机资产（端口与免密凭据同步生效）" />
          </el-form-item>
        </el-form>
      </template>

      <!-- 阶段二：纳管与免密执行结果明细 + 一键 WebSSH 直连 -->
      <template v-else>
        <el-alert
          :type="adoptResultSummary.ssh_ready_count > 0 ? 'success' : 'warning'"
          :closable="false"
          show-icon
          :title="adoptResultSummary.message || '纳管完成'"
          style="margin-bottom: 12px;"
        />
        <el-table :data="adoptResultRows" size="small" border max-height="360">
          <el-table-column label="云主机 / 接入地址" min-width="180">
            <template #default="{ row }">
              <div class="res-host-name">{{ row.name }}</div>
              <div class="res-host-addr">{{ row.ssh_user || 'root' }}@{{ row.ip }}:{{ row.port || 22 }}</div>
            </template>
          </el-table-column>
          <el-table-column label="接入方式" width="96" align="center">
            <template #default="{ row }">
              <el-tag size="small" effect="plain">{{ sshMethodLabel(row.method) }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="免密状态与诊断" min-width="230">
            <template #default="{ row }">
              <div class="res-status-line">
                <el-tag :type="sshResultTagType(row.status)" size="small" effect="light">
                  {{ sshResultStatusLabel(row.status) }}
                </el-tag>
                <span v-if="row.sg_authorized" class="sg-tag">安全组已放行</span>
              </div>
              <div class="res-msg">{{ row.message }}</div>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="110" align="center">
            <template #default="{ row }">
              <el-button
                v-if="row.host_id"
                size="small"
                :type="row.ssh_ready ? 'primary' : 'default'"
                @click="openResultWebSSH(row)"
              >
                WebSSH
              </el-button>
              <span v-else class="muted-cell">-</span>
            </template>
          </el-table-column>
        </el-table>
      </template>

      <template #footer>
        <template v-if="adoptResultRows.length === 0">
          <el-button @click="adoptDialogVisible = false">取消</el-button>
          <el-button type="primary" :loading="adopting" @click="submitAdoptHosts">
            {{ adoptForm.auto_setup_ssh ? '一键纳管并自动配置免密' : '确认一键纳管' }}
          </el-button>
        </template>
        <template v-else>
          <el-button @click="adoptResultRows = []">调整配置重试</el-button>
          <el-button type="primary" plain @click="goHostManagement">前往主机管理</el-button>
          <el-button type="primary" @click="adoptDialogVisible = false">完成</el-button>
        </template>
      </template>
    </el-dialog>

    <!-- 站内 WebSSH 终端抽屉（纳管后直接免密连入） -->
    <WebTerminalDrawer
      v-model="terminalDrawerVisible"
      :host-info="activeTerminalHost"
    />

    <!-- 云主机 Systemd 服务可视化 & 传包发版抽屉 -->
    <HostOpsDrawer
      v-model="ecsHostOpsVisible"
      :host="ecsHostOpsTarget"
      :initial-tab="ecsHostOpsTab"
    />

    <!-- ECS 服务器实时日志查看抽屉 -->
    <el-drawer
      v-model="ecsLogDrawerVisible"
      :title="`服务器日志 · ${ecsLogResource?.name || ''} (${ecsLogHost?.ip || ecsLogResource?.public_ip || ''})`"
      size="860px"
      append-to-body
      @closed="stopECSLogAutoRefresh"
    >
      <div class="ecs-log-drawer">
        <div class="ecs-log-toolbar">
          <el-select
            v-model="ecsLogSelectedKey"
            placeholder="选择系统日志 / 业务日志文件 / Docker 容器"
            filterable
            allow-create
            default-first-option
            style="flex: 1; min-width: 240px;"
            :loading="ecsLogLoadingSources"
            @change="handleECSLogSourceChange"
          >
            <el-option-group
              v-for="grp in ecsLogGroupedSources"
              :key="grp.label"
              :label="grp.label"
            >
              <el-option
                v-for="item in grp.options"
                :key="item.key"
                :label="item.label"
                :value="item.key"
              />
            </el-option-group>
          </el-select>
          <el-select v-model="ecsLogLevel" placeholder="级别" clearable style="width: 106px;" @change="fetchECSLogs">
            <el-option label="全部级别" value="" />
            <el-option label="仅 ERROR" value="error" />
            <el-option label="WARN+" value="warn" />
          </el-select>
          <el-select v-model="ecsLogLines" style="width: 96px;" @change="fetchECSLogs">
            <el-option label="100 行" :value="100" />
            <el-option label="200 行" :value="200" />
            <el-option label="500 行" :value="500" />
          </el-select>
          <el-input
            v-model="ecsLogKeyword"
            placeholder="过滤关键词 (回车)"
            clearable
            style="width: 170px;"
            @clear="fetchECSLogs"
            @keyup.enter="fetchECSLogs"
          />
        </div>

        <div class="ecs-log-subbar">
          <div class="ecs-log-meta">
            <span>来源：<strong>{{ ecsLogCurrentTarget || '-' }}</strong></span>
            <span v-if="ecsLogFetchedAt"> · 更新于 {{ ecsLogFetchedAt }}</span>
            <span v-if="ecsLogLineCount > 0"> · 共 {{ ecsLogLineCount }} 行</span>
            <span v-if="ecsLogDurationMs > 0"> · {{ ecsLogDurationMs }}ms</span>
          </div>
          <div class="ecs-log-actions">
            <el-switch
              v-model="ecsLogAutoFollow"
              size="small"
              active-text="5s 追踪"
              @change="toggleECSLogAutoRefresh"
            />
            <el-button size="small" plain icon="Refresh" :loading="ecsLogLoading" @click="fetchECSLogs">刷新</el-button>
            <el-button size="small" plain @click="copyQuickText(ecsLogContent, '日志内容')" :disabled="!ecsLogContent">复制</el-button>
            <el-button size="small" plain @click="downloadECSLog" :disabled="!ecsLogContent">下载</el-button>
            <el-button size="small" type="primary" plain @click="ecsLogResource && openCloudWebSSH(ecsLogResource)">打开终端</el-button>
          </div>
        </div>

        <el-alert v-if="ecsLogError" :title="ecsLogError" type="error" show-icon :closable="false" style="margin-bottom: 10px;" />

        <div ref="ecsLogViewerRef" v-loading="ecsLogLoading" class="ecs-log-viewer">
          <pre v-if="ecsLogContent" class="ecs-log-pre" v-html="highlightedECSLog"></pre>
          <div v-else class="ecs-log-empty">{{ ecsLogLoading ? '正在通过 SSH 读取服务器日志...' : '暂无匹配日志内容，可切换上方日志源或直接输入绝对路径（如 /opt/app/logs/app.log）' }}</div>
        </div>
      </div>
    </el-drawer>

    <!-- 深度实时洞察抽屉：域名解析记录 / ECS 安全组高危审计 / SLB 监听与后端 -->
    <el-drawer
      v-model="inspectDrawerVisible"
      :title="inspectDrawerTitle"
      size="780px"
      append-to-body
    >
      <div v-loading="inspectLoading" class="inspect-drawer-body">
        <!-- 1. 域名解析记录与资产自动反查 -->
        <template v-if="inspectMode === 'dns'">
          <div class="inspect-summary-bar">
            <div class="isb-left">
              <span class="isb-title">{{ dnsMeta.domain_name || inspectTarget?.name }}</span>
              <span v-if="dnsMeta.expired_at" class="expire-pill" :class="`exp-${dnsMeta.expire_status || 'none'}`">
                到期 {{ formatDate(dnsMeta.expired_at) }}
              </span>
              <el-tag size="small" effect="plain">共 {{ dnsRecords.length }} 条解析</el-tag>
              <el-tag size="small" type="success" effect="light">已关联站内资产 {{ dnsMeta.matched_count || 0 }} 条</el-tag>
            </div>
            <div class="isb-right">
              <el-input v-model="dnsKeyword" size="small" placeholder="搜索主机记录 / IP / CNAME" clearable style="width: 190px;" />
              <el-button size="small" type="primary" icon="Plus" @click="openDnsForm(null)">新增解析</el-button>
              <el-button size="small" plain icon="Refresh" @click="loadInspectData">刷新</el-button>
            </div>
          </div>

          <el-table :data="filteredDnsRecords" size="small" border max-height="560">
            <el-table-column label="主机记录 (RR)" min-width="130">
              <template #default="{ row }">
                <div class="spec-main">{{ row.rr }}</div>
                <div class="spec-sub">{{ row.full_domain }}</div>
              </template>
            </el-table-column>
            <el-table-column prop="type" label="类型" width="76" align="center">
              <template #default="{ row }">
                <el-tag size="small" effect="plain">{{ row.type }}</el-tag>
              </template>
            </el-table-column>
            <el-table-column label="记录值" min-width="165" show-overflow-tooltip>
              <template #default="{ row }">
                <span class="mono-text">{{ row.value }}</span>
              </template>
            </el-table-column>
            <el-table-column label="自动反查关联资产" min-width="165">
              <template #default="{ row }">
                <div v-if="row.matched_asset" class="matched-asset-chip">
                  <span class="ma-cat">{{ String(row.matched_asset.category || '').toUpperCase() }}</span>
                  <span class="ma-name">{{ row.matched_asset.name }}</span>
                  <span v-if="row.matched_asset.project" class="ma-proj">{{ row.matched_asset.project }}</span>
                </div>
                <span v-else class="muted-cell">外部地址</span>
              </template>
            </el-table-column>
            <el-table-column prop="ttl" label="TTL" width="64" align="center" />
            <el-table-column label="状态" width="72" align="center">
              <template #default="{ row }">
                <el-tag :type="row.status === 'ENABLE' ? 'success' : 'info'" size="small" effect="light">
                  {{ row.status === 'ENABLE' ? '启用' : '暂停' }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column label="操作" width="144" fixed="right" align="center">
              <template #default="{ row }">
                <div class="row-actions">
                  <button type="button" class="tbl-action is-edit" @click="openDnsForm(row)">改</button>
                  <button type="button" class="tbl-action is-ssh" @click="toggleDnsStatus(row)">
                    {{ row.status === 'ENABLE' ? '停' : '启' }}
                  </button>
                  <button type="button" class="tbl-action is-del" @click="deleteDnsRecord(row)">删</button>
                </div>
              </template>
            </el-table-column>
          </el-table>

          <!-- DNS 变更快照与一键回滚 -->
          <div class="billing-section-title" style="margin-top: 14px; display: flex; justify-content: space-between; align-items: center;">
            <span>变更历史快照（修改/删除前自动留存，支持一键回滚）</span>
            <el-button size="small" link type="primary" @click="loadDnsSnapshots">刷新快照</el-button>
          </div>
          <el-table :data="dnsSnapshots" size="small" border max-height="220" empty-text="暂无变更快照（修改或删除解析记录时将自动记录）">
            <el-table-column label="时间" width="150">
              <template #default="{ row }">{{ String(row.created_at || '').slice(0, 19).replace('T', ' ') }}</template>
            </el-table-column>
            <el-table-column label="记录" min-width="150">
              <template #default="{ row }"><span class="mono-text">{{ row.rr }}.{{ row.domain_name }}</span></template>
            </el-table-column>
            <el-table-column prop="type" label="类型" width="66" align="center" />
            <el-table-column prop="value" label="原记录值" min-width="140" show-overflow-tooltip>
              <template #default="{ row }"><span class="mono-text">{{ row.value }}</span></template>
            </el-table-column>
            <el-table-column label="触发动作" width="88" align="center">
              <template #default="{ row }">
                <el-tag size="small" :type="row.action === 'before_delete' ? 'danger' : 'warning'" effect="plain">
                  {{ row.action === 'before_delete' ? '删除前' : '修改前' }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column label="回滚" width="96" align="center">
              <template #default="{ row }">
                <el-button size="small" type="primary" link :disabled="row.rolled_back" @click="rollbackDnsSnapshot(row)">
                  {{ row.rolled_back ? '已回滚' : '一键回滚' }}
                </el-button>
              </template>
            </el-table-column>
          </el-table>
        </template>

        <!-- 2. ECS 安全组入站规则与高危审计 -->
        <template v-else-if="inspectMode === 'sg'">
          <div class="inspect-summary-bar">
            <div class="isb-left">
              <span class="isb-title">{{ inspectTarget?.name }} ({{ inspectTarget?.public_ip || inspectTarget?.private_ip }})</span>
              <el-tag size="small" effect="plain">安全组 {{ (sgData.sg_ids || []).length }} 个</el-tag>
              <el-tag :type="(sgData.high_risk_count || 0) > 0 ? 'danger' : 'success'" size="small" effect="light">
                高危暴露规则 {{ sgData.high_risk_count || 0 }} 条
              </el-tag>
            </div>
            <el-button size="small" plain icon="Refresh" @click="loadInspectData">刷新</el-button>
          </div>

          <el-table :data="sgData.rules || []" size="small" border max-height="560">
            <el-table-column label="风险" width="76" align="center">
              <template #default="{ row }">
                <el-tag :type="row.risk_level === 'high' ? 'danger' : row.risk_level === 'medium' ? 'warning' : 'success'" size="small" effect="light">
                  {{ row.risk_level === 'high' ? '高危' : row.risk_level === 'medium' ? '关注' : '正常' }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column label="协议 / 端口" width="120">
              <template #default="{ row }">
                <span class="mono-text">{{ row.ip_protocol }} {{ row.port_range }}</span>
              </template>
            </el-table-column>
            <el-table-column prop="source_cidr_ip" label="授权源 CIDR" width="135">
              <template #default="{ row }">
                <span class="mono-text">{{ row.source_cidr_ip || '-' }}</span>
              </template>
            </el-table-column>
            <el-table-column prop="policy" label="策略" width="72" align="center" />
            <el-table-column label="风险说明 / 备注" min-width="220">
              <template #default="{ row }">
                <div v-if="row.risk_reason" style="color: #dc2626; font-size: 12px;">{{ row.risk_reason }}</div>
                <div class="spec-sub">{{ row.description || row.security_group_name }}</div>
              </template>
            </el-table-column>
          </el-table>
        </template>

        <!-- 3. SLB 监听端口与后端挂载 ECS -->
        <template v-else-if="inspectMode === 'slb'">
          <div class="inspect-summary-bar">
            <div class="isb-left">
              <span class="isb-title">{{ slbData.name || inspectTarget?.name }}</span>
              <span class="mono-text">{{ slbData.address || inspectTarget?.ip }}</span>
              <el-tag size="small" effect="plain">监听 {{ (slbData.listeners || []).length }} 个</el-tag>
              <el-tag size="small" type="primary" effect="light">后端 ECS {{ (slbData.backends || []).length }} 台</el-tag>
            </div>
            <el-button size="small" plain icon="Refresh" @click="loadInspectData">刷新</el-button>
          </div>

          <div v-if="(slbData.listeners || []).length > 0" class="slb-listener-strip">
            <span v-for="(l, idx) in slbData.listeners" :key="idx" class="listener-chip">
              {{ l.protocol }} : {{ l.port }}
            </span>
          </div>

          <el-table :data="slbData.backends || []" size="small" border max-height="500" style="margin-top: 12px;">
            <el-table-column label="后端 ECS 实例" min-width="180">
              <template #default="{ row }">
                <div class="spec-main">{{ row.ecs_name || row.server_id }}</div>
                <div class="spec-sub">{{ row.server_id }}</div>
              </template>
            </el-table-column>
            <el-table-column label="IP 地址" min-width="150">
              <template #default="{ row }">
                <div v-if="row.public_ip" class="mono-text">公 {{ row.public_ip }}</div>
                <div v-if="row.private_ip" class="mono-text">内 {{ row.private_ip }}</div>
                <span v-if="!row.public_ip && !row.private_ip" class="muted-cell">-</span>
              </template>
            </el-table-column>
            <el-table-column prop="weight" label="权重" width="76" align="center" />
            <el-table-column label="健康状态" width="96" align="center">
              <template #default="{ row }">
                <el-tag :type="row.health_status === 'normal' ? 'success' : 'danger'" size="small" effect="light">
                  {{ row.health_status || 'normal' }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column prop="project" label="所属项目" min-width="120" />
          </el-table>
        </template>
      </div>
    </el-drawer>

    <!-- 新增 / 修改 DNS 解析记录弹窗 -->
    <el-dialog append-to-body v-model="dnsFormVisible" :title="dnsForm.record_id ? '修改解析记录' : '新增解析记录'" width="480px">
      <el-form :model="dnsForm" label-width="88px">
        <el-form-item label="主机记录" required>
          <el-input v-model="dnsForm.rr" placeholder="如 www / api / @ / *" />
        </el-form-item>
        <el-form-item label="记录类型" required>
          <el-select v-model="dnsForm.type" style="width: 100%">
            <el-option label="A (IPv4 地址)" value="A" />
            <el-option label="CNAME (域名别名)" value="CNAME" />
            <el-option label="AAAA (IPv6 地址)" value="AAAA" />
            <el-option label="TXT (文本验证)" value="TXT" />
            <el-option label="MX (邮件交换)" value="MX" />
          </el-select>
        </el-form-item>
        <el-form-item label="记录值" required>
          <el-input v-model="dnsForm.value" placeholder="如 121.40.187.202 或目标域名" />
        </el-form-item>
        <el-form-item label="TTL (秒)">
          <el-input-number v-model="dnsForm.ttl" :min="60" :max="86400" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dnsFormVisible = false">取消</el-button>
        <el-button type="primary" :loading="dnsSaving" @click="submitDnsForm">确定</el-button>
      </template>
    </el-dialog>

    <!-- 单账号账单钻取抽屉（完整产品占比 + 6个月明细） -->
    <el-drawer
      v-model="accountBillingDrawerVisible"
      :title="`账号账单明细 · ${activeBillingAccount?.account_name || ''}`"
      size="560px"
      append-to-body
    >
      <div v-if="activeBillingAccount" class="inspect-drawer-body">
        <div class="inspect-summary-bar">
          <div class="isb-left">
            <span class="isb-title">可用余额 ¥{{ formatMoney(activeBillingAccount.available_amount) }}</span>
            <el-tag size="small" effect="plain">本月 ¥{{ formatMoney(activeBillingAccount.current_month_spend) }}</el-tag>
            <el-tag size="small" type="success" effect="light">月均 ¥{{ formatMoney(activeBillingAccount.avg_monthly_spend) }}</el-tag>
          </div>
        </div>

        <div class="billing-section-title" style="margin-top: 4px;">近 6 个月消费明细</div>
        <el-table :data="activeBillingAccount.monthly_trend || []" size="small" border>
          <el-table-column prop="cycle" label="账期" width="120" />
          <el-table-column label="月度消费 (CNY)" align="right">
            <template #default="{ row }">
              <span class="mono-num">¥ {{ formatMoney(row.amount) }}</span>
            </template>
          </el-table-column>
        </el-table>

        <div class="billing-section-title" style="margin-top: 8px;">全量云产品消费占比</div>
        <div class="acct-prod-list">
          <div v-for="p in activeBillingAccount.product_list || []" :key="p.name" class="acct-prod-row">
            <div class="apr-top">
              <span class="apr-name">{{ p.name }}</span>
              <span class="mono-num">¥ {{ formatMoney(p.amount) }} <span class="apr-pct">({{ p.share_pct }}%)</span></span>
            </div>
            <el-progress :percentage="Math.min(100, p.share_pct)" :show-text="false" :stroke-width="6" color="#2563eb" />
          </div>
        </div>
      </div>
    </el-drawer>

    <!-- Feature 2: 到期预警推送预览弹窗 -->
    <el-dialog append-to-body v-model="notifyDialogVisible" title="云资产到期预警推送（钉钉 / 飞书 / 企微）" width="660px">
      <el-alert
        type="info"
        :closable="false"
        show-icon
        :title="`共汇总未来 30 天内 ${notifyPreviewData.alert_count || 0} 项临期资源，检测到 ${notifyPreviewData.channels_found || 0} 个已启用通知渠道（系统每天 09:30 也会自动巡检推送）。`"
        style="margin-bottom: 12px;"
      />
      <el-input v-model="notifyPreviewData.preview_markdown" type="textarea" :rows="11" readonly />
      <template #footer>
        <el-button @click="copyNotifyMarkdown">复制续费文案</el-button>
        <el-button @click="router.push('/notify/channels')">配置通知渠道</el-button>
        <el-button type="primary" :loading="notifySending" @click="sendNotifyNow">立即推送通知</el-button>
      </template>
    </el-dialog>
    <!-- 实例状态与自动续费管理弹窗 -->
    <el-dialog append-to-body v-model="controlDialogVisible" title="云实例状态与自动续费管理" width="560px">
      <div v-if="controlTarget" class="renew-dialog-body" v-loading="controlLoading">
        <div class="renew-asset-summary">
          <div class="ras-top" style="justify-content: space-between;">
            <div style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap;">
              <el-tag size="small" :type="categoryTagType(controlTarget.category || controlTarget.type)" effect="light">
                {{ categoryLabel(controlTarget.category || controlTarget.type) }}
              </el-tag>
              <span class="ras-name">{{ controlTarget.name || controlTarget.resource_id }}</span>
              <el-tag size="small" :type="statusTagType(controlState?.status || controlTarget.status)" effect="light">
                {{ controlState?.status || controlTarget.status || '-' }}
              </el-tag>
            </div>
            <el-button size="small" link type="primary" icon="Refresh" @click="fetchControlState">刷新状态</el-button>
          </div>
          <div class="ras-meta">
            <span>实例 ID：<code>{{ controlTarget.resource_id }}</code></span>
            <span>当前到期：<strong>{{ formatDate(controlState?.expired_at || controlTarget.expired_at) }}</strong></span>
          </div>
        </div>

        <!-- 区块 1: 自动续费开关 -->
        <div v-if="controlState?.supports_auto_renew" class="renew-quote-card">
          <div style="display: flex; align-items: center; justify-content: space-between; margin-bottom: 12px;">
            <div>
              <div style="font-size: 14px; font-weight: 600; color: var(--el-text-color-primary);">到期自动续费</div>
              <div style="font-size: 12px; color: var(--el-text-color-secondary); margin-top: 2px;">
                开启后阿里云将在到期前自动从账号余额扣款续费，避免意外停服
              </div>
            </div>
            <el-switch v-model="controlForm.auto_renew_enabled" />
          </div>

          <div v-if="controlForm.auto_renew_enabled" class="renew-period-row" style="margin-bottom: 12px;">
            <span class="renew-label">自动续费周期</span>
            <el-radio-group v-model="controlForm.renew_duration" size="small">
              <el-radio-button :value="1">1 个月</el-radio-button>
              <el-radio-button :value="3">3 个月</el-radio-button>
              <el-radio-button :value="6">6 个月</el-radio-button>
              <el-radio-button :value="12">1 年</el-radio-button>
            </el-radio-group>
          </div>

          <div v-if="controlState?.auto_renew_note" class="rqc-note" style="margin: 0 0 10px 0; border-top: none; padding-top: 0;">
            {{ controlState.auto_renew_note }}
          </div>

          <div style="display: flex; justify-content: flex-end;">
            <el-button type="primary" size="small" :loading="controlSavingAutoRenew" @click="saveAutoRenewConfig">
              保存自动续费设置
            </el-button>
          </div>
        </div>

        <!-- 区块 2: 实例电源与运行状态控制 -->
        <div v-if="controlState?.supports_start_stop || controlState?.supports_reboot" class="renew-quote-card">
          <div style="font-size: 14px; font-weight: 600; color: var(--el-text-color-primary); margin-bottom: 4px;">
            实例运行状态控制
          </div>
          <div style="font-size: 12px; color: var(--el-text-color-secondary); margin-bottom: 12px;">
            关机或重启属于高危操作，执行前将强制核验实例名称，防止误停生产业务
          </div>
          <div style="display: flex; gap: 10px; flex-wrap: wrap;">
            <el-button
              v-if="controlState?.supports_start_stop"
              type="success"
              plain
              size="small"
              icon="VideoPlay"
              :loading="controlPowerLoading === 'start'"
              :disabled="String(controlState?.status || '').toLowerCase() === 'running'"
              @click="triggerPowerAction('start')"
            >
              开机启动
            </el-button>
            <el-button
              v-if="controlState?.supports_reboot"
              type="warning"
              plain
              size="small"
              icon="RefreshRight"
              :loading="controlPowerLoading === 'reboot'"
              @click="triggerPowerAction('reboot')"
            >
              重启实例
            </el-button>
            <el-button
              v-if="controlState?.supports_start_stop"
              type="danger"
              plain
              size="small"
              icon="SwitchButton"
              :loading="controlPowerLoading === 'stop'"
              :disabled="String(controlState?.status || '').toLowerCase() === 'stopped'"
              @click="triggerPowerAction('stop')"
            >
              停止实例
            </el-button>
          </div>
        </div>
      </div>

      <template #footer>
        <div style="display: flex; justify-content: space-between; align-items: center; width: 100%;">
          <el-button
            v-if="canRenewResource(controlTarget)"
            type="warning"
            plain
            @click="switchControlToRenew"
          >
            立即余额续费 →
          </el-button>
          <span v-else></span>
          <el-button @click="controlDialogVisible = false">关闭</el-button>
        </div>
      </template>
    </el-dialog>

    <!-- 阿里云资源在线续费弹窗（官方实时询价 + 余额核验 + 二次名称确认护栏） -->
    <el-dialog append-to-body v-model="renewDialogVisible" title="云资源在线续费（余额扣款）" width="580px" :close-on-click-modal="false">
      <div v-if="renewTarget" class="renew-dialog-body">
        <div class="renew-asset-summary">
          <div class="ras-top">
            <el-tag size="small" :type="categoryTagType(renewTarget.category || renewTarget.type)" effect="light">
              {{ categoryLabel(renewTarget.category || renewTarget.type) }}
            </el-tag>
            <span class="ras-name">{{ renewTarget.name || renewTarget.resource_id }}</span>
            <span class="ras-id">{{ renewTarget.resource_id }}</span>
          </div>
          <div class="ras-meta">
            <span>所属账号：<strong>{{ renewQuote?.account_name || renewTarget.account?.name || renewTarget.account_name || '-' }}</strong></span>
            <span>当前到期：<strong>{{ formatDate(renewTarget.expired_at) }}</strong></span>
          </div>
        </div>

        <div class="renew-period-row">
          <span class="renew-label">选择续费时长</span>
          <el-radio-group v-model="renewPeriodKey" size="small" @change="fetchRenewQuote">
            <template v-if="isDomainRenewTarget">
              <el-radio-button value="1:Year">1 年</el-radio-button>
              <el-radio-button value="2:Year">2 年</el-radio-button>
              <el-radio-button value="3:Year">3 年</el-radio-button>
            </template>
            <template v-else>
              <el-radio-button value="1:Month">1 个月</el-radio-button>
              <el-radio-button value="3:Month">3 个月</el-radio-button>
              <el-radio-button value="6:Month">6 个月</el-radio-button>
              <el-radio-button value="12:Month">1 年</el-radio-button>
            </template>
          </el-radio-group>
        </div>

        <div v-if="renewQuoting" class="renew-quote-card">
          <div class="apple-shimmer" style="height: 14px; width: 35%; margin-bottom: 12px;"></div>
          <div class="apple-shimmer" style="height: 30px; width: 55%; margin-bottom: 10px;"></div>
          <div class="apple-shimmer" style="height: 12px; width: 70%;"></div>
        </div>
        <div v-else-if="renewQuote" class="renew-quote-card">
          <div class="rqc-grid">
            <div class="rqc-item">
              <div class="rqc-label">
                本次应付金额
                <el-tag size="small" :type="renewQuote.price_source === 'official' ? 'success' : 'info'" effect="plain" style="margin-left: 6px;">
                  {{ renewQuote.price_source === 'official' ? '官方实时询价' : '估算参考' }}
                </el-tag>
              </div>
              <div class="rqc-price apple-money">
                <span class="am-cur">¥</span>
                <span class="am-int">{{ splitMoney(renewQuote.trade_price).int }}</span>
                <span class="am-dec">{{ splitMoney(renewQuote.trade_price).dec }}</span>
                <span v-if="renewQuote.original_price > renewQuote.trade_price" class="rqc-orig">
                  ¥{{ formatMoney(renewQuote.original_price) }}
                </span>
              </div>
            </div>
            <div class="rqc-item">
              <div class="rqc-label">续费后预计到期</div>
              <div class="rqc-date">{{ formatDate(renewQuote.new_expired_at) }}</div>
              <div class="rqc-sub">
                账号可用余额：
                <strong>¥ {{ formatMoney(renewQuote.account_balance) }}</strong>
                <el-tag size="small" :type="renewQuote.balance_sufficient ? 'success' : 'danger'" effect="light" style="margin-left: 4px;">
                  {{ renewQuote.balance_sufficient ? '余额充足' : '余额不足' }}
                </el-tag>
              </div>
            </div>
          </div>
          <div v-if="renewQuote.quote_note" class="rqc-note">{{ renewQuote.quote_note }}</div>
        </div>

        <el-alert
          v-if="renewErrorMsg"
          type="error"
          :title="renewErrorMsg"
          show-icon
          :closable="false"
        />

        <div class="renew-confirm-box">
          <div class="rcb-title">
            防误扣确认：本操作将直接从阿里云账号可用余额扣款，请输入实例名称
            <code>{{ renewExpectedConfirmName }}</code>
            以解锁提交
          </div>
          <el-input
            v-model="renewConfirmInput"
            :placeholder="`请输入 ${renewExpectedConfirmName}`"
            clearable
          />
        </div>
      </div>
      <template #footer>
        <div style="display: flex; justify-content: space-between; align-items: center; width: 100%;">
          <a
            :href="renewQuote?.console_renew_url || 'https://renew.console.aliyun.com/#/renew'"
            target="_blank"
            rel="noopener noreferrer"
            class="renew-console-link"
          >
            前往阿里云续费控制台 ↗
          </a>
          <div style="display: flex; gap: 8px;">
            <el-button @click="renewDialogVisible = false">取消</el-button>
            <el-button
              type="primary"
              :loading="renewSubmitting"
              :disabled="renewQuoting || !renewCanSubmit"
              @click="submitCloudRenew"
            >
              确认余额扣款续费
            </el-button>
          </div>
        </div>
      </template>
    </el-dialog>

    <!-- 每日自动巡检与预警推送配置弹窗 -->
    <el-dialog append-to-body v-model="scheduleDialogVisible" title="云资产与账单每日自动巡检推送" width="600px">
      <el-form :model="scheduleForm" label-width="138px" v-loading="scheduleLoading">
        <el-form-item label="开启每日自动巡检">
          <el-switch v-model="scheduleForm.enabled" />
          <span class="muted-cell" style="margin-left: 10px;">
            已启用通知渠道: {{ scheduleEnabledChannels }} 个
          </span>
        </el-form-item>
        <el-form-item label="每日推送时间">
          <el-time-select
            v-model="scheduleForm.daily_time"
            start="00:00"
            step="00:30"
            end="23:30"
            placeholder="选择推送时间"
            style="width: 180px;"
          />
        </el-form-item>
        <el-form-item label="资产临期预警天数">
          <el-input-number v-model="scheduleForm.expiry_warn_days" :min="1" :max="180" />
          <span class="muted-cell" style="margin-left: 8px;">天内到期（含 ECS / RDS / 域名 / SSL）</span>
        </el-form-item>
        <el-form-item label="包含账单余额预警">
          <el-switch v-model="scheduleForm.include_billing" />
        </el-form-item>
        <el-form-item v-if="scheduleForm.include_billing" label="可用月数告警阈值">
          <el-input-number v-model="scheduleForm.runway_warn_months" :min="0.5" :max="24" :step="0.5" />
          <span class="muted-cell" style="margin-left: 8px;">个月（余额 / 月均消费低于此值告警）</span>
        </el-form-item>
        <el-form-item v-if="scheduleForm.include_billing" label="低余额绝对值阈值">
          <el-input-number v-model="scheduleForm.low_balance_amount" :min="0" :max="1000000" :step="500" />
          <span class="muted-cell" style="margin-left: 8px;">元（CNY）</span>
        </el-form-item>
        <el-form-item v-if="scheduleForm.last_run_at" label="最近巡检记录">
          <div style="font-size: 12.5px; color: #475569;">
            {{ String(scheduleForm.last_run_at).slice(0, 19).replace('T', ' ') }} · {{ scheduleForm.last_summary || scheduleForm.last_status }}
          </div>
        </el-form-item>
      </el-form>
      <div v-if="schedulePreviewMd" style="margin-top: 10px;">
        <div class="billing-section-title" style="margin: 4px 0 6px;">巡检报告预览</div>
        <el-input v-model="schedulePreviewMd" type="textarea" :rows="8" readonly />
      </div>
      <template #footer>
        <el-button @click="scheduleDialogVisible = false">关闭</el-button>
        <el-button plain :loading="scheduleRunning" @click="runInspectionScheduleNow(true)">预览报告</el-button>
        <el-button type="warning" plain :loading="scheduleRunning" @click="runInspectionScheduleNow(false)">立即巡检并推送</el-button>
        <el-button type="primary" :loading="scheduleSaving" @click="saveInspectionSchedule">保存计划</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { ref, reactive, computed, onMounted, onUnmounted, watch, nextTick } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import axios from 'axios'
import * as echarts from 'echarts'
import { ElMessage, ElMessageBox } from 'element-plus'
import { ChevronDown as ChevronDownIcon, MoreHorizontal as MoreHorizontalIcon, SlidersHorizontal as SlidersIcon } from 'lucide-vue-next'
import WebTerminalDrawer from '@/components/common/WebTerminalDrawer.vue'
import HostOpsDrawer from '@/components/common/HostOpsDrawer.vue'

const route = useRoute()
const router = useRouter()

const providerMap = {
  tencent: '腾讯云',
  baidu: '百度云',
  aliyun: '阿里云',
  huawei: '华为云',
  aws: 'AWS'
}

const categoryMap = {
  ecs: 'ECS',
  rds: 'RDS',
  oss: 'OSS',
  domain: '域名',
  redis: 'Redis',
  slb: 'SLB',
  ssl: 'SSL 证书',
  vpc: 'VPC',
  other: '其他'
}

const activeTab = ref('accounts')
const activeDialog = ref('accounts')
const dialogVisible = ref(false)
const dialogTitle = computed(() => (activeDialog.value === 'accounts' ? (isEdit.value ? '编辑云账号' : '新增云账号') : (isEdit.value ? '编辑云资源' : '新增云资源')))
const isEdit = ref(false)
const currentId = ref('')
const saving = ref(false)

const accounts = ref([])
const resources = ref([])
const currentPage = ref(1)
const pageSize = ref(20)
const totalResources = ref(0)

const resourceSummary = reactive({
  total: 0,
  by_category: { ecs: 0, rds: 0, oss: 0, domain: 0, redis: 0, slb: 0, ssl: 0, other: 0 },
  expired_count: 0,
  expiring_7_count: 0,
  expiring_30_count: 0,
  alert_count: 0
})

// 深度洞察（域名解析 / 安全组 / SLB）与账单分析状态
const inspectDrawerVisible = ref(false)
const inspectMode = ref('dns') // dns | sg | slb
const inspectTarget = ref(null)
const inspectLoading = ref(false)
const dnsMeta = ref({})
const dnsRecords = ref([])
const dnsKeyword = ref('')
const dnsFormVisible = ref(false)
const dnsSaving = ref(false)
const dnsForm = reactive({ record_id: '', rr: '', type: 'A', value: '', ttl: 600 })
const sgData = ref({ sg_ids: [], rules: [], high_risk_count: 0 })
const slbData = ref({ listeners: [], backends: [] })

const loadingBilling = ref(false)
const billingData = ref({ accounts: [], product_breakdown: {}, product_breakdown_list: [], monthly_trend: [], expiring_items: [], available_cycles: [] })
const billingFilters = reactive({ cycle: '', account_id: '' })
const billingTrendChartRef = ref(null)
const billingProductChartRef = ref(null)
let billingTrendChart = null
let billingProductChart = null
const accountBillingDrawerVisible = ref(false)
const activeBillingAccount = ref(null)

// 实例状态与自动续费管理弹窗状态
const controlDialogVisible = ref(false)
const controlTarget = ref(null)
const controlLoading = ref(false)
const controlState = ref(null)
const controlSavingAutoRenew = ref(false)
const controlPowerLoading = ref('')
const controlForm = reactive({
  auto_renew_enabled: false,
  renew_duration: 1
})

const canControlResource = (row) => {
  if (!row) return false
  const cat = String(row.category || row.type || '').toLowerCase()
  const provider = String(row.provider || row.account?.provider || 'aliyun').toLowerCase()
  return provider === 'aliyun' && ['ecs', 'rds', 'redis', 'slb'].includes(cat)
}

const openControlDialog = async (row) => {
  controlTarget.value = row
  controlState.value = null
  controlForm.auto_renew_enabled = false
  controlForm.renew_duration = 1
  controlDialogVisible.value = true
  await fetchControlState()
}

const fetchControlState = async () => {
  if (!controlTarget.value?.id) return
  controlLoading.value = true
  try {
    const res = await axios.get(`/api/v1/cmdb/cloud/resources/${controlTarget.value.id}/control-state`, {
      headers: headers(),
      timeout: 20000
    })
    if (res.data?.code === 0 && res.data.data) {
      controlState.value = res.data.data
      controlForm.auto_renew_enabled = Boolean(res.data.data.auto_renew_enabled)
      controlForm.renew_duration = Number(res.data.data.renew_duration) || 1
    }
  } catch (e) {
    ElMessage.error(getErrorMessage(e, '获取实例控制状态失败'))
  } finally {
    controlLoading.value = false
  }
}

const saveAutoRenewConfig = async () => {
  if (!controlTarget.value?.id) return
  controlSavingAutoRenew.value = true
  try {
    const res = await axios.post(
      `/api/v1/cmdb/cloud/resources/${controlTarget.value.id}/auto-renew`,
      {
        enabled: controlForm.auto_renew_enabled,
        duration: controlForm.renew_duration,
        period_unit: 'Month'
      },
      { headers: headers(), timeout: 20000 }
    )
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '自动续费配置已更新')
      await fetchControlState()
    } else {
      ElMessage.error(res.data?.message || '修改自动续费失败')
    }
  } catch (e) {
    ElMessage.error(getErrorMessage(e, '修改自动续费失败'))
  } finally {
    controlSavingAutoRenew.value = false
  }
}

const triggerPowerAction = async (action) => {
  if (!controlTarget.value?.id) return
  const targetName = String(controlTarget.value.name || controlTarget.value.resource_id || '').trim()
  const labelMap = { start: '开机启动', stop: '停止实例', reboot: '重启实例' }
  let confirmName = ''
  try {
    if (action === 'stop' || action === 'reboot') {
      const { value } = await ElMessageBox.prompt(
        `高危操作护栏：即将对云实例执行「${labelMap[action]}」，请输入完整实例名称 "${targetName}" 以确认：`,
        `${labelMap[action]}二次确认`,
        {
          type: 'warning',
          confirmButtonText: `确认${labelMap[action]}`,
          cancelButtonText: '取消',
          inputPlaceholder: targetName,
          inputValidator: (v) => (String(v || '').trim() === targetName ? true : `请输入 ${targetName}`)
        }
      )
      confirmName = String(value || '').trim()
    } else {
      await ElMessageBox.confirm(`确认对云实例 ${targetName} 执行「开机启动」吗？`, '开机确认', { type: 'info' })
    }
  } catch {
    return
  }

  controlPowerLoading.value = action
  try {
    const res = await axios.post(
      `/api/v1/cmdb/cloud/resources/${controlTarget.value.id}/power`,
      { action, force: false, confirm_name: confirmName },
      { headers: headers(), timeout: 20000 }
    )
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '指令已下发')
      await Promise.all([fetchControlState(), fetchResources(true)])
    } else {
      ElMessage.error(res.data?.message || '操作失败')
    }
  } catch (e) {
    ElMessage.error(getErrorMessage(e, '实例电源控制失败'))
  } finally {
    controlPowerLoading.value = ''
  }
}

const switchControlToRenew = () => {
  const row = controlTarget.value
  controlDialogVisible.value = false
  if (row) openRenewDialog(row)
}

// 在线续费弹窗状态（官方询价 + 余额核验 + 防误扣二次确认）
const renewDialogVisible = ref(false)
const renewTarget = ref(null)
const renewPeriodKey = ref('1:Month')
const renewQuoting = ref(false)
const renewQuote = ref(null)
const renewConfirmInput = ref('')
const renewSubmitting = ref(false)
const renewErrorMsg = ref('')

const isDomainRenewTarget = computed(() => {
  const cat = String(renewTarget.value?.category || renewTarget.value?.type || '').toLowerCase()
  return cat === 'domain'
})

const renewExpectedConfirmName = computed(() => {
  return String(renewTarget.value?.name || renewTarget.value?.resource_id || '').trim()
})

const renewCanSubmit = computed(() => {
  if (!renewTarget.value || !renewExpectedConfirmName.value) return false
  if (renewQuote.value && renewQuote.value.balance_source === 'official' && !renewQuote.value.balance_sufficient) return false
  return renewConfirmInput.value.trim() === renewExpectedConfirmName.value
})

const canRenewResource = (row) => {
  if (!row) return false
  const cat = String(row.category || row.type || '').toLowerCase()
  if (!['ecs', 'rds', 'redis', 'slb', 'domain'].includes(cat)) return false
  const provider = String(row.provider || row.account?.provider || 'aliyun').toLowerCase()
  if (provider && provider !== 'aliyun') return false
  if (String(row.charge_type || '').toLowerCase() === 'postpaid' && !row.expired_at) return false
  return Boolean(row.expired_at || String(row.charge_type || '').toLowerCase() === 'prepaid' || cat === 'domain')
}

const openRenewDialog = async (row) => {
  renewTarget.value = row
  const cat = String(row.category || row.type || '').toLowerCase()
  renewPeriodKey.value = cat === 'domain' ? '1:Year' : '1:Month'
  renewConfirmInput.value = ''
  renewErrorMsg.value = ''
  renewQuote.value = null
  renewDialogVisible.value = true
  await fetchRenewQuote()
}

const fetchRenewQuote = async () => {
  if (!renewTarget.value?.id) return
  const [pStr, unit] = String(renewPeriodKey.value || '1:Month').split(':')
  const period = Number(pStr) || 1
  renewQuoting.value = true
  renewErrorMsg.value = ''
  try {
    const res = await axios.post(
      `/api/v1/cmdb/cloud/resources/${renewTarget.value.id}/renew-quote`,
      { period, period_unit: unit || 'Month' },
      { headers: headers(), timeout: 20000 }
    )
    if (res.data?.code === 0 && res.data.data) {
      renewQuote.value = res.data.data
    } else {
      renewErrorMsg.value = res.data?.message || '获取官方续费报价失败'
    }
  } catch (e) {
    renewErrorMsg.value = getErrorMessage(e, '获取官方续费报价失败')
  } finally {
    renewQuoting.value = false
  }
}

const submitCloudRenew = async () => {
  if (!renewTarget.value?.id || !renewCanSubmit.value) return
  const [pStr, unit] = String(renewPeriodKey.value || '1:Month').split(':')
  const period = Number(pStr) || 1
  renewSubmitting.value = true
  renewErrorMsg.value = ''
  try {
    const res = await axios.post(
      `/api/v1/cmdb/cloud/resources/${renewTarget.value.id}/renew`,
      {
        period,
        period_unit: unit || 'Month',
        confirm_name: renewConfirmInput.value.trim(),
        quoted_amount: renewQuote.value?.trade_price || 0
      },
      { headers: headers(), timeout: 30000 }
    )
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '续费成功')
      renewDialogVisible.value = false
      await Promise.all([fetchResources(true), activeTab.value === 'billing' ? fetchBillingAnalysis(true) : Promise.resolve()])
    } else {
      renewErrorMsg.value = res.data?.message || '续费失败'
    }
  } catch (e) {
    renewErrorMsg.value = getErrorMessage(e, '续费失败')
  } finally {
    renewSubmitting.value = false
  }
}
const dnsSnapshots = ref([])
const scheduleDialogVisible = ref(false)
const scheduleLoading = ref(false)
const scheduleSaving = ref(false)
const scheduleRunning = ref(false)
const scheduleEnabledChannels = ref(0)
const schedulePreviewMd = ref('')
const scheduleForm = reactive({
  enabled: true,
  daily_time: '09:00',
  expiry_warn_days: 30,
  runway_warn_months: 2,
  low_balance_amount: 5000,
  include_billing: true,
  last_run_at: '',
  last_status: '',
  last_summary: ''
})

const openInspectionSchedule = async () => {
  scheduleDialogVisible.value = true
  schedulePreviewMd.value = ''
  scheduleLoading.value = true
  try {
    const res = await axios.get('/api/v1/cmdb/cloud/inspection-schedule', { headers: headers() })
    const data = res.data?.data || {}
    scheduleEnabledChannels.value = data.enabled_channels || 0
    if (data.schedule) {
      Object.assign(scheduleForm, data.schedule)
    }
  } catch (e) {
    ElMessage.error(getErrorMessage(e, '加载巡检计划失败'))
  } finally {
    scheduleLoading.value = false
  }
}

const saveInspectionSchedule = async () => {
  scheduleSaving.value = true
  try {
    await axios.put('/api/v1/cmdb/cloud/inspection-schedule', {
      enabled: scheduleForm.enabled,
      daily_time: scheduleForm.daily_time,
      expiry_warn_days: scheduleForm.expiry_warn_days,
      runway_warn_months: scheduleForm.runway_warn_months,
      low_balance_amount: scheduleForm.low_balance_amount,
      include_billing: scheduleForm.include_billing
    }, { headers: headers() })
    ElMessage.success('每日巡检计划已保存')
  } catch (e) {
    ElMessage.error(getErrorMessage(e, '保存巡检计划失败'))
  } finally {
    scheduleSaving.value = false
  }
}

const runInspectionScheduleNow = async (dryRun = true) => {
  scheduleRunning.value = true
  try {
    const res = await axios.post('/api/v1/cmdb/cloud/inspection-schedule/run', { dry_run: dryRun }, { headers: headers() })
    const data = res.data?.data || {}
    schedulePreviewMd.value = data.preview_markdown || ''
    if (data.schedule) Object.assign(scheduleForm, data.schedule)
    ElMessage.success(res.data?.message || (dryRun ? '已生成巡检报告预览' : '巡检已执行'))
  } catch (e) {
    ElMessage.error(getErrorMessage(e, '执行巡检失败'))
  } finally {
    scheduleRunning.value = false
  }
}

const loadDnsSnapshots = async () => {
  if (!inspectTarget.value) return
  try {
    const res = await axios.get('/api/v1/cmdb/cloud/dns/snapshots', {
      headers: headers(),
      params: { domain: inspectTarget.value.name }
    })
    dnsSnapshots.value = res.data?.data || []
  } catch {
    dnsSnapshots.value = []
  }
}

const rollbackDnsSnapshot = async (snap) => {
  try {
    await ElMessageBox.confirm(
      `确认将解析记录 ${snap.rr}.${snap.domain_name} (${snap.type}) 回滚至 ${snap.value} ？`,
      'DNS 快照回滚确认',
      { type: 'warning' }
    )
    const res = await axios.post(`/api/v1/cmdb/cloud/dns/snapshots/${snap.id}/rollback`, {}, { headers: headers() })
    ElMessage.success(res.data?.message || '回滚成功')
    await loadInspectData()
    await loadDnsSnapshots()
  } catch (e) {
    if (e !== 'cancel' && e !== 'close') ElMessage.error(getErrorMessage(e, '回滚失败'))
  }
}

const inspectDrawerTitle = computed(() => {
  const name = inspectTarget.value?.name || ''
  if (inspectMode.value === 'dns') return `域名解析记录 · ${name}`
  if (inspectMode.value === 'sg') return `ECS 安全组规则审计 · ${name}`
  return `SLB 监听与后端 ECS · ${name}`
})

const filteredDnsRecords = computed(() => {
  const kw = dnsKeyword.value.trim().toLowerCase()
  if (!kw) return dnsRecords.value
  return dnsRecords.value.filter((r) =>
    `${r.rr} ${r.full_domain} ${r.type} ${r.value} ${r.matched_asset?.name || ''} ${r.matched_asset?.project || ''}`.toLowerCase().includes(kw)
  )
})

const resourceFilters = reactive({
  company: '',
  account_id: '',
  project: '',
  category: 'all',
  expire_status: '',
  auto_renew: '',
  sort: '',
  keyword: ''
})

const companyOptions = computed(() => {
  const set = new Set()
  for (const a of accounts.value || []) {
    if (a.company && a.company.trim()) set.add(a.company.trim())
  }
  return Array.from(set)
})

const batchAutoRenewVisible = ref(false)
const batchAutoRenewSaving = ref(false)
const batchAutoRenewForm = reactive({ enabled: true, duration: 1 })

const copyQuickText = async (val, label = '内容') => {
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
    ElMessage.warning('复制失败，请手动复制')
  }
}

const openBatchAutoRenewDialog = () => {
  batchAutoRenewForm.enabled = true
  batchAutoRenewForm.duration = 1
  batchAutoRenewVisible.value = true
}

const submitBatchAutoRenew = async () => {
  const ids = selectedResources.value.map(r => r.id)
  if (!ids.length) return
  batchAutoRenewSaving.value = true
  try {
    const res = await axios.post('/api/v1/cmdb/cloud/resources/batch-auto-renew', {
      resource_ids: ids,
      enabled: batchAutoRenewForm.enabled,
      duration: batchAutoRenewForm.duration
    }, { headers: headers(), timeout: 60000 })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '批量设置完成')
      batchAutoRenewVisible.value = false
      await fetchResources(true)
    } else {
      ElMessage.error(res.data?.message || '批量设置失败')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '批量设置自动续费失败'))
  } finally {
    batchAutoRenewSaving.value = false
  }
}

// Feature 1, 2, 3, 4 增强状态
const projectList = ref([])
const loadingProjects = ref(false)
const extractingProjects = ref(false)

const detailDrawerVisible = ref(false)
const detailResource = ref(null)
const drawerProject = ref('')
const drawerRemark = ref('')
const savingDrawerMeta = ref(false)
const rebooting = ref(false)

const adoptDialogVisible = ref(false)
const adoptTargets = ref([])
const adopting = ref(false)
const adoptPrecheckLoading = ref(false)
const adoptPrecheck = ref({
  total: 0,
  cloud_assistant_online: 0,
  cloud_assistant_offline: 0,
  egress_ip: '',
  managed_credential: { exists: false, id: '', name: '' },
  items: []
})
const adoptResultRows = ref([])
const adoptResultSummary = ref({ message: '', ssh_ready_count: 0 })
const hostCredentials = ref([])
const hostGroups = ref([])
const adoptedHostByIP = ref({})
const terminalDrawerVisible = ref(false)
const activeTerminalHost = ref(null)

const adoptForm = reactive({
  ip_prefer: 'public',
  ssh_port: 22,
  credential_id: '',
  group_id: '',
  sync_jump: true,
  auto_setup_ssh: true,
  ssh_user: 'root',
  auth_method: 'auto',
  auto_detect_port: true,
  allow_security_group: false,
  egress_ip: '',
  bootstrap_password: ''
})

const notifyDialogVisible = ref(false)
const notifyLoading = ref(false)
const notifySending = ref(false)
const notifyPreviewData = ref({ preview_markdown: '', alert_count: 0, channels_found: 0 })

const selectedECSResources = computed(() =>
  selectedResources.value.filter((r) => String(r.category || r.type || '').toLowerCase() === 'ecs')
)

const loadingAccounts = ref(false)
const loadingResources = ref(false)
const selectedAccounts = ref([])
const selectedResources = ref([])

const importVisible = ref(false)
const importLoading = ref(false)
const importText = ref('')
const importFileInput = ref(null)
const parsedAccountPreview = ref([])
const importOptions = reactive({
  defaultProvider: 'auto',
  defaultRegion: '',
  duplicateMode: 'skip',
  autoSync: false
})

const testVisible = ref(false)
const testLoading = ref(false)
const testRow = ref(null)
const testError = ref('')
const testSuccess = ref('')

const syncResultVisible = ref(false)
const syncResultData = ref(null)
const batchSyncing = ref(false)
const detectingCompanies = ref(false)
const detectingSingleCompany = ref(false)
const autoRefreshEnabled = ref(true)
const lastRefreshedAt = ref('')
let hotRefreshTimer = null

const editingRemarkId = ref('')
const editingRemarkValue = ref('')
const savingRemark = ref(false)

const activeSelectedCount = computed(() => (
  activeTab.value === 'accounts' ? selectedAccounts.value.length : selectedResources.value.length
))

const endpointColumnLabel = computed(() => {
  switch (resourceFilters.category) {
    case 'ecs': return '公网 / 内网 IP'
    case 'rds':
    case 'redis': return '连接地址 (Endpoint)'
    case 'oss': return '访问域名 (Endpoint)'
    case 'domain': return '域名'
    default: return 'IP / 访问端点'
  }
})

const specColumnLabel = computed(() => {
  switch (resourceFilters.category) {
    case 'ecs': return '规格 / 操作系统'
    case 'rds':
    case 'redis': return '规格 / 数据库引擎'
    case 'oss': return '存储类型 / 容量包'
    case 'domain': return '域名类型 / DNS 解析'
    default: return '规格 / 引擎'
  }
})

const accountForm = reactive({
  name: '',
  company: '',
  provider: 'aliyun',
  auth_type: 'ak_sk',
  access_key: '',
  secret_key: '',
  role_arn: '',
  region: '',
  status: 1,
  description: ''
})

const resourceForm = reactive({
  account_id: '',
  resource_id: '',
  name: '',
  type: 'ecs',
  region: '',
  zone: '',
  ip: '',
  public_ip: '',
  private_ip: '',
  endpoint: '',
  status: '',
  spec: '',
  os_or_engine: '',
  charge_type: 'PrePaid',
  expired_at: null,
  tags: '',
  remark: ''
})

const headers = () => ({ Authorization: `Bearer ${localStorage.getItem('token')}` })

const getErrorMessage = (error, fallback) => {
  if (error?.response?.data?.message) return error.response.data.message
  if (error?.message) return error.message
  return fallback
}

const providerTagType = (p) => {
  const m = { aliyun: 'warning', tencent: 'primary', huawei: 'danger', aws: 'info', baidu: 'success' }
  return m[p] || 'info'
}

const categoryLabel = (cat) => categoryMap[String(cat || '').toLowerCase()] || String(cat || '其他').toUpperCase()

const parseRDSStorage = (row) => {
  if (!row || (row.category || row.type) !== 'rds' || !row.extra) return null
  try {
    const obj = typeof row.extra === 'string' ? JSON.parse(row.extra) : row.extra
    const total = Number(obj?.storage_total_gb || 0)
    if (!total || total <= 0) return null
    const used = Number(obj?.storage_used_gb || 0)
    const free = obj?.storage_free_gb !== undefined ? Number(obj.storage_free_gb) : Math.max(0, total - used)
    const pct = obj?.storage_use_pct !== undefined ? Number(obj.storage_use_pct) : Math.min(100, Math.round((used / total) * 1000) / 10)
    return {
      total,
      used,
      free,
      pct,
      data: Number(obj?.data_size_gb || 0),
      log: Number(obj?.log_size_gb || 0),
      backup: Number(obj?.backup_size_gb || 0),
      type: obj?.storage_type || ''
    }
  } catch {
    return null
  }
}

const formatStorageGB = (gb) => {
  const n = Number(gb || 0)
  if (n >= 1024) return `${(n / 1024).toFixed(2)}T`
  if (n >= 100) return `${Math.round(n)}G`
  if (n >= 10) return `${Number(n.toFixed(1))}G`
  return `${Number(n.toFixed(2))}G`
}

const rdsStorageLevel = (pct) => {
  const v = Number(pct || 0)
  if (v >= 85) return 'is-danger'
  if (v >= 70) return 'is-warn'
  return 'is-ok'
}

const categoryTagType = (cat) => {
  switch (String(cat || '').toLowerCase()) {
    case 'ecs': return 'primary'
    case 'rds': return 'success'
    case 'oss': return 'warning'
    case 'domain': return 'info'
    case 'redis': return 'danger'
    default: return ''
  }
}

const statusTagType = (status) => {
  const s = String(status || '').toLowerCase()
  if (s.includes('running') || s.includes('active') || s === '正常' || s === 'ok') return 'success'
  if (s.includes('stop') || s.includes('过期') || s.includes('续费') || s.includes('赎回') || s.includes('error')) return 'danger'
  return 'info'
}

const chargeLabel = (ct) => {
  switch (ct) {
    case 'PrePaid': return '包年包月'
    case 'PostPaid': return '按量付费'
    case 'Domain': return '域名注册'
    case 'Spot': return '抢占式'
    default: return ct || '-'
  }
}

const chargeTagType = (ct) => {
  if (ct === 'PrePaid' || ct === 'Domain') return 'primary'
  if (ct === 'PostPaid') return 'info'
  return ''
}

const expireTagType = (st) => {
  switch (st) {
    case 'expired':
    case 'expiring_7': return 'danger'
    case 'expiring_30': return 'warning'
    case 'normal': return 'success'
    default: return 'info'
  }
}

const formatExpireBadge = (row) => {
  if (row.expire_days === undefined || row.expire_days === null) return '-'
  if (row.expire_status === 'expired' || row.expire_days < 0) {
    return `已过期 ${Math.abs(row.expire_days)} 天`
  }
  if (row.expire_days === 0) return '今日到期'
  return `剩余 ${row.expire_days} 天`
}

const formatDate = (val) => {
  if (!val) return ''
  const d = new Date(val)
  if (Number.isNaN(d.getTime())) return String(val).slice(0, 10)
  const pad = (n) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

const formatDateTime = (val) => {
  if (!val) return ''
  const d = new Date(val)
  if (Number.isNaN(d.getTime())) return String(val)
  const pad = (n) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

const selectCategoryCard = (cat) => {
  resourceFilters.category = cat
  if (cat === 'all') {
    resourceFilters.expire_status = ''
  }
}

const selectExpireAlertCard = () => {
  resourceFilters.category = 'all'
  resourceFilters.auto_renew = ''
  resourceFilters.expire_status = resourceFilters.expire_status === 'alert' ? '' : 'alert'
  if (resourceFilters.expire_status === 'alert') {
    resourceFilters.sort = 'expired_asc'
  }
}

const selectManualAlertCard = () => {
  const isActive = resourceFilters.expire_status === 'alert' && resourceFilters.auto_renew === 'manual'
  resourceFilters.category = 'all'
  if (isActive) {
    resourceFilters.expire_status = ''
    resourceFilters.auto_renew = ''
  } else {
    resourceFilters.expire_status = 'alert'
    resourceFilters.auto_renew = 'manual'
    resourceFilters.sort = 'expired_asc'
  }
}

const hasActiveResourceFilters = computed(() => (
  Boolean(resourceFilters.company || resourceFilters.account_id || resourceFilters.project || resourceFilters.expire_status || resourceFilters.auto_renew || resourceFilters.keyword || resourceFilters.sort || resourceFilters.category !== 'all')
))

const resetResourceFilters = () => {
  resourceFilters.company = ''
  resourceFilters.account_id = ''
  resourceFilters.project = ''
  resourceFilters.category = 'all'
  resourceFilters.expire_status = ''
  resourceFilters.auto_renew = ''
  resourceFilters.sort = ''
  resourceFilters.keyword = ''
}

const markRefreshedNow = () => {
  const d = new Date()
  const pad = (n) => String(n).padStart(2, '0')
  lastRefreshedAt.value = `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}

const fetchAccounts = async (silent = false) => {
  if (!silent) loadingAccounts.value = true
  try {
    const res = await axios.get('/api/v1/cmdb/cloud/accounts', { headers: headers() })
    if (res.data.code === 0) {
      const syncingMap = new Map(accounts.value.map(a => [a.id, a.syncing]))
      accounts.value = (res.data.data || []).map(a => ({ ...a, syncing: syncingMap.get(a.id) || false }))
      markRefreshedNow()
    }
  } catch (error) {
    if (!silent) ElMessage.error(getErrorMessage(error, '加载云账号失败'))
  } finally {
    if (!silent) loadingAccounts.value = false
  }
}

const fetchResources = async (silent = false) => {
  if (!silent) loadingResources.value = true
  try {
    const res = await axios.get('/api/v1/cmdb/cloud/resources', {
      headers: headers(),
      params: {
        company: resourceFilters.company,
        account_id: resourceFilters.account_id,
        project: resourceFilters.project,
        category: resourceFilters.category === 'all' ? '' : resourceFilters.category,
        expire_status: resourceFilters.expire_status,
        auto_renew: resourceFilters.auto_renew,
        sort: resourceFilters.sort,
        keyword: resourceFilters.keyword,
        page: currentPage.value,
        page_size: pageSize.value
      }
    })
    if (res.data.code === 0) {
      const resData = res.data.data
      if (resData && typeof resData === 'object' && Array.isArray(resData.list)) {
        resources.value = resData.list
        totalResources.value = resData.total || 0
        if (resData.summary) {
          resourceSummary.total = resData.summary.total || 0
          resourceSummary.by_category = Object.assign(
            { ecs: 0, rds: 0, oss: 0, domain: 0, redis: 0, slb: 0, other: 0 },
            resData.summary.by_category || {}
          )
          resourceSummary.expired_count = resData.summary.expired_count || 0
          resourceSummary.expiring_7_count = resData.summary.expiring_7_count || 0
          resourceSummary.expiring_30_count = resData.summary.expiring_30_count || 0
          resourceSummary.alert_count = resData.summary.alert_count || 0
          resourceSummary.manual_alert_count = resData.summary.manual_alert_count || 0
        }
      } else {
        resources.value = Array.isArray(resData) ? resData : []
        totalResources.value = resources.value.length
      }
      markRefreshedNow()
    }
  } catch (error) {
    if (!silent) ElMessage.error(getErrorMessage(error, '加载云资源失败'))
  } finally {
    if (!silent) loadingResources.value = false
  }
}

watch(
  [
    () => resourceFilters.account_id,
    () => resourceFilters.project,
    () => resourceFilters.category,
    () => resourceFilters.expire_status,
    () => resourceFilters.sort,
    () => resourceFilters.keyword
  ],
  () => {
    currentPage.value = 1
    fetchResources()
  }
)

const startInlineRemark = (row) => {
  editingRemarkId.value = row.id
  editingRemarkValue.value = row.remark || ''
}

const cancelInlineRemark = () => {
  editingRemarkId.value = ''
  editingRemarkValue.value = ''
}

const saveInlineRemark = async (row) => {
  savingRemark.value = true
  try {
    const res = await axios.patch(
      `/api/v1/cmdb/cloud/resources/${row.id}/remark`,
      { remark: editingRemarkValue.value },
      { headers: headers() }
    )
    if (res.data?.code === 0) {
      row.remark = res.data.data?.remark ?? editingRemarkValue.value.trim()
      ElMessage.success('备注已保存')
      cancelInlineRemark()
    } else {
      ElMessage.error(res.data?.message || '保存备注失败')
    }
  } catch (error) {
    ElMessage.error(getErrorMessage(error, '保存备注失败'))
  } finally {
    savingRemark.value = false
  }
}

const handleSyncAccount = async (row) => {
  row.syncing = true
  try {
    const res = await axios.post(`/api/v1/cmdb/cloud/accounts/${row.id}/sync`, {}, { headers: headers(), timeout: 90000 })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '云资产自动发现与同步完成！')
      syncResultData.value = res.data.data || null
      syncResultVisible.value = true
      await Promise.all([fetchAccounts(true), fetchResources(true)])
    } else {
      ElMessage.error(res.data?.message || '同步失败')
    }
  } catch (err) {
    ElMessage.error(err?.response?.data?.message || '云资产检测与同步异常')
  } finally {
    row.syncing = false
  }
}

const handleBatchSync = async () => {
  const targetIds = (activeTab.value === 'accounts' && selectedAccounts.value.length > 0)
    ? selectedAccounts.value.map(a => a.id)
    : []
  batchSyncing.value = true
  try {
    const res = await axios.post(
      '/api/v1/cmdb/cloud/accounts/batch-sync',
      { account_ids: targetIds, scan_all_regions: true },
      { headers: headers(), timeout: 180000 }
    )
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '批量同步完成！')
      syncResultData.value = res.data.data || null
      syncResultVisible.value = true
      await Promise.all([fetchAccounts(true), fetchResources(true)])
    } else {
      ElMessage.error(res.data?.message || '批量同步失败')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '批量同步云资产异常'))
  } finally {
    batchSyncing.value = false
  }
}

const handleBatchDetectCompanies = async () => {
  const targetIds = selectedAccounts.value.length > 0
    ? selectedAccounts.value.map(a => a.id)
    : []
  detectingCompanies.value = true
  try {
    const res = await axios.post(
      '/api/v1/cmdb/cloud/accounts/detect-companies',
      { account_ids: targetIds, overwrite: targetIds.length > 0 },
      { headers: headers(), timeout: 60000 }
    )
    if (res.data?.code === 0) {
      const data = res.data.data || {}
      if (data.updated > 0) {
        ElMessage.success(res.data.message || `已自动识别 ${data.updated} 个账号的公司主体`)
      } else {
        ElMessage.info(res.data.message || '未发现需要更新的公司主体')
      }
      await fetchAccounts(true)
    } else {
      ElMessage.error(res.data?.message || '自动识别公司主体失败')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '自动识别公司主体失败'))
  } finally {
    detectingCompanies.value = false
  }
}

const handleDetectSingleCompany = async () => {
  if (!currentId.value) return
  detectingSingleCompany.value = true
  try {
    const res = await axios.post(
      `/api/v1/cmdb/cloud/accounts/${currentId.value}/detect-company`,
      {},
      { headers: headers(), timeout: 30000 }
    )
    if (res.data?.code === 0) {
      const data = res.data.data || {}
      if (data.detected && data.company) {
        accountForm.company = data.company
        ElMessage.success(res.data.message || `已自动获取：${data.company}`)
        await fetchAccounts(true)
      } else {
        ElMessage.warning(data.reason || res.data.message || '未自动识别到公司主体，请手工填写')
      }
    } else {
      ElMessage.error(res.data?.message || '自动获取公司主体失败')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '自动获取公司主体失败'))
  } finally {
    detectingSingleCompany.value = false
  }
}

const goToSyncedResources = () => {
  syncResultVisible.value = false
  if (syncResultData.value?.is_batch) {
    resourceFilters.account_id = ''
  } else if (syncResultData.value?.account_id) {
    resourceFilters.account_id = syncResultData.value.account_id
  }
  resourceFilters.category = 'all'
  resourceFilters.expire_status = ''
  activeTab.value = 'resources'
  fetchResources()
}

const refreshingStatus = ref(false)
const refreshActive = async () => {
  if (activeTab.value === 'accounts') {
    await fetchAccounts()
    return
  }
  if (activeTab.value === 'billing') {
    await fetchBillingAnalysis(true)
    return
  }
  refreshingStatus.value = true
  try {
    const res = await axios.post(
      '/api/v1/cmdb/cloud/resources/refresh-status',
      {
        account_id: resourceFilters.account_id || '',
        category: resourceFilters.category === 'all' ? '' : (resourceFilters.category || '')
      },
      { headers: headers(), timeout: 30000 }
    )
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '云资源状态已刷新')
    }
    await fetchResources(true)
    if (activeTab.value === 'projects') {
      await fetchProjects()
    }
  } catch (e) {
    ElMessage.error(getErrorMessage(e, '刷新云资源状态失败'))
    await fetchResources(true)
  } finally {
    refreshingStatus.value = false
  }
}

const openCreate = (tab) => {
  isEdit.value = false
  currentId.value = ''
  activeDialog.value = tab
  if (tab === 'accounts') {
    Object.assign(accountForm, {
      name: '',
      company: '',
      provider: 'aliyun',
      auth_type: 'ak_sk',
      access_key: '',
      secret_key: '',
      role_arn: '',
      region: '',
      status: 1,
      description: ''
    })
  } else {
    Object.assign(resourceForm, {
      account_id: resourceFilters.account_id || '',
      resource_id: '',
      name: '',
      type: resourceFilters.category !== 'all' ? resourceFilters.category : 'ecs',
      region: '',
      zone: '',
      ip: '',
      public_ip: '',
      private_ip: '',
      endpoint: '',
      status: 'Running',
      spec: '',
      os_or_engine: '',
      charge_type: 'PrePaid',
      expired_at: null,
      tags: '',
      remark: ''
    })
  }
  dialogVisible.value = true
}

const openEdit = async (tab, row) => {
  isEdit.value = true
  currentId.value = row.id
  activeDialog.value = tab
  if (tab === 'accounts') {
    try {
      const res = await axios.get(`/api/v1/cmdb/cloud/accounts/${row.id}`, { headers: headers() })
      if (res.data.code === 0) {
        Object.assign(accountForm, { auth_type: 'ak_sk', company: '' }, res.data.data || {})
        dialogVisible.value = true
      }
    } catch (error) {
      ElMessage.error(getErrorMessage(error, '获取云账号详情失败'))
    }
  } else {
    Object.assign(resourceForm, {
      account_id: row.account_id || '',
      resource_id: row.resource_id || '',
      name: row.name || '',
      type: row.type || row.category || 'ecs',
      region: row.region || '',
      zone: row.zone || '',
      ip: row.ip || '',
      public_ip: row.public_ip || '',
      private_ip: row.private_ip || '',
      endpoint: row.endpoint || '',
      status: row.status || '',
      spec: row.spec || '',
      os_or_engine: row.os_or_engine || '',
      charge_type: row.charge_type || '',
      expired_at: row.expired_at || null,
      tags: row.tags || '',
      remark: row.remark || ''
    })
    dialogVisible.value = true
  }
}

const saveDialog = async () => {
  if (activeDialog.value === 'accounts') {
    if (!accountForm.name || !accountForm.name.trim()) {
      ElMessage.warning('请输入账号名称')
      return
    }
    if (!accountForm.provider) {
      ElMessage.warning('请选择云厂商')
      return
    }
  } else {
    if (!resourceForm.account_id) {
      ElMessage.warning('请选择所属账号')
      return
    }
    if (!resourceForm.resource_id || !resourceForm.resource_id.trim()) {
      ElMessage.warning('请输入资源ID')
      return
    }
    if (!resourceForm.name || !resourceForm.name.trim()) {
      ElMessage.warning('请输入资源名称')
      return
    }
  }

  saving.value = true
  try {
    if (activeDialog.value === 'accounts') {
      const url = isEdit.value ? `/api/v1/cmdb/cloud/accounts/${currentId.value}` : '/api/v1/cmdb/cloud/accounts'
      const method = isEdit.value ? 'put' : 'post'
      const res = await axios({ url, method, data: accountForm, headers: headers() })
      if (res.data.code === 0) {
        ElMessage.success(isEdit.value ? '更新成功' : '创建成功')
        dialogVisible.value = false
        await fetchAccounts()
      }
    } else {
      const payload = { ...resourceForm }
      if (!payload.ip) {
        payload.ip = payload.public_ip || payload.private_ip || payload.endpoint || ''
      }
      if (!payload.expired_at) {
        payload.expired_at = null
      }
      const url = isEdit.value ? `/api/v1/cmdb/cloud/resources/${currentId.value}` : '/api/v1/cmdb/cloud/resources'
      const method = isEdit.value ? 'put' : 'post'
      const res = await axios({ url, method, data: payload, headers: headers() })
      if (res.data.code === 0) {
        ElMessage.success(isEdit.value ? '更新成功' : '创建成功')
        dialogVisible.value = false
        await fetchResources()
      }
    }
  } catch (error) {
    ElMessage.error(getErrorMessage(error, '保存失败'))
  } finally {
    saving.value = false
  }
}

const handleDelete = async (tab, row) => {
  const title = tab === 'accounts' ? `确定删除云账号“${row.name}”吗？` : `确定删除云资源“${row.name}”吗？`
  try {
    await ElMessageBox.confirm(title, '提示', { type: 'warning' })
    const url = tab === 'accounts' ? `/api/v1/cmdb/cloud/accounts/${row.id}` : `/api/v1/cmdb/cloud/resources/${row.id}`
    await axios.delete(url, { headers: headers() })
    ElMessage.success('删除成功')
    await refreshActive()
  } catch (error) {
    if (error !== 'cancel' && error !== 'close') {
      ElMessage.error(getErrorMessage(error, '删除失败'))
    }
  }
}

const handleBatchDelete = async () => {
  const rows = activeTab.value === 'accounts' ? selectedAccounts.value : selectedResources.value
  if (rows.length === 0) return
  const title = activeTab.value === 'accounts'
    ? `确定删除选中的 ${rows.length} 个云账号吗？`
    : `确定删除选中的 ${rows.length} 个云资源吗？`
  try {
    await ElMessageBox.confirm(title, '提示', { type: 'warning' })
    for (const row of rows) {
      const url = activeTab.value === 'accounts'
        ? `/api/v1/cmdb/cloud/accounts/${row.id}`
        : `/api/v1/cmdb/cloud/resources/${row.id}`
      await axios.delete(url, { headers: headers() })
    }
    ElMessage.success('批量删除成功')
    if (activeTab.value === 'accounts') selectedAccounts.value = []
    else selectedResources.value = []
    await refreshActive()
  } catch (error) {
    if (error !== 'cancel' && error !== 'close') {
      ElMessage.error(getErrorMessage(error, '批量删除失败'))
    }
  }
}

const openImport = () => {
  importText.value = ''
  parsedAccountPreview.value = []
  importVisible.value = true
}

const triggerImportFile = () => {
  if (importFileInput.value) {
    importFileInput.value.value = ''
    importFileInput.value.click()
  }
}

const handleImportFileChange = (event) => {
  const file = event.target?.files?.[0]
  if (!file) return
  const reader = new FileReader()
  reader.onload = (e) => {
    importText.value = String(e.target?.result || '')
  }
  reader.readAsText(file, 'utf-8')
}

const downloadImportTemplate = () => {
  const content = activeTab.value === 'accounts'
    ? 'name,provider,access_key,secret_key,region,status,description\ndemo-prod@example.onaliyun.com,aliyun,LTAI5tExampleAccessKey01,ExampleSecretKeyValue000000001,,1,生产环境阿里云\ntencent-prod,tencent,AKIDExampleSecretId0000001,ExampleTencentSecretKey000001,ap-guangzhou,1,生产环境腾讯云\n'
    : 'account_id,resource_id,name,type,region,zone,ip,status,spec,charge_type,expired_at,remark,tags\n,i-example001,prod-web-01,ecs,cn-hangzhou,cn-hangzhou-a,10.0.0.10,Running,ecs.c7.xlarge (4核8G),PrePaid,2027-12-31T00:00:00+08:00,核心业务网关,env=prod\n'
  const blob = new Blob(['\uFEFF' + content], { type: 'text/csv;charset=utf-8;' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = activeTab.value === 'accounts' ? 'cloud_accounts_template.csv' : 'cloud_resources_template.csv'
  a.click()
  URL.revokeObjectURL(url)
}

const fillImportExample = () => {
  importText.value = [
    '登录名称 ops-demo@example.onaliyun.com 登录密码 AccessKey ID LTAI5tDemoAccessKey000001 AccessKey Secret DemoSecretKeyValue000000000001 SecurityPhoneDevice SecurityEmailDevice',
    'ops-tencent,tencent,AKIDDemoSecretId0000000001,DemoTencentSecretKey0000000001,ap-shanghai,1,示例腾讯云账号'
  ].join('\n')
}

const maskKey = (k) => {
  const s = String(k || '').trim()
  if (!s) return '-'
  if (s.length <= 10) return s
  return `${s.slice(0, 6)}****${s.slice(-4)}`
}

const inferCloudProvider = (name, accessKey, explicitProvider) => {
  const p = String(explicitProvider || '').trim().toLowerCase()
  const providerAlias = {
    aliyun: 'aliyun', ali: 'aliyun', alibaba: 'aliyun', '阿里云': 'aliyun',
    tencent: 'tencent', qcloud: 'tencent', '腾讯云': 'tencent',
    huawei: 'huawei', huaweicloud: 'huawei', '华为云': 'huawei',
    aws: 'aws', amazon: 'aws',
    baidu: 'baidu', bce: 'baidu', '百度云': 'baidu'
  }
  if (providerAlias[p]) return providerAlias[p]

  const ak = String(accessKey || '').trim()
  const nm = String(name || '').trim().toLowerCase()
  if (nm.includes('.onaliyun.com') || nm.includes('aliyun') || /^LTAI/i.test(ak)) return 'aliyun'
  if (/^AKID/i.test(ak) || nm.includes('tencent') || nm.includes('qcloud')) return 'tencent'
  if (/^(AKIA|ASIA)/i.test(ak) || nm.includes('aws')) return 'aws'
  if (nm.includes('huawei')) return 'huawei'
  if (nm.includes('baidu')) return 'baidu'

  return importOptions.defaultProvider !== 'auto' ? importOptions.defaultProvider : 'aliyun'
}

const splitCSVLine = (line, delim) => {
  const result = []
  let cur = ''
  let inQuotes = false
  for (let i = 0; i < line.length; i++) {
    const ch = line[i]
    if (ch === '"') {
      if (inQuotes && line[i + 1] === '"') {
        cur += '"'
        i++
      } else {
        inQuotes = !inQuotes
      }
    } else if (ch === delim && !inQuotes) {
      result.push(cur.trim())
      cur = ''
    } else {
      cur += ch
    }
  }
  result.push(cur.trim())
  return result
}

const cleanImportText = (raw) => {
  return String(raw || '')
    .replace(/^\uFEFF/, '')
    // 兼容从飞书/钉钉/Markdown 粘贴过来的 [user@domain](mailto:user@domain) 邮箱链接
    .replace(/\[([^\]]+)\]\(mailto:[^)]+\)/gi, '$1')
    .replace(/：/g, ':')
    .replace(/，/g, ',')
}

const extractKVFromBlock = (block) => {
  const text = block.replace(/\s+/g, ' ').trim()
  if (!text) return null

  const akMatch = text.match(/(?:AccessKey\s*ID|Access\s*Key\s*ID|AccessKeyId|SecretId|Secret\s*ID|(?<![A-Za-z])AK)\s*[:=]?\s*([A-Za-z0-9_-]{12,64})/i)
  const skMatch = text.match(/(?:AccessKey\s*Secret|Access\s*Key\s*Secret|Secret\s*Access\s*Key|AccessKeySecret|SecretKey|Secret\s*Key|(?<![A-Za-z])SK)\s*[:=]?\s*([A-Za-z0-9+/=_-]{16,128})/i)
  if (!akMatch && !skMatch) return null

  const accessKey = akMatch ? akMatch[1].trim() : ''
  const secretKey = skMatch ? skMatch[1].trim() : ''

  let name = ''
  const nameMatch = text.match(/(?:登录名称|账号名称|RAM用户名|用户名|账户名|名称|User\s*Name|Login\s*Name|Account\s*Name)\s*[:=]?\s*([^\s,;|]+)/i)
  if (nameMatch) {
    const candidate = nameMatch[1].trim()
    if (!/^(登录密码|密码|AccessKey|Secret|AK|SK|Password)$/i.test(candidate)) {
      name = candidate
    }
  }
  if (!name) {
    const emailMatch = text.match(/[\w.+-]+@[\w.-]+\.[a-zA-Z]{2,}/)
    if (emailMatch) name = emailMatch[0]
  }
  if (!name && accessKey) {
    name = `云账号-${accessKey.slice(0, 8)}`
  }

  const providerMatch = text.match(/(?:云厂商|厂商|Provider)\s*[:=]?\s*([^\s,;|]+)/i)
  const regionMatch = text.match(/(?:默认区域|区域|地域|Region)\s*[:=]?\s*([a-z]{2,}-[a-z0-9-]+)/i)
  const descMatch = text.match(/(?:描述|备注|Description)\s*[:=]?\s*([^,;|]+)/i)

  return {
    name,
    provider: inferCloudProvider(name, accessKey, providerMatch ? providerMatch[1] : ''),
    access_key: accessKey,
    secret_key: secretKey,
    region: regionMatch ? regionMatch[1].trim() : importOptions.defaultRegion.trim(),
    status: 1,
    description: descMatch ? descMatch[1].trim() : ''
  }
}

const parseSmartCloudAccounts = (rawText) => {
  const cleaned = cleanImportText(rawText)
  const lines = cleaned.split(/\r?\n/).map(l => l.trim()).filter(Boolean)
  if (lines.length === 0) return []

  const extracted = []

  // 1. 优先判断是否为带表头的标准/云厂商官方 CSV 或 TSV（如 阿里云 AccessKey.csv / 腾讯云 SecretKey.csv / AWS accessKeys.csv）
  const firstLine = lines[0]
  const delim = firstLine.includes('\t') ? '\t' : (firstLine.includes(',') ? ',' : (firstLine.includes(';') ? ';' : ''))
  if (delim && lines.length >= 2) {
    const rawHeaders = splitCSVLine(firstLine, delim).map(h => h.toLowerCase().replace(/\s+/g, ' ').trim())
    const headerFieldMap = {
      name: 'name', 'account_name': 'name', '账号名称': 'name', '名称': 'name', '登录名称': 'name', 'user name': 'name', 'username': 'name', '用户名': 'name', 'ram用户名': 'name', '账号': 'name',
      company: 'company', '公司主体': 'company', '公司': 'company', '主体': 'company', '归属公司': 'company', '企业名称': 'company', 'entity': 'company',
      provider: 'provider', '云厂商': 'provider', '厂商': 'provider', 'cloud': 'provider',
      access_key: 'access_key', accesskey: 'access_key', 'accesskey id': 'access_key', 'access key id': 'access_key', 'accesskeyid': 'access_key', ak: 'access_key', secretid: 'access_key', 'secret id': 'access_key', 'secret_id': 'access_key',
      secret_key: 'secret_key', secretkey: 'secret_key', 'accesskey secret': 'secret_key', 'access key secret': 'secret_key', 'accesskeysecret': 'secret_key', 'secret access key': 'secret_key', 'secretaccesskey': 'secret_key', sk: 'secret_key', 'secret key': 'secret_key',
      region: 'region', '区域': 'region', '地域': 'region', 'region_id': 'region',
      status: 'status', '状态': 'status',
      description: 'description', '描述': 'description', '备注': 'description', desc: 'description'
    }
    const mappedCols = rawHeaders.map(h => headerFieldMap[h] || '')
    const hasKnownHeader = mappedCols.includes('access_key') || (mappedCols.includes('name') && mappedCols.includes('secret_key'))
    const firstLineLooksLikeData = /(LTAI[A-Za-z0-9]{10,}|AKID[A-Za-z0-9]{10,}|AKIA[A-Za-z0-9]{10,})/.test(firstLine)

    if (hasKnownHeader && !firstLineLooksLikeData) {
      for (const line of lines.slice(1)) {
        const parts = splitCSVLine(line, delim)
        const obj = { name: '', company: '', provider: '', access_key: '', secret_key: '', region: importOptions.defaultRegion.trim(), status: 1, description: '' }
        mappedCols.forEach((field, idx) => {
          if (field && parts[idx] !== undefined && parts[idx] !== '') {
            obj[field] = parts[idx]
          }
        })
        if (!obj.name && obj.access_key) obj.name = `云账号-${obj.access_key.slice(0, 8)}`
        obj.provider = inferCloudProvider(obj.name, obj.access_key, obj.provider)
        obj.status = obj.status !== '' && !Number.isNaN(Number(obj.status)) ? Number(obj.status) : 1
        extracted.push(obj)
      }
    }
  }

  // 2. 单行键值对模式（完美兼容阿里云控制台复制：登录名称 xxx 登录密码 AccessKey ID xxx AccessKey Secret xxx ...）
  if (extracted.length === 0) {
    let kvMatchedAny = false
    for (const line of lines) {
      const item = extractKVFromBlock(line)
      if (item && item.access_key && item.secret_key) {
        extracted.push(item)
        kvMatchedAny = true
      }
    }

    // 3. 多行键值对分块模式（登录名称、AccessKey ID、AccessKey Secret 分布在不同行）
    if (!kvMatchedAny && /(AccessKey\s*ID|Access\s*Key\s*ID|SecretId|AccessKey\s*Secret|SecretKey|登录名称)/i.test(cleaned)) {
      const blocks = []
      let currentBlock = []
      for (const line of lines) {
        const isStartMarker = /^(?:登录名称|账号名称|用户名|User\s*Name|AccessKey\s*ID|SecretId)/i.test(line)
        const blockStr = currentBlock.join('\n')
        const blockAlreadyHasKey = /(AccessKey\s*ID|Access\s*Key\s*ID|SecretId)/i.test(blockStr) && /(AccessKey\s*Secret|SecretKey|Secret\s*Access\s*Key)/i.test(blockStr)
        if (isStartMarker && blockAlreadyHasKey) {
          blocks.push(blockStr)
          currentBlock = [line]
        } else {
          currentBlock.push(line)
        }
      }
      if (currentBlock.length > 0) blocks.push(currentBlock.join('\n'))

      for (const blk of blocks) {
        const item = extractKVFromBlock(blk)
        if (item) extracted.push(item)
      }
    }
  }

  // 4. 无表头兜底模式（支持 name,provider,ak,sk,... 或 name,ak,sk 或 ak,sk，逗号/Tab/空格分隔）
  if (extracted.length === 0) {
    for (const line of lines) {
      const lineDelim = line.includes('\t') ? '\t' : (line.includes(',') ? ',' : (line.includes(';') ? ';' : ''))
      const parts = lineDelim ? splitCSVLine(line, lineDelim).filter(Boolean) : line.split(/\s+/).filter(Boolean)
      if (parts.length < 2) continue

      let name = ''
      let provider = ''
      let accessKey = ''
      let secretKey = ''
      let region = importOptions.defaultRegion.trim()
      let status = 1
      let description = ''

      if (parts.length === 2) {
        accessKey = parts[0]
        secretKey = parts[1]
        name = `云账号-${accessKey.slice(0, 8)}`
      } else if (parts.length === 3) {
        name = parts[0]
        accessKey = parts[1]
        secretKey = parts[2]
      } else {
        // 判断第 2 列是 provider 还是直接是 AK
        const secondLower = parts[1].toLowerCase()
        const isProviderCol = ['aliyun', 'ali', 'tencent', 'qcloud', 'huawei', 'aws', 'baidu', '阿里云', '腾讯云', '华为云', '百度云'].includes(secondLower)
        if (isProviderCol) {
          name = parts[0]
          provider = parts[1]
          accessKey = parts[2] || ''
          secretKey = parts[3] || ''
          region = parts[4] || region
          status = parts[5] !== undefined && parts[5] !== '' ? Number(parts[5]) : 1
          description = parts[6] || ''
        } else {
          name = parts[0]
          accessKey = parts[1]
          secretKey = parts[2]
          region = parts[3] || region
          description = parts.slice(4).join(' ')
        }
      }

      extracted.push({
        name: name.trim(),
        provider: inferCloudProvider(name, accessKey, provider),
        access_key: accessKey.trim(),
        secret_key: secretKey.trim(),
        region: region.trim(),
        status: Number.isNaN(status) ? 1 : status,
        description: description.trim()
      })
    }
  }

  // 与现有账号匹配同名状态 + 去除粘贴内重复项
  const existingNameMap = new Map()
  for (const acc of accounts.value) {
    existingNameMap.set(String(acc.name || '').trim().toLowerCase(), acc.id)
  }
  const seenInBatch = new Set()
  const finalRows = []
  for (const item of extracted) {
    const dedupKey = `${item.name.toLowerCase()}|${item.access_key}`
    if (seenInBatch.has(dedupKey)) continue
    seenInBatch.add(dedupKey)

    let valid = true
    let error = ''
    if (!item.name) {
      valid = false
      error = '缺少账号名'
    } else if (!item.access_key) {
      valid = false
      error = '缺少 AccessKey'
    } else if (!item.secret_key) {
      valid = false
      error = '缺少 SecretKey'
    }

    finalRows.push({
      ...item,
      auth_type: 'ak_sk',
      existingId: existingNameMap.get(item.name.trim().toLowerCase()) || '',
      valid,
      error
    })
  }
  return finalRows
}

const refreshImportPreview = () => {
  if (activeTab.value !== 'accounts') return
  parsedAccountPreview.value = parseSmartCloudAccounts(importText.value)
}

watch(
  [importText, () => importOptions.defaultProvider, () => importOptions.defaultRegion, importVisible],
  () => {
    if (importVisible.value && activeTab.value === 'accounts') {
      refreshImportPreview()
    }
  }
)

const removePreviewRow = (idx) => {
  parsedAccountPreview.value.splice(idx, 1)
}

const validImportAccountCount = computed(() => {
  return parsedAccountPreview.value.filter(row => {
    if (!row.valid) return false
    if (row.existingId && importOptions.duplicateMode === 'skip') return false
    return true
  }).length
})

const skippedDuplicateCount = computed(() => {
  return parsedAccountPreview.value.filter(row => row.valid && row.existingId && importOptions.duplicateMode === 'skip').length
})

const invalidImportAccountCount = computed(() => {
  return parsedAccountPreview.value.filter(row => !row.valid).length
})

const parseResourceCSV = (text) => {
  const cleaned = cleanImportText(text)
  const lines = cleaned.split(/\r?\n/).map(l => l.trim()).filter(Boolean)
  if (lines.length === 0) return []
  const delim = lines[0].includes('\t') ? '\t' : ','
  const aliasMap = {
    account_id: 'account_id', '账号id': 'account_id', '所属账号id': 'account_id',
    resource_id: 'resource_id', '资源id': 'resource_id', '实例id': 'resource_id',
    name: 'name', '名称': 'name', '资源名称': 'name', '实例名称': 'name',
    type: 'type', category: 'type', '类型': 'type', '分类': 'type',
    region: 'region', '区域': 'region', '地域': 'region',
    zone: 'zone', '可用区': 'zone',
    ip: 'ip', '公网ip': 'public_ip', public_ip: 'public_ip', '内网ip': 'private_ip', private_ip: 'private_ip',
    endpoint: 'endpoint', '连接地址': 'endpoint', '访问端点': 'endpoint',
    status: 'status', '状态': 'status',
    spec: 'spec', '规格': 'spec',
    os_or_engine: 'os_or_engine', '系统': 'os_or_engine', '引擎': 'os_or_engine',
    charge_type: 'charge_type', '计费方式': 'charge_type',
    expired_at: 'expired_at', '过期时间': 'expired_at', '到期时间': 'expired_at',
    remark: 'remark', '备注': 'remark', '实例备注': 'remark',
    tags: 'tags', '标签': 'tags'
  }
  const rawHeaders = splitCSVLine(lines[0], delim).map(s => s.toLowerCase().trim())
  const mappedHeaders = rawHeaders.map(h => aliasMap[h] || h)
  const hasHeader = mappedHeaders.includes('name') || mappedHeaders.includes('resource_id')
  const start = hasHeader ? 1 : 0
  const cols = hasHeader ? mappedHeaders : ['account_id', 'resource_id', 'name', 'type', 'region', 'zone', 'ip', 'status', 'spec', 'charge_type', 'expired_at', 'remark', 'tags']
  return lines.slice(start).map(line => {
    const parts = splitCSVLine(line, delim)
    const obj = {}
    cols.forEach((k, idx) => { obj[k] = parts[idx] || '' })
    return obj
  })
}

const submitImport = async () => {
  if (activeTab.value === 'accounts') {
    const rowsToProcess = parsedAccountPreview.value.filter(row => {
      if (!row.valid) return false
      if (row.existingId && importOptions.duplicateMode === 'skip') return false
      return true
    })
    if (rowsToProcess.length === 0) {
      ElMessage.warning('没有可导入的有效云账号')
      return
    }

    importLoading.value = true
    let created = 0
    let updated = 0
    const failed = []
    const syncedAccountIds = []

    try {
      for (const row of rowsToProcess) {
        const payload = {
          name: String(row.name || '').trim(),
          provider: row.provider || 'aliyun',
          auth_type: 'ak_sk',
          access_key: String(row.access_key || '').trim(),
          secret_key: String(row.secret_key || '').trim(),
          region: String(row.region || '').trim(),
          status: 1,
          description: String(row.description || '').trim()
        }
        try {
          if (row.existingId && importOptions.duplicateMode === 'update') {
            const res = await axios.put(`/api/v1/cmdb/cloud/accounts/${row.existingId}`, payload, { headers: headers() })
            if (res.data?.code === 0) {
              updated++
              syncedAccountIds.push(row.existingId)
            } else {
              failed.push(`${payload.name}: ${res.data?.message || '更新失败'}`)
            }
          } else {
            const res = await axios.post('/api/v1/cmdb/cloud/accounts', payload, { headers: headers() })
            if (res.data?.code === 0) {
              created++
              if (res.data?.data?.id) syncedAccountIds.push(res.data.data.id)
            } else {
              failed.push(`${payload.name}: ${res.data?.message || '创建失败'}`)
            }
          }
        } catch (err) {
          failed.push(`${payload.name}: ${getErrorMessage(err, '导入异常')}`)
        }
      }

      if (importOptions.autoSync && syncedAccountIds.length > 0) {
        ElMessage.info(`账号导入完成，正在自动同步 ${syncedAccountIds.length} 个云账号资产...`)
        for (const accId of syncedAccountIds) {
          try {
            await axios.post(`/api/v1/cmdb/cloud/accounts/${accId}/sync`, {}, { headers: headers(), timeout: 60000 })
          } catch (_) {}
        }
      }

      const summaryParts = []
      if (created > 0) summaryParts.push(`新增 ${created} 个`)
      if (updated > 0) summaryParts.push(`更新 ${updated} 个`)
      if (skippedDuplicateCount.value > 0) summaryParts.push(`跳过已存在 ${skippedDuplicateCount.value} 个`)
      if (failed.length > 0) summaryParts.push(`失败 ${failed.length} 个`)

      if (failed.length > 0) {
        ElMessage.warning(`导入完成：${summaryParts.join('，')}。失败原因：${failed[0]}`)
      } else {
        ElMessage.success(`云账号批量导入成功：${summaryParts.join('，')}`)
        importVisible.value = false
      }
      await fetchAccounts()
      if (importOptions.autoSync) {
        await fetchResources()
      }
    } finally {
      importLoading.value = false
    }
    return
  }

  const rows = parseResourceCSV(importText.value)
  if (rows.length === 0) {
    ElMessage.warning('请填写导入内容')
    return
  }
  importLoading.value = true
  try {
    for (const row of rows) {
      if (!row.expired_at) {
        delete row.expired_at
      }
      await axios.post('/api/v1/cmdb/cloud/resources', row, { headers: headers() })
    }
    ElMessage.success(`成功导入 ${rows.length} 条云资源`)
    importVisible.value = false
    await refreshActive()
  } catch (e) {
    ElMessage.error(getErrorMessage(e, '导入失败'))
  } finally {
    importLoading.value = false
  }
}

const exportCSV = () => {
  const headersArr = activeTab.value === 'accounts'
    ? ['name', 'company', 'provider', 'region', 'status', 'last_sync_at', 'description']
    : ['category', 'name', 'resource_id', 'company', 'account_name', 'region', 'zone', 'public_ip', 'private_ip', 'endpoint', 'spec', 'os_or_engine', 'status', 'charge_type', 'auto_renew', 'expired_at', 'expire_days', 'remark']
  const rows = (activeTab.value === 'accounts' ? accounts.value : resources.value)
    .map(r => headersArr.map(k => {
      if (k === 'company' && activeTab.value !== 'accounts') return r.account?.company || ''
      if (k === 'account_name') return r.account?.name || ''
      if (k === 'auto_renew') return r.auto_renew === true ? '自动续费' : (r.auto_renew === false ? '手动续费' : '')
      return r[k] ?? ''
    }))
  const csv = [headersArr.join(','), ...rows.map(r => r.map(v => `"${String(v ?? '').replace(/"/g, '""')}"`).join(','))].join('\n')
  const blob = new Blob(['\uFEFF' + csv], { type: 'text/csv;charset=utf-8;' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = activeTab.value === 'accounts' ? 'cmdb_cloud_accounts.csv' : 'cmdb_cloud_resources.csv'
  a.click()
  URL.revokeObjectURL(url)
}

const openTest = (row) => {
  testRow.value = row
  testError.value = ''
  testSuccess.value = ''
  testVisible.value = true
}

const submitTest = async () => {
  if (!testRow.value) return
  testLoading.value = true
  try {
    const res = await axios.post(`/api/v1/cmdb/cloud/accounts/${testRow.value.id}/test`, {}, { headers: headers() })
    if (res.data.code === 0) {
      testSuccess.value = res.data.message || '测试成功'
      await fetchAccounts()
    } else {
      testError.value = res.data.message || '测试失败'
    }
  } catch (e) {
    testError.value = getErrorMessage(e, '测试失败')
  } finally {
    testLoading.value = false
  }
}

const fetchProjects = async () => {
  loadingProjects.value = true
  try {
    const res = await axios.get('/api/v1/cmdb/cloud/projects', { headers: headers() })
    if (res.data?.code === 0 && res.data.data) {
      projectList.value = res.data.data.items || []
    }
  } catch (e) {
    ElMessage.error(getErrorMessage(e, '加载项目视图失败'))
  } finally {
    loadingProjects.value = false
  }
}

const autoExtractProjects = async () => {
  extractingProjects.value = true
  try {
    const res = await axios.post('/api/v1/cmdb/cloud/resources/auto-extract-projects', { overwrite: false }, { headers: headers() })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '项目归类完成')
      await Promise.all([fetchProjects(), fetchResources(true)])
    }
  } catch (e) {
    ElMessage.error(getErrorMessage(e, '自动识别项目失败'))
  } finally {
    extractingProjects.value = false
  }
}

const enterProjectResources = (proj) => {
  resourceFilters.project = proj.is_unassigned ? '__unassigned__' : proj.project
  resourceFilters.category = 'all'
  resourceFilters.expire_status = ''
  activeTab.value = 'resources'
}

const exportProjectsCSV = () => {
  const rows = [['项目名称', '总资源数', 'ECS', 'RDS', 'SLB', 'OSS', 'Redis', '域名', '已过期', '7天内临期', '30天内临期', '涉及账号']]
  projectList.value.forEach((p) => {
    rows.push([
      p.project, p.total, p.ecs, p.rds, p.slb, p.oss, p.redis, p.domain,
      p.expired_count, p.expiring_7_count, p.expiring_30_count, (p.accounts || []).join(';')
    ])
  })
  const csv = '\uFEFF' + rows.map((r) => r.map((v) => `"${String(v ?? '').replace(/"/g, '""')}"`).join(',')).join('\n')
  const blob = new Blob([csv], { type: 'text/csv;charset=utf-8;' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `lazyops-cloud-projects-${new Date().toISOString().slice(0, 10)}.csv`
  a.click()
  URL.revokeObjectURL(url)
  ElMessage.success('已导出项目资产汇总 CSV')
}

const openDetailDrawer = (row) => {
  detailResource.value = { ...row }
  drawerProject.value = row.project || ''
  drawerRemark.value = row.remark || ''
  detailDrawerVisible.value = true
}

const copyQuickConn = async (row, mode) => {
  const cat = String(row.category || row.type || '').toLowerCase()
  let txt = ''
  if (mode === 'ssh' || cat === 'ecs') {
    const ip = row.public_ip || row.private_ip || row.ip || ''
    txt = ip ? `ssh root@${ip}` : ''
  } else if (cat === 'rds') {
    const ep = row.endpoint || row.ip || ''
    txt = ep ? `mysql -h ${ep} -P 3306 -u root -p` : ''
  } else if (cat === 'redis') {
    const ep = row.endpoint || row.ip || ''
    txt = ep ? `redis-cli -h ${ep} -p 6379` : ''
  } else {
    txt = row.endpoint || row.public_ip || row.ip || row.name || ''
  }
  if (!txt) {
    ElMessage.warning('当前实例暂无可复制的地址')
    return
  }
  try {
    await navigator.clipboard.writeText(txt)
    ElMessage.success(`已复制：${txt}`)
  } catch {
    ElMessage.info(txt)
  }
}

const setRenewStatus = async (row, nextStatus) => {
  try {
    const res = await axios.patch(`/api/v1/cmdb/cloud/resources/${row.id}/renew-status`, { renew_status: nextStatus }, { headers: headers() })
    if (res.data?.code === 0) {
      row.renew_status = nextStatus
      if (detailResource.value?.id === row.id) detailResource.value.renew_status = nextStatus
      const target = resources.value.find((r) => r.id === row.id)
      if (target) target.renew_status = nextStatus
      ElMessage.success('续费状态已更新')
      fetchResources(true)
      fetchProjects()
    }
  } catch (e) {
    ElMessage.error(getErrorMessage(e, '更新续费状态失败'))
  }
}

const saveDrawerMeta = async () => {
  if (!detailResource.value) return
  savingDrawerMeta.value = true
  try {
    const res = await axios.patch(
      `/api/v1/cmdb/cloud/resources/${detailResource.value.id}/remark`,
      { remark: drawerRemark.value, project: drawerProject.value },
      { headers: headers() }
    )
    if (res.data?.code === 0) {
      const updated = res.data.data
      detailResource.value.project = updated?.project ?? drawerProject.value
      detailResource.value.remark = updated?.remark ?? drawerRemark.value
      const target = resources.value.find((r) => r.id === detailResource.value.id)
      if (target) {
        target.project = detailResource.value.project
        target.remark = detailResource.value.remark
      }
      ElMessage.success('项目与备注已保存')
      fetchProjects()
    }
  } catch (e) {
    ElMessage.error(getErrorMessage(e, '保存失败'))
  } finally {
    savingDrawerMeta.value = false
  }
}

const handleRebootResource = async (row) => {
  try {
    const { value } = await ElMessageBox.prompt(
      `危险操作：请输入实例名称「${row.name}」以确认向阿里云发送重启指令`,
      '受控重启 ECS 实例',
      { confirmButtonText: '确认重启', cancelButtonText: '取消', inputPlaceholder: row.name, type: 'warning' }
    )
    if (String(value || '').trim() !== String(row.name || '').trim()) {
      ElMessage.warning('输入的实例名称不一致，已取消重启')
      return
    }
    rebooting.value = true
    const res = await axios.post(
      `/api/v1/cmdb/cloud/resources/${row.id}/reboot`,
      { confirm_name: value, force_stop: false },
      { headers: headers() }
    )
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '重启指令已发送')
    }
  } catch (e) {
    if (e !== 'cancel' && e !== 'close') {
      ElMessage.error(getErrorMessage(e, '重启失败'))
    }
  } finally {
    rebooting.value = false
  }
}

const fetchAdoptedHosts = async () => {
  try {
    const res = await axios.get('/api/v1/cmdb/hosts', { headers: headers() })
    const list = res.data?.data || []
    const map = {}
    for (const h of list) {
      if (h?.ip) map[String(h.ip).trim()] = h
    }
    adoptedHostByIP.value = map
  } catch {}
}

const findAdoptedHost = (resource) => {
  if (!resource) return null
  const candidates = [resource.public_ip, resource.private_ip, resource.ip].filter(Boolean)
  for (const ip of candidates) {
    const found = adoptedHostByIP.value[String(ip).trim()]
    if (found) return found
  }
  return null
}

const openCloudWebSSH = (resource) => {
  const host = findAdoptedHost(resource)
  if (!host) {
    ElMessage.warning('该云主机尚未纳管到 CMDB，请先一键纳管')
    openAdoptDialog([resource])
    return
  }
  activeTerminalHost.value = {
    id: host.id,
    name: host.name || resource.name,
    hostname: host.name || resource.name,
    ip: host.ip,
    port: host.port || 22,
    username: host.credential?.username || 'root',
    os: host.os || resource.os_or_engine || ''
  }
  terminalDrawerVisible.value = true
}

const ecsHostOpsVisible = ref(false)
const ecsHostOpsTarget = ref(null)
const ecsHostOpsTab = ref('systemd')

const openECSHostOps = (resource, tab = 'systemd') => {
  const host = findAdoptedHost(resource)
  if (!host) {
    ElMessage.warning('该 ECS 尚未纳管到主机管理，请先一键纳管以建立免密 SSH 连接')
    openAdoptDialog([resource])
    return
  }
  ecsHostOpsTarget.value = host
  ecsHostOpsTab.value = tab
  ecsHostOpsVisible.value = true
}

// ECS 服务器实时日志查看状态与逻辑
const ecsLogDrawerVisible = ref(false)
const ecsLogResource = ref(null)
const ecsLogHost = ref(null)
const ecsLogSources = ref([])
const ecsLogSelectedKey = ref('')
const ecsLogSourceType = ref('file')
const ecsLogCurrentTarget = ref('')
const ecsLogLines = ref(200)
const ecsLogLevel = ref('')
const ecsLogKeyword = ref('')
const ecsLogContent = ref('')
const ecsLogLineCount = ref(0)
const ecsLogFetchedAt = ref('')
const ecsLogDurationMs = ref(0)
const ecsLogError = ref('')
const ecsLogLoadingSources = ref(false)
const ecsLogLoading = ref(false)
const ecsLogAutoFollow = ref(false)
const ecsLogViewerRef = ref(null)
let ecsLogTimer = null

const ecsLogGroupedSources = computed(() => {
  const groups = {}
  for (const s of ecsLogSources.value || []) {
    const g = s.group || '其他日志'
    if (!groups[g]) groups[g] = []
    groups[g].push({
      key: `${s.type}::${s.value}`,
      label: s.label,
      type: s.type,
      value: s.value
    })
  }
  return Object.entries(groups).map(([label, options]) => ({ label, options }))
})

const escapeLogHTML = (str) => String(str || '')
  .replace(/&/g, '&amp;')
  .replace(/</g, '&lt;')
  .replace(/>/g, '&gt;')

const highlightedECSLog = computed(() => {
  if (!ecsLogContent.value) return ''
  return escapeLogHTML(ecsLogContent.value)
    .split('\n')
    .map(line => {
      if (/\b(ERROR|FATAL|CRITICAL|CRIT|PANIC|Exception)\b/i.test(line)) {
        return `<span class="log-line-err">${line}</span>`
      }
      if (/\b(WARN|WARNING)\b/i.test(line)) {
        return `<span class="log-line-warn">${line}</span>`
      }
      return line
    })
    .join('\n')
})

const stopECSLogAutoRefresh = () => {
  ecsLogAutoFollow.value = false
  if (ecsLogTimer) {
    clearInterval(ecsLogTimer)
    ecsLogTimer = null
  }
}

const toggleECSLogAutoRefresh = (val) => {
  if (ecsLogTimer) {
    clearInterval(ecsLogTimer)
    ecsLogTimer = null
  }
  if (val) {
    ecsLogTimer = setInterval(() => {
      if (ecsLogDrawerVisible.value && !ecsLogLoading.value) {
        fetchECSLogs()
      }
    }, 5000)
  }
}

const handleECSLogSourceChange = (val) => {
  const raw = String(val || '').trim()
  if (!raw) return
  if (raw.includes('::')) {
    const idx = raw.indexOf('::')
    ecsLogSourceType.value = raw.slice(0, idx)
    ecsLogCurrentTarget.value = raw.slice(idx + 2)
  } else {
    ecsLogSourceType.value = 'file'
    ecsLogCurrentTarget.value = raw
  }
  fetchECSLogs()
}

const fetchECSLogs = async () => {
  if (!ecsLogHost.value?.id) return
  ecsLogLoading.value = true
  ecsLogError.value = ''
  try {
    const res = await axios.post(`/api/v1/cmdb/hosts/${ecsLogHost.value.id}/logs`, {
      source_type: ecsLogSourceType.value,
      target: ecsLogCurrentTarget.value,
      lines: ecsLogLines.value,
      level: ecsLogLevel.value,
      keyword: ecsLogKeyword.value
    }, { headers: headers(), timeout: 25000 })
    if (res.data?.code === 0 && res.data.data) {
      ecsLogContent.value = res.data.data.content || ''
      ecsLogLineCount.value = res.data.data.lines || 0
      ecsLogFetchedAt.value = res.data.data.fetched_at || ''
      ecsLogDurationMs.value = res.data.data.duration_ms || 0
      nextTick(() => {
        if (ecsLogViewerRef.value) {
          ecsLogViewerRef.value.scrollTop = ecsLogViewerRef.value.scrollHeight
        }
      })
    } else {
      ecsLogError.value = res.data?.message || '读取服务器日志失败'
    }
  } catch (err) {
    ecsLogError.value = getErrorMessage(err, '读取服务器日志失败')
  } finally {
    ecsLogLoading.value = false
  }
}

const downloadECSLog = () => {
  if (!ecsLogContent.value) return
  const blob = new Blob([ecsLogContent.value], { type: 'text/plain;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `${ecsLogResource.value?.name || 'ecs'}_${Date.now()}.log`
  a.click()
  URL.revokeObjectURL(url)
}

const openECSLogDrawer = async (resource) => {
  const host = findAdoptedHost(resource)
  if (!host) {
    ElMessage.warning('该 ECS 尚未纳管到主机管理，请先一键纳管以建立免密 SSH 连接')
    openAdoptDialog([resource])
    return
  }
  stopECSLogAutoRefresh()
  ecsLogResource.value = resource
  ecsLogHost.value = host
  ecsLogSources.value = []
  ecsLogSelectedKey.value = ''
  ecsLogContent.value = ''
  ecsLogError.value = ''
  ecsLogLevel.value = ''
  ecsLogKeyword.value = ''
  ecsLogDrawerVisible.value = true
  ecsLogLoadingSources.value = true
  try {
    const res = await axios.get(`/api/v1/cmdb/hosts/${host.id}/log-sources`, { headers: headers(), timeout: 20000 })
    if (res.data?.code === 0 && res.data.data) {
      ecsLogSources.value = res.data.data.sources || []
      if (ecsLogSources.value.length > 0) {
        const first = ecsLogSources.value[0]
        ecsLogSelectedKey.value = `${first.type}::${first.value}`
        ecsLogSourceType.value = first.type
        ecsLogCurrentTarget.value = first.value
        await fetchECSLogs()
      } else {
        ecsLogSourceType.value = 'file'
        ecsLogCurrentTarget.value = '/var/log/messages'
        ecsLogSelectedKey.value = '/var/log/messages'
        await fetchECSLogs()
      }
    } else {
      ecsLogError.value = res.data?.message || '探测服务器日志源失败'
    }
  } catch (err) {
    ecsLogError.value = getErrorMessage(err, '探测服务器日志源失败')
  } finally {
    ecsLogLoadingSources.value = false
  }
}

const openResultWebSSH = (row) => {
  if (!row?.host_id) return
  adoptDialogVisible.value = false
  activeTerminalHost.value = {
    id: row.host_id,
    name: row.name,
    hostname: row.name,
    ip: row.ip,
    port: row.port || 22,
    username: row.ssh_user || 'root'
  }
  terminalDrawerVisible.value = true
}

const goHostManagement = () => {
  adoptDialogVisible.value = false
  router.push('/host')
}

const sshMethodLabel = (m) => ({
  cloud_assistant: '阿里云助手',
  password_bootstrap: '密码引导',
  attach_keypair: '云密钥对',
  existing_key: '已有免密',
  skipped: '仅纳管'
}[m] || m || '-')

const sshResultStatusLabel = (s) => ({
  ready: '免密就绪',
  injected_unreachable: '公钥已写·待通网',
  pending_reboot: '待重启生效',
  skipped: '跳过注入',
  failed: '注入失败'
}[s] || s || '-')

const sshResultTagType = (s) => ({
  ready: 'success',
  injected_unreachable: 'warning',
  pending_reboot: 'warning',
  skipped: 'info',
  failed: 'danger'
}[s] || 'info')

const openAdoptDialog = async (targets) => {
  const ecsOnly = (targets || []).filter((r) => String(r.category || r.type || '').toLowerCase() === 'ecs')
  if (ecsOnly.length === 0) {
    ElMessage.warning('请至少选择 1 台 ECS 云服务器')
    return
  }
  adoptTargets.value = ecsOnly
  adoptResultRows.value = []
  adoptResultSummary.value = { message: '', ssh_ready_count: 0 }
  adoptForm.bootstrap_password = ''
  adoptDialogVisible.value = true
  adoptPrecheckLoading.value = true
  try {
    const [credRes, grpRes, preRes] = await Promise.all([
      axios.get('/api/v1/cmdb/credentials', { headers: headers() }),
      axios.get('/api/v1/cmdb/groups', { headers: headers() }),
      axios.post('/api/v1/cmdb/cloud/resources/ssh-precheck', {
        resource_ids: ecsOnly.map((r) => r.id),
        ssh_user: adoptForm.ssh_user || 'root'
      }, { headers: headers() }).catch(() => null)
    ])
    hostCredentials.value = credRes.data?.data || []
    hostGroups.value = grpRes.data?.data || []
    if (preRes?.data?.code === 0 && preRes.data.data) {
      adoptPrecheck.value = preRes.data.data
      if (preRes.data.data.egress_ip && !adoptForm.egress_ip) {
        adoptForm.egress_ip = preRes.data.data.egress_ip
      }
    }
  } catch {} finally {
    adoptPrecheckLoading.value = false
  }
}

const submitAdoptHosts = async () => {
  adopting.value = true
  try {
    const res = await axios.post('/api/v1/cmdb/cloud/resources/adopt-hosts', {
      resource_ids: adoptTargets.value.map((r) => r.id),
      credential_id: adoptForm.credential_id,
      group_id: adoptForm.group_id,
      ssh_port: adoptForm.ssh_port,
      ip_prefer: adoptForm.ip_prefer,
      sync_jump: adoptForm.sync_jump,
      auto_setup_ssh: adoptForm.auto_setup_ssh,
      ssh_user: adoptForm.ssh_user || 'root',
      auth_method: adoptForm.auth_method || 'auto',
      auto_detect_port: adoptForm.auto_detect_port,
      allow_security_group: adoptForm.allow_security_group,
      egress_ip: adoptForm.egress_ip,
      bootstrap_password: adoptForm.bootstrap_password
    }, { headers: headers(), timeout: 120000 })
    if (res.data?.code === 0) {
      adoptForm.bootstrap_password = ''
      await fetchAdoptedHosts()
      const data = res.data.data || {}
      const sshRows = Array.isArray(data.ssh_results) ? data.ssh_results : []
      ElMessage.success(res.data.message || '已成功纳管到主机管理')
      if (adoptForm.auto_setup_ssh && sshRows.length > 0) {
        adoptResultRows.value = sshRows
        adoptResultSummary.value = {
          message: res.data.message || '纳管与免密配置已完成',
          ssh_ready_count: data.ssh_ready_count || 0
        }
      } else {
        adoptDialogVisible.value = false
        try {
          await ElMessageBox.confirm('已成功写入 CMDB 主机管理与堡垒机，是否立即前往「主机管理」连接 WebSSH？', '纳管成功', {
            confirmButtonText: '前往主机管理',
            cancelButtonText: '留在本页',
            type: 'success'
          })
          router.push('/host')
        } catch {}
      }
    }
  } catch (e) {
    ElMessage.error(getErrorMessage(e, '一键纳管失败'))
  } finally {
    adopting.value = false
  }
}

const openNotifyDialog = async () => {
  notifyLoading.value = true
  try {
    const res = await axios.post('/api/v1/cmdb/cloud/expiring-notify', { days: 30, dry_run: true }, { headers: headers() })
    if (res.data?.code === 0 && res.data.data) {
      notifyPreviewData.value = res.data.data
      notifyDialogVisible.value = true
    }
  } catch (e) {
    ElMessage.error(getErrorMessage(e, '生成到期预警预览失败'))
  } finally {
    notifyLoading.value = false
  }
}

const copyNotifyMarkdown = async () => {
  try {
    await navigator.clipboard.writeText(notifyPreviewData.value.preview_markdown || '')
    ElMessage.success('已复制续费预警文案')
  } catch {
    ElMessage.warning('请手动复制文本框内容')
  }
}

const sendNotifyNow = async () => {
  notifySending.value = true
  try {
    const res = await axios.post('/api/v1/cmdb/cloud/expiring-notify', { days: 30, dry_run: false }, { headers: headers() })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '推送完成')
      if (res.data.data) notifyPreviewData.value = res.data.data
    }
  } catch (e) {
    ElMessage.error(getErrorMessage(e, '推送失败'))
  } finally {
    notifySending.value = false
  }
}

const formatMoney = (v) => {
  const n = Number(v || 0)
  return Number.isNaN(n) ? '0.00' : n.toLocaleString('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })
}

const topProducts = (mapObj) => {
  if (!mapObj || typeof mapObj !== 'object') return {}
  const entries = Object.entries(mapObj).sort((a, b) => Number(b[1]) - Number(a[1])).slice(0, 5)
  return Object.fromEntries(entries)
}

const formatRunway = (months) => {
  const m = Number(months || 0)
  if (m <= 0) return '-'
  if (m >= 24) return '> 24 个月'
  return `${m.toFixed(1)} 个月`
}

const splitMoney = (v) => {
  const formatted = formatMoney(v)
  const dotIdx = formatted.lastIndexOf('.')
  if (dotIdx === -1) return { int: formatted, dec: '' }
  return { int: formatted.slice(0, dotIdx), dec: formatted.slice(dotIdx) }
}

const openAccountBillingDrawer = (row) => {
  activeBillingAccount.value = row
  accountBillingDrawerVisible.value = true
}

const renderBillingCharts = () => {
  const trend = billingData.value?.monthly_trend || []
  const products = (billingData.value?.product_breakdown_list || []).slice(0, 8)

  if (billingTrendChartRef.value) {
    if (!billingTrendChart) {
      billingTrendChart = echarts.init(billingTrendChartRef.value)
    }
    billingTrendChart.setOption({
      tooltip: {
        trigger: 'axis',
        backgroundColor: 'rgba(255, 255, 255, 0.92)',
        borderColor: 'rgba(0, 0, 0, 0.06)',
        borderWidth: 1,
        padding: [10, 14],
        textStyle: { color: '#1d1d1f', fontSize: 12.5 },
        extraCssText: 'border-radius: 8px; box-shadow: 0 4px 14px rgba(0,0,0,0.08);',
        formatter: (params) => {
          const p = params?.[0]
          return p ? `<div style="color:#86868b;font-size:11px;margin-bottom:2px;">${p.name}</div><div style="font-weight:600;font-variant-numeric:tabular-nums;">¥ ${formatMoney(p.value)}</div>` : ''
        }
      },
      grid: { left: 56, right: 20, top: 20, bottom: 28 },
      xAxis: {
        type: 'category',
        data: trend.map((t) => t.cycle),
        axisLine: { show: false },
        axisTick: { show: false },
        axisLabel: { color: '#86868b', fontSize: 11 }
      },
      yAxis: {
        type: 'value',
        splitLine: { lineStyle: { color: 'rgba(0, 0, 0, 0.05)', type: 'dashed' } },
        axisLabel: { color: '#86868b', fontSize: 11, formatter: (v) => `¥${v}` }
      },
      series: [
        {
          name: '月度消费',
          type: 'bar',
          barMaxWidth: 26,
          itemStyle: {
            borderRadius: [8, 8, 0, 0],
            color: new echarts.graphic.LinearGradient(0, 0, 0, 1, [
              { offset: 0, color: '#0071e3' },
              { offset: 1, color: '#60a5fa' }
            ])
          },
          data: trend.map((t) => t.amount)
        },
        {
          name: '趋势线',
          type: 'line',
          smooth: true,
          symbolSize: 6,
          lineStyle: { color: '#5856d6', width: 2 },
          itemStyle: { color: '#5856d6' },
          data: trend.map((t) => t.amount)
        }
      ]
    }, true)
    billingTrendChart.resize()
  }

  if (billingProductChartRef.value) {
    if (!billingProductChart) {
      billingProductChart = echarts.init(billingProductChartRef.value)
    }
    const palette = ['#0071e3', '#5856d6', '#34c759', '#ff9500', '#00c7be', '#af52de', '#ff3b30', '#8e8e93']
    billingProductChart.setOption({
      tooltip: {
        trigger: 'item',
        backgroundColor: 'rgba(255, 255, 255, 0.92)',
        borderColor: 'rgba(0, 0, 0, 0.06)',
        borderWidth: 1,
        padding: [10, 14],
        textStyle: { color: '#1d1d1f', fontSize: 12.5 },
        extraCssText: 'border-radius: 8px; box-shadow: 0 4px 14px rgba(0,0,0,0.08);',
        formatter: (p) => `<div style="color:#86868b;font-size:11px;margin-bottom:2px;">${p.name}</div><div style="font-weight:600;font-variant-numeric:tabular-nums;">¥ ${formatMoney(p.value)} (${p.percent}%)</div>`
      },
      legend: {
        type: 'scroll',
        orient: 'vertical',
        right: 8,
        top: 12,
        bottom: 12,
        itemWidth: 10,
        itemHeight: 10,
        textStyle: { color: '#475569', fontSize: 11.5 },
        formatter: (name) => (name.length > 8 ? name.slice(0, 8) + '…' : name)
      },
      color: palette,
      series: [
        {
          name: '产品消费',
          type: 'pie',
          radius: ['44%', '68%'],
          center: ['28%', '50%'],
          label: { show: false },
          itemStyle: { borderRadius: 4, borderColor: '#fff', borderWidth: 2 },
          data: products.map((p) => ({ name: p.name, value: p.amount }))
        }
      ]
    }, true)
    billingProductChart.resize()
  }
}

const exportBillingCSV = () => {
  const rows = billingData.value?.accounts || []
  if (!rows.length) {
    ElMessage.warning('暂无可导出的账单数据')
    return
  }
  const header = ['账期', '云账号', '云厂商', '数据源', '可用余额(CNY)', '预计可用月数', '本月消费(CNY)', '上月消费(CNY)', '环比(%)', '30天续费预估(CNY)', 'Top产品消费']
  const lines = [header.join(',')]
  const cyc = billingData.value?.current_cycle || ''
  for (const r of rows) {
    const prods = (r.product_list || []).slice(0, 5).map((p) => `${p.name}:¥${p.amount}`).join(' / ')
    const cols = [
      cyc,
      r.account_name,
      providerMap[r.provider] || r.provider,
      r.billing_source === 'official_bss' ? '官方BSS' : '规格估算',
      r.available_amount ?? 0,
      r.runway_months ?? 0,
      r.current_month_spend ?? 0,
      r.last_month_spend ?? 0,
      r.mom_pct ?? 0,
      r.renewal_30d_estimate ?? 0,
      prods
    ].map((c) => `"${String(c).replace(/"/g, '""')}"`)
    lines.push(cols.join(','))
  }
  const blob = new Blob(['\uFEFF' + lines.join('\n')], { type: 'text/csv;charset=utf-8;' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `lazyops-cloud-billing-${cyc || 'report'}.csv`
  a.click()
  URL.revokeObjectURL(url)
  ElMessage.success('账单 CSV 报表已导出')
}

const fetchBillingAnalysis = async (forceRefresh = false) => {
  loadingBilling.value = true
  try {
    const res = await axios.get('/api/v1/cmdb/cloud/billing-analysis', {
      headers: headers(),
      params: {
        cycle: billingFilters.cycle || '',
        account_id: billingFilters.account_id || '',
        refresh: forceRefresh ? '1' : ''
      },
      timeout: 35000
    })
    if (res.data?.code === 0 && res.data.data) {
      billingData.value = res.data.data
      if (!billingFilters.cycle && res.data.data.current_cycle) {
        billingFilters.cycle = res.data.data.current_cycle
      }
      await nextTick()
      renderBillingCharts()
    }
  } catch (e) {
    ElMessage.error(getErrorMessage(e, '获取云账号账单分析失败'))
  } finally {
    loadingBilling.value = false
  }
}

const openInspectDrawer = async (mode, row) => {
  inspectMode.value = mode
  inspectTarget.value = row
  dnsKeyword.value = ''
  inspectDrawerVisible.value = true
  await loadInspectData()
}

const loadInspectData = async () => {
  if (!inspectTarget.value?.id) return
  inspectLoading.value = true
  try {
    const id = inspectTarget.value.id
    if (inspectMode.value === 'dns') {
      const res = await axios.get(`/api/v1/cmdb/cloud/resources/${id}/dns-records`, { headers: headers(), timeout: 25000 })
      if (res.data?.code === 0 && res.data.data) {
        dnsMeta.value = res.data.data
        dnsRecords.value = res.data.data.records || []
      }
      loadDnsSnapshots()
    } else if (inspectMode.value === 'sg') {
      const res = await axios.get(`/api/v1/cmdb/cloud/resources/${id}/security-groups`, { headers: headers(), timeout: 25000 })
      if (res.data?.code === 0 && res.data.data) {
        sgData.value = res.data.data
      }
    } else if (inspectMode.value === 'slb') {
      const res = await axios.get(`/api/v1/cmdb/cloud/resources/${id}/slb-detail`, { headers: headers(), timeout: 25000 })
      if (res.data?.code === 0 && res.data.data) {
        slbData.value = res.data.data
      }
    }
  } catch (e) {
    ElMessage.error(getErrorMessage(e, '拉取云资源实时配置失败'))
  } finally {
    inspectLoading.value = false
  }
}

const openDnsForm = (row) => {
  if (row) {
    Object.assign(dnsForm, { record_id: row.record_id, rr: row.rr, type: row.type, value: row.value, ttl: row.ttl || 600 })
  } else {
    Object.assign(dnsForm, { record_id: '', rr: '', type: 'A', value: '', ttl: 600 })
  }
  dnsFormVisible.value = true
}

const submitDnsForm = async () => {
  if (!dnsForm.rr.trim() || !dnsForm.value.trim()) {
    ElMessage.warning('请填写主机记录和记录值')
    return
  }
  dnsSaving.value = true
  try {
    const id = inspectTarget.value.id
    if (dnsForm.record_id) {
      await axios.put(`/api/v1/cmdb/cloud/resources/${id}/dns-records/${dnsForm.record_id}`, dnsForm, { headers: headers() })
      ElMessage.success('解析记录已更新')
    } else {
      await axios.post(`/api/v1/cmdb/cloud/resources/${id}/dns-records`, dnsForm, { headers: headers() })
      ElMessage.success('解析记录已新增')
    }
    dnsFormVisible.value = false
    await loadInspectData()
  } catch (e) {
    ElMessage.error(getErrorMessage(e, '保存解析记录失败'))
  } finally {
    dnsSaving.value = false
  }
}

const toggleDnsStatus = async (row) => {
  const nextStatus = row.status === 'ENABLE' ? 'Disable' : 'Enable'
  try {
    await axios.patch(`/api/v1/cmdb/cloud/resources/${inspectTarget.value.id}/dns-records/${row.record_id}/status`, { status: nextStatus }, { headers: headers() })
    ElMessage.success(`已${nextStatus === 'Enable' ? '启用' : '暂停'}解析记录`)
    await loadInspectData()
  } catch (e) {
    ElMessage.error(getErrorMessage(e, '切换解析状态失败'))
  }
}

const deleteDnsRecord = async (row) => {
  try {
    const { value } = await ElMessageBox.prompt(
      `高危操作护栏：删除线上 DNS 解析记录可能导致业务中断。请输入完整域名 "${row.full_domain}" 以确认删除（删除前将自动留存快照）：`,
      '高危删除二次确认',
      {
        type: 'warning',
        confirmButtonText: '确认删除',
        cancelButtonText: '取消',
        inputPlaceholder: row.full_domain,
        inputValidator: (v) => (String(v || '').trim() === row.full_domain ? true : `请输入 ${row.full_domain}`)
      }
    )
    if (String(value || '').trim() !== row.full_domain) return
    await axios.delete(`/api/v1/cmdb/cloud/resources/${inspectTarget.value.id}/dns-records/${row.record_id}`, { headers: headers() })
    ElMessage.success('解析记录已删除（已自动留存快照）')
    await loadInspectData()
    await loadDnsSnapshots()
  } catch (e) {
    if (e !== 'cancel' && e !== 'close') ElMessage.error(getErrorMessage(e, '删除失败'))
  }
}

watch(activeTab, (val) => {
  if (val === 'accounts') {
    fetchAccounts()
  } else if (val === 'projects') {
    fetchProjects()
  } else if (val === 'billing') {
    fetchBillingAnalysis()
  } else {
    fetchResources()
  }
})

const runSilentHotRefresh = () => {
  if (!autoRefreshEnabled.value) return
  if (editingRemarkId.value || dialogVisible.value || importVisible.value || batchSyncing.value || detailDrawerVisible.value || adoptDialogVisible.value || notifyDialogVisible.value || terminalDrawerVisible.value || inspectDrawerVisible.value) return
  if (activeTab.value === 'accounts') {
    fetchAccounts(true)
  } else if (activeTab.value === 'projects') {
    fetchProjects()
  } else if (activeTab.value === 'billing') {
    return
  } else {
    fetchResources(true)
  }
}

onMounted(async () => {
  const qTab = String(route.query?.tab || '')
  if (qTab === 'resources' || qTab === 'projects' || qTab === 'accounts' || qTab === 'billing') {
    activeTab.value = qTab
  }
  if (route.query?.expire) {
    resourceFilters.expire_status = String(route.query.expire)
    resourceFilters.sort = 'expired_asc'
  }
  if (route.query?.project) {
    resourceFilters.project = String(route.query.project)
  }
  if (route.query?.keyword) {
    resourceFilters.keyword = String(route.query.keyword)
  }
  await Promise.all([fetchAccounts(), fetchResources(), fetchProjects(), fetchAdoptedHosts()])
  hotRefreshTimer = setInterval(runSilentHotRefresh, 30000)
})

onUnmounted(() => {
  if (hotRefreshTimer) {
    clearInterval(hotRefreshTimer)
    hotRefreshTimer = null
  }
  if (billingTrendChart) {
    billingTrendChart.dispose()
    billingTrendChart = null
  }
  if (billingProductChart) {
    billingProductChart.dispose()
    billingProductChart = null
  }
})
</script>

<style scoped>
.page-card {
  max-width: 100%;
  margin: 0;
  transform: none !important;
}
.page-card:hover {
  transform: none !important;
}
.tab-panel-stage {
  animation: tabPanelReveal 0.24s cubic-bezier(0.22, 1, 0.36, 1);
}
@keyframes tabPanelReveal {
  from {
    opacity: 0;
    transform: translateY(6px);
  }
  to {
    opacity: 1;
    transform: translateY(0);
  }
}
.page-card :deep(.el-card__header) {
  padding: 18px 22px 14px;
  border-bottom: 1px solid rgba(148, 163, 184, 0.14);
}
.page-card :deep(.el-card__body) {
  padding: 14px 22px 20px;
}

.header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px 16px;
  flex-wrap: wrap;
}
.header-left {
  flex: 1 1 220px;
  min-width: 0;
}
.title {
  font-size: 18px;
  font-weight: 700;
  color: var(--el-text-color-primary);
  letter-spacing: -0.01em;
  line-height: 1.3;
}
.desc {
  color: var(--el-text-color-secondary);
  margin-top: 3px;
  font-size: 12.5px;
  line-height: 1.4;
}
.actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  flex-shrink: 0;
}
.sync-action-btn {
  color: #059669 !important;
}

.cloud-tabs :deep(.el-tabs__header) {
  margin-bottom: 16px;
}
.cloud-tabs :deep(.el-tabs__nav-wrap::after) {
  height: 1px;
  background-color: rgba(148, 163, 184, 0.18);
}
.cloud-tabs :deep(.el-tabs__item) {
  font-size: 14px;
  font-weight: 600;
  padding: 0 18px;
}

/* Mobbin Vercel/Neon Compact Horizontal Pill Strip */
.cloud-pill-strip {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  margin-bottom: 12px;
}
.cloud-cat-pill {
  appearance: none;
  height: 30px;
  padding: 0 10px;
  border-radius: 7px;
  border: 1px solid var(--border-subtle);
  background-color: var(--bg-surface);
  color: var(--text-secondary);
  font-size: 12.5px;
  font-weight: 500;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  cursor: pointer;
}
.cloud-cat-pill:hover {
  border-color: var(--border-strong);
  color: var(--text-primary);
}
.cloud-cat-pill.active {
  background-color: var(--bg-active);
  border-color: var(--border-strong);
  color: var(--text-primary);
  font-weight: 600;
}
.cloud-cat-pill.is-warn.active {
  background-color: var(--status-danger-bg);
  border-color: var(--status-danger-border);
  color: var(--status-danger);
}
.cat-num {
  font-size: 11.5px;
  color: var(--text-muted);
}
.cloud-cat-pill.active .cat-num { color: inherit; opacity: 0.85; }
.cat-sep {
  width: 1px;
  height: 16px;
  background-color: var(--border-subtle);
  margin: 0 2px;
}
.cat-dot {
  width: 6px;
  height: 6px;
  border-radius: 999px;
}
.cat-dot.is-danger { background-color: var(--status-danger-dot); }
.cat-dot.is-amber { background-color: var(--status-warning-dot); }

.cloud-single-filter {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 14px;
  flex-wrap: wrap;
}
.cloud-search-flex {
  flex: 1 1 260px;
  min-width: 200px;
}
.cloud-pop-filters {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.pop-f-item {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.pop-f-item label {
  font-size: 11.5px;
  font-weight: 600;
  color: var(--text-muted);
}

/* Quiet Action Cell (1 Primary + Overflow Icon) */
.cloud-op-cell {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  white-space: nowrap;
  flex-wrap: nowrap;
}
.cloud-op-main {
  appearance: none;
  height: 26px;
  padding: 0 9px;
  border-radius: 6px;
  border: 1px solid var(--border-subtle);
  background-color: var(--bg-surface);
  color: var(--text-primary);
  font-size: 12px;
  font-weight: 500;
  white-space: nowrap;
  flex-shrink: 0;
  cursor: pointer;
}
.cloud-op-main:hover:not(:disabled) {
  background-color: var(--bg-hover);
  border-color: var(--border-strong);
}
.cloud-op-main:disabled { opacity: 0.45; cursor: not-allowed; }
.cloud-op-more {
  appearance: none;
  width: 26px;
  height: 26px;
  border-radius: 6px;
  border: 1px solid transparent;
  background: transparent;
  color: var(--text-muted);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
}
.cloud-op-more:hover {
  background-color: var(--bg-hover);
  color: var(--text-primary);
}

/* Native macOS 5x2 Symmetric Hairline Grid (Zero orphan row, crisp 1px cell boundaries) */
.stat-strip {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 1px;
  background: var(--border-default);
  border: 1px solid var(--border-default);
  border-radius: 12px;
  box-shadow: var(--shadow-xs);
  overflow: hidden;
  margin-bottom: 14px;
}
@media (max-width: 1120px) {
  .stat-strip { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
.stat-tile {
  position: relative;
  background: var(--surface-card);
  border: none;
  border-top: 2.5px solid transparent;
  border-radius: 0;
  padding: 12px 15px;
  cursor: pointer;
  transition: background-color 0.12s ease, border-top-color 0.12s ease;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  min-width: 0;
}
.stat-tile:hover {
  background: var(--surface-subtle);
}
.stat-tile.active {
  background: rgba(0, 122, 255, 0.08);
  border-top-color: var(--apple-blue);
}
.stat-tile.tile-alert.has-alert {
  background: rgba(255, 59, 48, 0.045);
}
.stat-tile.tile-alert.active {
  background: rgba(255, 59, 48, 0.11);
  border-top-color: #ff3b30;
}
.tile-top {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-bottom: 6px;
}
.tile-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex-shrink: 0;
}
.dot-slate { background: #64748b; }
.dot-blue { background: #2563eb; }
.dot-emerald { background: #10b981; }
.dot-violet { background: #8b5cf6; }
.dot-cyan { background: #06b6d4; }
.dot-amber { background: #f59e0b; }
.dot-indigo { background: #6366f1; }
.dot-red { background: #ef4444; }

.tile-label {
  font-size: 12px;
  font-weight: 500;
  color: var(--el-text-color-secondary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.tile-value {
  font-size: 21px;
  font-weight: 700;
  color: var(--el-text-color-primary);
  line-height: 1.2;
  font-variant-numeric: tabular-nums;
  display: flex;
  align-items: baseline;
  gap: 6px;
  flex-wrap: wrap;
}
.tile-sub {
  font-size: 11px;
  font-weight: 600;
  color: #dc2626;
}

.text-primary { color: #2563eb; }
.text-success { color: #16a34a; }
.text-danger { color: #dc2626; }
.text-muted { color: var(--el-text-color-secondary); }

/* 筛选栏分组容器（清晰边界托底，自适应换行） */
.filters {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 14px;
  padding: 10px 12px;
  background: var(--surface-subtle);
  border: 1px solid var(--border-default);
  border-radius: 10px;
  flex-wrap: wrap;
}
.filter-select-account {
  flex: 0 1 220px;
  min-width: 165px;
}
.filter-select-sm {
  flex: 0 1 155px;
  min-width: 130px;
}
.filter-search {
  flex: 1 1 240px;
  min-width: 180px;
  max-width: 340px;
}

.table-container {
  width: 100%;
  overflow-x: auto;
}
.account-name {
  font-weight: 600;
  color: var(--el-text-color-primary);
}
.nowrap {
  white-space: nowrap;
}
.soft-badge {
  display: inline-flex;
  align-items: center;
  padding: 2px 10px;
  border-radius: 999px;
  font-size: 12px;
  font-weight: 600;
  white-space: nowrap;
  line-height: 1.5;
}
.badge-warning { background: rgba(245, 158, 11, 0.12); color: #d97706; }
.badge-primary { background: rgba(37, 99, 235, 0.1); color: #2563eb; }
.badge-danger { background: rgba(239, 68, 68, 0.1); color: #dc2626; }
.badge-success { background: rgba(16, 185, 129, 0.12); color: #059669; }
.badge-info { background: rgba(100, 116, 139, 0.12); color: #475569; }

.status-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 10px;
  border-radius: 999px;
  font-size: 12px;
  font-weight: 600;
  white-space: nowrap;
  line-height: 1.4;
}
.pill-ok, .pill-success { background: rgba(16, 185, 129, 0.11); color: #059669; }
.pill-warn, .pill-warning { background: rgba(245, 158, 11, 0.12); color: #d97706; }
.pill-off, .pill-danger { background: rgba(239, 68, 68, 0.11); color: #dc2626; }
.pill-info { background: rgba(100, 116, 139, 0.12); color: #475569; }

.dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;
}
.dot-ok, .dot-success { background: #10b981; }
.dot-warn, .dot-warning { background: #f59e0b; }
.dot-off, .dot-danger { background: #ef4444; }
.dot-info { background: #64748b; }

.expire-pill {
  display: inline-flex;
  align-items: center;
  padding: 2px 8px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
  white-space: nowrap;
  line-height: 1.4;
}
.exp-expired, .exp-expiring_7 { background: #ef4444; color: #ffffff; }
.exp-expiring_30 { background: rgba(245, 158, 11, 0.15); color: #b45309; }
.exp-normal { background: rgba(16, 185, 129, 0.12); color: #059669; }
.exp-none { background: rgba(100, 116, 139, 0.12); color: #64748b; }

.row-actions {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  white-space: nowrap;
}
.account-name-ellipsis {
  display: block;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
:deep(.action-col-cell .cell) {
  padding: 0 8px !important;
}
.tbl-action {
  appearance: none;
  border: 1px solid transparent;
  background: transparent;
  font-family: inherit;
  font-size: 12.5px;
  font-weight: 600;
  padding: 4px 10px;
  border-radius: 999px;
  cursor: pointer;
  white-space: nowrap;
  line-height: 1.3;
  transition: background-color 0.18s ease, border-color 0.18s ease, color 0.18s ease, transform 0.2s cubic-bezier(0.34, 1.56, 0.64, 1), box-shadow 0.2s ease;
}
.tbl-action:hover:not(:disabled) {
  transform: translateY(-1px);
}
.tbl-action:active:not(:disabled) {
  transform: scale(0.93);
}
.tbl-action:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}
.tbl-action.is-sync { color: #059669; }
.tbl-action.is-sync:hover { background: rgba(16, 185, 129, 0.12); border-color: rgba(16, 185, 129, 0.22); }
.tbl-action.is-test { color: #d97706; }
.tbl-action.is-test:hover { background: rgba(245, 158, 11, 0.12); border-color: rgba(245, 158, 11, 0.24); }
.tbl-action.is-edit { color: #0a7aff; }
.tbl-action.is-edit:hover { background: rgba(10, 122, 255, 0.11); border-color: rgba(10, 122, 255, 0.22); }
.tbl-action.is-del { color: #e11d48; }
.tbl-action.is-renew { color: #b45309; background: rgba(245, 158, 11, 0.1); }
.tbl-action.is-renew:hover { background: rgba(245, 158, 11, 0.18); border-color: rgba(245, 158, 11, 0.28); }

.renew-dialog-body {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.renew-asset-summary {
  padding: 12px 14px;
  border-radius: 12px;
  background: var(--page-bg);
  border: 1px solid var(--glass-hairline);
}
.ras-top {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.ras-name {
  font-size: 14.5px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}
.ras-id {
  font-family: var(--font-mono);
  font-size: 11.5px;
  color: var(--el-text-color-secondary);
}
.ras-meta {
  display: flex;
  gap: 16px;
  flex-wrap: wrap;
  margin-top: 6px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.renew-period-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}
.renew-label {
  font-size: 13px;
  font-weight: 500;
  color: var(--el-text-color-primary);
}
.renew-quote-card {
  padding: 16px;
  border-radius: 14px;
  background: var(--surface-card);
  border: 1px solid var(--glass-hairline);
  box-shadow: var(--shadow-xs);
}
.rqc-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 14px;
}
.rqc-label {
  font-size: 12px;
  color: var(--el-text-color-secondary);
  display: flex;
  align-items: center;
}
.rqc-price {
  font-size: 28px;
  color: var(--apple-blue);
  margin-top: 6px;
}
.rqc-orig {
  font-size: 13px;
  color: var(--el-text-color-secondary);
  text-decoration: line-through;
  margin-left: 8px;
  font-weight: 400;
}
.rqc-date {
  font-size: 20px;
  font-weight: 600;
  color: var(--el-text-color-primary);
  font-family: var(--font-mono);
  margin-top: 6px;
}
.rqc-sub {
  font-size: 12px;
  color: var(--el-text-color-secondary);
  margin-top: 4px;
}
.rqc-note {
  margin-top: 10px;
  padding-top: 8px;
  border-top: 1px solid var(--glass-hairline);
  font-size: 11.5px;
  color: var(--el-text-color-secondary);
}
.renew-confirm-box {
  padding: 12px 14px;
  border-radius: 12px;
  background: rgba(245, 158, 11, 0.06);
  border: 1px solid rgba(245, 158, 11, 0.24);
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.rcb-title {
  font-size: 12.5px;
  color: var(--el-text-color-regular);
  line-height: 1.5;
}
.rcb-title code {
  padding: 1px 6px;
  border-radius: 5px;
  background: rgba(0, 0, 0, 0.06);
  font-weight: 600;
  color: var(--el-text-color-primary);
}
.renew-console-link {
  font-size: 12.5px;
  color: var(--apple-blue);
  text-decoration: none;
  font-weight: 500;
}
.renew-console-link:hover {
  text-decoration: underline;
}
.tbl-action.is-del:hover { background: rgba(244, 63, 94, 0.11); border-color: rgba(244, 63, 94, 0.22); }

.res-name { font-weight: 600; color: var(--el-text-color-primary); line-height: 1.4; }
.res-name.is-clickable { cursor: pointer; transition: color 0.16s ease; }
.res-name.is-clickable:hover { color: #0a7aff; text-decoration: underline; text-underline-offset: 2px; }
.res-id { font-size: 11.5px; color: var(--el-text-color-secondary); font-family: ui-monospace, SFMono-Regular, Menlo, monospace; margin-top: 1px; display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.res-proj-chip { font-family: var(--font-sans); font-size: 10.5px; font-weight: 600; padding: 1px 7px; border-radius: 999px; background: rgba(10, 122, 255, 0.1); color: #0a7aff; }

/* 项目视图卡片 */
.project-toolbar { display: flex; align-items: center; justify-content: space-between; gap: 10px; flex-wrap: wrap; margin-bottom: 14px; }
.project-toolbar-right { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.project-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; }
.project-card {
  padding: 16px;
  border-radius: 18px;
  background: var(--glass-bg, #ffffff);
  border: 1px solid var(--glass-hairline, rgba(15, 23, 42, 0.08));
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.85), 0 4px 14px rgba(15, 23, 42, 0.04);
  cursor: pointer;
  display: flex;
  flex-direction: column;
  gap: 12px;
  transition: transform 0.22s cubic-bezier(0.34, 1.56, 0.64, 1), border-color 0.2s ease, box-shadow 0.22s ease;
}
.project-card:hover {
  transform: translateY(-2px);
  border-color: rgba(10, 122, 255, 0.42);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.92), 0 12px 26px rgba(10, 122, 255, 0.11);
}
.project-card.has-risk { border-color: rgba(244, 63, 94, 0.26); }
.project-card-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.project-name-wrap { display: flex; align-items: center; gap: 8px; min-width: 0; }
.project-dot { width: 8px; height: 8px; border-radius: 50%; flex-shrink: 0; }
.project-dot.is-brand { background: #0a7aff; box-shadow: 0 0 8px rgba(10, 122, 255, 0.55); }
.project-dot.is-muted { background: #94a3b8; }
.project-name { font-size: 14.5px; font-weight: 700; color: var(--el-text-color-primary); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.project-total-pill { padding: 2px 10px; border-radius: 999px; background: rgba(10, 122, 255, 0.1); color: #0a7aff; font-size: 12px; font-weight: 700; white-space: nowrap; }
.project-cats { display: flex; flex-wrap: wrap; gap: 6px; }
.pcat-pill { padding: 2px 9px; border-radius: 999px; font-size: 11.5px; font-weight: 600; background: rgba(100, 116, 139, 0.1); color: #475569; }
.pcat-pill.is-ecs { background: rgba(10, 122, 255, 0.1); color: #0a7aff; }
.pcat-pill.is-rds { background: rgba(16, 185, 129, 0.11); color: #059669; }
.pcat-pill.is-slb { background: rgba(99, 102, 241, 0.11); color: #4f46e5; }
.pcat-pill.is-oss { background: rgba(245, 158, 11, 0.12); color: #b45309; }
.pcat-pill.is-redis { background: rgba(244, 63, 94, 0.11); color: #e11d48; }
.pcat-pill.is-domain { background: rgba(6, 182, 212, 0.12); color: #0891b2; }
.project-card-foot { display: flex; align-items: center; justify-content: space-between; gap: 8px; padding-top: 8px; border-top: 1px solid var(--glass-hairline, rgba(15, 23, 42, 0.06)); }
.prisk-badge { padding: 2px 9px; border-radius: 999px; font-size: 11px; font-weight: 700; }
.prisk-badge.is-red { background: rgba(244, 63, 94, 0.12); color: #e11d48; }
.prisk-badge.is-amber { background: rgba(245, 158, 11, 0.14); color: #b45309; }
.prisk-badge.is-ok { background: rgba(16, 185, 129, 0.11); color: #059669; }
.project-link-cta { font-size: 12px; font-weight: 600; color: #0a7aff; }

/* 详情抽屉 */
.detail-drawer-body { display: flex; flex-direction: column; gap: 16px; }
.detail-hero {
  padding: 14px 16px;
  border-radius: 8px;
  background: var(--surface-subtle);
  border: 1px solid var(--border-default);
}
.detail-hero-top { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; margin-bottom: 8px; }
.detail-hero-name { font-size: 17px; font-weight: 700; color: var(--el-text-color-primary); word-break: break-word; }
.detail-hero-id { font-size: 12px; color: var(--el-text-color-secondary); font-family: var(--font-mono); margin-top: 2px; }
.detail-quick-bar { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 12px; }
.detail-section { padding: 14px; border-radius: 8px; background: var(--surface-subtle); border: 1px solid var(--border-default); }
.detail-section-title { font-size: 13px; font-weight: 700; color: var(--el-text-color-primary); margin-bottom: 10px; }
.renew-btn-group { display: flex; gap: 8px; flex-wrap: wrap; }

@media (max-width: 1180px) {
  .project-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
@media (max-width: 680px) {
  .project-grid { grid-template-columns: 1fr; }
}
.ip-line { font-size: 12.5px; line-height: 1.55; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; display: flex; align-items: center; gap: 5px; }
.ip-badge {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-size: 10.5px;
  width: 18px;
  height: 16px;
  border-radius: 4px;
  font-weight: 600;
  flex-shrink: 0;
}
.ip-badge.pub { background: rgba(37, 99, 235, 0.12); color: #2563eb; }
.ip-badge.priv { background: rgba(100, 116, 139, 0.14); color: #475569; }
.mono-text { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12.5px; color: var(--el-text-color-regular); }
.spec-main { font-size: 13px; color: var(--el-text-color-primary); line-height: 1.4; }
.spec-sub { font-size: 11.5px; color: var(--el-text-color-secondary); margin-top: 2px; }
.rds-storage-box { margin-top: 5px; display: flex; flex-direction: column; gap: 3px; max-width: 210px; }
.rds-storage-text { display: flex; align-items: center; justify-content: space-between; gap: 6px; font-size: 11px; color: var(--el-text-color-secondary); font-variant-numeric: tabular-nums; white-space: nowrap; }
.rds-storage-free { font-weight: 600; }
.rds-storage-free.is-ok { color: #1f8a3c; }
.rds-storage-free.is-warn { color: #d97706; }
.rds-storage-free.is-danger { color: #ff3b30; }
.rds-storage-bar { width: 100%; height: 4px; border-radius: 999px; background: rgba(142, 142, 147, 0.2); overflow: hidden; }
.rds-storage-fill { height: 100%; border-radius: 999px; transition: width 0.25s ease; }
.rds-storage-fill.is-ok { background: #34c759; }
.rds-storage-fill.is-warn { background: #ff9500; }
.rds-storage-fill.is-danger { background: #ff3b30; }

.ecs-log-drawer { display: flex; flex-direction: column; height: calc(100vh - 108px); }
.ecs-log-toolbar { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; margin-bottom: 10px; }
.ecs-log-subbar { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px; margin-bottom: 10px; padding: 8px 12px; border-radius: 10px; background: var(--el-fill-color-light); }
.ecs-log-meta { font-size: 12px; color: var(--el-text-color-secondary); }
.ecs-log-actions { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.ecs-log-viewer { flex: 1; min-height: 0; overflow: auto; border-radius: 12px; background: #1c1c1e; border: 1px solid rgba(255, 255, 255, 0.08); padding: 12px 14px; }
.ecs-log-pre { margin: 0; font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace; font-size: 12px; line-height: 1.55; color: #e5e5ea; white-space: pre-wrap; word-break: break-all; }
.ecs-log-empty { color: #8e8e93; font-size: 13px; text-align: center; padding: 48px 16px; }
:deep(.log-line-err) { color: #ff6961; font-weight: 500; }
:deep(.log-line-warn) { color: #ffd60a; }
.muted-cell { font-size: 12.5px; color: var(--el-text-color-secondary); }
.charge-text { font-size: 12.5px; color: var(--el-text-color-regular); }
.time-text { font-size: 12.5px; color: var(--el-text-color-secondary); font-variant-numeric: tabular-nums; }
.warn-hint { color: #d97706; font-size: 12.5px; }

.copyable-text {
  cursor: pointer;
  border-radius: 4px;
  transition: color 0.15s ease, background-color 0.15s ease;
}
.copyable-text:hover {
  color: var(--el-color-primary);
  background: rgba(0, 113, 227, 0.08);
}
.expire-cell { display: flex; flex-direction: column; align-items: flex-start; gap: 4px; }
.expire-date { font-size: 12.5px; font-weight: 600; color: var(--el-text-color-primary); font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
.expire-badges { display: flex; flex-wrap: wrap; align-items: center; gap: 4px; }
.auto-renew-tag {
  display: inline-flex;
  align-items: center;
  padding: 1px 6px;
  border-radius: 999px;
  font-size: 10.5px;
  font-weight: 500;
  line-height: 1.5;
  white-space: nowrap;
}
.auto-renew-tag.is-on {
  background: rgba(52, 199, 89, 0.14);
  color: #1f8a3c;
}
.auto-renew-tag.is-off {
  background: rgba(142, 142, 147, 0.14);
  color: #6e6e73;
}
html.dark .auto-renew-tag.is-on {
  background: rgba(48, 209, 88, 0.18);
  color: #5ee380;
}
html.dark .auto-renew-tag.is-off {
  background: rgba(142, 142, 147, 0.22);
  color: #a1a1a6;
}
.expire-none { font-size: 12px; color: var(--el-text-color-secondary); }

.remark-display {
  display: flex;
  align-items: center;
  gap: 6px;
  cursor: pointer;
  padding: 4px 8px;
  border-radius: 8px;
  border: 1px dashed transparent;
  transition: all 0.15s ease;
  min-height: 28px;
}
.remark-display:hover {
  background: rgba(37, 99, 235, 0.05);
  border-color: rgba(37, 99, 235, 0.25);
}
.remark-display:hover .remark-edit-icon {
  opacity: 1;
}
.remark-text {
  font-size: 12.5px;
  color: var(--el-text-color-regular);
  word-break: break-word;
  line-height: 1.45;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}
.remark-placeholder {
  font-size: 12px;
  color: var(--el-text-color-placeholder);
}
.remark-edit-icon {
  font-size: 13px;
  color: #2563eb;
  opacity: 0;
  flex-shrink: 0;
  transition: opacity 0.15s ease;
}
.remark-edit-box {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.remark-edit-actions {
  display: flex;
  gap: 6px;
}

.sync-counts-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
  gap: 10px;
  margin-top: 14px;
}
.sync-count-item {
  background: rgba(148, 163, 184, 0.08);
  border: 1px solid rgba(148, 163, 184, 0.2);
  border-radius: 10px;
  padding: 10px 12px;
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 13px;
  color: var(--el-text-color-regular);
}
.sync-count-item strong {
  font-size: 16px;
  color: #2563eb;
  font-variant-numeric: tabular-nums;
}
.warn-list { margin: 4px 0 0; padding-left: 18px; font-size: 12.5px; }
.mt-12 { margin-top: 12px; }
.mb-12 { margin-bottom: 12px; }
.import-tips { font-size: 12px; line-height: 1.7; margin-top: 4px; color: var(--el-text-color-regular); }
.import-tips code { background: rgba(148, 163, 184, 0.18); padding: 1px 5px; border-radius: 4px; font-size: 11.5px; color: var(--el-text-color-primary); }
.import-toolbar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 12px;
}
.import-toolbar-left, .import-toolbar-right {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.toolbar-label { font-size: 12px; color: var(--el-text-color-secondary); }
.import-textarea :deep(textarea) { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12px; }
.import-preview-section { margin-top: 14px; }
.preview-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 8px;
  font-size: 13px;
  color: var(--el-text-color-primary);
  flex-wrap: wrap;
  gap: 8px;
}
.import-actions { display: flex; justify-content: flex-end; gap: 8px; margin-top: 14px; }
.test-tip { color: var(--el-text-color-secondary); margin-top: 8px; }
.helper-row { margin-top: 6px; color: var(--el-text-color-secondary); font-size: 12px; line-height: 1.4; }
.pagination-wrapper { display: flex; justify-content: flex-end; margin-top: 16px; flex-wrap: wrap; }

.tbl-action.is-ssh {
  color: #0f766e;
  background: rgba(20, 184, 166, 0.12);
  border-color: rgba(20, 184, 166, 0.28);
}
.tbl-action.is-ssh:hover {
  color: #ffffff;
  background: #0d9488;
  border-color: #0d9488;
}

.ssh-precheck-bar {
  background: rgba(241, 245, 249, 0.72);
  border: 1px solid rgba(148, 163, 184, 0.25);
  border-radius: 12px;
  padding: 10px 12px;
  margin-bottom: 14px;
}
.precheck-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}
.precheck-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  font-weight: 500;
  padding: 3px 10px;
  border-radius: 6px;
  border: 1px solid transparent;
}
.precheck-chip.is-ok {
  background: rgba(16, 185, 129, 0.12);
  color: #047857;
  border-color: rgba(16, 185, 129, 0.25);
}
.precheck-chip.is-warn {
  background: rgba(245, 158, 11, 0.14);
  color: #b45309;
  border-color: rgba(245, 158, 11, 0.28);
}
.precheck-chip.is-info {
  background: rgba(37, 99, 235, 0.1);
  color: #1d4ed8;
  border-color: rgba(37, 99, 235, 0.2);
}
.precheck-chip.is-neutral {
  background: rgba(100, 116, 139, 0.1);
  color: #475569;
  border-color: rgba(100, 116, 139, 0.2);
}
.precheck-hint {
  margin-top: 6px;
  font-size: 12px;
  color: #b45309;
  line-height: 1.45;
}
.ssh-bootstrap-panel {
  background: rgba(248, 250, 252, 0.82);
  border: 1px solid rgba(37, 99, 235, 0.16);
  border-radius: 14px;
  padding: 14px 14px 4px;
  margin-bottom: 10px;
}
.adopt-inline-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
}
.sg-row {
  width: 100%;
  display: flex;
  flex-direction: column;
}
.res-host-name {
  font-weight: 600;
  color: var(--el-text-color-primary);
  font-size: 13px;
}
.res-host-addr {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 11.5px;
  color: var(--el-text-color-secondary);
}
.res-status-line {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.sg-tag {
  font-size: 11px;
  padding: 1px 6px;
  border-radius: 999px;
  background: rgba(37, 99, 235, 0.1);
  color: #1d4ed8;
}
.res-msg {
  margin-top: 4px;
  font-size: 11.5px;
  line-height: 1.4;
  color: var(--el-text-color-secondary);
}

.billing-kpi-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
}
.billing-toolbar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  margin-bottom: 14px;
}
.billing-toolbar-left, .billing-toolbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.billing-charts-grid {
  display: grid;
  grid-template-columns: 1.15fr 1fr;
  gap: 12px;
  margin-top: 14px;
}
.billing-chart-card {
  background: #ffffff;
  border: 1px solid #e5e7eb;
  border-radius: 12px;
  padding: 14px 16px;
}
.chart-card-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 8px;
}
.chart-card-title { font-size: 13.5px; font-weight: 600; color: #09090b; }
.chart-card-sub { font-size: 11.5px; color: #94a3b8; }
.billing-chart-canvas { width: 100%; height: 240px; }
.billing-section-title {
  font-size: 13.5px;
  font-weight: 600;
  color: #09090b;
  margin: 16px 0 8px;
}
.billing-expiring-block { margin-top: 8px; }
.acct-prod-list { display: flex; flex-direction: column; gap: 10px; padding-right: 6px; box-sizing: border-box; }
.acct-prod-row { display: flex; flex-direction: column; gap: 4px; }
.apr-top { display: flex; justify-content: space-between; align-items: center; gap: 12px; font-size: 12.5px; }
.apr-name { color: #0f172a; font-weight: 500; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.apr-top .mono-num { flex-shrink: 0; white-space: nowrap; }
.apr-pct { font-size: 11.5px; color: #64748b; font-weight: 400; }
.billing-kpi-card {
  background: var(--surface-card);
  border: 1px solid var(--glass-hairline);
  border-radius: 14px;
  padding: 16px 18px;
  box-shadow: var(--shadow-xs);
}
.bk-label { font-size: 12px; color: var(--el-text-color-secondary); font-weight: 500; }
.bk-value { font-size: 26px; font-weight: 600; color: var(--el-text-color-primary); margin-top: 6px; font-variant-numeric: tabular-nums; letter-spacing: -0.025em; }
.bk-value.is-blue { color: var(--apple-blue); }
.bk-value.is-amber { color: #d97706; }
.bk-sub { font-size: 11.5px; color: #94a3b8; margin-top: 4px; }
.mom-up { color: #dc2626; font-weight: 600; }
.mom-down { color: #059669; font-weight: 600; }
.mono-num { font-family: var(--font-mono); font-weight: 600; font-size: 13px; color: #09090b; }
.billing-prod-chips { display: flex; flex-wrap: wrap; gap: 5px; }
.prod-chip { font-size: 11px; padding: 2px 7px; border-radius: 6px; background: #f8fafc; border: 1px solid #e2e8f0; color: #334155; font-family: var(--font-mono); }
.bss-hint-line { margin-top: 4px; font-size: 11px; color: #b45309; }

.inspect-drawer-body { display: flex; flex-direction: column; gap: 12px; }
.inspect-summary-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  padding: 10px 12px;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 10px;
}
.isb-left, .isb-right { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.isb-title { font-weight: 600; font-size: 14px; color: #09090b; }
.matched-asset-chip { display: inline-flex; align-items: center; gap: 5px; font-size: 11.5px; padding: 2px 7px; border-radius: 6px; background: #ecfdf5; border: 1px solid #a7f3d0; color: #065f46; }
.ma-cat { font-weight: 700; font-size: 10px; }
.ma-proj { color: #047857; font-size: 11px; }
.slb-listener-strip { display: flex; gap: 8px; flex-wrap: wrap; }
.listener-chip { font-family: var(--font-mono); font-size: 12px; padding: 4px 10px; border-radius: 6px; background: #eff6ff; border: 1px solid #bfdbfe; color: #1d4ed8; font-weight: 600; }

@media (max-width: 1180px) {
  .page-card :deep(.el-card__header) { padding: 14px 16px 12px; }
  .page-card :deep(.el-card__body) { padding: 12px 16px 16px; }
  .stat-strip { grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 8px; }
  .tile-value { font-size: 18px; }
}
@media (max-width: 640px) {
  .stat-strip { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
</style>
