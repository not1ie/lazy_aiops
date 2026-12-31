<template>
  <div
    class="cb-dash-root"
    :data-palette="palette"
    :data-theme="isDark ? 'dark' : 'light'"
    v-loading="loading"
  >
    <!-- Soft Corbel Mesh Atmosphere -->
    <div class="cb-mesh" aria-hidden="true"><i /><i /><i /></div>

    <div class="cb-shell">
      <!-- Top Control Bar -->
      <div class="cb-topbar">
        <div class="cb-topbar-left">
          <h1 class="cb-title">运行总览</h1>
          <!-- Segmented Scope Switch -->
          <div class="cb-seg" role="tablist" aria-label="视图维度">
            <span
              class="cb-seg-thumb"
              :style="{ width: `calc((100% - 6px) / 3)`, transform: `translateX(${scopeIdx * 100}%)` }"
            />
            <button
              v-for="s in SCOPES"
              :key="s.id"
              type="button"
              role="tab"
              class="cb-seg-btn"
              :class="{ 'is-on': scope === s.id }"
              @click="scope = s.id"
            >{{ s.label }}</button>
          </div>
          <!-- Corbel 4-Palette Swatch Picker -->
          <div class="cb-palettes" role="radiogroup" aria-label="调色盘">
            <button
              v-for="p in PALETTES"
              :key="p.id"
              type="button"
              role="radio"
              :aria-checked="palette === p.id"
              :title="`调色盘：${p.label}`"
              class="cb-pal-btn"
              :class="{ 'is-on': palette === p.id }"
              @click="setPalette(p.id)"
            >
              <span class="cb-pal-swatch">
                <i v-for="(c, idx) in p.sw" :key="idx" :style="{ background: c }" />
              </span>
              <span class="cb-pal-name">{{ p.label }}</span>
            </button>
          </div>
        </div>

        <div class="cb-topbar-right">
          <div class="cb-live-pill" :title="`实时时钟 ${nowStr}`">
            <span class="cb-ping-dot" aria-hidden="true" />
            <span class="tabular-nums">{{ onlineHostTotal }} 台在线</span>
            <span class="cb-live-sep">·</span>
            <span class="tabular-nums cb-live-time">{{ shortTime }}</span>
          </div>
          <button type="button" class="cb-btn" @click="copyMorningBriefing">
            <el-icon><DocumentCopy /></el-icon>
            <span>今日晨报</span>
          </button>
          <button type="button" class="cb-btn cb-btn-ink" :disabled="expiryNotifyLoading" @click="openExpiryNotifyPreview">
            <el-icon><Bell /></el-icon>
            <span>到期预警</span>
          </button>
          <el-switch v-model="autoRefresh" size="small" active-text="自动" class="cb-auto-sw" />
          <button type="button" class="cb-icon-btn" title="立即刷新" @click="refreshAll">
            <el-icon><Refresh /></el-icon>
          </button>
        </div>
      </div>

      <!-- SQLite Warning -->
      <el-alert
        v-if="isSqlite"
        title="当前系统运行在 SQLite 模式下，生产环境建议迁移至 MySQL / PostgreSQL 以避免高并发写锁。"
        type="warning"
        show-icon
        :closable="false"
        style="border-radius: 14px;"
      />

      <!-- Row 1: 4 Corbel Solid KPI Tiles -->
      <section class="cb-kpi-grid" aria-label="核心运维指标">
        <!-- Tile 1: Sky — Cloud Balance / Total Resources -->
        <article class="cb-tile cb-sky" @click="go('/cmdb/cloud?tab=billing')">
          <div class="cb-tile-head">
            <span>{{ scope === 'hosts' ? '纳管主机总数' : '云账号可用余额' }}</span>
          </div>
          <div class="cb-tile-body">
            <div class="cb-tile-val-col">
              <p class="cb-tile-num tabular-nums">
                <template v-if="scope === 'hosts'">{{ totalHostCount }} <small class="cb-num-unit">台</small></template>
                <template v-else>¥{{ fmtInt(billingQuick.total_balance) }}</template>
              </p>
              <p class="cb-tile-sub">
                <span class="cb-delta" :class="{ 'is-down': billingQuick.total_runway_months > 0 && billingQuick.total_runway_months < 2 }">
                  <template v-if="scope === 'hosts'">在线 {{ onlineHostTotal }} 台</template>
                  <template v-else-if="billingQuick.total_runway_months > 0">可用 {{ billingQuick.total_runway_months }} 个月</template>
                  <template v-else>{{ cloudTotalResources }} 项云资产</template>
                </span>
              </p>
            </div>
            <!-- MiniBars -->
            <div class="cb-mini-bars" aria-hidden="true">
              <span v-for="(h, idx) in miniBarHeights" :key="idx" class="cb-mini-bar-slot">
                <span class="cb-mini-bar-fill" :class="{ 'is-last': idx === miniBarHeights.length - 1 }" :style="{ height: h + '%' }" />
              </span>
            </div>
          </div>
          <div class="cb-tile-foot">查看云账单与余额 →</div>
        </article>

        <!-- Tile 2: Mint — Monthly Cloud Spend / Avg CPU -->
        <article class="cb-tile cb-mint" @click="go(scope === 'hosts' ? '/monitor/hosts' : '/cmdb/cloud')">
          <div class="cb-tile-head">
            <span>{{ scope === 'hosts' ? '集群平均 CPU' : `本月消费 (${billingQuick.current_cycle || '当月'})` }}</span>
          </div>
          <div class="cb-tile-body">
            <div class="cb-tile-val-col">
              <p class="cb-tile-num tabular-nums">
                <template v-if="scope === 'hosts'">{{ (metrics.cpu || 0).toFixed(1) }}%</template>
                <template v-else>¥{{ fmtInt(billingQuick.total_current_spend) }}</template>
              </p>
              <p class="cb-tile-sub">
                <span class="cb-delta" :class="{ 'is-down': (metrics.cpu || 0) > 80 }">
                  {{ scope === 'hosts' ? ((metrics.cpu || 0) > 80 ? '高负载' : '运行平稳') : `共 ${cloudTotalResources} 项资源` }}
                </span>
              </p>
            </div>
            <!-- Spark SVG -->
            <svg viewBox="0 0 84 40" class="cb-spark" aria-hidden="true">
              <path :d="sparkAreaPath" fill="currentColor" fill-opacity="0.16" />
              <path :d="sparkLinePath" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" />
              <circle :cx="sparkEnd[0]" :cy="sparkEnd[1]" r="3" fill="var(--cb-surface)" stroke="currentColor" stroke-width="2.2" />
            </svg>
          </div>
          <div class="cb-tile-foot">{{ scope === 'hosts' ? '进入主机监控 →' : '查看全品类云资源 →' }}</div>
        </article>

        <!-- Tile 3: Lemon — Online Rate / Memory -->
        <article class="cb-tile cb-lemon" @click="go('/host')">
          <div class="cb-tile-head">
            <span>{{ scope === 'cloud' ? '云资源纳管覆盖' : '主机在线率' }}</span>
          </div>
          <div class="cb-tile-body">
            <div class="cb-tile-val-col">
              <p class="cb-tile-num tabular-nums">
                {{ onlineHostTotal }}<span class="cb-num-slash">/{{ totalHostCount }}</span>
              </p>
              <p class="cb-tile-sub">
                <span class="cb-delta" :class="{ 'is-down': offlineHostTotal > 0 }">
                  {{ offlineHostTotal > 0 ? `${offlineHostTotal} 台离线` : '全部在线' }}
                </span>
              </p>
            </div>
            <!-- MiniRing -->
            <div class="cb-mini-ring" aria-hidden="true">
              <svg viewBox="0 0 44 44" class="cb-mini-ring-svg">
                <circle cx="22" cy="22" r="17" fill="none" stroke="var(--cb-well)" stroke-width="5" />
                <circle
                  cx="22" cy="22" r="17" fill="none" stroke="var(--cb-c3)" stroke-width="5"
                  stroke-linecap="round" pathLength="100"
                  :stroke-dasharray="`${onlineRatePct} 100`"
                />
              </svg>
              <b class="cb-mini-ring-txt tabular-nums">{{ onlineRatePct }}%</b>
            </div>
          </div>
          <div class="cb-tile-foot">进入主机资产管理 →</div>
        </article>

        <!-- Tile 4: Coral — Expiry & Alert Risk -->
        <article class="cb-tile cb-coral" @click="go('/cmdb/cloud?tab=resources&expire=alert')">
          <div class="cb-tile-head">
            <span>临期与待处理风险</span>
          </div>
          <div class="cb-tile-body">
            <div class="cb-tile-val-col">
              <p class="cb-tile-num tabular-nums">{{ totalRiskCount }}</p>
              <p class="cb-tile-sub">
                <span class="cb-delta" :class="{ 'is-down': totalRiskCount > 0 }">
                  临期 {{ cloudExpiry.total_alert_count || cloudExpiry.expiring_30_count || 0 }} · 告警 {{ firingAlerts.length }}
                </span>
              </p>
            </div>
            <!-- Equaliser -->
            <div class="cb-eq" aria-hidden="true">
              <span v-for="(v, idx) in eqBars" :key="idx" class="cb-eq-slot">
                <span class="cb-eq-fill" :class="{ 'is-last': idx === eqBars.length - 1 }" :style="{ height: v + '%' }" />
              </span>
            </div>
          </div>
          <div class="cb-tile-foot">处理临期与告警项 →</div>
        </article>
      </section>

      <!-- Row 2: 4-col Ocean Health Gauge + 8-col Interactive Lens Bar Chart -->
      <div class="cb-grid-12">
        <!-- Left 4 cols: Corbel Ocean Gauge Card -->
        <section class="cb-ocean cb-col-4" aria-label="系统综合健康分">
          <div class="cb-card-head">
            <h2>系统综合健康分</h2>
            <span class="cb-grade-chip">Grade {{ healthGrade }}</span>
          </div>

          <div class="cb-gauge-wrap">
            <svg viewBox="0 0 240 136" class="cb-gauge-svg" role="img" :aria-label="`系统健康分 ${healthScore} / 100`">
              <defs>
                <linearGradient id="cbGaugeGrad" x1="0" x2="1" y1="0" y2="0">
                  <stop offset="0%" style="stop-color: var(--cb-c2)" />
                  <stop offset="55%" style="stop-color: var(--cb-c1)" />
                  <stop offset="100%" style="stop-color: var(--cb-c4)" />
                </linearGradient>
              </defs>
              <g>
                <line
                  v-for="(tk, i) in GAUGE_TICKS"
                  :key="i"
                  :x1="tk.x1" :y1="tk.y1" :x2="tk.x2" :y2="tk.y2"
                  stroke="var(--cb-primary)"
                  stroke-width="2"
                  stroke-linecap="round"
                  :style="{ opacity: i <= litTicks ? 0.88 : 0.16, transition: 'opacity 0.25s' }"
                />
              </g>
              <path d="M30 125 A90 90 0 0 1 210 125" fill="none" stroke="var(--cb-well)" stroke-width="16" stroke-linecap="round" />
              <path
                d="M30 125 A90 90 0 0 1 210 125"
                fill="none"
                stroke="url(#cbGaugeGrad)"
                stroke-width="16"
                stroke-linecap="round"
                pathLength="100"
                :stroke-dasharray="`${healthScore} 100`"
                style="transition: stroke-dasharray 0.7s cubic-bezier(0.16, 1, 0.3, 1)"
              />
              <circle :cx="knobPos.x" :cy="knobPos.y" r="10" fill="var(--cb-surface)" stroke="var(--cb-primary)" stroke-width="3" style="transition: all 0.7s cubic-bezier(0.16, 1, 0.3, 1)" />
              <circle :cx="knobPos.x" :cy="knobPos.y" r="4" fill="var(--cb-primary)" style="transition: all 0.7s cubic-bezier(0.16, 1, 0.3, 1)" />
            </svg>
            <div class="cb-gauge-center">
              <div class="cb-gauge-num-row">
                <b class="cb-gauge-num tabular-nums">{{ healthScore }}</b>
                <span class="cb-delta" :class="{ 'is-down': healthScore < 75 }">
                  {{ healthScore >= 90 ? '健康' : healthScore >= 75 ? '良好' : '需关注' }}
                </span>
              </div>
              <small class="cb-faint">满分 100 分</small>
            </div>
          </div>

          <div class="cb-gauge-note">
            <h3>{{ healthHeadline }}</h3>
            <p class="cb-muted">{{ healthSubtext }}</p>
          </div>

          <div class="cb-ocean-metrics">
            <div class="cb-om-item">
              <span class="cb-faint">内存均值</span>
              <b class="tabular-nums">{{ (metrics.memory || 0).toFixed(1) }}%</b>
            </div>
            <div class="cb-om-item">
              <span class="cb-faint">磁盘均值</span>
              <b class="tabular-nums">{{ (metrics.disk || 0).toFixed(1) }}%</b>
            </div>
            <div class="cb-om-item">
              <span class="cb-faint">容器 / K8s</span>
              <b class="tabular-nums">{{ dockerHosts.length }} / {{ k8sClusters.length }}</b>
            </div>
          </div>

          <button type="button" class="cb-ocean-link" @click="go('/monitor/hosts')">
            查看全站主机与巡检详情 →
          </button>
        </section>

        <!-- Right 8 cols: Corbel Interactive Travelling-Lens Bar Chart -->
        <section class="cb-pane cb-col-8" aria-label="负载与账单趋势">
          <div class="cb-card-head">
            <div class="cb-head-title-group">
              <h2>{{ chartMode === 'hosts' ? '纳管主机实时负载分布' : '月度云账单消费趋势' }}</h2>
              <span class="cb-faint cb-head-sub">{{ chartSummaryText }}</span>
            </div>
            <div class="cb-seg is-sm" role="tablist">
              <span
                class="cb-seg-thumb"
                :style="{ width: 'calc((100% - 6px) / 2)', transform: `translateX(${chartMode === 'hosts' ? 0 : 100}%)` }"
              />
              <button type="button" class="cb-seg-btn" :class="{ 'is-on': chartMode === 'hosts' }" @click="switchChartMode('hosts')">主机负载</button>
              <button type="button" class="cb-seg-btn" :class="{ 'is-on': chartMode === 'billing' }" @click="switchChartMode('billing')">云账单</button>
            </div>
          </div>

          <div class="cb-chart-stage" v-if="chartBars.length > 0">
            <div class="cb-chart-plot">
              <!-- Y-axis gridlines -->
              <div class="cb-y-grid" aria-hidden="true">
                <div v-for="(tick, idx) in chartYTicks" :key="idx" class="cb-y-row">
                  <span class="cb-y-label tabular-nums">{{ tick }}</span>
                  <i class="cb-y-line" />
                </div>
              </div>

              <!-- Dashed average line -->
              <div
                class="cb-avg-line"
                :style="{ top: `${(1 - chartAvg / chartMax) * 100}%` }"
                aria-hidden="true"
              >
                <span class="cb-avg-tag tabular-nums">均值 {{ chartMode === 'hosts' ? `${chartAvg.toFixed(0)}%` : `¥${fmtInt(chartAvg)}` }}</span>
              </div>

              <!-- Columns & Travelling Lens -->
              <div
                class="cb-cols"
                :style="{ gridTemplateColumns: `repeat(${chartBars.length}, minmax(0, 1fr))` }"
                @mouseleave="activeBarIdx = pinnedBarIdx"
              >
                <!-- Travelling Lens -->
                <div
                  class="cb-lens-track"
                  :style="{
                    width: `calc(100% / ${chartBars.length})`,
                    transform: `translateX(${activeBarIdx * 100}%)`
                  }"
                  aria-hidden="true"
                >
                  <span class="cb-lens-col">
                    <span
                      class="cb-lens"
                      :style="{ transform: `translateY(${barFillY(chartBars[activeBarIdx]?.value || 0)}%)` }"
                    >
                      <span class="cb-lens-cap" />
                    </span>
                  </span>
                </div>

                <!-- Individual Hatch Bars -->
                <button
                  v-for="(bar, idx) in chartBars"
                  :key="bar.key"
                  type="button"
                  class="cb-col-btn"
                  @mouseenter="activeBarIdx = idx"
                  @focus="activeBarIdx = idx"
                  @click="pinnedBarIdx = idx; activeBarIdx = idx"
                >
                  <span class="cb-bar-slot">
                    <span
                      class="cb-hatch"
                      :style="{ transform: `translateY(${barFillY(bar.value)}%)` }"
                    />
                  </span>
                  <span class="cb-x-label" :class="{ 'is-on': idx === activeBarIdx }" :title="bar.fullLabel">
                    {{ bar.label }}
                  </span>
                </button>

                <!-- Floating Tooltip Riding with Lens -->
                <div
                  v-if="chartBars[activeBarIdx]"
                  class="cb-tip-anchor"
                  :style="{
                    width: `calc(100% / ${chartBars.length})`,
                    transform: `translate(${activeBarIdx * 100}%, ${Math.max(-6, (barFillY(chartBars[activeBarIdx].value) / 100) * 218 - 88)}px)`
                  }"
                >
                  <div
                    class="cb-tip"
                    :style="{ transform: `translateX(-${12 + (activeBarIdx / Math.max(1, chartBars.length - 1)) * 76}%)` }"
                  >
                    <div class="cb-tip-head">{{ chartBars[activeBarIdx].fullLabel }}</div>
                    <dl class="cb-tip-dl">
                      <div v-for="(row, ri) in chartBars[activeBarIdx].details" :key="ri">
                        <dt>{{ row.k }}</dt>
                        <dd :class="row.cls">{{ row.v }}</dd>
                      </div>
                    </dl>
                  </div>
                </div>
              </div>
            </div>
          </div>
          <div v-else class="cb-empty-chart">
            暂无{{ chartMode === 'hosts' ? '主机监控采集' : '月度账单' }}数据
          </div>
        </section>
      </div>

      <!-- Row 3: 7-col Ops Radar & Tables + 5-col Multi-Cloud Donut -->
      <div class="cb-grid-12">
        <!-- Left 7 cols: Tabbed Ops Matrix (Expiry / SRE / Hosts / Alerts) -->
        <section class="cb-pane cb-col-7" aria-label="运维实时态势">
          <div class="cb-card-head">
            <div class="cb-seg is-sm" role="tablist">
              <span
                class="cb-seg-thumb"
                :style="{ width: 'calc((100% - 6px) / 4)', transform: `translateX(${bottomTabIdx * 100}%)` }"
              />
              <button
                v-for="t in BOTTOM_TABS"
                :key="t.id"
                type="button"
                class="cb-seg-btn"
                :class="{ 'is-on': bottomTab === t.id }"
                @click="bottomTab = t.id"
              >{{ t.label }}</button>
            </div>
            <button type="button" class="cb-link-btn" @click="goBottomTabTarget">查看全部 →</button>
          </div>

          <!-- Tab 1: Cloud Expiring Soon -->
          <div v-if="bottomTab === 'expiry'" class="cb-list-body">
            <div v-if="cloudExpiry.urgent_items && cloudExpiry.urgent_items.length > 0" class="cb-expiry-list">
              <div
                v-for="item in cloudExpiry.urgent_items.slice(0, 6)"
                :key="item.id"
                class="cb-row cb-expiry-row"
                @click="go(`/cmdb/cloud?tab=resources&keyword=${encodeURIComponent(item.name)}`)"
              >
                <span class="cb-type-chip">{{ (item.category || item.type || 'CLOUD').toUpperCase() }}</span>
                <div class="cb-row-main">
                  <b>{{ item.name }}</b>
                  <small class="cb-faint">{{ item.project || item.remark || '未归类项目' }}</small>
                </div>
                <span class="cb-faint font-mono cb-date-col">{{ String(item.expired_at || '').slice(0, 10) }}</span>
                <span class="cb-days-pill" :class="(item.expire_days ?? 99) <= 7 ? 'is-red' : 'is-amber'">
                  {{ (item.expire_days ?? 0) < 0 ? `已过期 ${Math.abs(item.expire_days)}天` : (item.expire_days === 0 ? '今日到期' : `剩余 ${item.expire_days}天`) }}
                </span>
              </div>
            </div>
            <div v-else class="cb-all-good">当前 30 天内无高危到期云资源，续费状态健康。</div>
          </div>

          <!-- Tab 2: SRE Radar Heatmap Tiles -->
          <div v-else-if="bottomTab === 'sre'" class="cb-sre-grid">
            <button
              v-for="it in sreRadar.items"
              :key="it.key"
              type="button"
              class="cb-sre-cell"
              :class="{ 'has-risk': it.count > 0 }"
              :title="it.detail"
              @click="go(it.path)"
            >
              <span class="cb-sre-label">{{ it.title }}</span>
              <b class="cb-sre-val tabular-nums">{{ it.count }}</b>
            </button>
            <div v-if="!sreRadar.items || sreRadar.items.length === 0" class="cb-all-good">暂无巡检待办数据</div>
          </div>

          <!-- Tab 3: Live SSH / Agent Hosts -->
          <div v-else-if="bottomTab === 'hosts'" class="cb-list-body">
            <div v-if="liveHostRows.length > 0" class="cb-host-table">
              <div class="cb-ht-head">
                <span>主机节点</span>
                <span class="text-right">CPU</span>
                <span class="text-right">内存</span>
                <span class="text-right">磁盘</span>
                <span class="text-right">状态</span>
              </div>
              <div
                v-for="h in liveHostRows.slice(0, 6)"
                :key="h.host_id || h.ip || h.hostname"
                class="cb-row cb-ht-row"
                @click="go('/monitor/hosts')"
              >
                <div class="cb-ht-name">
                  <span class="cb-status-dot" :class="h.status === 'online' ? 'is-up' : 'is-down'" />
                  <b :title="h.hostname || h.ip">{{ h.hostname || h.ip }}</b>
                </div>
                <span class="text-right tabular-nums" :class="metricTone(h.cpu, 80, 60)">{{ Number(h.cpu || 0).toFixed(1) }}%</span>
                <span class="text-right tabular-nums" :class="metricTone(h.memory, 85, 70)">{{ Number(h.memory || 0).toFixed(0) }}%</span>
                <span class="text-right tabular-nums" :class="metricTone(h.disk, 85, 70)">{{ Number(h.disk || 0).toFixed(0) }}%</span>
                <span class="text-right">
                  <span class="cb-pill-mini" :class="h.status === 'online' ? 'is-up' : 'is-down'">
                    {{ h.status === 'online' ? '在线' : '离线' }}
                  </span>
                </span>
              </div>
            </div>
            <div v-else class="cb-all-good">暂无纳管主机指标，前往主机管理接入。</div>
          </div>

          <!-- Tab 4: Firing Alerts -->
          <div v-else class="cb-list-body">
            <div v-if="firingAlerts.length > 0" class="cb-expiry-list">
              <div
                v-for="a in firingAlerts.slice(0, 6)"
                :key="a.id"
                class="cb-row cb-expiry-row"
                @click="go('/alert/events')"
              >
                <span class="cb-days-pill" :class="a.severity === 'critical' ? 'is-red' : 'is-amber'">
                  {{ a.severity === 'critical' ? '严重' : '警告' }}
                </span>
                <div class="cb-row-main">
                  <b>{{ a.rule_name || a.alert_name }}</b>
                  <small class="cb-faint">{{ a.target }}</small>
                </div>
                <span class="cb-faint cb-date-col">{{ fmtRel(a.fired_at || a.created_at) }}</span>
              </div>
            </div>
            <div v-else class="cb-all-good">当前无活跃告警，所有核心业务稳定运行。</div>
          </div>
        </section>

        <!-- Right 5 cols: Corbel Interactive Multi-Cloud Donut -->
        <section class="cb-pane cb-col-5" aria-label="多云资产分布">
          <div class="cb-card-head">
            <h2>多云资产分布</h2>
            <button type="button" class="cb-link-btn" @click="go('/cmdb/cloud')">云资源 →</button>
          </div>

          <div class="cb-donut-layout">
            <div class="cb-donut-left">
              <p class="cb-donut-total tabular-nums">{{ cloudTotalResources }}</p>
              <p class="cb-faint cb-donut-sub">全账号同步云资产</p>
              <ul class="cb-donut-legend">
                <li v-for="(part, idx) in donutParts" :key="part.key">
                  <button
                    type="button"
                    class="cb-legend-btn"
                    :class="{ 'is-dim': donutFocus >= 0 && donutFocus !== idx }"
                    @mouseenter="donutFocus = idx"
                    @mouseleave="donutFocus = -1"
                    @click="go(`/cmdb/cloud?tab=resources&category=${part.key}`)"
                  >
                    <i class="cb-legend-dot" :style="{ background: `var(--cb-c${(idx % 5) + 1})` }" />
                    <span class="cb-legend-name">{{ part.label }}</span>
                    <b class="tabular-nums">{{ part.value }}</b>
                  </button>
                </li>
              </ul>
            </div>

            <div class="cb-donut-ring">
              <svg viewBox="0 0 160 160" class="cb-donut-svg" role="img" aria-label="多云资产分类占比">
                <circle cx="80" cy="80" r="60" fill="none" stroke="var(--cb-well)" stroke-width="20" />
                <circle
                  v-for="(seg, idx) in donutSegments"
                  :key="seg.key"
                  cx="80" cy="80" r="60" fill="none" stroke-width="20"
                  :stroke="`var(--cb-c${(idx % 5) + 1})`"
                  pathLength="100"
                  :stroke-dasharray="`${Math.max(0, seg.len - 1.4)} 100`"
                  :transform="`rotate(${-90 + (seg.start + 0.7) * 3.6} 80 80)`"
                  class="cb-donut-arc"
                  :style="{
                    opacity: donutFocus < 0 || donutFocus === idx ? 1 : 0.28,
                    strokeWidth: donutFocus === idx ? 23 : 20
                  }"
                  @mouseenter="donutFocus = idx"
                  @mouseleave="donutFocus = -1"
                  @click="go(`/cmdb/cloud?tab=resources&category=${seg.key}`)"
                />
              </svg>
              <div class="cb-donut-center">
                <b class="tabular-nums">{{ donutCenterPct }}%</b>
                <small class="cb-faint">{{ donutCenterLabel }}</small>
              </div>
            </div>
          </div>
        </section>
      </div>
    </div>

    <!-- Expiry Notification Preview Dialog -->
    <el-dialog append-to-body v-model="expiryNotifyVisible" title="资产到期预警推送（钉钉 / 飞书 / 企微）" width="660px">
      <el-alert
        type="info"
        :closable="false"
        show-icon
        :title="`已汇总未来 30 天内 ${expiryNotifyData.alert_count || 0} 项临期资产，检测到 ${expiryNotifyData.channels_found || 0} 个已启用通知渠道。`"
        style="margin-bottom: 12px;"
      />
      <el-input v-model="expiryNotifyData.preview_markdown" type="textarea" :rows="11" readonly />
      <template #footer>
        <el-button @click="copyExpiryMarkdown">复制续费文案</el-button>
        <el-button @click="go('/notify/channels')">配置通知渠道</el-button>
        <el-button type="primary" :loading="expiryNotifySending" @click="sendExpiryNotifyNow">立即推送通知</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { ref, reactive, computed, onMounted, onUnmounted } from 'vue'
