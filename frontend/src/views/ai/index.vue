<template>
  <el-card class="page-card">
    <div class="page-header">
      <div>
        <h2>AI 运维助手</h2>
        <p class="page-desc">对话问答、日志分析与生产故障辅助排查</p>
      </div>
      <div class="page-actions">
        <button
          v-if="runtimeConfig"
          type="button"
          class="llm-status-pill"
          @click="activeTab = 'config'"
        >
          <span class="llm-dot" :class="runtimeConfig.has_api_key || runtimeConfig.provider === 'ollama' ? 'is-ok' : 'is-warn'"></span>
          <span class="font-mono">{{ runtimeConfig.provider || '未接入' }} · {{ runtimeConfig.model || '未选择模型' }}</span>
          <span class="llm-pill-link">配置</span>
        </button>
        <el-button plain @click="refreshAll">刷新</el-button>
      </div>
    </div>

    <el-tabs v-model="activeTab">
      <el-tab-pane label="智能问答" name="chat">
        <!-- Lemni + v0 Viewport-Locked Hairline Split-Pane (Zero Card-Inside-Card) -->
        <div class="ai-split-shell">
          <aside class="ai-session-rail">
            <div class="rail-head">
              <span class="rail-title">会话记录</span>
              <el-button size="small" plain @click="startNewSession">新建</el-button>
            </div>
            <div class="rail-list">
              <div
                v-for="item in sessions"
                :key="item.id"
                class="session-row"
                :class="{ active: item.id === activeSessionId }"
                @click="selectSession(item)"
              >
                <div class="session-header-row">
                  <div class="session-title">{{ item.title || '未命名会话' }}</div>
                  <el-button link type="danger" size="small" @click.stop="removeSession(item)">删除</el-button>
                </div>
                <div class="session-time">{{ formatTime(item.updated_at) }}</div>
              </div>
            </div>
          </aside>

          <section class="ai-chat-pane">
            <div class="chat-pane-head">
              <span class="chat-pane-title">{{ activeSessionTitle }}</span>
            </div>

            <div ref="chatScrollRef" class="chat-viewport">
              <!-- Empty State: Centered 4 Ops Prompt Cards -->
              <div v-if="!messages.length && !chatting" class="ai-empty-stage">
                <div class="ai-empty-head">
                  <SparklesIcon :size="20" :stroke-width="1.75" class="ai-empty-icon" />
                  <h3>LazyOps 智能运维助手</h3>
                  <p>已连接生产资产、监控指标与告警上下文，选择一个常见排查场景开始：</p>
                </div>
                <div class="ai-prompt-grid">
                  <button
                    v-for="card in emptyGuideCards"
                    :key="card.title"
                    type="button"
                    class="ai-prompt-card"
                    @click="applyChatPrompt(card.prompt)"
                  >
                    <div class="prompt-card-title">{{ card.title }}</div>
                    <div class="prompt-card-desc">{{ card.desc }}</div>
                  </button>
                </div>
              </div>

              <!-- Centered Reading Stream -->
              <div v-else class="chat-stream" @click="onChatMarkdownClick">
                <div v-for="msg in messages" :key="msg.id" class="msg-row" :class="msg.role === 'user' ? 'is-user' : 'is-ai'">
                  <div class="msg-container">
                    <div class="msg-meta">
                      <span class="msg-role">{{ msg.role === 'user' ? '我' : 'LazyOps AI' }}</span>
                      <span class="msg-time font-mono">{{ formatTime(msg.created_at) }}</span>
                    </div>

                    <details
                      v-if="msg.role !== 'user' && (messageMeta(msg).context_summary || messageMeta(msg).tool_calls?.length)"
                      class="ops-steps-disclosure"
                    >
                      <summary class="ops-steps-summary">
                        <span class="steps-dot is-done"></span>
                        <span>已完成 {{ (messageMeta(msg).tool_calls?.length || 0) + (messageMeta(msg).context_summary ? 1 : 0) }} 项只读排查步骤</span>
                        <ChevronRightIcon :size="13" :stroke-width="1.75" class="steps-chevron" />
                      </summary>
                      <div class="ops-steps-body">
                        <div v-if="messageMeta(msg).context_summary" class="step-row">
                          <span class="step-badge font-mono">CONTEXT</span>
                          <span>{{ messageMeta(msg).context_summary }}</span>
                        </div>
                        <div
                          v-for="tool in messageMeta(msg).tool_calls || []"
                          :key="`${msg.id}-${tool.name}-${tool.status}`"
                          class="step-row"
                        >
                          <span class="step-badge font-mono" :class="tool.status === 'success' ? 'is-ok' : 'is-warn'">
                            {{ tool.status === 'success' ? 'OK' : tool.status }}
                          </span>
                          <span class="font-mono">{{ tool.name }}</span>
                        </div>
                      </div>
                    </details>

                    <div v-if="msg.role === 'user'" class="msg-content">{{ msg.content }}</div>
                    <div v-else class="msg-content ops-md-body" v-html="renderOpsMarkdown(msg.content)"></div>
                    <div v-if="messageMeta(msg).execution_plan?.need_approval" class="execution-plan-card">
                      <div class="execution-plan-header">
                        <div>
                          <div class="execution-plan-title">{{ messageMeta(msg).execution_plan.title }}</div>
                          <div class="execution-plan-meta">
                            <span>风险：{{ messageMeta(msg).execution_plan.risk_level || 'medium' }}</span>
                            <span>工单类型：{{ messageMeta(msg).execution_plan.workorder_type_code || 'change_apply' }}</span>
                          </div>
                        </div>
                        <el-button
                          size="small"
                          type="warning"
                          plain
                          :disabled="Boolean(messageMeta(msg).execution_plan.created_workorder_id)"
                          @click="createApprovalWorkOrder(msg)"
                        >
                          {{ messageMeta(msg).execution_plan.created_workorder_id ? '已生成审批工单' : '生成审批工单' }}
                        </el-button>
                      </div>
                      <div class="execution-plan-summary">{{ messageMeta(msg).execution_plan.summary }}</div>
                      <div v-if="messageMeta(msg).execution_plan.approval_reason" class="execution-plan-section">
                        <strong>审批原因：</strong>{{ messageMeta(msg).execution_plan.approval_reason }}
                      </div>
                      <div v-if="messageMeta(msg).execution_plan.prechecks?.length" class="execution-plan-section">
                        <strong>前置检查：</strong>
                        <div v-for="item in messageMeta(msg).execution_plan.prechecks" :key="item" class="execution-plan-item">{{ item }}</div>
                      </div>
                      <div v-if="messageMeta(msg).execution_plan.steps?.length" class="execution-plan-section">
                        <strong>执行步骤：</strong>
                        <div v-for="(step, index) in messageMeta(msg).execution_plan.steps" :key="`${msg.id}-step-${index}`" class="execution-plan-step">
                          <div class="execution-plan-step-title">
                            {{ index + 1 }}. {{ step.title }}
                            <span v-if="step.node_type" class="execution-plan-step-type">{{ step.node_type }}</span>
                            <span v-if="step.requires_confirmation" class="execution-plan-step-type manual">manual-confirm</span>
                          </div>
                          <div class="execution-plan-item">{{ step.action }}</div>
                          <div v-if="step.command_hint" class="execution-plan-code font-mono">{{ step.command_hint }}</div>
                          <div v-if="step.url" class="execution-plan-code font-mono">{{ (step.method || 'POST').toUpperCase() }} {{ step.url }}</div>
                          <div v-if="step.body" class="execution-plan-code font-mono">{{ step.body }}</div>
                          <div v-if="step.risk" class="execution-plan-risk">风险：{{ step.risk }}</div>
                        </div>
                      </div>
                      <div v-if="messageMeta(msg).execution_plan.rollback_steps?.length" class="execution-plan-section">
                        <strong>回滚步骤：</strong>
                        <div v-for="item in messageMeta(msg).execution_plan.rollback_steps" :key="item" class="execution-plan-item">{{ item }}</div>
                      </div>
                      <div v-if="messageMeta(msg).execution_plan.validation_steps?.length" class="execution-plan-section">
                        <strong>验证步骤：</strong>
                        <div v-for="item in messageMeta(msg).execution_plan.validation_steps" :key="item" class="execution-plan-item">{{ item }}</div>
                      </div>
                      <div v-if="messageMeta(msg).execution_plan.created_workorder_id" class="execution-plan-workorder">
                        审批工单已创建：{{ messageMeta(msg).execution_plan.created_workorder_id }}
                      </div>
                    </div>
                    <div class="msg-actions">
                      <el-button link size="small" @click="copyMessage(msg.content)">复制</el-button>
                      <el-button v-if="msg.role === 'user'" link size="small" @click="reuseMessage(msg.content)">再次编辑</el-button>
                    </div>
                  </div>
                </div>

                <div v-if="chatting" class="msg-row is-ai">
                  <div class="msg-container">
                    <div class="msg-meta">
                      <span class="msg-role">LazyOps AI</span>
                      <span class="msg-time font-mono">推理中</span>
                    </div>
                    <div class="ops-steps-pending">
                      <span class="steps-dot is-loading"></span>
                      <span>{{ chatProgressText || '正在结合生产资产与监控指标进行排查分析…' }}</span>
                    </div>
                  </div>
                </div>
              </div>
            </div>

            <!-- v0-Style Unified Pinned Composer -->
            <div class="v0-composer-wrap">
              <div class="v0-composer">
                <el-input
                  ref="chatInputRef"
                  v-model="chatInput"
                  type="textarea"
                  :rows="2"
                  resize="none"
                  class="v0-textarea"
                  placeholder="输入运维问题，Enter 发送（如：排查高负载节点 / 生成 Nginx 限流配置）..."
                  @keydown.enter.exact.prevent="sendChat"
                />
                <div class="v0-composer-bar">
                  <div class="composer-left-tools">
                    <el-switch v-model="autoContextEnabled" size="small" active-text="场景上下文" />
                    <el-select v-model="chatRunbookTemplate" size="small" class="runbook-select-sm" placeholder="Runbook 模板">
                      <el-option v-for="item in runbookTemplates" :key="item.value" :label="item.label" :value="item.value" />
                    </el-select>
                    <el-button size="small" plain @click="applyRunbookTemplate">填入</el-button>
                  </div>
                  <div class="actions-right">
                    <el-button type="primary" size="small" :loading="chatting" :disabled="chatting" @click="sendChat">{{ chatting ? '处理中' : '发送' }}</el-button>
                  </div>
                </div>
              </div>
            </div>
          </section>
        </div>
      </el-tab-pane>

      <el-tab-pane label="日志分析" name="analyze">
        <el-row :gutter="12">
          <el-col :md="14" :sm="24">
            <el-card>
              <template #header>
                <span>日志分析</span>
              </template>
              <el-form label-width="90px">
                <el-form-item label="日志来源">
                  <el-radio-group v-model="analyzeForm.sourceType">
                    <el-radio-button label="manual">手动粘贴</el-radio-button>
                    <el-radio-button label="service">Docker 服务</el-radio-button>
                    <el-radio-button label="container">Docker 容器</el-radio-button>
                    <el-radio-button label="k8s-pod">K8s Pod</el-radio-button>
                  </el-radio-group>
                </el-form-item>
                <template v-if="analyzeForm.sourceType === 'service' || analyzeForm.sourceType === 'container'">
                  <el-form-item label="主机">
                    <el-select
                      v-model="analyzeForm.hostId"
                      placeholder="选择 Docker 环境"
                      filterable
                      clearable
                      style="width: 100%"
                      @change="onAnalyzeHostChange"
                    >
                      <el-option
                        v-for="host in dockerHosts"
                        :key="host.id"
                        :label="`${host.name || host.id} (${host.status || 'unknown'})`"
                        :value="host.id"
                      />
                    </el-select>
                  </el-form-item>
                  <el-form-item :label="analyzeForm.sourceType === 'service' ? '服务' : '容器'">
                    <div class="log-source-row">
                      <el-select
                        v-model="analyzeForm.targetId"
                        placeholder="选择目标"
                        filterable
                        clearable
                        style="flex: 1"
                        :loading="targetLoading"
                      >
                        <el-option
                          v-for="target in analyzeTargets"
                          :key="target.id"
                          :label="target.label"
                          :value="target.id"
                        />
                      </el-select>
                      <el-input-number v-model="analyzeForm.tail" :min="50" :max="2000" :step="50" controls-position="right" />
                      <el-button :loading="pullingLogs" @click="pullTargetLogs">拉取日志</el-button>
                    </div>
                  </el-form-item>
                </template>
                <template v-if="analyzeForm.sourceType === 'k8s-pod'">
                  <el-form-item label="集群">
                    <el-select
                      v-model="analyzeForm.clusterId"
                      placeholder="选择 K8s 集群"
                      filterable
                      clearable
                      style="width: 100%"
                      @change="onAnalyzeClusterChange"
                    >
                      <el-option
                        v-for="cluster in k8sClusters"
                        :key="cluster.id"
                        :label="cluster.display_name || cluster.name || cluster.id"
                        :value="cluster.id"
                      />
                    </el-select>
                  </el-form-item>
                  <el-form-item label="命名空间">
                    <el-select
                      v-model="analyzeForm.namespace"
                      placeholder="选择命名空间"
                      filterable
                      clearable
                      style="width: 100%"
                      :loading="targetLoading"
                      @change="onAnalyzeNamespaceChange"
                    >
                      <el-option
                        v-for="ns in k8sNamespaces"
                        :key="ns.name"
                        :label="ns.name"
                        :value="ns.name"
                      />
                    </el-select>
                  </el-form-item>
                  <el-form-item label="Pod">
                    <div class="log-source-row">
                      <el-select
                        v-model="analyzeForm.podName"
                        placeholder="选择 Pod"
                        filterable
                        clearable
                        style="flex: 1"
                        :loading="targetLoading"
                        @change="onAnalyzePodChange"
                      >
                        <el-option
                          v-for="pod in k8sPods"
                          :key="pod.name"
                          :label="`${pod.name} (${pod.status || '-'})`"
                          :value="pod.name"
                        />
                      </el-select>
                      <el-input-number v-model="analyzeForm.tail" :min="50" :max="2000" :step="50" controls-position="right" />
                      <el-button :loading="pullingLogs" @click="pullTargetLogs">拉取日志</el-button>
                    </div>
                  </el-form-item>
                  <el-form-item label="容器(可选)">
                    <el-select
                      v-model="analyzeForm.containerName"
                      placeholder="默认首个容器"
                      clearable
                      filterable
                      style="width: 100%"
                    >
                      <el-option v-for="ct in k8sContainers" :key="ct.name" :label="ct.name" :value="ct.name" />
                    </el-select>
                  </el-form-item>
                </template>
                <el-form-item label="分析模板">
                  <div class="log-source-row">
                    <el-select v-model="analyzeForm.template" clearable placeholder="选择一个常见故障场景模板" style="flex: 1">
                      <el-option v-for="tpl in analyzeTemplates" :key="tpl.value" :label="tpl.label" :value="tpl.value" />
                    </el-select>
                    <el-button @click="applyAnalyzeTemplate">应用模板</el-button>
                  </div>
                </el-form-item>
                <el-form-item label="服务名">
                  <el-input v-model="analyzeForm.service" placeholder="例如: payment-service" />
                </el-form-item>
                <el-form-item label="日志内容" required>
                  <el-input v-model="analyzeForm.logs" type="textarea" :rows="12" placeholder="粘贴日志内容" />
                </el-form-item>
                <el-form-item label="上下文">
                  <el-input v-model="analyzeForm.context" type="textarea" :rows="3" placeholder="补充环境、版本、变更记录等" />
                </el-form-item>
                <el-form-item label="Prometheus">
                  <div class="prom-switch">
                    <el-switch v-model="analyzeForm.attachPromContext" />
                    <span class="muted">分析时自动附加该服务最近 5 分钟 CPU/内存摘要</span>
                  </div>
                </el-form-item>
              </el-form>
              <div class="actions-right">
                <el-button type="primary" :loading="analyzing" @click="analyzeLogs">开始分析</el-button>
              </div>
            </el-card>
          </el-col>
          <el-col :md="10" :sm="24">
            <el-card>
              <template #header>
                <span>分析结果</span>
              </template>
              <el-empty v-if="!analysisResult" description="暂无分析结果" :image-size="80" />
              <template v-else>
                <el-descriptions :column="1" border>
                  <el-descriptions-item label="服务">{{ analysisResult.service || analyzeForm.service || '-' }}</el-descriptions-item>
                  <el-descriptions-item label="告警级别">{{ analysisResult.alert_level || '-' }}</el-descriptions-item>
                  <el-descriptions-item label="置信度">{{ analysisResult.confidence || '-' }}</el-descriptions-item>
                  <el-descriptions-item label="日志统计">
                    共 {{ analysisResult.log_count || 0 }} 条，错误 {{ analysisResult.error_count || 0 }}，警告 {{ analysisResult.warning_count || 0 }}
                  </el-descriptions-item>
                  <el-descriptions-item label="根因">{{ analysisResult.root_cause || '-' }}</el-descriptions-item>
                  <el-descriptions-item label="影响">{{ (analysisResult.impact || []).join('；') || '-' }}</el-descriptions-item>
                  <el-descriptions-item label="处理建议">{{ (analysisResult.solutions || []).join('；') || '-' }}</el-descriptions-item>
                </el-descriptions>
              </template>
            </el-card>
          </el-col>
        </el-row>

        <el-card class="mt-12">
          <template #header>
            <span>分析历史</span>
          </template>
          <el-table :fit="true" :data="analysisHistory" v-loading="historyLoading" stripe>
            <el-table-column prop="service" label="服务" width="180" />
            <el-table-column label="告警" width="100">
              <template #default="{ row }">
                <el-tag :type="row.need_alert ? 'danger' : 'success'">{{ row.need_alert ? '需要告警' : '正常' }}</el-tag>
              </template>
            </el-table-column>
            <el-table-column prop="alert_level" label="级别" width="100" />
            <el-table-column prop="root_cause" label="根因" min-width="220" show-overflow-tooltip />
            <el-table-column prop="confidence" label="置信度" width="100" />
            <el-table-column label="时间" width="180">
              <template #default="{ row }">{{ formatTime(row.created_at) }}</template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-tab-pane>

      <el-tab-pane label="模型配置" name="config">
        <el-card>
          <template #header>
            <div class="section-header">
              <span>自定义 API 接入</span>
              <el-button size="small" type="primary" icon="Plus" @click="openConfigDialog()">新增配置</el-button>
            </div>
          </template>

          <el-alert
            type="info"
            :closable="false"
            show-icon
            class="mb-12"
            title="支持 OpenAI 兼容 API / 私有网关 / 三方模型代理。"
          />

          <el-descriptions v-if="runtimeConfig" :column="2" border size="small" class="mb-12">
            <el-descriptions-item label="当前 Provider">{{ runtimeConfig.provider || '-' }}</el-descriptions-item>
            <el-descriptions-item label="当前 Model">{{ runtimeConfig.model || '-' }}</el-descriptions-item>
            <el-descriptions-item label="Auth 类型">{{ runtimeConfig.auth_type || '-' }}</el-descriptions-item>
            <el-descriptions-item label="超时">{{ runtimeConfig.timeout_second || 0 }}s</el-descriptions-item>
            <el-descriptions-item label="Base URL" :span="2">{{ runtimeConfig.base_url || '-' }}</el-descriptions-item>
          </el-descriptions>

          <el-table :fit="true" :data="providerConfigs" v-loading="configLoading" stripe>
            <el-table-column prop="name" label="名称" min-width="140" />
            <el-table-column prop="provider" label="Provider" width="110" />
            <el-table-column prop="base_url" label="Base URL" min-width="240" show-overflow-tooltip />
            <el-table-column prop="model" label="Model" min-width="160" show-overflow-tooltip />
            <el-table-column prop="auth_type" label="Auth" width="110" />
            <el-table-column prop="timeout_second" label="超时(s)" width="90" />
            <el-table-column label="当前" width="80">
              <template #default="{ row }">
                <el-tag v-if="row.active" type="success">激活</el-tag>
                <span v-else>-</span>
              </template>
            </el-table-column>
            <el-table-column label="操作" width="330" fixed="right">
              <template #default="{ row }">
                <el-button size="small" @click="openConfigDialog(row)">编辑</el-button>
                <el-button size="small" type="primary" plain @click="activateConfig(row)" :disabled="row.active">设为当前</el-button>
                <el-button size="small" type="warning" plain @click="testConfig(row)">测试</el-button>
                <el-button size="small" type="danger" plain @click="removeConfig(row)">删除</el-button>
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-tab-pane>

      <el-tab-pane label="AI Ops闭环" name="ops">
        <AIOpsLoopPanel />
      </el-tab-pane>
    </el-tabs>

    <el-dialog append-to-body v-model="configDialogVisible" :title="configEditing ? '编辑模型配置' : '新增模型配置'" width="700px" @closed="handleConfigDialogClosed">
      <el-form :model="configForm" label-width="110px">
        <el-form-item label="快捷预设">
          <div style="display: flex; flex-wrap: wrap; gap: 6px">
            <el-tag
              v-for="p in presetModels"
              :key="p.name"
              type="primary"
              effect="plain"
              style="cursor: pointer"
              @click="applyPreset(p)"
            >
              {{ p.name }}
            </el-tag>
          </div>
        </el-form-item>
        <el-form-item label="配置名称" required>
          <el-input v-model="configForm.name" placeholder="如：OpenAI-Prod" />
        </el-form-item>
        <el-row :gutter="12">
          <el-col :span="12">
            <el-form-item label="Provider">
              <el-select v-model="configForm.provider" style="width: 100%">
                <el-option label="openai" value="openai" />
                <el-option label="ollama" value="ollama" />
                <el-option label="custom" value="custom" />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="Auth 类型">
              <el-select v-model="configForm.auth_type" style="width: 100%">
                <el-option label="bearer" value="bearer" />
                <el-option label="x-api-key" value="x-api-key" />
                <el-option label="api-key" value="api-key" />
                <el-option label="none" value="none" />
              </el-select>
            </el-form-item>
          </el-col>
        </el-row>
        <el-form-item label="Base URL" required>
          <el-input v-model="configForm.base_url" placeholder="如：https://api.openai.com/v1" />
        </el-form-item>
        <el-row :gutter="12">
          <el-col :span="12">
            <el-form-item label="模型" required>
              <el-input v-model="configForm.model" placeholder="如：gpt-4o-mini" />
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="超时(秒)">
              <el-input-number v-model="configForm.timeout_second" :min="5" :max="300" :step="5" />
            </el-form-item>
          </el-col>
        </el-row>
        <el-form-item label="API Key">
          <el-input v-model="configForm.api_key" type="password" show-password :placeholder="configEditing ? '已加载当前 API Key，可直接修改' : '请输入 API Key'" />
        </el-form-item>
        <el-form-item label="附加请求头">
          <el-input
            v-model="configForm.extra_headers"
            type="textarea"
            :rows="3"
            placeholder='JSON对象，如 {"x-tenant":"ops","x-region":"cn"}'
          />
        </el-form-item>
        <el-form-item label="说明">
          <el-input v-model="configForm.description" type="textarea" :rows="2" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="configDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="configSaving" @click="saveConfig">保存</el-button>
      </template>
    </el-dialog>
  </el-card>
