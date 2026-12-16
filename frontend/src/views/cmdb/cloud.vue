<template>
  <div>
    <el-card class="page-card">
      <template #header>
        <div class="header">
          <div>
            <div class="title">云资源管理</div>
            <div class="desc">多云账号接入、全品类资产自动发现（ECS / RDS / OSS / 域名 / Redis / SLB）与到期预警</div>
          </div>
          <div class="actions">
            <el-button type="primary" icon="Plus" @click="openCreate(activeTab)">新增</el-button>
            <el-button icon="Upload" @click="openImport">批量导入</el-button>
            <el-button icon="Download" @click="exportCSV">导出</el-button>
            <el-button type="danger" plain icon="Delete" :disabled="activeSelectedCount === 0" @click="handleBatchDelete">
              批量删除 ({{ activeSelectedCount }})
            </el-button>
            <el-button icon="Refresh" @click="refreshActive">刷新</el-button>
          </div>
        </div>
      </template>

      <el-tabs v-model="activeTab" class="cloud-tabs">
        <!-- 云账号 Tab -->
        <el-tab-pane label="云账号" name="accounts">
          <el-table :fit="true" :data="accounts" v-loading="loadingAccounts" stripe @selection-change="selectedAccounts = $event">
            <el-table-column type="selection" width="48" />
            <el-table-column prop="name" label="账号名称" min-width="160" />
            <el-table-column prop="provider" label="云厂商" width="110">
              <template #default="{ row }">
                <el-tag :type="providerTagType(row.provider)" size="small">{{ providerMap[row.provider] || row.provider }}</el-tag>
              </template>
            </el-table-column>
            <el-table-column prop="region" label="默认区域" width="130">
              <template #default="{ row }">
                <span>{{ row.region || '全地域' }}</span>
              </template>
            </el-table-column>
            <el-table-column prop="status" label="状态" width="110">
              <template #default="{ row }">
                <el-tag :type="row.status === 1 ? 'success' : (row.status === 2 ? 'warning' : 'danger')" size="small">
                  {{ row.status === 1 ? '正常' : (row.status === 2 ? '异常' : '禁用') }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column label="最近同步时间" width="170">
              <template #default="{ row }">
                <span class="time-text">{{ formatDateTime(row.last_sync_at) || '尚未同步' }}</span>
              </template>
            </el-table-column>
            <el-table-column label="备注 / 同步提示" min-width="200" show-overflow-tooltip>
              <template #default="{ row }">
                <span v-if="row.status_reason" class="warn-hint">{{ row.status_reason }}</span>
                <span v-else>{{ row.description || '-' }}</span>
              </template>
            </el-table-column>
            <el-table-column label="操作" width="320" fixed="right">
              <template #default="{ row }">
                <el-space size="8">
                  <el-button size="small" type="success" plain icon="Refresh" :loading="row.syncing" @click="handleSyncAccount(row)">自动同步资产</el-button>
                  <el-button size="small" type="warning" plain icon="FirstAidKit" @click="openTest(row)">测试</el-button>
                  <el-button size="small" type="primary" plain @click="openEdit('accounts', row)">编辑</el-button>
                  <el-button size="small" type="danger" plain @click="handleDelete('accounts', row)">删除</el-button>
                </el-space>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>

        <!-- 云资源 Tab -->
        <el-tab-pane label="云资源" name="resources">
          <!-- 顶部资产分类概览 & 过期预警卡片 -->
          <div class="summary-cards">
            <div
              class="summary-card"
              :class="{ active: resourceFilters.category === 'all' && !resourceFilters.expire_status }"
              @click="selectCategoryCard('all')"
            >
              <div class="card-label">全部资源</div>
              <div class="card-value">{{ resourceSummary.total }}</div>
            </div>
            <div
              class="summary-card"
              :class="{ active: resourceFilters.category === 'ecs' }"
              @click="selectCategoryCard('ecs')"
            >
              <div class="card-label">ECS 云服务器</div>
              <div class="card-value text-primary">{{ resourceSummary.by_category.ecs || 0 }}</div>
            </div>
            <div
              class="summary-card"
              :class="{ active: resourceFilters.category === 'rds' }"
              @click="selectCategoryCard('rds')"
            >
              <div class="card-label">RDS 数据库</div>
              <div class="card-value text-success">{{ resourceSummary.by_category.rds || 0 }}</div>
            </div>
            <div
              class="summary-card"
              :class="{ active: resourceFilters.category === 'oss' }"
              @click="selectCategoryCard('oss')"
            >
              <div class="card-label">OSS 对象存储</div>
              <div class="card-value text-purple">{{ resourceSummary.by_category.oss || 0 }}</div>
            </div>
            <div
              class="summary-card"
              :class="{ active: resourceFilters.category === 'domain' }"
              @click="selectCategoryCard('domain')"
            >
              <div class="card-label">域名 Domain</div>
              <div class="card-value text-cyan">{{ resourceSummary.by_category.domain || 0 }}</div>
            </div>
            <div
              class="summary-card"
              :class="{ active: resourceFilters.category === 'redis' }"
              @click="selectCategoryCard('redis')"
            >
              <div class="card-label">Redis 缓存</div>
              <div class="card-value">{{ resourceSummary.by_category.redis || 0 }}</div>
            </div>
            <div
              class="summary-card"
              :class="{ active: resourceFilters.category === 'slb' }"
              @click="selectCategoryCard('slb')"
            >
              <div class="card-label">SLB 负载均衡</div>
              <div class="card-value">{{ resourceSummary.by_category.slb || 0 }}</div>
            </div>
            <div
              class="summary-card alert-card"
              :class="{ active: resourceFilters.expire_status === 'alert', 'has-alert': resourceSummary.alert_count > 0 }"
              @click="selectExpireAlertCard"
            >
              <div class="card-label">即将过期 / 已过期</div>
              <div class="card-value text-danger">
                {{ resourceSummary.alert_count }}
                <span v-if="resourceSummary.expired_count > 0" class="card-sub">
                  (已过期 {{ resourceSummary.expired_count }})
                </span>
              </div>
            </div>
          </div>

          <!-- 分类胶囊 Tabs -->
          <div class="category-bar">
            <el-radio-group v-model="resourceFilters.category" size="default">
              <el-radio-button label="all">全部 ({{ resourceSummary.total }})</el-radio-button>
              <el-radio-button label="ecs">ECS ({{ resourceSummary.by_category.ecs || 0 }})</el-radio-button>
              <el-radio-button label="rds">RDS ({{ resourceSummary.by_category.rds || 0 }})</el-radio-button>
              <el-radio-button label="oss">OSS ({{ resourceSummary.by_category.oss || 0 }})</el-radio-button>
              <el-radio-button label="domain">域名 ({{ resourceSummary.by_category.domain || 0 }})</el-radio-button>
              <el-radio-button label="redis">Redis ({{ resourceSummary.by_category.redis || 0 }})</el-radio-button>
              <el-radio-button label="slb">SLB ({{ resourceSummary.by_category.slb || 0 }})</el-radio-button>
              <el-radio-button v-if="(resourceSummary.by_category.other || 0) > 0" label="other">
                其他 ({{ resourceSummary.by_category.other || 0 }})
              </el-radio-button>
            </el-radio-group>
          </div>

          <!-- 筛选工具栏 -->
          <div class="filters">
            <el-select v-model="resourceFilters.account_id" placeholder="按云账号筛选" clearable>
              <el-option v-for="acc in accounts" :key="acc.id" :label="`${acc.name} (${providerMap[acc.provider] || acc.provider})`" :value="acc.id" />
            </el-select>
            <el-select v-model="resourceFilters.expire_status" placeholder="过期状态" clearable style="width: 170px">
              <el-option label="即将过期 + 已过期" value="alert" />
              <el-option label="已过期" value="expired" />
              <el-option label="7天内到期" value="expiring_7" />
              <el-option label="30天内到期" value="expiring_30" />
              <el-option label="90天内到期" value="expiring_90" />
              <el-option label="正常 (>30天)" value="normal" />
              <el-option label="按量 / 无到期时间" value="none" />
            </el-select>
            <el-select v-model="resourceFilters.sort" placeholder="排序方式" style="width: 170px">
              <el-option label="预警优先 (默认)" value="" />
              <el-option label="最快到期优先" value="expired_asc" />
              <el-option label="最晚到期优先" value="expired_desc" />
            </el-select>
            <el-input
              v-model="resourceFilters.keyword"
              placeholder="搜索名称 / ID / IP / 域名 / 规格 / 备注"
              clearable
              style="width: 310px"
              @clear="fetchResources"
              @keyup.enter="fetchResources"
            >
              <template #append>
                <el-button icon="Search" @click="fetchResources" />
              </template>
            </el-input>
          </div>

          <!-- 云资源列表 -->
          <el-table :fit="true" :data="resources" v-loading="loadingResources" stripe @selection-change="selectedResources = $event">
            <el-table-column type="selection" width="46" />
            <el-table-column label="资源分类" width="105">
              <template #default="{ row }">
                <el-tag :type="categoryTagType(row.category || row.type)" effect="light" size="small">
                  {{ categoryLabel(row.category || row.type) }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column label="资源名称 / ID" min-width="220" show-overflow-tooltip>
              <template #default="{ row }">
                <div class="res-name">{{ row.name }}</div>
                <div class="res-id">{{ row.resource_id }}</div>
              </template>
            </el-table-column>

            <!-- 动态核心字段：IP / 连接地址 / 域名 -->
            <el-table-column :label="endpointColumnLabel" min-width="200" show-overflow-tooltip>
              <template #default="{ row }">
                <template v-if="(row.category || row.type) === 'ecs'">
                  <div v-if="row.public_ip" class="ip-line"><span class="ip-badge pub">公</span> {{ row.public_ip }}</div>
                  <div v-if="row.private_ip" class="ip-line"><span class="ip-badge priv">内</span> {{ row.private_ip }}</div>
                  <span v-if="!row.public_ip && !row.private_ip">{{ row.ip || '-' }}</span>
                </template>
                <template v-else>
                  <span class="mono-text">{{ row.endpoint || row.ip || '-' }}</span>
                </template>
              </template>
            </el-table-column>

            <!-- 规格 / 引擎 / 存储类型 -->
            <el-table-column :label="specColumnLabel" min-width="190" show-overflow-tooltip>
              <template #default="{ row }">
                <div class="spec-main">{{ row.spec || '-' }}</div>
                <div v-if="row.os_or_engine" class="spec-sub">{{ row.os_or_engine }}</div>
              </template>
            </el-table-column>

            <el-table-column label="地域 / 可用区" width="145" show-overflow-tooltip>
              <template #default="{ row }">
                <div>{{ row.region || '-' }}</div>
                <div v-if="row.zone" class="spec-sub">{{ row.zone }}</div>
              </template>
            </el-table-column>

            <el-table-column prop="status" label="状态" width="105">
              <template #default="{ row }">
                <el-tag :type="statusTagType(row.status)" size="small">{{ row.status || '-' }}</el-tag>
              </template>
            </el-table-column>

            <el-table-column label="计费方式" width="100">
              <template #default="{ row }">
                <el-tag :type="chargeTagType(row.charge_type)" size="small" effect="plain">
                  {{ chargeLabel(row.charge_type) }}
                </el-tag>
              </template>
            </el-table-column>

            <!-- 核心新增：过期时间与倒计时预警 -->
            <el-table-column label="过期时间" min-width="195">
              <template #default="{ row }">
                <div v-if="row.expired_at" class="expire-cell">
                  <div class="expire-date">{{ formatDate(row.expired_at) }}</div>
                  <el-tag :type="expireTagType(row.expire_status)" :effect="row.expire_status === 'expired' || row.expire_status === 'expiring_7' ? 'dark' : 'light'" size="small">
                    {{ formatExpireBadge(row) }}
                  </el-tag>
                </div>
                <span v-else class="expire-none">
                  {{ row.charge_type === 'PostPaid' ? '按量计费 (无到期)' : '长期有效 / 未设置' }}
                </span>
              </template>
            </el-table-column>

            <el-table-column label="实例备注" min-width="190">
              <template #default="{ row }">
                <div v-if="editingRemarkId === row.id" class="remark-edit-box">
                  <el-input
                    v-model="editingRemarkValue"
                    size="small"
                    placeholder="输入业务用途/负责人等备注"
                    maxlength="200"
                    @keyup.enter="saveInlineRemark(row)"
                    @keyup.esc="cancelInlineRemark"
                  />
                  <div class="remark-edit-actions">
                    <el-button size="small" type="primary" :loading="savingRemark" @click="saveInlineRemark(row)">保存</el-button>
                    <el-button size="small" @click="cancelInlineRemark">取消</el-button>
                  </div>
                </div>
                <div v-else class="remark-display" @click="startInlineRemark(row)" title="点击编辑备注（自动同步不会覆盖）">
                  <span v-if="row.remark" class="remark-text">{{ row.remark }}</span>
                  <span v-else class="remark-placeholder">+ 添加备注</span>
                  <el-icon class="remark-edit-icon"><EditPen /></el-icon>
                </div>
              </template>
            </el-table-column>

            <el-table-column label="所属账号" min-width="130" show-overflow-tooltip>
              <template #default="{ row }">
                <div>{{ row.account?.name || '-' }}</div>
                <div v-if="row.provider || row.account?.provider" class="spec-sub">
                  {{ providerMap[row.provider || row.account?.provider] || row.provider || row.account?.provider }}
                </div>
              </template>
            </el-table-column>

            <el-table-column label="操作" width="150" fixed="right">
              <template #default="{ row }">
                <el-space size="6">
                  <el-button size="small" type="primary" plain @click="openEdit('resources', row)">编辑</el-button>
                  <el-button size="small" type="danger" plain @click="handleDelete('resources', row)">删除</el-button>
                </el-space>
              </template>
            </el-table-column>
          </el-table>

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
        </el-tab-pane>
      </el-tabs>
    </el-card>

    <!-- 新增 / 编辑弹窗 -->
    <el-dialog append-to-body v-model="dialogVisible" :title="dialogTitle" width="620px">
      <el-form v-if="activeDialog === 'accounts'" :model="accountForm" label-width="110px">
        <el-form-item label="账号名称" required>
          <el-input v-model="accountForm.name" placeholder="如：生产环境-阿里云" />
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
          <el-alert type="success" :closable="false" class="mb-12">
            🛡️ 免密模式：如果 LazyOps 部署在当前云的 ECS 上，只需给该 ECS 绑定 RAM 实例角色，无需输入任何密钥！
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
    <el-dialog append-to-body v-model="syncResultVisible" title="云资产同步结果" width="560px">
      <div v-if="syncResultData" class="sync-result-box">
        <el-alert type="success" :closable="false" show-icon :title="`共扫描 ${syncResultData.scanned_regions || 0} 个地域，发现 ${syncResultData.total_synced || 0} 项资产（新增 ${syncResultData.created_count || 0}、更新 ${syncResultData.updated_count || 0}）`" />
        <div class="sync-counts-grid">
          <div class="sync-count-item"><span>ECS 云服务器</span><strong>{{ syncResultData.counts_by_type?.ecs || 0 }}</strong></div>
          <div class="sync-count-item"><span>RDS 数据库</span><strong>{{ syncResultData.counts_by_type?.rds || 0 }}</strong></div>
          <div class="sync-count-item"><span>OSS 对象存储</span><strong>{{ syncResultData.counts_by_type?.oss || 0 }}</strong></div>
          <div class="sync-count-item"><span>域名 Domain</span><strong>{{ syncResultData.counts_by_type?.domain || 0 }}</strong></div>
          <div class="sync-count-item"><span>Redis 缓存</span><strong>{{ syncResultData.counts_by_type?.redis || 0 }}</strong></div>
          <div class="sync-count-item"><span>SLB 负载均衡</span><strong>{{ syncResultData.counts_by_type?.slb || 0 }}</strong></div>
        </div>
        <el-alert
          v-if="syncResultData.warnings && syncResultData.warnings.length > 0"
          type="warning"
          :closable="false"
          show-icon
          class="mt-12"
          title="部分产品未同步（可能缺少对应 RAM 只读权限）："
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

    <el-dialog append-to-body v-model="importVisible" title="批量导入" width="720px">
      <el-alert type="info" :closable="false" show-icon>
        账号格式：name,provider,access_key,secret_key,region,status,description<br />
        资源格式：account_id,resource_id,name,type,region,zone,ip,status,spec,charge_type,expired_at,tags
      </el-alert>
      <el-input v-model="importText" type="textarea" :rows="10" class="mt-12" />
      <div class="import-actions">
        <el-button @click="importVisible = false">取消</el-button>
        <el-button type="primary" :loading="importLoading" @click="submitImport">开始导入</el-button>
      </div>
    </el-dialog>

    <el-dialog append-to-body v-model="testVisible" title="云账号测试" width="560px">
      <el-alert v-if="testError" type="error" :closable="false" show-icon>{{ testError }}</el-alert>
      <el-alert v-if="testSuccess" type="success" :closable="false" show-icon>{{ testSuccess }}</el-alert>
      <div class="test-tip">🚀 系统将真实向云厂商 OpenAPI 发起签名与连通性校验，实时测试 Key 是否可用及账号状态。</div>
      <template #footer>
        <el-button @click="testVisible = false">关闭</el-button>
        <el-button type="primary" :loading="testLoading" @click="submitTest">测试</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { ref, reactive, computed, onMounted, watch } from 'vue'
import axios from 'axios'
import { ElMessage, ElMessageBox } from 'element-plus'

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
  by_category: { ecs: 0, rds: 0, oss: 0, domain: 0, redis: 0, slb: 0, other: 0 },
  expired_count: 0,
  expiring_7_count: 0,
  expiring_30_count: 0,
  alert_count: 0
})