import { useRouter } from 'vue-router'
import axios from 'axios'
import { ElMessage } from 'element-plus'
import { useTheme } from '@/utils/theme'

const router = useRouter()
const { isDark } = useTheme()

const authHeaders = () => ({ Authorization: 'Bearer ' + localStorage.getItem('token') })

/* ── Corbel Palettes & UI State ── */
const PALETTES = [
  { id: 'mono', label: 'Mono', sw: ['#121212', '#ffffff', '#e2e2de', '#a6a6a1'] },
  { id: 'pastel', label: 'Pastel', sw: ['#a9d2f1', '#a7e1ca', '#f1e08f', '#f6b4a3'] },
  { id: 'ocean', label: 'Ocean', sw: ['#173f5f', '#9fcbef', '#9fdce0', '#8fc6d6'] },
  { id: 'sage', label: 'Sage', sw: ['#234a3a', '#bfe0c4', '#ece2a8', '#e9c9a7'] },
]
const palette = ref(localStorage.getItem('lazyops_corbel_palette') || 'mono')
const setPalette = (p) => {
  palette.value = p
  localStorage.setItem('lazyops_corbel_palette', p)
}

const SCOPES = [
  { id: 'all', label: '总览' },
  { id: 'cloud', label: '云资源' },
  { id: 'hosts', label: '纳管主机' },
]
const scope = ref('all')
const scopeIdx = computed(() => Math.max(0, SCOPES.findIndex((s) => s.id === scope.value)))