</template>

<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import axios from 'axios'
import { ElMessage, ElMessageBox } from 'element-plus'
import { ChevronRight as ChevronRightIcon, Sparkles as SparklesIcon } from 'lucide-vue-next'
import { getErrorMessage, isCancelError } from '@/utils/error'
import { renderOpsMarkdown, handleOpsCodeCopyClick } from '@/utils/opsMarkdown'
import AIOpsLoopPanel from '@/components/ai/AIOpsLoopPanel.vue'

const emptyGuideCards = [
  {
    title: '排查高负载节点',
    desc: '检查当前 CPU / 内存 / Load 异常主机并给出止血命令',
    prompt: '请排查当前平台中 CPU 或内存水位最高的节点，分析可能根因并给出排查与止血 Shell 命令。'
  },
  {
    title: '分析近期告警趋势',
    desc: '汇总未恢复告警的根因分布与高频故障节点',
    prompt: '请分析近期未恢复与高频触发的告警事件，按根因和主机汇总处理优先级建议。'
  },
  {
    title: '生成 Nginx 限流配置',
    desc: '输出生产级 limit_req 限流与上游熔断配置模板',
    prompt: '请生成一份生产级 Nginx 限流与上游熔断配置（包含 limit_req_zone、连接数限制和 502/504 容错参数）。'
  },
  {
    title: '巡检临期云资源与证书',
    desc: '盘点 14 天内到期实例与 SSL 证书续期清单',
    prompt: '帮我整理14天内到期云资源与 SSL 证书清单，按项目分类并给出续费优先级建议。'
  }
]

