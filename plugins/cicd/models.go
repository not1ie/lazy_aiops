package cicd

import (
	"time"

	"github.com/lazyautoops/lazy-auto-ops/internal/core"
)

// CICDPipeline CI/CD流水线
type CICDPipeline struct {
	core.BaseModel
	Name            string `json:"name" gorm:"size:100"`
	Description     string `json:"description" gorm:"size:500"`
	Provider        string `json:"provider" gorm:"size:50"` // jenkins, gitlab, argocd, github
	CredentialID    string `json:"credential_id,omitempty" gorm:"size:36;index"`
	CredentialName  string `json:"credential_name,omitempty" gorm:"-"`
	RequireApproval bool   `json:"require_approval" gorm:"default:false"`
	WorkorderTypeID string `json:"workorder_type_id,omitempty" gorm:"size:36;index"`
	NotifyTargetID  string `json:"notify_target_id,omitempty" gorm:"size:36;index"`
	NotifyReceiver  string `json:"notify_receiver,omitempty" gorm:"size:256"`
	// Jenkins配置
	JenkinsURL   string `json:"jenkins_url,omitempty" gorm:"size:500"`
	JenkinsJob   string `json:"jenkins_job,omitempty" gorm:"size:200"`
	JenkinsUser  string `json:"jenkins_user,omitempty" gorm:"size:100"`
	JenkinsToken string `json:"jenkins_token,omitempty" gorm:"size:500"`
	// GitLab配置
	GitLabURL       string `json:"gitlab_url,omitempty" gorm:"size:500"`
	GitLabProjectID string `json:"gitlab_project_id,omitempty" gorm:"size:100"`
	GitLabToken     string `json:"gitlab_token,omitempty" gorm:"size:500"`
	GitLabRef       string `json:"gitlab_ref,omitempty" gorm:"size:100"`
	// ArgoCD配置
	ArgoCDURL   string `json:"argocd_url,omitempty" gorm:"size:500"`
	ArgoCDApp   string `json:"argocd_app,omitempty" gorm:"size:200"`
	ArgoCDToken string `json:"argocd_token,omitempty" gorm:"size:500"`
	// GitHub Actions
	GitHubRepo     string `json:"github_repo,omitempty" gorm:"size:200"`
	GitHubToken    string `json:"github_token,omitempty" gorm:"size:500"`
	GitHubWorkflow string `json:"github_workflow,omitempty" gorm:"size:200"`
	// 通用配置
	TargetRegistryID string `json:"target_registry_id,omitempty" gorm:"size:36;index"`
	Parameters string `json:"parameters" gorm:"type:text"` // JSON参数
	EnvVars    string `json:"env_vars" gorm:"type:text"`   // 环境变量
	Status     int    `json:"status" gorm:"default:1"`     // 1启用 0禁用
}

// CICDJob 关联的Job
type CICDJob struct {
	core.BaseModel
	PipelineID  string     `json:"pipeline_id" gorm:"size:36;index"`
	Name        string     `json:"name" gorm:"size:100"`
	RemoteID    string     `json:"remote_id" gorm:"size:100"` // 远程Job ID
	LastBuildNo int        `json:"last_build_no"`
	LastStatus  string     `json:"last_status" gorm:"size:50"`
	LastBuildAt *time.Time `json:"last_build_at"`
}

// CICDExecution 执行记录
type CICDExecution struct {
	core.BaseModel
	PipelineID    string     `json:"pipeline_id" gorm:"size:36;index"`
	PipelineName  string     `json:"pipeline_name" gorm:"size:100"`
	Provider      string     `json:"provider" gorm:"size:50"`
	WorkOrderID   string     `json:"workorder_id,omitempty" gorm:"size:36;index"`
	RemoteBuildID string     `json:"remote_build_id" gorm:"size:100"`
	Status        int        `json:"status" gorm:"default:0"` // 0运行中 1成功 2失败 3取消
	Trigger       string     `json:"trigger" gorm:"size:50"`  // manual, schedule, webhook
	TriggerBy     string     `json:"trigger_by" gorm:"size:100"`
	Parameters    string     `json:"parameters" gorm:"type:text"`
	Logs          string     `json:"logs" gorm:"type:longtext"`
	StartedAt     time.Time  `json:"started_at"`
	FinishedAt    *time.Time `json:"finished_at"`
	Duration      int        `json:"duration"` // 秒
}

// CICDSchedule 定时发布
type CICDSchedule struct {
	core.BaseModel
	Name        string     `json:"name" gorm:"size:100"`
	PipelineID  string     `json:"pipeline_id" gorm:"size:36;index"`
	Cron        string     `json:"cron" gorm:"size:100"`        // cron表达式
	Parameters  string     `json:"parameters" gorm:"type:text"` // 执行参数
	Enabled     bool       `json:"enabled" gorm:"default:true"`
	LastRunAt   *time.Time `json:"last_run_at"`
	NextRunAt   *time.Time `json:"next_run_at"`
	Description string     `json:"description" gorm:"size:500"`
}