const BOTTOM_TABS = [
  { id: 'expiry', label: '临期云资产' },
  { id: 'sre', label: 'SRE 巡检' },
  { id: 'hosts', label: '主机负载' },
  { id: 'alerts', label: '活跃告警' },
]
const bottomTab = ref('expiry')
const bottomTabIdx = computed(() => Math.max(0, BOTTOM_TABS.findIndex((t) => t.id === bottomTab.value)))

const chartMode = ref('hosts')
const pinnedBarIdx = ref(0)
const activeBarIdx = ref(0)
const donutFocus = ref(-1)

/* ── Real LazyOps Backend Data ── */
const loading = ref(false)
const autoRefresh = ref(true)
const nowStr = ref('')
const shortTime = ref('')
let clockTimer = null
let refreshTimer = null

const summary = reactive({
  hostOnline: 0,
  hostOffline: 0,
  hostStale: 0,
  k8sTotal: 0,
  dockerTotal: 0,
  dockerOnline: 0,
  dockerOffline: 0,
  alertOpen: 0,
})
const metrics = reactive({ cpu: 0, memory: 0, disk: 0 })
const agents = ref([])
const sshHosts = ref([])
const firingAlerts = ref([])
const metricHistory = ref([])
const dockerHosts = ref([])
const k8sClusters = ref([])
const quality = ref({ trust_score: 96, trust_grade: 'A', summary: '', action_hints: [] })
const isSqlite = ref(false)
const sreRadar = ref({ total_risks: 0, items: [], briefing_markdown: '' })
const cloudExpiry = ref({
  total_resources: 0,
  expired_count: 0,
  expiring_7_count: 0,
  expiring_30_count: 0,
  total_alert_count: 0,
  ssl_expiring_count: 0,
  urgent_items: [],
})
const billingQuick = ref({
  loaded: false,
  total_balance: 0,
  total_runway_months: 0,
  total_current_spend: 0,
  current_cycle: '',
  monthly_trend: [],
})
const cloudByCategory = ref({ ecs: 0, rds: 0, slb: 0, oss: 0, domain: 0, redis: 0, ssl: 0 })

const expiryNotifyVisible = ref(false)
const expiryNotifyLoading = ref(false)
const expiryNotifySending = ref(false)
const expiryNotifyData = ref({ preview_markdown: '', alert_count: 0, channels_found: 0 })

/* ── Computed Metrics & Visualizations ── */
const fmtInt = (v) => Math.round(Number(v || 0)).toLocaleString('zh-CN')

const liveHostRows = computed(() => {
  if (sshHosts.value.length > 0) return sshHosts.value
  return agents.value
})

const totalHostCount = computed(() => {
  const s = summary.hostOnline + summary.hostOffline + summary.hostStale
  return Math.max(s, liveHostRows.value.length)
})

const onlineHostTotal = computed(() => {
  if (sshHosts.value.length > 0) {
    return sshHosts.value.filter((h) => h.status === 'online').length
  }
  return summary.hostOnline
})

const offlineHostTotal = computed(() => Math.max(0, totalHostCount.value - onlineHostTotal.value))

const onlineRatePct = computed(() => {
  if (!totalHostCount.value) return 100
  return Math.round((onlineHostTotal.value / totalHostCount.value) * 100)
})

const cloudTotalResources = computed(() => {
  const sum = Object.values(cloudByCategory.value).reduce((a, b) => a + Number(b || 0), 0)
  return sum || cloudExpiry.value.total_resources || 0
})

const totalRiskCount = computed(() => {
  return (cloudExpiry.value.total_alert_count || cloudExpiry.value.expiring_30_count || 0) + firingAlerts.value.length
})