const onChatMarkdownClick = (event) => {
  handleOpsCodeCopyClick(event, () => ElMessage.success('代码已复制'))
}

const route = useRoute()

const activeTab = ref('chat')
const chatting = ref(false)
const analyzing = ref(false)
const historyLoading = ref(false)
const targetLoading = ref(false)
const pullingLogs = ref(false)

const sessions = ref([])
const activeSessionId = ref('')
const messages = ref([])
const chatInputRef = ref(null)
const chatScrollRef = ref(null)
const chatInput = ref('')
const chatContext = ref('')
const dockerHosts = ref([])
const dockerServices = ref([])
const dockerContainers = ref([])
const k8sClusters = ref([])
const k8sNamespaces = ref([])
const k8sPods = ref([])
const k8sContainers = ref([])
const chatQuickPrompts = [
  '帮我整理14天内到期云资源清单，按项目分类生成发给财务的续费文案',
  '盘点 CentOS 6.5 和 MySQL 5.6 老旧系统实例及所属项目',
  '按项目维度统计全部云资源分布（ECS/RDS/OSS/SLB/域名）',
  '帮我梳理当前异常的排障路径与 10 分钟止血方案'
]
const chatRunbookTemplate = ref('k8s_crashloop')
const chatProgressText = ref('等待发送请求')
const LAST_BUSINESS_CONTEXT_KEY = 'lao:last-business-context'
const autoContextEnabled = ref(true)
const lastBusinessContext = ref(null)
const contextPackPreview = ref(null)
const contextPackLoading = ref(false)
const runbookTemplates = [
  { value: 'k8s_crashloop', label: 'K8s CrashLoopBackOff' },
  { value: 'k8s_notready', label: 'K8s Pod NotReady' },
  { value: 'docker_restart', label: 'Docker 容器重启风暴' },
  { value: 'latency_spike', label: '接口延迟突增' }
]
const analyzeTemplates = [
  { value: 'cpu', label: 'CPU 持续升高' },
  { value: 'oom', label: '内存上涨/OOM' },
  { value: 'timeout', label: '接口超时/延迟抖动' },
  { value: 'db', label: '数据库连接异常' }
]

const analyzeForm = reactive({
  sourceType: 'manual',
  template: '',
  hostId: '',
  targetId: '',
  clusterId: '',
  namespace: '',
  podName: '',
  containerName: '',
  tail: 300,
  service: '',
  logs: '',
  context: '',
  attachPromContext: true
})
const analysisResult = ref(null)
const analysisHistory = ref([])
const providerConfigs = ref([])
const runtimeConfig = ref(null)
const configLoading = ref(false)
const configSaving = ref(false)
const configDialogVisible = ref(false)
const configEditing = ref(false)
const configForm = reactive({
  id: '',
  name: '',
  provider: 'openai',
  base_url: '',
  model: 'gpt-3.5-turbo',
  auth_type: 'bearer',
  api_key: '',
  timeout_second: 60,
  extra_headers: '{}',
  description: ''
})

const presetModels = [
  { name: 'DeepSeek (推荐/国内高性价比)', provider: 'openai', base_url: 'https://api.deepseek.com/v1', model: 'deepseek-chat', auth_type: 'bearer', description: 'DeepSeek 官方大模型，高性价比与强逻辑运维推导' },
  { name: 'OpenAI (GPT-4o Mini)', provider: 'openai', base_url: 'https://api.openai.com/v1', model: 'gpt-4o-mini', auth_type: 'bearer', description: 'OpenAI 官方通用大模型' },
  { name: 'Qwen / 通义千问 (阿里云)', provider: 'openai', base_url: 'https://dashscope.aliyuncs.com/compatible-mode/v1', model: 'qwen-max', auth_type: 'bearer', description: '阿里云通义千问 OpenAI 兼容端点' },
  { name: 'Kimi / 月之暗面', provider: 'openai', base_url: 'https://api.moonshot.cn/v1', model: 'moonshot-v1-8k', auth_type: 'bearer', description: 'Moonshot 长上下文分析模型' },
  { name: 'Ollama 本地私有化模型', provider: 'ollama', base_url: 'http://localhost:11434/api', model: 'qwen2.5:7b', auth_type: 'none', description: '私有部署 Ollama 本地运行模型' },
  { name: 'Google Gemini', provider: 'gemini', base_url: 'https://generativelanguage.googleapis.com/v1beta', model: 'gemini-2.5-flash', auth_type: 'x-api-key', description: 'Google 官方 Gemini 端点' }
]