const resourceFilters = reactive({
  account_id: '',
  category: 'all',
  expire_status: '',
  sort: '',
  keyword: ''
})

const loadingAccounts = ref(false)
const loadingResources = ref(false)
const selectedAccounts = ref([])
const selectedResources = ref([])

const importVisible = ref(false)
const importLoading = ref(false)
const importText = ref('')

const testVisible = ref(false)
const testLoading = ref(false)
const testRow = ref(null)
const testError = ref('')
const testSuccess = ref('')

const syncResultVisible = ref(false)
const syncResultData = ref(null)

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
  resourceFilters.expire_status = resourceFilters.expire_status === 'alert' ? '' : 'alert'
  if (resourceFilters.expire_status === 'alert') {
    resourceFilters.sort = 'expired_asc'
  }
}

const fetchAccounts = async () => {
  loadingAccounts.value = true
  try {
    const res = await axios.get('/api/v1/cmdb/cloud/accounts', { headers: headers() })
    if (res.data.code === 0) {
      accounts.value = res.data.data || []
    }
  } catch (error) {
    ElMessage.error(getErrorMessage(error, '加载云账号失败'))
  } finally {
    loadingAccounts.value = false
  }
}

const fetchResources = async () => {
  loadingResources.value = true
  try {
    const res = await axios.get('/api/v1/cmdb/cloud/resources', {
      headers: headers(),
      params: {
        account_id: resourceFilters.account_id,
        category: resourceFilters.category === 'all' ? '' : resourceFilters.category,
        expire_status: resourceFilters.expire_status,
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
        }
      } else {
        resources.value = Array.isArray(resData) ? resData : []
        totalResources.value = resources.value.length
      }
    }
  } catch (error) {
    ElMessage.error(getErrorMessage(error, '加载云资源失败'))
  } finally {
    loadingResources.value = false
  }
}