const healthScore = computed(() => {
  let score = Number(quality.value.trust_score || 95)
  if (offlineHostTotal.value > 0) score -= Math.min(18, offlineHostTotal.value * 4)
  if (firingAlerts.value.length > 0) score -= Math.min(20, firingAlerts.value.length * 5)
  if ((cloudExpiry.value.expired_count || 0) > 0) score -= 12
  else if ((cloudExpiry.value.expiring_7_count || 0) > 0) score -= 6
  return Math.max(20, Math.min(100, Math.round(score)))
})

const healthGrade = computed(() => {
  const s = healthScore.value
  if (s >= 90) return 'A'
  if (s >= 80) return 'B'
  if (s >= 65) return 'C'
  return 'D'
})

const healthHeadline = computed(() => {
  if (healthScore.value >= 90) return '全站运行状态优秀'
  if (healthScore.value >= 75) return '整体稳定，有少量待关注项'
  return '存在高优风险，建议立即排查'
})

const healthSubtext = computed(() => {
  const parts = []
  if (offlineHostTotal.value > 0) parts.push(`${offlineHostTotal.value} 台主机离线`)
  if ((cloudExpiry.value.expiring_7_count || 0) > 0) parts.push(`${cloudExpiry.value.expiring_7_count} 项资源 7 天内到期`)
  if (firingAlerts.value.length > 0) parts.push(`${firingAlerts.value.length} 条活跃告警`)
  return parts.length ? `当前需重点关注：${parts.join('、')}。` : '所有核心纳管主机、云资产与告警通道运行健康。'
})

/* Corbel 31-tick Semi-Circle Gauge */
const GAUGE_TICKS = Array.from({ length: 31 }, (_, i) => {
  const a = Math.PI - (i / 30) * Math.PI
  const r1 = 104
  const r2 = i % 5 === 0 ? 113 : 109
  return {
    x1: 120 + r1 * Math.cos(a),
    y1: 125 - r1 * Math.sin(a),
    x2: 120 + r2 * Math.cos(a),
    y2: 125 - r2 * Math.sin(a),
  }
})
const litTicks = computed(() => Math.round((healthScore.value / 100) * 30))
const knobPos = computed(() => {
  const a = Math.PI - (healthScore.value / 100) * Math.PI
  return { x: 120 + 90 * Math.cos(a), y: 125 - 90 * Math.sin(a) }
})

/* KPI Mini Visualizations */
const miniBarHeights = computed(() => {
  const trend = billingQuick.value.monthly_trend || []
  if (trend.length >= 3) {
    const vals = trend.slice(-3).map((x) => Number(x.amount ?? x.total ?? x.spend ?? 0))
    const m = Math.max(...vals, 1)
    return vals.map((v) => Math.max(22, Math.round((v / m) * 92)))
  }
  return [46, 68, 86]
})

const sparkPts = computed(() => {
  const vals = metricHistory.value.length >= 4
    ? metricHistory.value.slice(-8).map((m) => Number(m.cpu_usage || 0))
    : [18, 24, 21, 32, 28, 36, 31, Math.max(12, metrics.cpu || 26)]
  const lo = Math.min(...vals) * 0.85
  const hi = Math.max(...vals, lo + 1)
  return vals.map((v, i) => [4 + i * (76 / Math.max(1, vals.length - 1)), 34 - ((v - lo) / (hi - lo)) * 26])
})
const sparkLinePath = computed(() => sparkPts.value.map(([x, y], i) => `${i ? 'L' : 'M'}${x.toFixed(1)} ${y.toFixed(1)}`).join(' '))
const sparkAreaPath = computed(() => `${sparkLinePath.value} L80 40 L4 40 Z`)
const sparkEnd = computed(() => sparkPts.value[sparkPts.value.length - 1] || [80, 20])

const eqBars = computed(() => {
  const base = [36, 52, 44, 68, 58, 76, 62, 84, 70, 92]
  if (totalRiskCount.value === 0) return [24, 30, 28, 36, 32, 40, 35, 42, 38, 46]
  return base
})

/* Travelling-Lens Bar Chart (Hosts Load OR Monthly Cloud Billing) */
const chartBars = computed(() => {
  if (chartMode.value === 'billing') {
    const trend = billingQuick.value.monthly_trend || []
    return trend.slice(-12).map((item, idx) => {
      const amt = Number(item.amount ?? item.total ?? item.spend ?? 0)
      const cyc = String(item.cycle || item.month || `M${idx + 1}`)
      return {
        key: cyc,
        label: cyc.slice(-5),
        fullLabel: `${cyc} 账单`,
        value: amt,
        details: [
          { k: '月消费', v: `¥${fmtInt(amt)}` },
          { k: '统计口径', v: '全云账号汇总' },
        ],
      }
    })
  }
  const rows = liveHostRows.value.slice(0, 12)
  return rows.map((h, idx) => {
    const mem = Number(h.memory || 0)
    const cpu = Number(h.cpu || 0)
    const disk = Number(h.disk || 0)
    const nm = h.hostname || h.ip || `Host-${idx + 1}`
    return {
      key: h.host_id || nm,
      label: nm.length > 7 ? nm.slice(0, 6) + '…' : nm,
      fullLabel: nm,
      value: Math.round(mem),
      details: [
        { k: '内存', v: `${mem.toFixed(1)}%`, cls: mem >= 85 ? 'is-down' : 'is-up' },
        { k: 'CPU', v: `${cpu.toFixed(1)}%` },
        { k: '磁盘', v: `${disk.toFixed(0)}%`, cls: disk >= 85 ? 'is-down' : '' },
      ],
    }
  })
})

const chartMax = computed(() => {
  if (chartMode.value === 'hosts') return 100
  const top = Math.max(...chartBars.value.map((b) => b.value), 1000) * 1.12
  return Math.ceil(top / 1000) * 1000
})

const chartAvg = computed(() => {
  if (!chartBars.value.length) return 0
  return chartBars.value.reduce((s, b) => s + b.value, 0) / chartBars.value.length
})

const chartYTicks = computed(() => {
  const m = chartMax.value
  return [1, 0.75, 0.5, 0.25, 0].map((r) => {
    const v = m * r
    if (chartMode.value === 'hosts') return `${Math.round(v)}%`
    return v < 1 ? '¥0' : `¥${(v / 1000).toFixed(0)}k`
  })
})

const chartSummaryText = computed(() => {
  if (chartMode.value === 'billing') {
    const sum = chartBars.value.reduce((s, b) => s + b.value, 0)
    return `近 ${chartBars.value.length} 期累计 ¥${fmtInt(sum)}`
  }
  return `展示前 ${chartBars.value.length} 台纳管主机内存负载（悬停或点击查看详情）`
})

const barFillY = (val) => (1 - Math.min(1, Math.max(0.04, val / Math.max(1, chartMax.value)))) * 100

const switchChartMode = (m) => {
  chartMode.value = m
  const idx = Math.max(0, chartBars.value.length - 1)
  pinnedBarIdx.value = idx
  activeBarIdx.value = idx
}

/* Interactive Multi-Cloud Donut */
const donutParts = computed(() => {
  const c = cloudByCategory.value
  const list = [
    { key: 'ecs', label: 'ECS 云服务器', value: Number(c.ecs || 0) },
    { key: 'slb', label: 'SLB 负载均衡', value: Number(c.slb || 0) },
    { key: 'oss', label: 'OSS 对象存储', value: Number(c.oss || 0) },
    { key: 'domain', label: '域名资产', value: Number(c.domain || 0) },
    { key: 'rds', label: 'RDS 数据库', value: Number(c.rds || 0) },
    { key: 'ssl', label: 'SSL 证书', value: Number(c.ssl || 0) },
    { key: 'redis', label: 'Redis 缓存', value: Number(c.redis || 0) },
  ].filter((x) => x.value > 0)
  return list.sort((a, b) => b.value - a.value).slice(0, 5)
})

const donutTotal = computed(() => donutParts.value.reduce((s, p) => s + p.value, 0) || 1)

const donutSegments = computed(() => {
  let acc = 0
  return donutParts.value.map((p) => {
    const len = (p.value / donutTotal.value) * 100
    const seg = { ...p, start: acc, len }
    acc += len
    return seg
  })
})

const donutCenterItem = computed(() => {
  if (donutFocus.value >= 0 && donutParts.value[donutFocus.value]) return donutParts.value[donutFocus.value]
  return donutParts.value[0] || { label: '云资产', value: 0 }
})
const donutCenterPct = computed(() => Math.round((donutCenterItem.value.value / donutTotal.value) * 100))
const donutCenterLabel = computed(() => donutCenterItem.value.label)

/* ── Helpers & Actions ── */
const go = (p) => router.push(p)
const goBottomTabTarget = () => {
  if (bottomTab.value === 'expiry') go('/cmdb/cloud?tab=resources&expire=alert')
  else if (bottomTab.value === 'hosts') go('/monitor/hosts')
  else if (bottomTab.value === 'alerts') go('/alert/events')
  else go('/ops/timeline')
}
const metricTone = (v, hi, mid) => (Number(v || 0) >= hi ? 'is-down-txt' : Number(v || 0) >= mid ? 'is-warn-txt' : '')
const fmtRel = (v) => {
  if (!v) return ''
  const d = Math.floor((Date.now() - new Date(v).getTime()) / 1000)
  if (d < 60) return '刚刚'
  if (d < 3600) return `${Math.floor(d / 60)}分钟前`
  if (d < 86400) return `${Math.floor(d / 3600)}小时前`
  return `${Math.floor(d / 86400)}天前`
}

const updateClock = () => {
  const n = new Date()
  const pad = (x) => String(x).padStart(2, '0')
  nowStr.value = `${n.getFullYear()}/${n.getMonth() + 1}/${n.getDate()} ${pad(n.getHours())}:${pad(n.getMinutes())}:${pad(n.getSeconds())}`
  shortTime.value = `${pad(n.getHours())}:${pad(n.getMinutes())}`
}

const copyMorningBriefing = async () => {
  const txt = sreRadar.value?.briefing_markdown || ''
  if (!txt) {
    ElMessage.info('正在汇总今日晨报，请稍后再试')
    return
  }
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(txt)
    } else {
      const ta = document.createElement('textarea')
      ta.value = txt
      ta.style.position = 'fixed'
      ta.style.opacity = '0'
      document.body.appendChild(ta)
      ta.select()
      document.execCommand('copy')
      document.body.removeChild(ta)
    }
    ElMessage.success('已复制今日 SRE 巡检晨报')
  } catch {
    ElMessage.warning('复制失败，请手动复制')
  }
}