const applyPreset = (preset) => {
  configForm.name = preset.name
  configForm.provider = preset.provider
  configForm.base_url = preset.base_url
  configForm.model = preset.model
  configForm.auth_type = preset.auth_type
  configForm.description = preset.description
  ElMessage.success(`已应用预设【${preset.name}】，请输入对应 API Key 保持或保存`)
}

const authHeaders = () => ({ Authorization: `Bearer ${localStorage.getItem('token')}` })

const activeSessionTitle = computed(() => sessions.value.find(item => item.id === activeSessionId.value)?.title || '新会话')
const analyzeTargets = computed(() => (analyzeForm.sourceType === 'service' ? dockerServices.value : dockerContainers.value))
const contextScopeLabel = computed(() => {
  const scope = contextPackPreview.value?.scope
  switch (scope) {
    case 'asset': return '资产上下文'
    case 'k8s': return '容器/K8s上下文'
    case 'monitor': return '监控上下文'
    case 'delivery': return '交付上下文'
    case 'system': return '系统上下文'
    default: return '通用上下文'
  }
})

const formatTime = (value) => {
  if (!value) return '-'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '-'
  return date.toLocaleString()
}

const progressPhases = [
  '已提交请求，正在构建上下文',
  '上下文已准备，正在调用大模型',
  '模型已返回，正在整理最终回复'
]
let progressTimer = null

const startChatProgress = () => {
  let phaseIndex = 0
  const startedAt = Date.now()
  chatProgressText.value = progressPhases[phaseIndex]
  clearInterval(progressTimer)
  progressTimer = window.setInterval(() => {
    phaseIndex = Math.min(phaseIndex + 1, progressPhases.length - 1)
    const elapsed = Math.max(1, Math.floor((Date.now() - startedAt) / 1000))
    chatProgressText.value = `${progressPhases[phaseIndex]} · 已等待 ${elapsed}s`
  }, 1400)
}

const stopChatProgress = () => {
  clearInterval(progressTimer)
  progressTimer = null
  chatProgressText.value = '等待发送请求'
}

const scrollChatToBottom = async () => {
  await nextTick()
  const el = chatScrollRef.value
  if (!el) return
  if (typeof el.setScrollTop === 'function') {
    el.setScrollTop(10 ** 8)
  } else {
    el.scrollTop = el.scrollHeight
  }
}

const focusChatInput = async () => {
  await nextTick()
  chatInputRef.value?.focus?.()
}

const messageMeta = (msg) => {
  try {
    if (!msg?.meta) return {}
    return typeof msg.meta === 'string' ? JSON.parse(msg.meta) : (msg.meta || {})
  } catch {
    return {}
  }
}

const setMessageMeta = (messageId, nextMeta) => {
  const idx = messages.value.findIndex((item) => item.id === messageId)
  if (idx < 0) return
  messages.value[idx] = {
    ...messages.value[idx],
    meta: JSON.stringify(nextMeta || {})
  }
}

const readLastBusinessContext = () => {
  try {
    const raw = localStorage.getItem(LAST_BUSINESS_CONTEXT_KEY)
    if (!raw) return null
    return JSON.parse(raw)
  } catch {
    return null
  }
}

const buildContextHintPayload = () => {
  const item = lastBusinessContext.value
  if (!item?.path) return null
  return {
    path: item.path || '',
    full_path: item.full_path || item.path || '',
    title: item.title || '',
    query: item.query || {}
  }
}

const syncLastBusinessContext = () => {
  lastBusinessContext.value = readLastBusinessContext()
}

const refreshContextPackPreview = async () => {
  syncLastBusinessContext()
  const hint = buildContextHintPayload()
  if (!hint || !autoContextEnabled.value) {
    contextPackPreview.value = null
    return
  }
  contextPackLoading.value = true
  try {
    const res = await axios.post('/api/v1/ai/context-pack', { context_hint: hint }, { headers: authHeaders() })
    if (res.data?.code === 0) {
      contextPackPreview.value = res.data.data || null
    }
  } catch (err) {
    contextPackPreview.value = null
    ElMessage.error(getErrorMessage(err, '获取自动上下文失败'))
  } finally {
    contextPackLoading.value = false
  }
}

const copyMessage = async (content) => {
  try {
    await navigator.clipboard.writeText(String(content || ''))
    ElMessage.success('已复制到剪贴板')
  } catch {
    ElMessage.error('复制失败，请检查浏览器权限')
  }
}

const createApprovalWorkOrder = async (msg) => {
  const meta = messageMeta(msg)
  if (meta.execution_plan?.created_workorder_id) {
    ElMessage.success(`审批工单已存在：${meta.execution_plan.created_workorder_id}`)
    return
  }
  try {
    const res = await axios.post(`/api/v1/ai/messages/${msg.id}/create-workorder`, {}, { headers: authHeaders() })
    if (res.data?.code === 0) {
      const workorderId = res.data.data?.order?.id || ''
      const nextMeta = {
        ...meta,
        execution_plan: {
          ...(meta.execution_plan || {}),
          created_workorder_id: workorderId
        }
      }
      setMessageMeta(msg.id, nextMeta)
      ElMessage.success(`审批工单已创建${workorderId ? `：${workorderId}` : ''}`)
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '创建审批工单失败'))
  }
}

const reuseMessage = async (content) => {
  chatInput.value = String(content || '')
  await focusChatInput()
  ElMessage.success('已将内容放回输入框')
}

const fetchSessions = async () => {
  try {
    const res = await axios.get('/api/v1/ai/sessions', { headers: authHeaders() })
    if (res.data?.code === 0) {
      sessions.value = res.data.data || []
      const activeExists = sessions.value.some(item => item.id === activeSessionId.value)
      if (activeSessionId.value && !activeExists) {
        activeSessionId.value = ''
        messages.value = []
      }
      if (!activeSessionId.value && sessions.value.length) {
        await selectSession(sessions.value[0])
      } else if (!sessions.value.length) {
        messages.value = []
      }
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '获取会话失败'))
  }
}

const fetchMessages = async () => {
  if (!activeSessionId.value) {
    messages.value = []
    return
  }
  try {
    const res = await axios.get(`/api/v1/ai/sessions/${activeSessionId.value}/messages`, { headers: authHeaders() })
    if (res.data?.code === 0) messages.value = res.data.data || []
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '获取消息失败'))
  }
}

const selectSession = async (item) => {
  activeSessionId.value = item.id
  await fetchMessages()
  await scrollChatToBottom()
}

const startNewSession = async () => {
  try {
    const res = await axios.post('/api/v1/ai/sessions', { title: '新会话' }, { headers: authHeaders() })
    if (res.data?.code === 0 && res.data.data?.id) {
      activeSessionId.value = res.data.data.id
      chatInput.value = ''
      chatContext.value = ''
      await fetchSessions()
      await fetchMessages()
      await scrollChatToBottom()
      await focusChatInput()
      return
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '创建会话失败'))
  }
  // 兜底：保留本地清空态
  activeSessionId.value = ''
  messages.value = []
  chatInput.value = ''
  chatContext.value = ''
}

const sendChat = async () => {
  const message = chatInput.value.trim()
  if (!message) {
    ElMessage.warning('请输入消息')
    return
  }

  const riskyKeywords = ['删除', '重启', '回滚', '扩容', '缩容', '停止', 'drain', 'rm -rf', 'drop table']
  const riskyHit = riskyKeywords.find((item) => message.toLowerCase().includes(item.toLowerCase()))
  if (riskyHit) {
    try {
      await ElMessageBox.confirm(
        `检测到高风险关键词「${riskyHit}」，建议你先让 AI 输出“只读检查步骤 + 回滚方案 + 执行前置条件”。是否继续发送？`,
        '高风险操作提醒',
        { type: 'warning', confirmButtonText: '继续发送', cancelButtonText: '取消' }
      )
    } catch {
      return
    }
  }

  chatting.value = true
  startChatProgress()
  await scrollChatToBottom()
  try {
    const contextHint = buildContextHintPayload()
    const res = await axios.post('/api/v1/ai/chat', {
      session_id: activeSessionId.value || '',
      message,
      context: chatContext.value?.trim() || '',
      auto_context: Boolean(autoContextEnabled.value && contextHint),
      context_hint: autoContextEnabled.value ? contextHint : null
    }, { headers: authHeaders() })

    if (res.data?.code === 0 && res.data.data) {
      activeSessionId.value = res.data.data.session_id || activeSessionId.value
      contextPackPreview.value = res.data.data.context_pack || contextPackPreview.value
      chatInput.value = ''
      await fetchSessions()
      await fetchMessages()
      await scrollChatToBottom()
      await focusChatInput()
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '发送失败'))
  } finally {
    chatting.value = false
    stopChatProgress()
  }
}

const applyChatPrompt = (text) => {
  if (!text) return
  if (chatInput.value.trim()) {
    chatInput.value = `${chatInput.value.trim()}\n${text}`
  } else {
    chatInput.value = text
  }
}