// CICDRelease 发布记录（支持 CMDB 主机直连发布与流水线发布）
type CICDRelease struct {
	core.BaseModel
	Name            string     `json:"name" gorm:"size:120"`
	DeployMode      string     `json:"deploy_mode" gorm:"size:32;default:host"` // host | pipeline
	PipelineID      string     `json:"pipeline_id" gorm:"size:36;index"`
	PipelineName    string     `json:"pipeline_name" gorm:"size:120"`
	Version         string     `json:"version" gorm:"size:100"`
	Environment     string     `json:"environment" gorm:"size:50;default:prod"`
	Status          int        `json:"status" gorm:"default:0"` // 0待发布 1已发布 2已回滚 3失败 4发布中 5部分失败
	HostIDs         string     `json:"host_ids" gorm:"type:text"`
	HostNames       string     `json:"host_names" gorm:"type:text"`
	HostCount       int        `json:"host_count" gorm:"default:0"`
	Strategy        string     `json:"strategy" gorm:"size:32;default:rolling"` // rolling | canary | parallel
	BatchSize       int        `json:"batch_size" gorm:"default:1"`
	StopOnError     bool       `json:"stop_on_error" gorm:"default:true"`
	AutoRollback    bool       `json:"auto_rollback" gorm:"default:false"`
	BackupEnabled   bool       `json:"backup_enabled" gorm:"default:true"`
	ArtifactType    string     `json:"artifact_type" gorm:"size:32;default:script"` // script | url | git | docker
	ArtifactURL     string     `json:"artifact_url" gorm:"size:500"`
	DeployDir       string     `json:"deploy_dir" gorm:"size:256"`
	PreScript       string     `json:"pre_script" gorm:"type:text"`
	DeployScript    string     `json:"deploy_script" gorm:"type:text"`
	RollbackScript  string     `json:"rollback_script" gorm:"type:text"`
	HealthCheckType string     `json:"health_check_type" gorm:"size:32;default:none"` // none | http | port | cmd
	HealthCheckVal  string     `json:"health_check_val" gorm:"size:500"`
	HealthTimeout   int        `json:"health_timeout" gorm:"default:30"`
	Notes           string     `json:"notes" gorm:"size:1000"`
	Summary         string     `json:"summary" gorm:"size:500"`
	ReleaseAt       *time.Time `json:"release_at"`
	FinishedAt      *time.Time `json:"finished_at"`
	Operator        string     `json:"operator" gorm:"size:100"`
}

// CICDReleaseHostLog 单台主机发布/回滚执行日志
type CICDReleaseHostLog struct {
	core.BaseModel
	ReleaseID  string     `json:"release_id" gorm:"size:36;index"`
	Action     string     `json:"action" gorm:"size:32;default:deploy"` // deploy | rollback
	BatchNo    int        `json:"batch_no" gorm:"default:1"`
	HostID     string     `json:"host_id" gorm:"size:36;index"`
	HostName   string     `json:"host_name" gorm:"size:128"`
	HostIP     string     `json:"host_ip" gorm:"size:64"`
	HostPort   int        `json:"host_port" gorm:"default:22"`
	Phase      string     `json:"phase" gorm:"size:32"`  // pending | precheck | backup | deploy | healthcheck | rollback | done | skipped
	Status     string     `json:"status" gorm:"size:32"` // pending | running | success | failed | skipped | rolled_back
	BackupPath string     `json:"backup_path" gorm:"size:256"`
	Output     string     `json:"output" gorm:"type:longtext"`
	Error      string     `json:"error" gorm:"size:500"`
	StartedAt  *time.Time `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
	DurationMs int64      `json:"duration_ms"`
}

// ImageRegistry 镜像仓库资产
type ImageRegistry struct {
	core.BaseModel
	Name        string `json:"name" gorm:"size:100;uniqueIndex"`
	URL         string `json:"url" gorm:"size:500"` // https://harbor.example.com
	Provider    string `json:"provider" gorm:"size:50"` // harbor, docker-registry
	Username    string `json:"username" gorm:"size:100"`
	Password    string `json:"password" gorm:"size:500"` // 加密存储
	IsDefault   bool   `json:"is_default" gorm:"default:false"`
	Description string `json:"description" gorm:"size:500"`
}

// RegistryCleanRule 镜像清理规则
type RegistryCleanRule struct {
	core.BaseModel
	RegistryID     string `json:"registry_id" gorm:"size:36;index"`
	RepositoryName string `json:"repository_name" gorm:"size:256"` // 支持正则表达式或 *
	RetainTags     int    `json:"retain_tags" gorm:"default:5"` // 保留最近n个版本
	TagRegex       string `json:"tag_regex" gorm:"size:256"` // 仅匹配特定的tag，例如 ^v.*$
	Enabled        bool   `json:"enabled" gorm:"default:true"`
}