const openExpiryNotifyPreview = async () => {
  expiryNotifyLoading.value = true
  try {
    const res = await axios.post('/api/v1/cmdb/cloud/expiring-notify', { days: 30, dry_run: true }, { headers: authHeaders() })
    if (res.data?.code === 0 && res.data.data) {
      expiryNotifyData.value = res.data.data
      expiryNotifyVisible.value = true
    }
  } catch (e) {
    ElMessage.error(e?.response?.data?.message || '生成到期预警预览失败')
  } finally {
    expiryNotifyLoading.value = false
  }
}

const copyExpiryMarkdown = async () => {
  try {
    await navigator.clipboard.writeText(expiryNotifyData.value.preview_markdown || '')
    ElMessage.success('已复制续费预警文案')
  } catch {
    ElMessage.warning('请手动选中文本框内容复制')
  }
}

const sendExpiryNotifyNow = async () => {
  expiryNotifySending.value = true
  try {
    const res = await axios.post('/api/v1/cmdb/cloud/expiring-notify', { days: 30, dry_run: false }, { headers: authHeaders() })
    if (res.data?.code === 0) {
      ElMessage.success(res.data.message || '推送完成')
      if (res.data.data) expiryNotifyData.value = res.data.data
    }
  } catch (e) {
    ElMessage.error(e?.response?.data?.message || '推送失败')
  } finally {
    expiryNotifySending.value = false
  }
}

/* ── Data Loaders ── */
const fetchAll = async () => {
  loading.value = true
  const h = authHeaders()
  try {
    const [ovRes, sreRes, expRes, billRes, sshRes, resListRes] = await Promise.all([
      axios.get('/api/v1/dashboard/overview', { headers: h }).catch(() => null),
      axios.get('/api/v1/dashboard/sre-radar', { headers: h }).catch(() => null),
      axios.get('/api/v1/cmdb/cloud/expiring-summary', { headers: h, params: { days: 30, limit: 8 } }).catch(() => null),
      axios.get('/api/v1/cmdb/cloud/billing-analysis', { headers: h }).catch(() => null),
      axios.get('/api/v1/monitor/hosts/ssh-metrics', { headers: h }).catch(() => null),
      axios.get('/api/v1/cmdb/cloud/resources', { headers: h, params: { page: 1, page_size: 500 } }).catch(() => null),
    ])

    if (ovRes?.data?.data) {
      const d = ovRes.data.data
      if (d.summary) {
        summary.hostOnline = d.summary.host_online || 0
        summary.hostOffline = d.summary.host_offline || 0
        summary.hostStale = d.summary.host_stale || 0
        summary.k8sTotal = d.summary.k8s_total || 0
        summary.dockerTotal = d.summary.docker_total || 0
        summary.dockerOnline = d.summary.docker_online || 0
        summary.dockerOffline = d.summary.docker_offline || 0
        summary.alertOpen = d.summary.alert_open || 0
      }
      if (d.quality) quality.value = d.quality
      isSqlite.value = !!d.is_sqlite
      if (d.snapshots) {
        agents.value = d.snapshots.agents || []
        firingAlerts.value = (d.snapshots.alerts || []).filter((a) => a.status === 0)
        metricHistory.value = d.snapshots.metric_history || []
        dockerHosts.value = d.snapshots.docker_hosts || []
        k8sClusters.value = d.snapshots.k8s_clusters || []
        if (d.snapshots.metrics) {
          metrics.cpu = d.snapshots.metrics.cpu || 0
          metrics.memory = d.snapshots.metrics.memory || 0
          metrics.disk = d.snapshots.metrics.disk || 0
        }
      }
    }

    if (sreRes?.data?.code === 0 && sreRes.data.data) {
      sreRadar.value = sreRes.data.data
    }

    if (expRes?.data?.code === 0 && expRes.data.data) {
      cloudExpiry.value = expRes.data.data
    }

    if (billRes?.data?.code === 0 && billRes.data.data) {
      const bd = billRes.data.data
      billingQuick.value = {
        loaded: true,
        total_balance: bd.total_balance || 0,
        total_runway_months: bd.total_runway_months || 0,
        total_current_spend: bd.current_month_total ?? bd.current_month_spend ?? 0,
        current_cycle: bd.current_cycle || '',
        monthly_trend: bd.monthly_trend || bd.trend || [],
      }
    }

    if (sshRes?.data?.code === 0 && sshRes.data.data) {
      const list = sshRes.data.data.hosts || []
      sshHosts.value = list
      const online = list.filter((x) => x.status === 'online')
      if (online.length > 0) {
        metrics.cpu = online.reduce((s, x) => s + Number(x.cpu || 0), 0) / online.length
        metrics.memory = online.reduce((s, x) => s + Number(x.memory || 0), 0) / online.length
        metrics.disk = online.reduce((s, x) => s + Number(x.disk || 0), 0) / online.length
      }
    }

    if (resListRes?.data?.code === 0) {
      const byCat = resListRes.data.summary?.by_category || resListRes.data.data?.summary?.by_category
      if (byCat && Object.keys(byCat).length > 0) {
        cloudByCategory.value = byCat
      } else {
        const items = Array.isArray(resListRes.data.data)
          ? resListRes.data.data
          : (resListRes.data.data?.list || resListRes.data.data?.items || [])
        const counts = {}
        items.forEach((it) => {
          const k = String(it.category || it.resource_type || it.type || 'other').toLowerCase()
          counts[k] = (counts[k] || 0) + 1
        })
        cloudByCategory.value = counts
      }
    }

    if (chartBars.value.length > 0) {
      const def = Math.min(2, chartBars.value.length - 1)
      pinnedBarIdx.value = def
      activeBarIdx.value = def
    }
  } finally {
    loading.value = false
  }
}

const refreshAll = () => fetchAll()

onMounted(() => {
  updateClock()
  fetchAll()
  clockTimer = setInterval(updateClock, 1000)
  refreshTimer = setInterval(() => {
    if (autoRefresh.value) fetchAll()
  }, 30000)
})

onUnmounted(() => {
  if (clockTimer) clearInterval(clockTimer)
  if (refreshTimer) clearInterval(refreshTimer)
})
</script>

<style scoped>
/* ═══════════════════════════════════════════════════════════════════
   Corbel Design Tokens — 4 Palettes (mono / pastel / ocean / sage) × Light & Dark
   ═══════════════════════════════════════════════════════════════════ */
.cb-dash-root {
  --cb-bg: #e6ecef;
  --cb-mesh-a: #bcd9f2;
  --cb-mesh-b: #bfe6d6;
  --cb-mesh-c: #f6cfc7;
  --cb-glass: rgba(255, 255, 255, 0.72);
  --cb-glass-2: rgba(255, 255, 255, 0.82);
  --cb-glass-3: rgba(255, 255, 255, 0.96);
  --cb-rim: rgba(255, 255, 255, 0.9);
  --cb-float: #fbfcfd;
  --cb-surface: #fbfcfd;
  --cb-surface-2: rgba(255, 255, 255, 0.6);
  --cb-well: rgba(20, 32, 42, 0.065);
  --cb-line: rgba(20, 32, 42, 0.1);
  --cb-line-2: rgba(20, 32, 42, 0.18);
  --cb-shadow: 0 1px 0 rgba(255, 255, 255, 0.75) inset, 0 20px 44px -28px rgba(28, 60, 82, 0.25);
  --cb-shadow-pop: 0 20px 48px -16px rgba(20, 40, 56, 0.34), 0 2px 6px rgba(20, 40, 56, 0.08);
  --cb-text: #14202a;
  --cb-muted: #4c5a65;
  --cb-faint: #64748b;
  --cb-primary: #2a6f9a;
  --cb-primary-2: #8ec3ea;
  --cb-primary-ink: #1d5578;
  --cb-primary-soft: #d6e8f5;
  --cb-pill: #14202a;
  --cb-on-pill: #f3f7f8;
  --cb-sky: #a9d2f1;
  --cb-mint: #a7e1ca;
  --cb-coral: #f6b4a3;
  --cb-lemon: #f1e08f;
  --cb-ocean: #1f4d6a;
  --cb-oc-1: #a9d2f1;
  --cb-oc-2: #a7e1ca;
  --cb-oc-3: #f1e08f;
  --cb-c1: #2a6f9a;
  --cb-c2: #8ec3ea;
  --cb-c3: #2f9a7e;
  --cb-c4: #df7659;
  --cb-c5: #cf9426;
  --cb-hatch: rgba(42, 111, 154, 0.22);
  --cb-hatch-bg: rgba(42, 111, 154, 0.05);
  --cb-up: #22735c;
  --cb-up-soft: #d5eee4;
  --cb-down: #b1412a;
  --cb-down-soft: #f8e1da;
  --cb-sea: #1b6e78;
  --cb-sea-soft: #d3ecee;

  position: relative;
  isolation: isolate;
  border-radius: 20px;
  padding: 18px 20px 24px;
  background: var(--cb-bg);
  color: var(--cb-text);
  overflow: hidden;
  min-height: calc(100vh - 96px);
}

/* Dark Base */
.cb-dash-root[data-theme='dark'] {
  --cb-bg: #0c1216;
  --cb-mesh-a: rgba(70, 140, 200, 0.24);
  --cb-mesh-b: rgba(46, 160, 128, 0.18);
  --cb-mesh-c: rgba(230, 120, 95, 0.12);
  --cb-glass: rgba(255, 255, 255, 0.055);
  --cb-glass-2: rgba(255, 255, 255, 0.09);
  --cb-glass-3: #1d272e;
  --cb-rim: rgba(255, 255, 255, 0.09);
  --cb-float: #1a242b;
  --cb-surface: #172129;
  --cb-surface-2: rgba(255, 255, 255, 0.06);
  --cb-well: rgba(255, 255, 255, 0.075);
  --cb-line: rgba(255, 255, 255, 0.1);
  --cb-line-2: rgba(255, 255, 255, 0.18);
  --cb-shadow: 0 1px 0 rgba(255, 255, 255, 0.05) inset, 0 24px 48px -30px rgba(0, 0, 0, 0.7);
  --cb-shadow-pop: 0 24px 60px -18px rgba(0, 0, 0, 0.75);
  --cb-text: #e8eef1;
  --cb-muted: #a7b3bb;
  --cb-faint: #8d9aa3;
  --cb-primary: #79b6e3;
  --cb-primary-2: #a9d2f1;
  --cb-primary-ink: #a9d2f1;
  --cb-primary-soft: rgba(121, 182, 227, 0.16);
  --cb-pill: #e8eef1;
  --cb-on-pill: #0f171c;
  --cb-ocean: #24597a;
  --cb-c1: #79b6e3;
  --cb-c2: #b8daf3;
  --cb-c3: #5fcaa8;
  --cb-c4: #f09a82;
  --cb-c5: #e7b552;
  --cb-hatch: rgba(140, 195, 235, 0.25);
  --cb-hatch-bg: rgba(140, 195, 235, 0.06);
  --cb-up: #6fd3b0;
  --cb-up-soft: rgba(111, 211, 176, 0.14);
  --cb-down: #f2937c;
  --cb-down-soft: rgba(242, 147, 124, 0.14);
  --cb-sea: #6ccbd3;
  --cb-sea-soft: rgba(108, 203, 211, 0.14);
}