const buildRunbookContext = () => {
  if (analyzeForm.sourceType === 'k8s-pod') {
    const cluster = k8sClusters.value.find((item) => item.id === analyzeForm.clusterId)
    return `目标: cluster=${cluster?.display_name || cluster?.name || '-'}, ns=${analyzeForm.namespace || '-'}, pod=${analyzeForm.podName || '-'}, container=${analyzeForm.containerName || '-'}`
  }
  if (analyzeForm.sourceType === 'service' || analyzeForm.sourceType === 'container') {
    const host = dockerHosts.value.find((item) => item.id === analyzeForm.hostId)
    const target = analyzeTargets.value.find((item) => item.id === analyzeForm.targetId)
    return `目标: docker_host=${host?.name || host?.id || '-'}, object=${target?.label || '-'}`
  }
  return '目标: 请先补充环境、版本、最近变更与异常时间窗口'
}

const applyRunbookTemplate = () => {
  const context = buildRunbookContext()
  const promptMap = {
    k8s_crashloop: `请输出 K8s CrashLoopBackOff 的分层 Runbook：\n1) 只读检查命令（kubectl describe/logs/events）\n2) 根因判断分支与判定条件\n3) 10分钟止血动作（最小变更）\n4) 永久修复建议\n5) 回滚与验证清单\n${context}`,
    k8s_notready: `请输出 K8s Pod NotReady 排障 Runbook：\n1) 调度/节点/网络/DNS 四层检查命令\n2) 每一步预期结果与异常分支\n3) 可执行修复动作（带风险说明）\n4) 复盘指标与告警阈值建议\n${context}`,
    docker_restart: `请输出 Docker 容器重启风暴 Runbook：\n1) restart policy / 健康检查 / 退出码核查\n2) 日志与资源指标关联分析\n3) 先止血再修复的执行顺序\n4) 回滚条件与自动化脚本建议\n${context}`,
    latency_spike: `请输出接口延迟突增 Runbook：\n1) 网关、应用、DB、依赖服务逐层定位\n2) 每层最关键3条命令与阈值\n3) 快速降级与限流建议\n4) 事后优化项（容量、连接池、缓存）\n${context}`
  }
  const prompt = promptMap[chatRunbookTemplate.value]
  if (!prompt) return
  applyChatPrompt(prompt)
}

const removeSession = async (item) => {
  try {
    await ElMessageBox.confirm('确认删除该会话?', '提示', { type: 'warning' })
    await axios.delete(`/api/v1/ai/sessions/${item.id}`, { headers: authHeaders() })
    ElMessage.success('删除成功')
    if (activeSessionId.value === item.id) {
      activeSessionId.value = ''
      messages.value = []
    }
    await fetchSessions()
  } catch (err) {
    if (!isCancelError(err)) ElMessage.error(getErrorMessage(err, '删除失败'))
  }
}

const fetchDockerHosts = async () => {
  try {
    const res = await axios.get('/api/v1/docker/hosts', { headers: authHeaders() })
    if (res.data?.code === 0) {
      dockerHosts.value = res.data.data || []
      if (!analyzeForm.hostId && dockerHosts.value.length) {
        analyzeForm.hostId = dockerHosts.value[0].id
      }
    }
  } catch (err) {
    dockerHosts.value = []
  }
}

const fetchK8sClusters = async () => {
  try {
    const res = await axios.get('/api/v1/k8s/clusters', { headers: authHeaders() })
    if (res.data?.code === 0) {
      k8sClusters.value = res.data.data || []
      if (!analyzeForm.clusterId && k8sClusters.value.length) {
        analyzeForm.clusterId = k8sClusters.value[0].id
      }
    }
  } catch (err) {
    k8sClusters.value = []
  }
}

const loadDockerTargets = async () => {
  if (!analyzeForm.hostId) {
    dockerServices.value = []
    dockerContainers.value = []
    analyzeForm.targetId = ''
    return
  }
  targetLoading.value = true
  try {
    const [servicesRes, containersRes] = await Promise.all([
      axios.get(`/api/v1/docker/hosts/${analyzeForm.hostId}/services`, { headers: authHeaders() }),
      axios.get(`/api/v1/docker/hosts/${analyzeForm.hostId}/containers`, { headers: authHeaders() })
    ])
    const services = servicesRes.data?.code === 0 ? (servicesRes.data.data || []) : []
    const containers = containersRes.data?.code === 0 ? (containersRes.data.data || []) : []
    dockerServices.value = services.map((item) => ({
      id: item.ID || item.id,
      label: `${item.Name || item.name || item.ID || item.id} (${item.Replicas || '-'})`
    }))
    dockerContainers.value = containers.map((item) => {
      const name = Array.isArray(item.names) ? (item.names[0] || item.id) : (item.name || item.id)
      return {
        id: item.id,
        label: `${name || item.id} (${item.status || '-'})`
      }
    })
    if (analyzeForm.targetId) {
      const exists = analyzeTargets.value.some((item) => item.id === analyzeForm.targetId)
      if (!exists) analyzeForm.targetId = ''
    }
  } catch (err) {
    dockerServices.value = []
    dockerContainers.value = []
    analyzeForm.targetId = ''
  } finally {
    targetLoading.value = false
  }
}

const loadK8sNamespaces = async () => {
  if (!analyzeForm.clusterId) {
    k8sNamespaces.value = []
    analyzeForm.namespace = ''
    return
  }
  targetLoading.value = true
  try {
    const res = await axios.get(`/api/v1/k8s/clusters/${analyzeForm.clusterId}/namespaces`, { headers: authHeaders() })
    const list = res.data?.code === 0 ? (res.data.data || []) : []
    k8sNamespaces.value = list
    if (!analyzeForm.namespace && k8sNamespaces.value.length) {
      analyzeForm.namespace = k8sNamespaces.value[0].name
    }
  } catch (err) {
    k8sNamespaces.value = []
    analyzeForm.namespace = ''
  } finally {
    targetLoading.value = false
  }
}

const loadK8sPods = async () => {
  if (!analyzeForm.clusterId || !analyzeForm.namespace) {
    k8sPods.value = []
    k8sContainers.value = []
    analyzeForm.podName = ''
    analyzeForm.containerName = ''
    return
  }
  targetLoading.value = true
  try {
    const res = await axios.get(`/api/v1/k8s/clusters/${analyzeForm.clusterId}/namespaces/${analyzeForm.namespace}/pods`, {
      headers: authHeaders()
    })
    k8sPods.value = res.data?.code === 0 ? (res.data.data || []) : []
    if (!k8sPods.value.some((p) => p.name === analyzeForm.podName)) {
      analyzeForm.podName = ''
      analyzeForm.containerName = ''
      k8sContainers.value = []
    }
  } catch (err) {
    k8sPods.value = []
    k8sContainers.value = []
    analyzeForm.podName = ''
    analyzeForm.containerName = ''
  } finally {
    targetLoading.value = false
  }
}

const loadAnalyzeTargets = async () => {
  if (analyzeForm.sourceType === 'service' || analyzeForm.sourceType === 'container') {
    await loadDockerTargets()
    return
  }
  if (analyzeForm.sourceType === 'k8s-pod') {
    await loadK8sNamespaces()
    await loadK8sPods()
  }
}

const onAnalyzeHostChange = async () => {
  analyzeForm.targetId = ''
  await loadDockerTargets()
}

const onAnalyzeClusterChange = async () => {
  analyzeForm.namespace = ''
  analyzeForm.podName = ''
  analyzeForm.containerName = ''
  await loadK8sNamespaces()
  await loadK8sPods()
}

const onAnalyzeNamespaceChange = async () => {
  analyzeForm.podName = ''
  analyzeForm.containerName = ''
  await loadK8sPods()
}

const onAnalyzePodChange = () => {
  const pod = k8sPods.value.find((item) => item.name === analyzeForm.podName)
  const containers = Array.isArray(pod?.containers) ? pod.containers : []
  k8sContainers.value = containers
  if (containers.length === 1) {
    analyzeForm.containerName = containers[0].name
  } else if (!containers.some((c) => c.name === analyzeForm.containerName)) {
    analyzeForm.containerName = ''
  }
}

const selectedTargetLabel = () => {
  if (analyzeForm.sourceType === 'k8s-pod') return analyzeForm.podName || ''
  const target = analyzeTargets.value.find((item) => item.id === analyzeForm.targetId)
  if (!target) return ''
  return String(target.label || '').split('(')[0].trim()
}

const applyAnalyzeTemplate = () => {
  const tpl = analyzeForm.template
  if (!tpl) return
  const serviceName = analyzeForm.service?.trim() || selectedTargetLabel()
  if (serviceName) analyzeForm.service = serviceName

  const templateMap = {
    cpu: '症状: CPU 持续高于 80%。请重点判断是否存在热点接口、无限重试、批任务突增、GC 抖动，并给出可验证步骤。',
    oom: '症状: 内存持续上涨或 OOMKilled。请分析内存泄漏、缓存膨胀、请求堆积、对象生命周期问题，并给出止血建议。',
    timeout: '症状: 接口超时与延迟波动。请分析上下游依赖、连接池、DNS/网络抖动、线程池耗尽等因素，并给出排查顺序。',
    db: '症状: 数据库连接错误/慢查询。请分析连接池、锁等待、慢 SQL、突发流量与配置项风险，并给出优化建议。'
  }
  const append = templateMap[tpl] || ''
  if (!append) return
  analyzeForm.context = analyzeForm.context ? `${analyzeForm.context}\n${append}` : append
}

