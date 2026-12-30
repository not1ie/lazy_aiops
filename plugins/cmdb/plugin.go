package cmdb

import (
	"log"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazyautoops/lazy-auto-ops/internal/core"
	"github.com/lazyautoops/lazy-auto-ops/pkg/plugin"
)

func init() {
	plugin.Register("cmdb", func() plugin.Plugin {
		return &CMDBPlugin{}
	})
}

type CMDBPlugin struct {
	core         *core.Core
	cfg          map[string]interface{}
	statusTicker *time.Ticker
	cloudTicker  *time.Ticker
	stopCh       chan struct{}
	wg           sync.WaitGroup
}

func (p *CMDBPlugin) Name() string    { return "cmdb" }
func (p *CMDBPlugin) Version() string { return "1.0.0" }
func (p *CMDBPlugin) Description() string {
	return "资产管理模块 - 主机、数据库、云资源管理"
}

func (p *CMDBPlugin) Init(c *core.Core, cfg map[string]interface{}) error {
	p.core = c
	p.cfg = cfg
	return nil
}

func (p *CMDBPlugin) Start() error {
	handler := NewHostHandler(p.core.DB, p.core.Config.JWT.Secret)
	interval := p.statusSyncInterval()
	p.statusTicker = time.NewTicker(interval)
	cloudInterval := p.cloudSyncInterval()
	p.cloudTicker = time.NewTicker(cloudInterval)
	p.stopCh = make(chan struct{})
	p.wg.Add(2)
	go func() {
		defer p.wg.Done()
		if _, err := handler.syncHostStatuses(nil, 2*time.Second); err != nil {
			log.Printf("[CMDB] host status bootstrap sync failed: %v", err)
		}
		handler.syncDatabaseStatuses(nil, 2*time.Second)
		for {
			select {
			case <-p.stopCh:
				return
			case <-p.statusTicker.C:
				if _, err := handler.syncHostStatuses(nil, 2*time.Second); err != nil {
					log.Printf("[CMDB] host status auto-sync failed: %v", err)
				}
				handler.syncDatabaseStatuses(nil, 2*time.Second)
				handler.runEnabledBlackboxProbesBackground()
				handler.runDueBackupJobsBackground()
			}
		}
	}()
	// 云资产后台定时热更新调度器（自动防重增量更新 ECS/RDS/OSS/域名/Redis/SLB 及过期时间）
	go func() {
		defer p.wg.Done()
		select {
		case <-p.stopCh:
			return
		case <-time.After(15 * time.Second):
			ran, created, updated := handler.syncEnabledCloudAccountsBackground(cloudInterval)
			if ran > 0 {
				log.Printf("[CMDB] cloud bootstrap auto-sync finished: accounts=%d created=%d updated=%d", ran, created, updated)
			}
		}
		for {
			select {
			case <-p.stopCh:
				return
			case <-p.cloudTicker.C:
				ran, created, updated := handler.syncEnabledCloudAccountsBackground(0)
				if ran > 0 {
					log.Printf("[CMDB] cloud periodic auto-sync finished: accounts=%d created=%d updated=%d", ran, created, updated)
				}
				handler.RunScheduledCloudInspectionIfDue()
			}
		}
	}()
	return nil
}

func (p *CMDBPlugin) Stop() error {
	if p.statusTicker != nil {
		p.statusTicker.Stop()
		p.statusTicker = nil
	}
	if p.cloudTicker != nil {
		p.cloudTicker.Stop()
		p.cloudTicker = nil
	}
	if p.stopCh != nil {
		close(p.stopCh)
		p.stopCh = nil
	}
	p.wg.Wait()
	return nil
}

func (p *CMDBPlugin) cloudSyncInterval() time.Duration {
	const fallback = 10 * time.Minute
	if p.cfg == nil {
		return fallback
	}
	value, ok := p.cfg["cloud_sync_interval_minutes"]
	if !ok {
		return fallback
	}
	parse := func(raw string) time.Duration {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			return fallback
		}
		if n < 2 {
			n = 2
		}
		if n > 1440 {
			n = 1440
		}
		return time.Duration(n) * time.Minute
	}
	switch v := value.(type) {
	case int:
		return parse(strconv.Itoa(v))
	case int64:
		return parse(strconv.FormatInt(v, 10))
	case float64:
		return parse(strconv.Itoa(int(v)))
	case string:
		return parse(v)
	default:
		return fallback
	}
}