/* Mono Palette (Default — Corbel signature B&W) */
.cb-dash-root[data-palette='mono'] {
  --cb-bg: #efefed;
  --cb-mesh-a: #e1e1de;
  --cb-mesh-b: #f9f9f7;
  --cb-mesh-c: #e6e6e3;
  --cb-glass: rgba(255, 255, 255, 0.72);
  --cb-glass-2: rgba(255, 255, 255, 0.85);
  --cb-glass-3: rgba(255, 255, 255, 0.96);
  --cb-rim: rgba(255, 255, 255, 0.95);
  --cb-float: #fcfcfb;
  --cb-surface: #fcfcfb;
  --cb-well: rgba(17, 17, 17, 0.065);
  --cb-line: rgba(17, 17, 17, 0.1);
  --cb-line-2: rgba(17, 17, 17, 0.18);
  --cb-text: #121212;
  --cb-muted: #4f4f4c;
  --cb-faint: #636360;
  --cb-primary: #121212;
  --cb-primary-2: #a3a39e;
  --cb-primary-ink: #121212;
  --cb-primary-soft: #e4e4e1;
  --cb-pill: #121212;
  --cb-on-pill: #f6f6f4;
  --cb-sky: #121212;
  --cb-mint: #ffffff;
  --cb-lemon: #e4e4e0;
  --cb-coral: #d6d6d1;
  --cb-ocean: #121212;
  --cb-oc-1: #ffffff;
  --cb-oc-2: #8e8e89;
  --cb-oc-3: #cfcfca;
  --cb-c1: #121212;
  --cb-c2: #b4b4af;
  --cb-c3: #6a6a66;
  --cb-c4: #8e8e89;
  --cb-c5: #c8c8c3;
  --cb-hatch: rgba(0, 0, 0, 0.16);
  --cb-hatch-bg: rgba(0, 0, 0, 0.035);
  --cb-sea: #3f3f3c;
  --cb-sea-soft: #e4e4e1;
}
.cb-dash-root[data-palette='mono'][data-theme='dark'] {
  --cb-bg: #111113;
  --cb-mesh-a: rgba(255, 255, 255, 0.04);
  --cb-mesh-b: rgba(255, 255, 255, 0.02);
  --cb-mesh-c: rgba(255, 255, 255, 0.03);
  --cb-glass: rgba(255, 255, 255, 0.05);
  --cb-glass-2: rgba(255, 255, 255, 0.085);
  --cb-glass-3: #222225;
  --cb-rim: rgba(255, 255, 255, 0.085);
  --cb-float: #1a1a1d;
  --cb-surface: #18181b;
  --cb-text: #ededeb;
  --cb-muted: #a9a9a5;
  --cb-faint: #8e8e8a;
  --cb-primary: #ededeb;
  --cb-primary-2: #6c6c68;
  --cb-primary-ink: #ffffff;
  --cb-pill: #ededeb;
  --cb-on-pill: #111111;
  --cb-sky: #f0f0ee;
  --cb-mint: #d6d6d2;
  --cb-lemon: #c2c2bd;
  --cb-coral: #ababa6;
  --cb-ocean: #1e1e21;
  --cb-c1: #ededeb;
  --cb-c2: #6c6c68;
  --cb-c3: #a9a9a5;
  --cb-c4: #8e8e8a;
  --cb-c5: #c4c4bf;
  --cb-hatch: rgba(255, 255, 255, 0.2);
  --cb-hatch-bg: rgba(255, 255, 255, 0.04);
}

/* Ocean Palette */
.cb-dash-root[data-palette='ocean'] {
  --cb-bg: #e4ebf0;
  --cb-mesh-a: #b4d3ef;
  --cb-mesh-b: #b6e2e6;
  --cb-mesh-c: #cfe0f3;
  --cb-sky: #9fcbef;
  --cb-mint: #9fdce0;
  --cb-lemon: #cfe3f5;
  --cb-coral: #8fc6d6;
  --cb-ocean: #173f5f;
  --cb-oc-1: #9fcbef;
  --cb-oc-2: #9fdce0;
  --cb-oc-3: #ffffff;
}
.cb-dash-root[data-palette='ocean'][data-theme='dark'] {
  --cb-bg: #0a1118;
  --cb-ocean: #1e4c70;
}

/* Sage Palette */
.cb-dash-root[data-palette='sage'] {
  --cb-bg: #e9ebe4;
  --cb-mesh-a: #cfe3c8;
  --cb-mesh-b: #e6e2c6;
  --cb-mesh-c: #c9e2d6;
  --cb-primary: #2f6b4f;
  --cb-primary-2: #9ccdb2;
  --cb-primary-ink: #245640;
  --cb-primary-soft: #dcede3;
  --cb-sky: #bfe0c4;
  --cb-mint: #a9dcc6;
  --cb-lemon: #ece2a8;
  --cb-coral: #e9c9a7;
  --cb-ocean: #234a3a;
  --cb-oc-1: #bfe0c4;
  --cb-oc-2: #ece2a8;
  --cb-oc-3: #ffffff;
  --cb-c1: #2f6b4f;
  --cb-c2: #9ccdb2;
  --cb-c3: #5c9a3e;
  --cb-c4: #d0864f;
  --cb-c5: #c79a2a;
  --cb-hatch: rgba(47, 107, 79, 0.22);
  --cb-hatch-bg: rgba(47, 107, 79, 0.05);
}
.cb-dash-root[data-palette='sage'][data-theme='dark'] {
  --cb-bg: #0c120f;
  --cb-primary: #8fd1ad;
  --cb-primary-2: #b9e3c8;
  --cb-ocean: #2a5845;
  --cb-c1: #8fd1ad;
  --cb-c2: #c9e8d3;
  --cb-c3: #a6d36f;
  --cb-c4: #f0a576;
  --cb-c5: #e7c159;
  --cb-hatch: rgba(150, 215, 175, 0.25);
}

/* Soft Mesh Background */
.cb-mesh {
  position: absolute;
  inset: 0;
  z-index: -1;
  pointer-events: none;
  overflow: hidden;
}
.cb-mesh i {
  position: absolute;
  border-radius: 50%;
  filter: blur(64px);
  opacity: 0.9;
}
.cb-mesh i:nth-child(1) {
  width: 52vmax;
  height: 52vmax;
  left: -14vmax;
  top: -20vmax;
  background: radial-gradient(closest-side, var(--cb-mesh-a), transparent);
}
.cb-mesh i:nth-child(2) {
  width: 56vmax;
  height: 56vmax;
  right: -18vmax;
  bottom: -24vmax;
  background: radial-gradient(closest-side, var(--cb-mesh-b), transparent);
}
.cb-mesh i:nth-child(3) {
  width: 38vmax;
  height: 38vmax;
  right: 10vmax;
  top: -12vmax;
  background: radial-gradient(closest-side, var(--cb-mesh-c), transparent);
}

.cb-shell {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

/* Top Control Bar */
.cb-topbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
.cb-topbar-left,
.cb-topbar-right {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
.cb-title {
  margin: 0;
  font-size: 24px;
  font-weight: 700;
  letter-spacing: -0.028em;
  color: var(--cb-text);
}

/* Segmented Control */
.cb-seg {
  position: relative;
  display: inline-grid;
  grid-auto-flow: column;
  grid-auto-columns: 1fr;
  padding: 3px;
  border-radius: 999px;
  background: var(--cb-well);
}
.cb-seg-thumb {
  position: absolute;
  top: 3px;
  bottom: 3px;
  left: 3px;
  border-radius: 999px;
  background: var(--cb-glass-3);
  box-shadow: 0 2px 8px rgba(20, 40, 56, 0.1);
  transition: transform 0.36s cubic-bezier(0.16, 1, 0.3, 1);
  pointer-events: none;
}
.cb-seg-btn {
  position: relative;
  z-index: 1;
  border: none;
  background: transparent;
  height: 30px;
  padding: 0 13px;
  border-radius: 999px;
  font-size: 12.5px;
  font-weight: 600;
  color: var(--cb-muted);
  cursor: pointer;
  white-space: nowrap;
  transition: color 0.16s ease;
}
.cb-seg.is-sm .cb-seg-btn {
  height: 27px;
  padding: 0 11px;
  font-size: 12px;
}
.cb-seg-btn.is-on,
.cb-seg-btn:hover {
  color: var(--cb-text);
}

/* Palette Swatches */
.cb-palettes {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}
.cb-pal-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 32px;
  padding: 0 10px 0 6px;
  border: none;
  border-radius: 999px;
  background: var(--cb-glass-2);
  box-shadow: inset 0 0 0 1px var(--cb-line);
  color: var(--cb-muted);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  transition: all 0.16s ease;
}
.cb-pal-btn:hover {
  background: var(--cb-glass-3);
  color: var(--cb-text);
}
.cb-pal-btn.is-on {
  background: var(--cb-glass-3);
  color: var(--cb-text);
  box-shadow: inset 0 0 0 1.5px var(--cb-text);
}
.cb-pal-swatch {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  width: 18px;
  height: 18px;
  border-radius: 50%;
  overflow: hidden;
  box-shadow: inset 0 0 0 1px rgba(0, 0, 0, 0.12);
}
.cb-pal-name {
  white-space: nowrap;
}
@media (max-width: 1320px) {
  .cb-pal-name { display: none; }
  .cb-pal-btn { padding: 0 6px; }
}

/* Live Status Pill */
.cb-live-pill {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  height: 34px;
  padding: 0 13px;
  border-radius: 999px;
  background: var(--cb-mint);
  color: #14202a;
  font-size: 12.5px;
  font-weight: 600;
  box-shadow: inset 0 0 0 1px rgba(0, 0, 0, 0.08);
}
.cb-dash-root[data-palette='mono'][data-theme='dark'] .cb-live-pill {
  background: var(--cb-glass-2);
  color: var(--cb-text);
  box-shadow: inset 0 0 0 1px var(--cb-line);
}
.cb-ping-dot {
  position: relative;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: currentColor;
}
.cb-ping-dot::after {
  content: '';
  position: absolute;
  inset: -4px;
  border-radius: 50%;
  border: 1.5px solid currentColor;
  animation: cbPing 2.2s cubic-bezier(0.2, 0.6, 0.3, 1) infinite;
}
@keyframes cbPing {
  0% { transform: scale(0.4); opacity: 0.85; }
  80%, 100% { transform: scale(1.6); opacity: 0; }
}
.cb-live-sep { opacity: 0.45; }
.cb-live-time { font-family: var(--font-mono); font-size: 12px; }

/* Corbel Buttons */
.cb-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 34px;
  padding: 0 14px;
  border: none;
  border-radius: 999px;
  background: var(--cb-glass-2);
  box-shadow: inset 0 0 0 1px var(--cb-line-2);
  color: var(--cb-text);
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
  transition: background-color 0.16s ease;
}
.cb-btn:hover { background: var(--cb-glass-3); }
.cb-btn-ink {
  background: var(--cb-pill);
  color: var(--cb-on-pill);
  box-shadow: none;
}
.cb-btn-ink:hover { opacity: 0.9; background: var(--cb-pill); }
.cb-icon-btn {
  width: 34px;
  height: 34px;
  border: none;
  border-radius: 50%;
  background: var(--cb-glass-2);
  box-shadow: inset 0 0 0 1px var(--cb-line-2);
  color: var(--cb-text);
  display: inline-grid;
  place-items: center;
  cursor: pointer;
}
.cb-icon-btn:hover { background: var(--cb-glass-3); }
.cb-auto-sw :deep(.el-switch__label) {
  font-size: 12px;
  color: var(--cb-muted);
}