const buildSourceContext = () => {
  if (analyzeForm.sourceType === 'service' || analyzeForm.sourceType === 'container') {
    const host = dockerHosts.value.find((item) => item.id === analyzeForm.hostId)
    const target = analyzeTargets.value.find((item) => item.id === analyzeForm.targetId)
    return `日志来源: docker/${analyzeForm.sourceType}, 主机=${host?.name || host?.id || '-'}, 目标=${target?.label || '-'}, tail=${analyzeForm.tail}`
  }
  if (analyzeForm.sourceType === 'k8s-pod') {
    const cluster = k8sClusters.value.find((item) => item.id === analyzeForm.clusterId)
    const containerName = analyzeForm.containerName || '-'
    return `日志来源: k8s/pod, 集群=${cluster?.display_name || cluster?.name || analyzeForm.clusterId || '-'}, 命名空间=${analyzeForm.namespace || '-'}, Pod=${analyzeForm.podName || '-'}, 容器=${containerName}, tail=${analyzeForm.tail}`
  }
  return '日志来源: manual/paste'
}

const pullTargetLogs = async () => {
  let endpoint = ''
  let params = { tail: analyzeForm.tail, timestamps: 1 }
  let warnText = ''

  if (analyzeForm.sourceType === 'service' || analyzeForm.sourceType === 'container') {
    if (!analyzeForm.hostId) {
      ElMessage.warning('请先选择主机')
      return
    }
    if (!analyzeForm.targetId) {
      ElMessage.warning(`请先选择${analyzeForm.sourceType === 'service' ? '服务' : '容器'}`)
      return
    }
    endpoint = analyzeForm.sourceType === 'service'
      ? `/api/v1/docker/hosts/${analyzeForm.hostId}/services/${analyzeForm.targetId}/logs`
      : `/api/v1/docker/hosts/${analyzeForm.hostId}/containers/${analyzeForm.targetId}/logs`
    warnText = analyzeForm.sourceType === 'service'
      ? '未获取到服务日志（请确认当前节点是 Swarm manager）'
      : '未获取到容器日志'
  } else if (analyzeForm.sourceType === 'k8s-pod') {
    if (!analyzeForm.clusterId || !analyzeForm.namespace || !analyzeForm.podName) {
      ElMessage.warning('请先选择集群、命名空间和 Pod')
      return
    }
    endpoint = `/api/v1/k8s/clusters/${analyzeForm.clusterId}/namespaces/${analyzeForm.namespace}/pods/${analyzeForm.podName}/logs`
    params = { tail: analyzeForm.tail }
    if (analyzeForm.containerName) params.container = analyzeForm.containerName
    warnText = '未获取到 Pod 日志'
  } else {
    ElMessage.warning('手动粘贴模式无需拉取日志')
    return
  }

  pullingLogs.value = true
  try {
    const res = await axios.get(endpoint, { headers: authHeaders(), params })
    if (res.data?.code === 0) {
      analyzeForm.logs = String(res.data.data || '').trim()
      if (!analyzeForm.logs) {
        ElMessage.warning(warnText)
        return
      }
      if (!analyzeForm.service.trim()) {
        analyzeForm.service = selectedTargetLabel()
      }
      ElMessage.success('日志拉取成功')
    } else {
      ElMessage.error(res.data?.message || '日志拉取失败')
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '日志拉取失败'))
  } finally {
    pullingLogs.value = false
  }
}

const escapePromRegex = (v) => String(v || '').replace(/[.*+?^${}()|[\]\\]/g, '\\$&')

const fetchPromInstant = async (query) => {
  const res = await axios.get('/api/v1/monitor/prometheus/query', {
    headers: authHeaders(),
    params: { query }
  })
  if (res.data?.status === 'success') {
    return res.data?.data?.result || []
  }
  return []
}

const buildPromContext = async (serviceName) => {
  const key = escapePromRegex(serviceName)
  if (!key) return ''
  const cpuQuery = `sum(rate(container_cpu_usage_seconds_total{name=~".*${key}.*"}[5m]))`
  const memQuery = `sum(container_memory_working_set_bytes{name=~".*${key}.*"}) / 1024 / 1024`
  const [cpuRes, memRes] = await Promise.allSettled([fetchPromInstant(cpuQuery), fetchPromInstant(memQuery)])
  const cpu = cpuRes.status === 'fulfilled' ? Number(cpuRes.value?.[0]?.value?.[1] || 0) : 0
  const mem = memRes.status === 'fulfilled' ? Number(memRes.value?.[0]?.value?.[1] || 0) : 0
  if (cpu <= 0 && mem <= 0) return ''
  return `Prometheus 摘要(最近5分钟): CPU=${cpu.toFixed(3)} 核, 内存=${mem.toFixed(1)} MiB`
}

const analyzeLogs = async () => {
  if (!analyzeForm.logs.trim()) {
    ElMessage.warning('请输入日志内容')
    return
  }
  const resolvedService = analyzeForm.service.trim() || selectedTargetLabel() || 'unknown-service'
  analyzing.value = true
  try {
    const logs = analyzeForm.logs
      .split('\n')
      .map(item => item.trim())
      .filter(Boolean)
    let contextText = analyzeForm.context || ''
    const sourceContext = buildSourceContext()
    if (sourceContext) {
      contextText = contextText ? `${contextText}\n${sourceContext}` : sourceContext
    }
    if (analyzeForm.attachPromContext) {
      const promContext = await buildPromContext(resolvedService)
      if (promContext) {
        contextText = contextText ? `${contextText}\n${promContext}` : promContext
      }
    }
    const res = await axios.post('/api/v1/ai/analyze/logs-detailed', {
      logs,
      service: resolvedService,
      context: contextText
    }, { headers: authHeaders() })

    if (res.data?.code === 0) {
      analysisResult.value = res.data.data || null
      ElMessage.success('分析完成')
      await fetchHistory()
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '分析失败'))
  } finally {
    analyzing.value = false
  }
}

const fetchHistory = async () => {
  historyLoading.value = true
  try {
    const service = analyzeForm.service || selectedTargetLabel() || undefined
    const res = await axios.get('/api/v1/ai/analyze/history', {
      headers: authHeaders(),
      params: { service }
    })
    if (res.data?.code === 0) analysisHistory.value = res.data.data || []
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '加载历史失败'))
  } finally {
    historyLoading.value = false
  }
}

const fetchConfigs = async () => {
  configLoading.value = true
  try {
    const res = await axios.get('/api/v1/ai/configs', { headers: authHeaders() })
    if (res.data?.code === 0) {
      providerConfigs.value = res.data.data?.configs || []
      runtimeConfig.value = res.data.data?.runtime || null
    }
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '加载模型配置失败'))
  } finally {
    configLoading.value = false
  }
}

const resetConfigForm = () => {
  configForm.id = ''
  configForm.name = ''
  configForm.provider = 'openai'
  configForm.base_url = ''
  configForm.model = 'gpt-3.5-turbo'
  configForm.auth_type = 'bearer'
  configForm.api_key = ''
  configForm.timeout_second = 60
  configForm.extra_headers = '{}'
  configForm.description = ''
}

const handleConfigDialogClosed = () => {
  configEditing.value = false
  resetConfigForm()
}

const openConfigDialog = async (row) => {
  resetConfigForm()
  configEditing.value = !!row
  if (row) {
    try {
      const res = await axios.get(`/api/v1/ai/configs/${row.id}`, { headers: authHeaders() })
      if (res.data.code === 0) {
        const data = res.data.data || {}
        configForm.id = data.id
        configForm.name = data.name || ''
        configForm.provider = data.provider || 'openai'
        configForm.base_url = data.base_url || ''
        configForm.model = data.model || 'gpt-3.5-turbo'
        configForm.auth_type = data.auth_type || 'bearer'
        configForm.api_key = data.api_key || ''
        configForm.timeout_second = Number(data.timeout_second || 60)
        configForm.extra_headers = data.extra_headers || '{}'
        configForm.description = data.description || ''
      }
    } catch (err) {
      ElMessage.error(getErrorMessage(err, '加载模型配置详情失败'))
      return
    }
  }
  configDialogVisible.value = true
}

const saveConfig = async () => {
  if (!configForm.name.trim()) {
    ElMessage.warning('请输入配置名称')
    return
  }
  if (!configForm.base_url.trim()) {
    ElMessage.warning('请输入 Base URL')
    return
  }
  if (!configForm.model.trim()) {
    ElMessage.warning('请输入模型名称')
    return
  }
  let headersPayload = {}
  const rawHeaders = (configForm.extra_headers || '').trim()
  if (rawHeaders) {
    try {
      headersPayload = JSON.parse(rawHeaders)
    } catch {
      ElMessage.warning('附加请求头必须是 JSON 对象')
      return
    }
  }

  configSaving.value = true
  try {
    const payload = {
      name: configForm.name.trim(),
      provider: configForm.provider,
      base_url: configForm.base_url.trim(),
      model: configForm.model.trim(),
      auth_type: configForm.auth_type,
      api_key: configForm.api_key || '',
      timeout_second: Number(configForm.timeout_second || 60),
      extra_headers: headersPayload,
      description: configForm.description
    }
    if (configEditing.value && configForm.id) {
      await axios.put(`/api/v1/ai/configs/${configForm.id}`, payload, { headers: authHeaders() })
      ElMessage.success('配置已更新')
    } else {
      await axios.post('/api/v1/ai/configs', payload, { headers: authHeaders() })
      ElMessage.success('配置已创建')
    }
    configDialogVisible.value = false
    await fetchConfigs()
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '保存配置失败'))
  } finally {
    configSaving.value = false
  }
}