func (p *CMDBPlugin) statusSyncInterval() time.Duration {
	const fallback = 45 * time.Second
	if p.cfg == nil {
		return fallback
	}
	value, ok := p.cfg["status_sync_interval_seconds"]
	if !ok {
		return fallback
	}
	parse := func(raw string) time.Duration {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			return fallback
		}
		if n < 10 {
			n = 10
		}
		if n > 300 {
			n = 300
		}
		return time.Duration(n) * time.Second
	}
	switch v := value.(type) {
	case int:
		return parse(strconv.Itoa(v))
	case int64:
		return parse(strconv.FormatInt(v, 10))
	case float64:
		return parse(strconv.Itoa(int(v)))
	case string:
		return parse(v)
	default:
		return fallback
	}
}

func (p *CMDBPlugin) Migrate() error {
	return p.core.DB.AutoMigrate(
		&Host{},
		&HostService{},
		&NetworkDevice{},
		&HostGroup{},
		&Credential{},
		&DatabaseAsset{},
		&CloudAccount{},
		&CloudResource{},
		&CloudInspectionSchedule{},
		&CloudDNSSnapshot{},
		&ESXiHost{},
		&BlackboxTarget{},
		&BlackboxResult{},
		&BackupJob{},
		&BackupRecord{},
		&CloudRenewalRecord{},
	)
}