/* ── Row 1: 4 Solid Color KPI Tiles ── */
.cb-kpi-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 14px;
}
@media (max-width: 1080px) {
  .cb-kpi-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
.cb-tile {
  --cb-text: #14202a;
  --cb-muted: rgba(20, 32, 42, 0.76);
  --cb-faint: rgba(20, 32, 42, 0.68);
  --cb-well: rgba(20, 32, 42, 0.09);
  --cb-line-2: rgba(20, 32, 42, 0.22);
  --cb-surface: rgba(255, 255, 255, 0.75);
  --cb-up: #1b5e4a;
  --cb-up-soft: rgba(255, 255, 255, 0.58);
  --cb-down: #991b1b;
  --cb-down-soft: rgba(255, 255, 255, 0.68);
  --cb-primary: #14202a;
  --cb-c2: rgba(20, 32, 42, 0.3);
  --cb-c3: #14202a;

  color: var(--cb-text);
  border-radius: 20px;
  padding: 16px 18px 14px;
  display: flex;
  flex-direction: column;
  gap: 10px;
  cursor: pointer;
  box-shadow: inset 0 0 0 1px rgba(255, 255, 255, 0.4), 0 10px 24px -18px rgba(20, 32, 42, 0.28);
  transition: transform 0.22s cubic-bezier(0.22, 1, 0.36, 1);
}
.cb-tile:hover { transform: translateY(-2px); }
.cb-sky { background: var(--cb-sky); }
.cb-mint { background: var(--cb-mint); }
.cb-lemon { background: var(--cb-lemon); }
.cb-coral { background: var(--cb-coral); }

/* Dark Mode Override: Crisp Obsidian Cards instead of blinding white slabs */
.cb-dash-root[data-theme='dark'] .cb-tile,
.cb-dash-root[data-theme='dark'] .cb-sky,
.cb-dash-root[data-theme='dark'] .cb-mint,
.cb-dash-root[data-theme='dark'] .cb-lemon,
.cb-dash-root[data-theme='dark'] .cb-coral {
  --cb-text: #f4f5f7;
  --cb-muted: #8b92a1;
  --cb-faint: #6b7280;
  --cb-well: rgba(255, 255, 255, 0.08);
  --cb-line: rgba(255, 255, 255, 0.08);
  --cb-line-2: rgba(255, 255, 255, 0.14);
  --cb-surface: #14161b;
  --cb-up: #34d399;
  --cb-up-soft: rgba(16, 185, 129, 0.14);
  --cb-down: #fb7185;
  --cb-down-soft: rgba(244, 63, 94, 0.14);
  --cb-primary: #3b82f6;
  --cb-c2: rgba(255, 255, 255, 0.24);
  --cb-c3: #3b82f6;
  background: #14161b;
  color: #f4f5f7;
  box-shadow: inset 0 0 0 1px rgba(255, 255, 255, 0.08);
}
.cb-dash-root[data-theme='dark'] .cb-btn-ink {
  background: #2563eb;
  color: #ffffff;
}
.cb-dash-root[data-theme='dark'] .cb-tip {
  background: #191b22;
  color: #f4f5f7;
  box-shadow: 0 12px 32px rgba(0, 0, 0, 0.6), inset 0 0 0 1px rgba(255, 255, 255, 0.12);
}
.cb-dash-root[data-theme='dark'] .cb-avg-badge {
  background: #1b1e26;
  color: #c9cdd6;
  border: 1px solid rgba(255, 255, 255, 0.1);
}

/* Mono light mode: first sky card is signature jet black */
.cb-dash-root[data-palette='mono']:not([data-theme='dark']) .cb-sky,
.cb-ocean {
  --cb-text: #f3f7f8;
  --cb-muted: rgba(243, 247, 248, 0.78);
  --cb-faint: rgba(243, 247, 248, 0.68);
  --cb-well: rgba(255, 255, 255, 0.14);
  --cb-line: rgba(255, 255, 255, 0.14);
  --cb-line-2: rgba(255, 255, 255, 0.24);
  --cb-surface: var(--cb-ocean);
  --cb-up: #8fe3c4;
  --cb-up-soft: rgba(143, 227, 196, 0.18);
  --cb-down: #ffb3a1;
  --cb-down-soft: rgba(255, 179, 161, 0.18);
  --cb-primary: #f3f7f8;
  --cb-c1: var(--cb-oc-1);
  --cb-c2: var(--cb-oc-2);
  --cb-c4: var(--cb-oc-3);
  color: var(--cb-text);
}

.cb-tile-head {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--cb-muted);
}
.cb-tile-body {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 10px;
}
.cb-tile-val-col {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
}
.cb-tile-num {
  margin: 0;
  font-size: 26px;
  font-weight: 700;
  line-height: 1.08;
  letter-spacing: -0.03em;
  white-space: nowrap;
}
.cb-num-unit,
.cb-num-slash {
  font-size: 14px;
  font-weight: 500;
  opacity: 0.72;
}
.cb-tile-sub { margin: 0; }
.cb-delta {
  display: inline-flex;
  align-items: center;
  height: 21px;
  padding: 0 8px;
  border-radius: 999px;
  background: var(--cb-up-soft);
  color: var(--cb-up);
  font-size: 11px;
  font-weight: 700;
  white-space: nowrap;
}
.cb-delta.is-down {
  background: var(--cb-down-soft);
  color: var(--cb-down);
}
.cb-tile-foot {
  border-top: 1px dashed var(--cb-line-2);
  padding-top: 8px;
  font-size: 12px;
  font-weight: 600;
  color: var(--cb-muted);
}

/* MiniBars, Spark, MiniRing, Equaliser */
.cb-mini-bars {
  display: flex;
  align-items: flex-end;
  gap: 5px;
  height: 40px;
}
.cb-mini-bar-slot {
  width: 12px;
  height: 100%;
  border-radius: 5px;
  background: var(--cb-well);
  display: flex;
  align-items: flex-end;
  overflow: hidden;
}
.cb-mini-bar-fill {
  width: 100%;
  border-radius: 5px;
  background: var(--cb-c2);
  transition: height 0.5s ease;
}
.cb-mini-bar-fill.is-last { background: var(--cb-primary); }

.cb-spark { width: 82px; height: 40px; flex-shrink: 0; }

.cb-mini-ring {
  position: relative;
  width: 46px;
  height: 46px;
  flex-shrink: 0;
}
.cb-mini-ring-svg { width: 100%; height: 100%; transform: rotate(-90deg); }
.cb-mini-ring-txt {
  position: absolute;
  inset: 0;
  display: grid;
  place-items: center;
  font-size: 11px;
  font-weight: 700;
}

.cb-eq {
  display: flex;
  align-items: flex-end;
  gap: 3px;
  height: 38px;
}
.cb-eq-slot {
  width: 5px;
  height: 100%;
  border-radius: 3px;
  background: var(--cb-well);
  display: flex;
  align-items: flex-end;
  overflow: hidden;
}
.cb-eq-fill {
  width: 100%;
  border-radius: 3px;
  background: var(--cb-c2);
}
.cb-eq-fill.is-last { background: var(--cb-primary); }

/* ── 12-Col Grid & Panes ── */
.cb-grid-12 {
  display: grid;
  grid-template-columns: repeat(12, minmax(0, 1fr));
  gap: 14px;
}
.cb-col-4 { grid-column: span 4; }
.cb-col-5 { grid-column: span 5; }
.cb-col-7 { grid-column: span 7; }
.cb-col-8 { grid-column: span 8; }
@media (max-width: 1140px) {
  .cb-col-4, .cb-col-5, .cb-col-7, .cb-col-8 { grid-column: span 12; }
}

.cb-pane {
  position: relative;
  min-width: 0;
  border-radius: 20px;
  padding: 18px 20px;
  background: var(--cb-glass);
  box-shadow: inset 0 0 0 1px var(--cb-rim), var(--cb-shadow);
}
.cb-ocean {
  background: var(--cb-ocean);
  border-radius: 20px;
  padding: 18px 20px;
  display: flex;
  flex-direction: column;
  box-shadow: inset 0 0 0 1px rgba(255, 255, 255, 0.12), var(--cb-shadow);
}

.cb-card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  margin-bottom: 14px;
}
.cb-card-head h2 {
  margin: 0;
  font-size: 15px;
  font-weight: 700;
  letter-spacing: -0.01em;
}
.cb-head-title-group {
  display: flex;
  align-items: baseline;
  gap: 10px;
  flex-wrap: wrap;
}
.cb-head-sub { font-size: 12px; }
.cb-muted { color: var(--cb-muted); }
.cb-faint { color: var(--cb-faint); }

/* ── Ocean Gauge Card ── */
.cb-grade-chip {
  font-size: 11.5px;
  font-weight: 700;
  padding: 2px 9px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.14);
}
.cb-gauge-wrap {
  position: relative;
  width: 100%;
  max-width: 268px;
  margin: 4px auto 0;
}
.cb-gauge-svg { display: block; width: 100%; height: auto; overflow: visible; }
.cb-gauge-center {
  position: absolute;
  inset: auto 0 2px;
  display: grid;
  justify-items: center;
  gap: 2px;
}
.cb-gauge-num-row {
  display: flex;
  align-items: center;
  gap: 7px;
}
.cb-gauge-num {
  font-size: 34px;
  font-weight: 700;
  line-height: 1;
  letter-spacing: -0.035em;
}
.cb-gauge-note {
  margin-top: 14px;
}
.cb-gauge-note h3 {
  margin: 0 0 3px;
  font-size: 14px;
  font-weight: 700;
}
.cb-gauge-note p {
  margin: 0;
  font-size: 12.5px;
  line-height: 1.45;
}
.cb-ocean-metrics {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 8px;
  margin-top: 14px;
  padding-top: 12px;
  border-top: 1px solid var(--cb-line);
}
.cb-om-item {
  display: flex;
  flex-direction: column;
  gap: 2px;
  font-size: 12px;
}
.cb-om-item b { font-size: 14px; }
.cb-ocean-link {
  margin-top: auto;
  padding-top: 12px;
  border: none;
  background: transparent;
  color: inherit;
  font-size: 12.5px;
  font-weight: 600;
  text-align: left;
  cursor: pointer;
  text-decoration: underline;
  text-decoration-color: var(--cb-line-2);
  text-underline-offset: 3px;
}
.cb-ocean-link:hover { text-decoration-color: currentColor; }