watch(
  [
    () => resourceFilters.account_id,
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
    const res = await axios.post(`/api/v1/cmdb/cloud/accounts/${row.id}/sync`, {}, { headers: headers(), timeout: 60000 })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '云资产自动发现与同步完成！')
      syncResultData.value = res.data.data || null
      syncResultVisible.value = true
      await fetchAccounts()
      await fetchResources()
    } else {
      ElMessage.error(res.data?.message || '同步失败')
    }
  } catch (err) {
    ElMessage.error(err?.response?.data?.message || '云资产检测与同步异常')
  } finally {
    row.syncing = false
  }
}

const goToSyncedResources = () => {
  syncResultVisible.value = false
  if (syncResultData.value?.account_id) {
    resourceFilters.account_id = syncResultData.value.account_id
  }
  resourceFilters.category = 'all'
  resourceFilters.expire_status = ''
  activeTab.value = 'resources'
  fetchResources()
}

const refreshActive = () => {
  if (activeTab.value === 'accounts') {
    fetchAccounts()
  } else {
    fetchResources()
  }
}

const openCreate = (tab) => {
  isEdit.value = false
  currentId.value = ''
  activeDialog.value = tab
  if (tab === 'accounts') {
    Object.assign(accountForm, {
      name: '',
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
        Object.assign(accountForm, { auth_type: 'ak_sk' }, res.data.data || {})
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
  importVisible.value = true
}

const parseCSV = (text) => {
  const lines = text.split(/\r?\n/).map(l => l.trim()).filter(Boolean)
  if (lines.length === 0) return []
  const delim = lines[0].includes('\t') ? '\t' : ','
  const headersList = lines[0].toLowerCase().split(delim).map(s => s.trim())
  const hasHeader = headersList.includes('name') || headersList.includes('resource_id')
  const start = hasHeader ? 1 : 0
  const cols = hasHeader ? headersList : (activeTab.value === 'accounts'
    ? ['name', 'provider', 'access_key', 'secret_key', 'region', 'status', 'description']
    : ['account_id', 'resource_id', 'name', 'type', 'region', 'zone', 'ip', 'status', 'spec', 'charge_type', 'expired_at', 'tags'])
  return lines.slice(start).map(line => {
    const parts = line.split(delim).map(s => s.trim())
    const obj = {}
    cols.forEach((k, idx) => { obj[k] = parts[idx] || '' })
    return obj
  })
}

const submitImport = async () => {
  const rows = parseCSV(importText.value)
  if (rows.length === 0) {
    ElMessage.warning('请填写导入内容')
    return
  }
  importLoading.value = true
  try {
    for (const row of rows) {
      if (activeTab.value === 'accounts') {
        row.status = row.status !== undefined && row.status !== '' ? Number(row.status) : 1
      } else if (!row.expired_at) {
        delete row.expired_at
      }
      const url = activeTab.value === 'accounts' ? '/api/v1/cmdb/cloud/accounts' : '/api/v1/cmdb/cloud/resources'
      await axios.post(url, row, { headers: headers() })
    }
    ElMessage.success('导入完成')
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
    ? ['name', 'provider', 'region', 'status', 'last_sync_at', 'description']
    : ['category', 'name', 'resource_id', 'region', 'zone', 'public_ip', 'private_ip', 'endpoint', 'spec', 'os_or_engine', 'status', 'charge_type', 'expired_at', 'expire_days', 'remark']
  const rows = (activeTab.value === 'accounts' ? accounts.value : resources.value)
    .map(r => headersArr.map(k => r[k] ?? ''))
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

watch(activeTab, (val) => {
  if (val === 'accounts') {
    fetchAccounts()
  } else {
    fetchResources()
  }
})

onMounted(async () => {
  await fetchAccounts()
  await fetchResources()
})
</script>

<style scoped>
.page-card { max-width: 100%; margin: 0; }
.header { display: flex; justify-content: space-between; align-items: center; gap: 12px; flex-wrap: wrap; }
.title { font-size: 18px; font-weight: 600; }
.desc { color: #909399; margin-top: 4px; font-size: 13px; }
.actions { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.cloud-tabs { margin-top: 8px; }

/* 分类总览卡片 */
.summary-cards {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(132px, 1fr));
  gap: 10px;
  margin-bottom: 14px;
}
.summary-card {
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
  padding: 12px 14px;
  cursor: pointer;
  transition: all 0.2s ease;
}
.summary-card:hover {
  border-color: #38bdf8;
  transform: translateY(-1px);
  box-shadow: 0 4px 12px rgba(15, 23, 42, 0.06);
}
.summary-card.active {
  border-color: #0284c7;
  background: #f0f9ff;
  box-shadow: 0 0 0 1px #0284c7 inset;
}
.summary-card.alert-card.has-alert {
  background: #fef2f2;
  border-color: #fca5a5;
}
.summary-card.alert-card.active {
  border-color: #dc2626;
  background: #fee2e2;
  box-shadow: 0 0 0 1px #dc2626 inset;
}
.card-label {
  font-size: 12px;
  color: #64748b;
  margin-bottom: 4px;
}
.card-value {
  font-size: 22px;
  font-weight: 700;
  color: #0f172a;
  line-height: 1.2;
}
.card-sub {
  font-size: 12px;
  font-weight: 500;
  color: #dc2626;
  margin-left: 4px;
}
.text-primary { color: #0284c7; }
.text-success { color: #16a34a; }
.text-purple { color: #7c3aed; }
.text-cyan { color: #0891b2; }
.text-danger { color: #dc2626; }

.category-bar {
  margin-bottom: 12px;
  overflow-x: auto;
}
.filters {
  display: flex;
  gap: 10px;
  margin-bottom: 14px;
  flex-wrap: wrap;
}
.filters .el-select { width: 200px; }

.res-name { font-weight: 600; color: #0f172a; line-height: 1.4; }
.res-id { font-size: 12px; color: #64748b; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
.ip-line { font-size: 12.5px; line-height: 1.6; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
.ip-badge {
  display: inline-block;
  font-size: 11px;
  padding: 0 4px;
  border-radius: 3px;
  margin-right: 4px;
  font-weight: 600;
}
.ip-badge.pub { background: #dbeafe; color: #1d4ed8; }
.ip-badge.priv { background: #f1f5f9; color: #475569; }
.mono-text { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12.5px; }
.spec-main { font-size: 13px; color: #1e293b; }
.spec-sub { font-size: 12px; color: #64748b; margin-top: 2px; }
.time-text { font-size: 12.5px; color: #475569; }
.warn-hint { color: #d97706; font-size: 12.5px; }

.expire-cell { display: flex; flex-direction: column; align-items: flex-start; gap: 3px; }
.expire-date { font-size: 12.5px; font-weight: 500; color: #334155; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
.expire-none { font-size: 12px; color: #94a3b8; }

.remark-display {
  display: flex;
  align-items: center;
  gap: 6px;
  cursor: pointer;
  padding: 4px 6px;
  border-radius: 4px;
  transition: background 0.15s ease;
  min-height: 28px;
}
.remark-display:hover {
  background: #f1f5f9;
}
.remark-display:hover .remark-edit-icon {
  opacity: 1;
}
.remark-text {
  font-size: 12.5px;
  color: #334155;
  word-break: break-word;
  line-height: 1.4;
}
.remark-placeholder {
  font-size: 12px;
  color: #94a3b8;
}
.remark-edit-icon {
  font-size: 13px;
  color: #0284c7;
  opacity: 0.45;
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
  grid-template-columns: repeat(3, 1fr);
  gap: 10px;
  margin-top: 14px;
}
.sync-count-item {
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 6px;
  padding: 10px 12px;
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 13px;
  color: #475569;
}
.sync-count-item strong {
  font-size: 16px;
  color: #0284c7;
}
.warn-list { margin: 4px 0 0; padding-left: 18px; font-size: 12.5px; }
.mt-12 { margin-top: 12px; }
.mb-12 { margin-bottom: 12px; }
.import-actions { display: flex; justify-content: flex-end; gap: 8px; margin-top: 12px; }
.test-tip { color: #909399; margin-top: 8px; }
.helper-row { margin-top: 6px; color: var(--el-text-color-secondary); font-size: 12px; line-height: 1.4; }
.pagination-wrapper { display: flex; justify-content: flex-end; margin-top: 16px; }
</style>