func (p *CMDBPlugin) RegisterRoutes(g *gin.RouterGroup) {
	h := NewHostHandler(p.core.DB, p.core.Config.JWT.Secret)

	// 主机管理
	hosts := g.Group("/hosts")
	{
		hosts.GET("", h.List)
		hosts.POST("", h.Create)
		hosts.POST("/sync-status", h.SyncHostStatuses)
		hosts.GET("/:id", h.Get)
		hosts.POST("/:id/test", h.TestHost)
		hosts.POST("/:id/diagnose", h.DiagnoseHost)
		hosts.POST("/:id/sre-snapshot", h.GetHostSRESnapshot)
		hosts.POST("/:id/quick-clean", h.QuickCleanHost)
		hosts.GET("/:id/log-sources", h.ListHostLogSources)
		hosts.POST("/:id/logs", h.FetchHostLogs)
		hosts.POST("/security-audit", h.SecurityAuditHosts)
		hosts.GET("/:id/systemd/services", h.ListHostSystemdServices)
		hosts.POST("/:id/systemd/action", h.ControlHostSystemdService)
		hosts.GET("/:id/systemd/detail", h.GetHostSystemdServiceDetail)
		hosts.POST("/:id/deploy-package", h.DeployHostPackage)
		hosts.GET("/:id/deploy-backups", h.ListHostDeployBackups)
		hosts.POST("/:id/deploy-rollback", h.RollbackHostDeployBackup)
		hosts.POST("/:id/disk-top", h.ScanHostDiskTop)
		hosts.POST("/:id/truncate-file", h.TruncateHostFile)
		hosts.GET("/:id/nginx/configs", h.ListHostNginxConfigs)
		hosts.GET("/:id/nginx/file", h.GetHostNginxFile)
		hosts.POST("/:id/nginx/save", h.SaveHostNginxFile)
		hosts.GET("/:id/crontab", h.GetHostCrontab)
		hosts.POST("/:id/crontab", h.SaveHostCrontab)
		hosts.POST("/:id/crontab/run-once", h.RunHostCronOnce)
		hosts.POST("/config-diff", h.CompareHostConfigFiles)
		hosts.POST("/config-sync", h.SyncHostConfigFile)
		hosts.PUT("/:id", h.Update)
		hosts.DELETE("/:id", h.Delete)
		hosts.POST("/batch-delete", h.BatchDelete)
		hosts.POST("/batch-update-group", h.BatchUpdateGroup)
		hosts.POST("/batch-exec", h.BatchExec)
		hosts.POST("/batch-distribute", h.BatchDistributeFile)
		hosts.POST("/import", h.BatchImport)
	}

	// 单机 / 本地服务发现与关联
	hostServices := g.Group("/host-services")
	{
		hostServices.GET("", h.ListHostServices)
		hostServices.POST("", h.CreateHostService)
		hostServices.POST("/discover", h.DiscoverHostServices)
		hostServices.POST("/sync-topology", h.SyncHostServicesToTopology)
		hostServices.GET("/link-candidates", h.ListHostServiceLinkCandidates)
		hostServices.PUT("/:id", h.UpdateHostService)
		hostServices.DELETE("/:id", h.DeleteHostService)
	}

	// 网络设备（交换机/防火墙）
	networkDevices := g.Group("/network-devices")
	{
		networkDevices.GET("", h.ListNetworkDevices)
		networkDevices.POST("", h.CreateNetworkDevice)
		networkDevices.GET("/:id", h.GetNetworkDevice)
		networkDevices.POST("/:id/test", h.TestNetworkDevice)
		networkDevices.PUT("/:id", h.UpdateNetworkDevice)
		networkDevices.DELETE("/:id", h.DeleteNetworkDevice)
		networkDevices.POST("/sync/firewalls", h.SyncNetworkDevicesFromFirewalls)
	}

	// 主机分组
	groups := g.Group("/groups")
	{
		groups.GET("", h.ListGroups)
		groups.POST("", h.CreateGroup)
		groups.PUT("/:id", h.UpdateGroup)
		groups.DELETE("/:id", h.DeleteGroup)
		groups.POST("/batch-delete", h.BatchDeleteGroup)
	}

	// 凭据管理
	creds := g.Group("/credentials")
	{
		creds.GET("", h.ListCredentials)
		creds.GET("/:id", h.GetCredential)
		creds.POST("", h.CreateCredential)
		creds.POST("/:id/test", h.TestCredential)
		creds.PUT("/:id", h.UpdateCredential)
		creds.DELETE("/:id", h.DeleteCredential)
	}

	// 数据库资产
	databases := g.Group("/databases")
	{
		databases.GET("", h.ListDatabases)
		databases.POST("", h.CreateDatabase)
		databases.GET("/:id", h.GetDatabase)
		databases.POST("/:id/test", h.TestDatabase)
		databases.GET("/:id/inspect", h.InspectDatabase)
		databases.POST("/:id/query", h.ExecuteDatabaseSQL)
		databases.POST("/:id/kill-process", h.KillDatabaseProcess)
		databases.POST("/sync-from-cloud", h.SyncDatabasesFromCloudRDS)
		databases.POST("/:id/slowlog/toggle", h.ToggleSlowLog)
		databases.GET("/:id/slowlog/analysis", h.GetSlowLogAnalysis)
		databases.PUT("/:id", h.UpdateDatabase)
		databases.DELETE("/:id", h.DeleteDatabase)
	}

	// 云资源
	cloudAccounts := g.Group("/cloud/accounts")
	{
		cloudAccounts.GET("", h.ListCloudAccounts)
		cloudAccounts.POST("", h.CreateCloudAccount)
		cloudAccounts.POST("/batch-sync", h.BatchSyncCloudAccounts)
		cloudAccounts.POST("/detect-companies", h.BatchDetectCloudAccountCompanies)
		cloudAccounts.GET("/:id", h.GetCloudAccount)
		cloudAccounts.POST("/:id/test", h.TestCloudAccount)
		cloudAccounts.POST("/:id/sync", h.SyncCloudAccountResources)
		cloudAccounts.POST("/:id/detect-company", h.DetectCloudAccountCompany)
		cloudAccounts.PUT("/:id", h.UpdateCloudAccount)
		cloudAccounts.DELETE("/:id", h.DeleteCloudAccount)
	}
	// 云资源到期预警、项目维度聚合、账号账单分析、定时自动巡检与 DNS 快照回滚
	g.GET("/cloud/expiring-summary", h.GetCloudExpiringSummary)
	g.POST("/cloud/expiring-notify", h.NotifyCloudExpiringResources)
	g.GET("/cloud/inspection-schedule", h.GetCloudInspectionSchedule)
	g.PUT("/cloud/inspection-schedule", h.UpdateCloudInspectionSchedule)
	g.POST("/cloud/inspection-schedule/run", h.RunCloudInspectionScheduleNow)
	g.GET("/cloud/dns/snapshots", h.ListCloudDNSSnapshots)
	g.POST("/cloud/dns/snapshots/:id/rollback", h.RollbackCloudDNSSnapshot)
	g.GET("/cloud/renewal-records", h.ListCloudRenewalRecords)
	g.GET("/cloud/projects", h.ListCloudProjects)
	g.GET("/cloud/billing-analysis", h.GetCloudBillingAnalysis)

	cloudResources := g.Group("/cloud/resources")
	{
		cloudResources.GET("", h.ListCloudResources)
		cloudResources.POST("", h.CreateCloudResource)
		cloudResources.POST("/adopt-hosts", h.AdoptCloudResourcesToHosts)
		cloudResources.POST("/refresh-status", h.RefreshCloudResourceStatuses)
		cloudResources.POST("/batch-auto-renew", h.BatchSetCloudResourceAutoRenew)
		cloudResources.POST("/ssh-precheck", h.PrecheckCloudSSHBootstrap)
		cloudResources.POST("/setup-ssh", h.SetupCloudResourcesSSH)
		cloudResources.POST("/auto-extract-projects", h.AutoExtractCloudProjects)
		cloudResources.GET("/:id", h.GetCloudResource)
		cloudResources.GET("/:id/dns-records", h.ListCloudDomainRecords)
		cloudResources.POST("/:id/dns-records", h.CreateCloudDomainRecord)
		cloudResources.PUT("/:id/dns-records/:record_id", h.UpdateCloudDomainRecord)
		cloudResources.PATCH("/:id/dns-records/:record_id/status", h.ToggleCloudDomainRecordStatus)
		cloudResources.DELETE("/:id/dns-records/:record_id", h.DeleteCloudDomainRecord)
		cloudResources.GET("/:id/security-groups", h.GetCloudECSSecurityGroups)
		cloudResources.GET("/:id/slb-detail", h.GetCloudSLBDetail)
		cloudResources.PUT("/:id", h.UpdateCloudResource)
		cloudResources.PATCH("/:id/remark", h.UpdateCloudResourceRemark)
		cloudResources.PATCH("/:id/renew-status", h.UpdateCloudResourceRenewStatus)
		cloudResources.POST("/:id/renew-quote", h.QuoteCloudResourceRenewal)
		cloudResources.POST("/:id/renew", h.RenewCloudResource)
		cloudResources.GET("/:id/control-state", h.GetCloudResourceControlState)
		cloudResources.POST("/:id/auto-renew", h.SetCloudResourceAutoRenew)
		cloudResources.POST("/:id/power", h.ControlCloudResourcePower)
		cloudResources.POST("/:id/reboot", h.RebootCloudResource)
		cloudResources.DELETE("/:id", h.DeleteCloudResource)
	}

	// 内置轻量级 vSphere / ESXi 虚拟化控制面
	esxi := g.Group("/esxi")
	{
		esxi.GET("/overview", h.GetESXiOverview)
		esxi.GET("/hosts", h.ListESXiHosts)
		esxi.POST("/hosts", h.CreateESXiHost)
		esxi.PUT("/hosts/:id", h.UpdateESXiHost)
		esxi.DELETE("/hosts/:id", h.DeleteESXiHost)
		esxi.POST("/hosts/:id/test", h.TestESXiHost)
		esxi.POST("/hosts/:id/vms/:vmRef/power", h.PowerControlESXiVM)
		esxi.POST("/hosts/:id/vms/:vmRef/reconfig", h.ReconfigureESXiVM)
		esxi.GET("/hosts/:id/vms/:vmRef/snapshots", h.ListESXiVMSnapshots)
		esxi.POST("/hosts/:id/vms/:vmRef/snapshots", h.CreateESXiVMSnapshot)
		esxi.POST("/hosts/:id/vms/:vmRef/snapshots/revert", h.RevertESXiVMSnapshot)
		esxi.POST("/hosts/:id/vms/:vmRef/snapshots/remove", h.RemoveESXiVMSnapshot)
		esxi.POST("/hosts/:id/vms/:vmRef/console", h.GetESXiVMConsole)
		esxi.GET("/hosts/:id/isos", h.ListESXiDatastoreISOs)
		esxi.POST("/hosts/:id/vms", h.CreateESXiVM)
		esxi.POST("/hosts/:id/vms/:vmRef/iso", h.MountESXiVMIso)
		esxi.POST("/hosts/:id/vms/:vmRef/clone", h.CloneESXiVM)
		esxi.POST("/adopt-vm", h.AdoptESXiVMToHost)
	}

	// 黑盒业务拨测（HTTP/HTTPS/TCP/TLS）
	blackbox := g.Group("/blackbox")
	{
		blackbox.GET("/targets", h.ListBlackboxTargets)
		blackbox.POST("/targets", h.CreateBlackboxTarget)
		blackbox.PUT("/targets/:id", h.UpdateBlackboxTarget)
		blackbox.DELETE("/targets/:id", h.DeleteBlackboxTarget)
		blackbox.POST("/targets/:id/run", h.RunBlackboxTargetNow)
		blackbox.GET("/targets/:id/results", h.ListBlackboxResults)
	}

	// 全局变更时间线
	g.GET("/change-timeline", h.GetChangeTimeline)

	// MySQL 与主机目录自动备份中心
	backups := g.Group("/backups")
	{
		backups.GET("/jobs", h.ListBackupJobs)
		backups.POST("/jobs", h.CreateBackupJob)
		backups.DELETE("/jobs/:id", h.DeleteBackupJob)
		backups.POST("/jobs/:id/run", h.RunBackupJobNow)
		backups.GET("/records", h.ListBackupRecords)
	}

	// SSL 证书热分发与 ACME 自动续签
	g.POST("/ssl/distribute", h.DistributeSSLCertToHosts)
	g.POST("/ssl/acme-issue", h.IssueAliyunACMECert)
}