/* ── Travelling-Lens Bar Chart ── */
.cb-chart-stage {
  position: relative;
  padding-bottom: 26px;
}
.cb-chart-plot {
  position: relative;
  height: 224px;
}
.cb-y-grid {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  pointer-events: none;
}
.cb-y-row {
  position: relative;
  height: 0;
  padding-left: 44px;
}
.cb-y-label {
  position: absolute;
  left: 0;
  top: -7px;
  width: 38px;
  text-align: right;
  font-size: 11px;
  color: var(--cb-faint);
}
.cb-y-line {
  display: block;
  border-top: 1px dashed var(--cb-line-2);
}
.cb-avg-line {
  position: absolute;
  left: 44px;
  right: 0;
  z-index: 2;
  height: 0;
  border-top: 1.5px dashed var(--cb-c4);
  pointer-events: none;
  transition: top 0.45s cubic-bezier(0.16, 1, 0.3, 1);
}
.cb-avg-tag {
  position: absolute;
  right: 0;
  top: -21px;
  padding: 1px 7px;
  border-radius: 6px;
  background: var(--cb-sea-soft);
  color: var(--cb-sea);
  font-size: 11px;
  font-weight: 600;
}
.cb-cols {
  position: absolute;
  inset: 0 0 0 44px;
  display: grid;
}
.cb-lens-track {
  position: absolute;
  top: 0;
  bottom: 0;
  left: 0;
  z-index: 1;
  display: flex;
  justify-content: center;
  pointer-events: none;
  transition: transform 0.42s cubic-bezier(0.16, 1, 0.3, 1);
}
.cb-lens-col,
.cb-bar-slot {
  position: relative;
  height: 100%;
  width: min(28px, 64%);
  overflow: hidden;
  border-radius: 999px;
}
.cb-lens {
  position: absolute;
  inset: 0;
  border-radius: 999px;
  background: linear-gradient(180deg, var(--cb-primary-2), var(--cb-primary) 42%, var(--cb-primary-ink));
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.35);
  transition: transform 0.45s cubic-bezier(0.16, 1, 0.3, 1);
}
.cb-lens-cap {
  position: absolute;
  left: 50%;
  top: 7px;
  width: 9px;
  height: 9px;
  margin-left: -4.5px;
  border-radius: 50%;
  background: #ffffff;
  box-shadow: 0 0 0 4px rgba(255, 255, 255, 0.3);
}
.cb-col-btn {
  position: relative;
  display: flex;
  justify-content: center;
  height: 100%;
  border: none;
  background: transparent;
  padding: 0;
  cursor: pointer;
}
.cb-hatch {
  position: absolute;
  inset: 0;
  border-radius: 999px;
  background: repeating-linear-gradient(-45deg, var(--cb-hatch) 0 2px, transparent 2px 7px), var(--cb-hatch-bg);
  transition: transform 0.55s cubic-bezier(0.16, 1, 0.3, 1);
}
.cb-x-label {
  position: absolute;
  bottom: -24px;
  font-size: 11px;
  color: var(--cb-faint);
  white-space: nowrap;
}
.cb-x-label.is-on {
  color: var(--cb-text);
  font-weight: 700;
}
.cb-tip-anchor {
  position: absolute;
  left: 0;
  top: 0;
  z-index: 4;
  pointer-events: none;
  transition: transform 0.42s cubic-bezier(0.16, 1, 0.3, 1);
}
.cb-tip {
  position: absolute;
  left: 50%;
  top: 0;
  min-width: 156px;
  padding: 9px 12px;
  border-radius: 12px;
  background: var(--cb-pill);
  color: var(--cb-on-pill);
  box-shadow: var(--cb-shadow-pop);
  font-size: 12px;
  transition: transform 0.42s cubic-bezier(0.16, 1, 0.3, 1);
}
.cb-tip-head {
  font-weight: 700;
  margin-bottom: 6px;
  white-space: nowrap;
}
.cb-tip-dl {
  margin: 0;
  display: grid;
  gap: 3px;
}
.cb-tip-dl > div {
  display: flex;
  justify-content: space-between;
  gap: 14px;
}
.cb-tip-dl dt { opacity: 0.72; }
.cb-tip-dl dd { margin: 0; font-weight: 700; font-variant-numeric: tabular-nums; }
.cb-tip-dl dd.is-up { color: #5ee6b4; }
.cb-tip-dl dd.is-down { color: #ff9ea2; }

.cb-empty-chart {
  height: 224px;
  display: grid;
  place-items: center;
  color: var(--cb-faint);
  font-size: 13px;
}

/* ── Bottom Left: Tabbed Ops Matrix ── */
.cb-link-btn {
  border: none;
  background: transparent;
  color: var(--cb-primary-ink);
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
}
.cb-link-btn:hover { text-decoration: underline; }
.cb-list-body {
  display: flex;
  flex-direction: column;
}
.cb-expiry-list {
  display: flex;
  flex-direction: column;
}
.cb-row {
  border-radius: 12px;
  transition: background-color 0.14s ease;
  cursor: pointer;
}
.cb-row:hover { background: var(--cb-surface-2); }
.cb-expiry-row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 9px 10px;
  border-bottom: 1px solid var(--cb-line);
}
.cb-expiry-row:last-child { border-bottom: none; }
.cb-type-chip {
  font-size: 10.5px;
  font-weight: 700;
  padding: 2px 7px;
  border-radius: 6px;
  background: var(--cb-well);
  color: var(--cb-text);
  flex-shrink: 0;
}
.cb-row-main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
}
.cb-row-main b {
  font-size: 13px;
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.cb-row-main small {
  font-size: 11.5px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.cb-date-col { font-size: 12px; flex-shrink: 0; }
.cb-days-pill {
  font-size: 11px;
  font-weight: 700;
  padding: 2px 8px;
  border-radius: 999px;
  flex-shrink: 0;
}
.cb-days-pill.is-red { background: var(--cb-down-soft); color: var(--cb-down); }
.cb-days-pill.is-amber { background: rgba(245, 158, 11, 0.16); color: #b45309; }

.cb-sre-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
}
@media (max-width: 720px) {
  .cb-sre-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
.cb-sre-cell {
  border: none;
  border-radius: 14px;
  padding: 13px 14px;
  background: var(--cb-well);
  color: var(--cb-text);
  display: flex;
  align-items: center;
  justify-content: space-between;
  cursor: pointer;
  transition: background-color 0.14s ease, transform 0.14s ease;
}
.cb-sre-cell:hover { transform: translateY(-1px); background: var(--cb-surface-2); }
.cb-sre-cell.has-risk { background: var(--cb-down-soft); color: var(--cb-down); }
.cb-sre-label { font-size: 12.5px; font-weight: 600; }
.cb-sre-val { font-size: 18px; font-weight: 700; }

.cb-host-table { display: flex; flex-direction: column; }
.cb-ht-head,
.cb-ht-row {
  display: grid;
  grid-template-columns: 2.2fr 0.8fr 0.8fr 0.8fr 0.8fr;
  align-items: center;
  padding: 8px 10px;
  font-size: 12.5px;
}
.cb-ht-head {
  font-size: 11.5px;
  font-weight: 600;
  color: var(--cb-faint);
  border-bottom: 1px solid var(--cb-line);
}
.cb-ht-row { border-bottom: 1px solid var(--cb-line); }
.cb-ht-row:last-child { border-bottom: none; }
.cb-ht-name {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.cb-ht-name b {
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.cb-status-dot { width: 7px; height: 7px; border-radius: 50%; flex-shrink: 0; }
.cb-status-dot.is-up { background: var(--cb-up); }
.cb-status-dot.is-down { background: var(--cb-down); }
.cb-pill-mini {
  font-size: 11px;
  font-weight: 700;
  padding: 2px 7px;
  border-radius: 999px;
}
.cb-pill-mini.is-up { background: var(--cb-up-soft); color: var(--cb-up); }
.cb-pill-mini.is-down { background: var(--cb-down-soft); color: var(--cb-down); }
.is-down-txt { color: var(--cb-down); font-weight: 700; }
.is-warn-txt { color: #b45309; font-weight: 700; }
.text-right { text-align: right; }

.cb-all-good {
  padding: 36px 16px;
  text-align: center;
  color: var(--cb-up);
  font-size: 13px;
  font-weight: 600;
}

/* ── Bottom Right: Interactive Multi-Cloud Donut ── */
.cb-donut-layout {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 164px;
  align-items: center;
  gap: 16px;
}
@media (max-width: 640px) {
  .cb-donut-layout { grid-template-columns: 1fr; }
}
.cb-donut-total {
  margin: 0;
  font-size: 28px;
  font-weight: 700;
  line-height: 1.1;
  letter-spacing: -0.03em;
}
.cb-donut-sub {
  margin: 4px 0 12px;
  font-size: 12px;
}
.cb-donut-legend {
  margin: 0;
  padding: 0;
  list-style: none;
  display: grid;
  gap: 2px;
}
.cb-legend-btn {
  width: 100%;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 5px 8px;
  margin-left: -8px;
  border: none;
  border-radius: 9px;
  background: transparent;
  color: var(--cb-text);
  font-size: 12.5px;
  cursor: pointer;
  transition: background-color 0.14s ease, opacity 0.16s ease;
}
.cb-legend-btn:hover { background: var(--cb-well); }
.cb-legend-btn.is-dim { opacity: 0.36; }
.cb-legend-dot {
  width: 9px;
  height: 9px;
  border-radius: 3px;
  flex-shrink: 0;
}
.cb-legend-name {
  flex: 1;
  text-align: left;
  color: var(--cb-muted);
}
.cb-donut-ring {
  position: relative;
  width: 164px;
  height: 164px;
  justify-self: center;
}
.cb-donut-svg { width: 100%; height: 100%; overflow: visible; }
.cb-donut-arc {
  cursor: pointer;
  transition: opacity 0.2s ease, stroke-width 0.2s ease;
}
.cb-donut-center {
  position: absolute;
  inset: 0;
  display: grid;
  place-content: center;
  text-align: center;
  pointer-events: none;
}
.cb-donut-center b {
  font-size: 26px;
  font-weight: 700;
  line-height: 1.1;
  letter-spacing: -0.03em;
}
.cb-donut-center small {
  font-size: 11px;
  margin-top: 2px;
}
</style>