const activateConfig = async (row) => {
  try {
    await axios.post(`/api/v1/ai/configs/${row.id}/activate`, {}, { headers: authHeaders() })
    ElMessage.success('已切换为当前模型配置')
    await fetchConfigs()
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '激活失败'))
  }
}

const testConfig = async (row) => {
  try {
    const res = await axios.post(`/api/v1/ai/configs/${row.id}/test`, {}, { headers: authHeaders() })
    const info = res.data?.data?.reply ? `，返回: ${String(res.data.data.reply).slice(0, 30)}` : ''
    ElMessage.success(`测试通过${info}`)
  } catch (err) {
    ElMessage.error(getErrorMessage(err, '测试失败'))
  }
}

const removeConfig = async (row) => {
  try {
    await ElMessageBox.confirm(`确认删除模型配置 ${row.name} ?`, '提示', { type: 'warning' })
    await axios.delete(`/api/v1/ai/configs/${row.id}`, { headers: authHeaders() })
    ElMessage.success('删除成功')
    await fetchConfigs()
  } catch (err) {
    if (!isCancelError(err)) ElMessage.error(getErrorMessage(err, '删除失败'))
  }
}

const refreshAll = async () => {
  syncLastBusinessContext()
  await Promise.all([fetchSessions(), fetchHistory(), fetchConfigs(), fetchDockerHosts(), fetchK8sClusters()])
  await loadAnalyzeTargets()
  await refreshContextPackPreview()
  await fetchMessages()
  await scrollChatToBottom()
}

watch(() => analyzeForm.sourceType, async () => {
  analyzeForm.targetId = ''
  analyzeForm.podName = ''
  analyzeForm.containerName = ''
  await loadAnalyzeTargets()
})

watch(autoContextEnabled, async (value) => {
  if (!value) {
    contextPackPreview.value = null
    return
  }
  await refreshContextPackPreview()
})

onMounted(() => {
  if (route.path.endsWith('/config') || route.query.tab === 'config') {
    activeTab.value = 'config'
  } else if (route.query.tab === 'analyze') {
    activeTab.value = 'analyze'
  } else if (route.query.tab === 'ops') {
    activeTab.value = 'ops'
  }
  refreshAll()
  // 从其他页面跳转过来时，自动带上上下文作为首次提问
  const ctxHint = sessionStorage.getItem('ai_context_hint')
  if (ctxHint) {
    try {
      const ctx = JSON.parse(ctxHint)
      sessionStorage.removeItem('ai_context_hint')
      if (ctx.summary) {
        chatInput.value = `请帮我分析以下运维对象：\n\n${ctx.summary}`
        // 自动发送
        nextTick(() => {
          setTimeout(() => sendChat(), 300)
        })
      }
    } catch (e) { /* ignore */ }
  }
})

onBeforeUnmount(() => {
  stopChatProgress()
})
</script>

<style scoped>
.page-card { max-width: 100%; margin: 0; }
.page-header { display: flex; justify-content: space-between; align-items: center; gap: 12px; margin-bottom: 12px; }
.page-desc { color: var(--muted-text); margin: 4px 0 0; }
.page-actions { display: flex; align-items: center; gap: 8px; }
.section-header { display: flex; justify-content: space-between; align-items: center; gap: 8px; }
.section-title { font-size: 15px; font-weight: 700; }
.section-meta { color: var(--muted-text); font-size: 12px; margin-top: 4px; }
.h-full { height: auto; }
.llm-status-pill {
  appearance: none;
  display: inline-flex;
  align-items: center;
  gap: 7px;
  height: 30px;
  padding: 0 10px;
  border-radius: 8px;
  border: 1px solid var(--border-subtle);
  background-color: var(--bg-surface);
  color: var(--text-secondary);
  font-size: 12px;
  cursor: pointer;
}
.llm-status-pill:hover {
  border-color: var(--border-strong);
  color: var(--text-primary);
}
.llm-dot {
  width: 6px;
  height: 6px;
  border-radius: 999px;
}
.llm-dot.is-ok { background-color: var(--status-success-dot); }
.llm-dot.is-warn { background-color: var(--status-warning-dot); }
.llm-pill-link {
  color: var(--accent);
  font-weight: 500;
  padding-left: 6px;
  border-left: 1px solid var(--border-subtle);
}

/* Lemni + v0 Full-Viewport Split-Pane */
.ai-split-shell {
  display: flex;
  height: calc(100vh - 188px);
  min-height: 520px;
  border: 1px solid var(--border-subtle);
  border-radius: 10px;
  background-color: var(--bg-surface);
  overflow: hidden;
}
.ai-session-rail {
  width: 244px;
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  background-color: var(--bg-canvas);
  border-right: 1px solid var(--border-subtle);
}
.rail-head {
  height: 44px;
  padding: 0 12px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  border-bottom: 1px solid var(--border-subtle);
  flex-shrink: 0;
}
.rail-title {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--text-muted);
}
.rail-list {
  flex: 1;
  overflow-y: auto;
  padding: 8px;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.session-row {
  padding: 8px 10px;
  border-radius: 7px;
  cursor: pointer;
  transition: background-color 150ms ease;
}
.session-row:hover {
  background-color: var(--bg-hover);
}
.session-row.active {
  background-color: var(--bg-active);
}
.session-row:hover .session-header-row :deep(.el-button) {
  opacity: 1;
}

.ai-chat-pane {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  background-color: var(--bg-surface);
}
.chat-pane-head {
  height: 44px;
  padding: 0 20px;
  display: flex;
  align-items: center;
  border-bottom: 1px solid var(--border-subtle);
  flex-shrink: 0;
}
.chat-pane-title {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.chat-viewport {
  flex: 1;
  overflow-y: auto;
  padding: 20px 24px;
}
.v0-composer-wrap {
  padding: 12px 24px 16px;
  border-top: 1px solid var(--border-subtle);
  background-color: var(--bg-surface);
  flex-shrink: 0;
}
.v0-composer {
  max-width: 800px;
  margin: 0 auto;
  border: 1px solid var(--border-default);
  border-radius: 12px;
  background-color: var(--bg-canvas);
  overflow: hidden;
  transition: border-color 150ms ease, box-shadow 150ms ease;
}
.v0-composer:focus-within {
  border-color: var(--accent);
  box-shadow: 0 0 0 3px var(--focus-ring);
}
.v0-textarea :deep(.el-textarea__inner) {
  border: none;
  box-shadow: none;
  background: transparent;
  padding: 10px 14px 6px;
}
.v0-textarea :deep(.el-textarea__inner:focus) {
  box-shadow: none;
}
.v0-composer-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 6px 10px 8px 12px;
  border-top: 1px solid var(--border-subtle);
}
.chat-panel { background: var(--card-bg); }
.chat-panel :deep(.el-card__header) { padding: 12px 16px !important; }
.chat-panel :deep(.el-card__body) { padding: 12px 16px !important; }
.chat-session-panel :deep(.el-card__body) { padding-top: 12px !important; }
.session-item {
  border: 1px solid var(--border-subtle);
  border-radius: 10px;
  padding: 10px 12px;
  margin-bottom: 8px;
  cursor: pointer;
  background: var(--bg-canvas);
  transition: border-color 150ms ease, background-color 150ms ease;
}
.session-item:hover { background: var(--bg-hover); border-color: var(--border-strong); }
.session-item.active {
  border-color: var(--accent-border);
  background: var(--accent-soft);
}
.session-header-row { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.session-header-row :deep(.el-button) { opacity: 0; transition: opacity 150ms ease; }
.session-item:hover .session-header-row :deep(.el-button) { opacity: 1; }
.session-title { font-weight: 600; font-size: 13px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.session-time { color: var(--text-muted); font-size: 11.5px; margin-top: 4px; font-family: var(--font-mono); }
.chat-area {
  height: calc(100vh - 420px);
  min-height: 360px;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-card);
  padding: 18px 20px;
  background-color: var(--bg-canvas);
}

/* Linear / Vercel AI Centered Reading Stream */
.ai-empty-stage {
  max-width: 780px;
  margin: 28px auto 16px;
  display: flex;
  flex-direction: column;
  gap: 20px;
}
.ai-empty-head {
  text-align: center;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
}
.ai-empty-icon {
  color: var(--accent);
}
.ai-empty-head h3 {
  margin: 0;
  font-size: 16px;
  font-weight: 600;
  color: var(--text-primary);
}
.ai-empty-head p {
  margin: 0;
  font-size: 13px;
  color: var(--text-muted);
}
.ai-prompt-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}
.ai-prompt-card {
  appearance: none;
  text-align: left;
  padding: 14px 16px;
  border-radius: 10px;
  border: 1px solid var(--border-subtle);
  background-color: var(--bg-surface);
  cursor: pointer;
  display: flex;
  flex-direction: column;
  gap: 4px;
  transition: border-color 0.14s ease, background-color 0.14s ease;
}
.ai-prompt-card:hover {
  border-color: var(--border-strong);
  background-color: var(--bg-hover);
}
.prompt-card-title {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--text-primary);
}
.prompt-card-desc {
  font-size: 12px;
  color: var(--text-muted);
  line-height: 1.45;
}

.chat-stream {
  max-width: 800px;
  margin: 0 auto;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.msg-row {
  border-radius: 10px;
  padding: 14px 16px;
  border: 1px solid transparent;
}
.msg-row.is-user {
  background-color: var(--bg-muted);
  border-color: var(--border-subtle);
}
.msg-row.is-ai {
  background-color: var(--bg-surface);
  border-color: var(--border-subtle);
}
.msg-container {
  display: flex;
  flex-direction: column;
}
.msg-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 8px;
}
.msg-role {
  font-weight: 600;
  font-size: 12px;
  color: var(--text-muted);
}
.msg-time {
  color: var(--text-faint);
  font-size: 11.5px;
}
.msg-content {
  line-height: 1.7;
  font-size: 13.5px;
  color: var(--text-primary);
  white-space: pre-wrap;
}
.msg-content.ops-md-body {
  white-space: normal;
}
.msg-content.ops-md-body :deep(p) {
  margin: 0 0 8px;
}
.msg-content.ops-md-body :deep(p:last-child) {
  margin-bottom: 0;
}
.msg-content.ops-md-body :deep(ul),
.msg-content.ops-md-body :deep(ol) {
  margin: 6px 0;
  padding-left: 20px;
}
.msg-content.ops-md-body :deep(code:not(.ops-code-pre code)) {
  font-family: var(--font-mono);
  font-size: 12px;
  padding: 1px 5px;
  border-radius: 4px;
  background-color: var(--bg-muted);
  border: 1px solid var(--border-subtle);
}
.msg-content.ops-md-body :deep(table) {
  display: block;
  width: 100%;
  overflow-x: auto;
  border-collapse: collapse;
  margin: 10px 0;
  font-size: 12.5px;
}
.msg-content.ops-md-body :deep(th),
.msg-content.ops-md-body :deep(td) {
  padding: 7px 10px;
  border: 1px solid var(--border-subtle);
  white-space: nowrap;
  text-align: left;
}
.msg-content.ops-md-body :deep(th) {
  background-color: var(--bg-muted);
  color: var(--text-muted);
  font-weight: 600;
}
.composer-left-tools {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.runbook-select-sm {
  width: 170px;
}

/* Collapsible Tool / Context Step Bar */
.ops-steps-disclosure {
  margin-bottom: 10px;
  border-radius: 8px;
  border: 1px solid var(--border-subtle);
  background-color: var(--bg-canvas);
}
.ops-steps-summary {
  list-style: none;
  padding: 7px 10px;
  font-size: 12px;
  font-weight: 500;
  color: var(--text-muted);
  display: flex;
  align-items: center;
  gap: 8px;
  cursor: pointer;
  user-select: none;
}
.ops-steps-summary::-webkit-details-marker { display: none; }
.ops-steps-disclosure[open] .steps-chevron { transform: rotate(90deg); }
.steps-chevron { margin-left: auto; transition: transform 0.14s ease; }
.steps-dot {
  width: 6px;
  height: 6px;
  border-radius: 999px;
  flex-shrink: 0;
}
.steps-dot.is-done { background-color: var(--status-success-dot); }
.steps-dot.is-loading {
  background-color: var(--accent);
  animation: ops-step-pulse 1.2s ease-in-out infinite;
}
@keyframes ops-step-pulse {
  0%, 100% { opacity: 0.35; transform: scale(0.9); }
  50% { opacity: 1; transform: scale(1.2); }
}
.ops-steps-body {
  padding: 8px 10px;
  border-top: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.step-row {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  font-size: 12px;
  color: var(--text-secondary);
}
.step-badge {
  font-size: 10px;
  font-weight: 600;
  padding: 1px 5px;
  border-radius: 4px;
  background-color: var(--bg-muted);
  border: 1px solid var(--border-subtle);
  color: var(--text-muted);
  flex-shrink: 0;
}
.step-badge.is-ok {
  background-color: var(--status-success-bg);
  border-color: var(--status-success-border);
  color: var(--status-success);
}
.step-badge.is-warn {
  background-color: var(--status-warning-bg);
  border-color: var(--status-warning-border);
  color: var(--status-warning);
}
.ops-steps-pending {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 8px 12px;
  border-radius: 8px;
  border: 1px dashed var(--border-default);
  background-color: var(--bg-canvas);
  font-size: 12.5px;
  color: var(--text-muted);
}
.chat-assist-strip {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 8px;
}
.context-pack-compact {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 7px 12px;
  margin: 8px 0;
  border-radius: 8px;
  background-color: var(--accent-soft);
  border: 1px solid var(--accent-border);
}
.context-compact-left {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  flex-wrap: wrap;
}
.context-compact-title {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--text-primary);
  white-space: nowrap;
}
.context-compact-muted {
  font-size: 12px;
  color: var(--text-muted);
}
.composer-ctx-input {
  max-width: 340px;
}
.composer-tip {
  font-size: 12px;
  margin-right: 8px;
  white-space: nowrap;
}
.execution-plan-card {
  margin-top: 12px;
  padding: 12px;
  border-radius: 16px;
  border: 1px solid rgba(245, 158, 11, 0.28);
  background: rgba(245, 158, 11, 0.06);
}
.execution-plan-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
}
.execution-plan-title {
  font-size: 14px;
  font-weight: 700;
}
.execution-plan-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  margin-top: 4px;
  font-size: 12px;
  color: var(--muted-text);
}
.execution-plan-summary {
  margin-top: 10px;
  line-height: 1.7;
}
.execution-plan-section {
  margin-top: 10px;
  font-size: 13px;
  line-height: 1.7;
}
.execution-plan-item {
  margin-top: 4px;
  color: var(--muted-text);
}
.execution-plan-step {
  margin-top: 8px;
  padding: 8px 10px;
  border-radius: 8px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
}
.execution-plan-step-title {
  font-weight: 700;
  margin-bottom: 4px;
}
.execution-plan-step-type {
  display: inline-flex;
  align-items: center;
  margin-left: 8px;
  padding: 1px 8px;
  border-radius: 999px;
  background: rgba(59, 130, 246, 0.12);
  color: #2563eb;
  font-size: 11px;
  font-weight: 600;
}
.execution-plan-step-type.manual {
  background: rgba(245, 158, 11, 0.14);
  color: #b45309;
}
.execution-plan-code {
  margin-top: 6px;
  padding: 8px 10px;
  border-radius: 10px;
  background: rgba(15, 23, 42, 0.08);
  font-family: Menlo, Monaco, Consolas, monospace;
  font-size: 12px;
  word-break: break-all;
}
.execution-plan-risk {
  margin-top: 6px;
  color: #b45309;
  font-size: 12px;
}
.execution-plan-workorder {
  margin-top: 10px;
  font-size: 12px;
  color: #b45309;
}
.msg-actions { display: flex; align-items: center; gap: 8px; margin-top: 10px; }
.msg-progress { color: var(--muted-text); font-size: 12px; margin-top: 8px; }
.pending-content { color: var(--el-text-color-secondary); }
.chat-input-shell {
  margin-top: 12px;
  padding: 12px;
  border-radius: var(--radius-card);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
}
.quick-prompts { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; margin-bottom: 0; }
.prompt-tag { cursor: pointer; border-radius: 999px; }
.runbook-assist { display: flex; gap: 8px; align-items: center; margin-bottom: 0; flex-wrap: wrap; }
.runbook-select { min-width: 240px; }
.context-pack-shell {
  margin-bottom: 10px;
  padding: 12px;
  border-radius: 18px;
  border: 1px solid var(--el-border-color-light);
  background: rgba(59, 130, 246, 0.05);
}
.context-pack-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 10px;
}
.context-pack-actions {
  display: flex;
  align-items: center;
  gap: 10px;
}
.context-pack-card {
  border-radius: 16px;
  padding: 12px;
  border: 1px dashed rgba(59, 130, 246, 0.28);
  background: rgba(255, 255, 255, 0.72);
}
.context-pack-card.is-disabled { opacity: 0.64; }
.context-pack-title { font-size: 14px; font-weight: 700; }
.context-pack-route {
  margin-top: 4px;
  font-size: 12px;
  color: var(--muted-text);
  word-break: break-all;
}
.context-pack-summary {
  margin-top: 8px;
  line-height: 1.65;
  font-size: 13px;
}
.context-pack-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 10px;
}
.composer-footer { display: flex; justify-content: space-between; align-items: center; gap: 12px; }
.actions-right { display: flex; justify-content: flex-end; }
.log-source-row { display: flex; width: 100%; gap: 8px; align-items: center; }
.prom-switch { display: flex; align-items: center; gap: 8px; }
.muted { color: var(--muted-text); font-size: 12px; }
.mt-8 { margin-top: 8px; }
.mt-12 { margin-top: 12px; }
.mb-12 { margin-bottom: 12px; }

:global(html[data-theme='dark'] .session-item),
:global(html[data-theme='dark'] .chat-area),
:global(html[data-theme='dark'] .chat-input-shell),
:global(html[data-theme='dark'] .msg-bubble),
:global(html[data-theme='dark'] .context-pack-card) {
  background: rgba(15, 23, 42, 0.58);
}

:global(html[data-theme='dark'] .role-user .msg-bubble) {
  background: linear-gradient(180deg, rgba(36, 146, 255, 0.2) 0%, rgba(36, 146, 255, 0.12) 100%);
}

:global(html[data-theme='dark'] .tool-chip) {
  background: rgba(34, 197, 94, 0.16);
  color: #86efac;
}

:global(html[data-theme='dark'] .execution-plan-step) {
  background: rgba(15, 23, 42, 0.52);
}

:global(html[data-theme='dark'] .execution-plan-code) {
  background: rgba(15, 23, 42, 0.72);
}

@media (max-width: 1200px) {
  .chat-workspace { grid-template-columns: 1fr; }
}

@media (max-width: 768px) {
  .msg-bubble { max-width: 100%; }
  .composer-footer { flex-direction: column; align-items: stretch; }
  .runbook-select { min-width: 100%; }
  .context-pack-header { flex-direction: column; align-items: stretch; }
  .context-pack-actions { justify-content: space-between; }
  .execution-plan-header { flex-direction: column; align-items: stretch; }
}
</style>
