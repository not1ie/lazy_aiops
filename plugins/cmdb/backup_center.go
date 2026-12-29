package cmdb

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazyautoops/lazy-auto-ops/internal/security"
)

// BackupJob 定时自动备份策略（支持 MySQL 数据库备份 与 Linux 主机关键目录打包备份）
type BackupJob struct {
	BaseModel
	Name         string     `gorm:"size:128" json:"name"`
	Type         string     `gorm:"size:32" json:"type"` // host_dir | mysql
	HostID       string     `gorm:"size:36;index" json:"host_id"`
	DatabaseID   string     `gorm:"size:36;index" json:"database_id"`
	SourcePath   string     `gorm:"size:512" json:"source_path"`             // 主机目录路径或数据库名
	BackupDir    string     `gorm:"size:256;default:/data/backups" json:"backup_dir"`
	DailyTime    string     `gorm:"size:16;default:03:00" json:"daily_time"` // HH:MM
	KeepCount    int        `gorm:"default:7" json:"keep_count"`
	Enabled      bool       `gorm:"default:true" json:"enabled"`
	LastRunDate  string     `gorm:"size:16" json:"last_run_date"`
	LastRunAt    *time.Time `json:"last_run_at,omitempty"`
	LastStatus   string     `gorm:"size:32" json:"last_status"` // success | failed
	LastFileSize string     `gorm:"size:64" json:"last_file_size"`
	LastMessage  string     `gorm:"size:512" json:"last_message"`
}

// BackupRecord 单次备份执行历史记录
type BackupRecord struct {
	BaseModel
	JobID      string    `gorm:"size:36;index" json:"job_id"`
	JobName    string    `gorm:"size:128" json:"job_name"`
	Type       string    `gorm:"size:32" json:"type"`
	Target     string    `gorm:"size:256" json:"target"`
	Status     string    `gorm:"size:32" json:"status"` // success | failed
	FilePath   string    `gorm:"size:512" json:"file_path"`
	FileSize   string    `gorm:"size:64" json:"file_size"`
	DurationMs int64     `json:"duration_ms"`
	Output     string    `gorm:"type:text" json:"output"`
	ExecutedAt time.Time `gorm:"index" json:"executed_at"`
}

func (h *HostHandler) executeBackupJob(job BackupJob) BackupRecord {
	now := time.Now()
	ts := now.Format("20060102_150405")
	keep := job.KeepCount
	if keep <= 0 {
		keep = 7
	}
	backupDir := strings.TrimSpace(job.BackupDir)
	if backupDir == "" {
		backupDir = "/tmp/lazyops-backups"
	}

	rec := BackupRecord{
		JobID:      job.ID,
		JobName:    job.Name,
		Type:       job.Type,
		Status:     "failed",
		ExecutedAt: now,
	}

	var host Host
	if job.HostID != "" {
		if err := h.db.Preload("Credential").First(&host, "id = ?", job.HostID).Error; err != nil {
			rec.Output = "找不到执行主机: " + err.Error()
			h.finishBackupRecord(&job, &rec)
			return rec
		}
		rec.Target = fmt.Sprintf("%s (%s)", host.Name, host.IP)
	}

	if job.Type == "mysql" {
		var dbAsset DatabaseAsset
		if err := h.db.First(&dbAsset, "id = ?", job.DatabaseID).Error; err != nil {
			rec.Output = "找不到目标数据库资产: " + err.Error()
			h.finishBackupRecord(&job, &rec)
			return rec
		}
		if host.ID == "" {
			rec.Output = "请为 MySQL 备份任务选择一台装有 mysqldump 的执行主机"
			h.finishBackupRecord(&job, &rec)
			return rec
		}
		plainPwd := dbAsset.Password
		if p, err := security.Decrypt(h.secretKey, "cmdb.database.password", dbAsset.Password); err == nil {
			plainPwd = p
		}
		dbName := firstNonEmpty(strings.TrimSpace(job.SourcePath), strings.TrimSpace(dbAsset.Database), "--all-databases")
		port := dbAsset.Port
		if port <= 0 {
			port = 3306
		}
		safeTag := strings.ReplaceAll(strings.TrimPrefix(dbName, "--"), "/", "_")
		filePath := fmt.Sprintf("%s/%s_%s.sql.gz", strings.TrimRight(backupDir, "/"), safeTag, ts)
		rec.FilePath = filePath
		rec.Target = fmt.Sprintf("%s:%d/%s (via %s)", dbAsset.Host, port, dbName, host.Name)

		dbArg := fmt.Sprintf("'%s'", escapeLogSingleQuote(dbName))
		if dbName == "--all-databases" {
			dbArg = "--all-databases"
		}
		cmd := fmt.Sprintf(`sh -c 'set -e
mkdir -p '%s'
MYSQL_PWD='%s' mysqldump -h '%s' -P %d -u '%s' --single-transaction --quick %s | gzip > '%s'
ls -1dt '%s'/%s_*.sql.gz 2>/dev/null | tail -n +%d | xargs -r rm -f
SIZE=$(du -h '%s' | awk "{print \$1}")
echo "BACKUP_SIZE=${SIZE}"
'`,
			escapeLogSingleQuote(backupDir),
			escapeLogSingleQuote(plainPwd),
			escapeLogSingleQuote(dbAsset.Host),
			port,
			escapeLogSingleQuote(dbAsset.Username),
			dbArg,
			escapeLogSingleQuote(filePath),
			escapeLogSingleQuote(backupDir),
			escapeLogSingleQuote(safeTag),
			keep+1,
			escapeLogSingleQuote(filePath),
		)
		res := h.execSingleHost(host, cmd, 180*time.Second)
		rec.DurationMs = res.DurationMs
		rec.Output = strings.TrimSpace(res.Stdout + "\n" + res.Stderr)
		if res.Status == "success" {
			rec.Status = "success"
			rec.FileSize = extractBackupSize(res.Stdout)
		}
		h.finishBackupRecord(&job, &rec)
		return rec
	}

	// host_dir 目录打包备份
	srcPath := strings.TrimSpace(job.SourcePath)
	if srcPath == "" || !strings.HasPrefix(srcPath, "/") || strings.Contains(srcPath, "..") {
		rec.Output = "源目录必须为合法绝对路径且不能包含 .."
		h.finishBackupRecord(&job, &rec)
		return rec
	}
	if host.ID == "" {
		rec.Output = "请选择目标主机"
		h.finishBackupRecord(&job, &rec)
		return rec
	}
	safeTag := strings.Trim(strings.ReplaceAll(srcPath, "/", "_"), "_")
	if safeTag == "" {
		safeTag = "dir"
	}
	filePath := fmt.Sprintf("%s/%s_%s.tar.gz", strings.TrimRight(backupDir, "/"), safeTag, ts)
	rec.FilePath = filePath
	rec.Target = fmt.Sprintf("%s:%s", host.Name, srcPath)

	cmd := fmt.Sprintf(`sh -c 'set -e
mkdir -p '%s'
tar -czf '%s' '%s' 2>&1
ls -1dt '%s'/%s_*.tar.gz 2>/dev/null | tail -n +%d | xargs -r rm -f
SIZE=$(du -h '%s' | awk "{print \$1}")
echo "BACKUP_SIZE=${SIZE}"
'`,
		escapeLogSingleQuote(backupDir),
		escapeLogSingleQuote(filePath),
		escapeLogSingleQuote(srcPath),
		escapeLogSingleQuote(backupDir),
		escapeLogSingleQuote(safeTag),
		keep+1,
		escapeLogSingleQuote(filePath),
	)
	res := h.execSingleHost(host, cmd, 180*time.Second)
	rec.DurationMs = res.DurationMs
	rec.Output = strings.TrimSpace(res.Stdout + "\n" + res.Stderr)
	if res.Status == "success" {
		rec.Status = "success"
		rec.FileSize = extractBackupSize(res.Stdout)
	}
	h.finishBackupRecord(&job, &rec)
	return rec
}

func extractBackupSize(out string) string {
	for _, line := range strings.Split(out, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "BACKUP_SIZE=") {
			return strings.TrimPrefix(t, "BACKUP_SIZE=")
		}
	}
	return "-"
}

func (h *HostHandler) finishBackupRecord(job *BackupJob, rec *BackupRecord) {
	_ = h.db.Create(rec).Error
	now := rec.ExecutedAt
	msg := "备份成功 (" + rec.FileSize + ")"
	if rec.Status != "success" {
		msg = firstNonEmpty(rec.Output, "备份失败")
		if len(msg) > 480 {
			msg = msg[:480]
		}
	}
	_ = h.db.Model(&BackupJob{}).Where("id = ?", job.ID).Updates(map[string]interface{}{
		"last_run_date":  now.Format("2006-01-02"),
		"last_run_at":    &now,
		"last_status":    rec.Status,
		"last_file_size": rec.FileSize,
		"last_message":   msg,
	}).Error
}

func (h *HostHandler) runDueBackupJobsBackground() {
	now := time.Now()
	today := now.Format("2006-01-02")
	curHHMM := now.Format("15:04")
	var jobs []BackupJob
	if err := h.db.Where("enabled = ?", true).Find(&jobs).Error; err != nil {
		return
	}
	for _, j := range jobs {
		if j.LastRunDate == today {
			continue
		}
		targetTime := firstNonEmpty(strings.TrimSpace(j.DailyTime), "03:00")
		if curHHMM >= targetTime {
			h.executeBackupJob(j)
		}
	}
}

func (h *HostHandler) ListBackupJobs(c *gin.Context) {
	var jobs []BackupJob
	if err := h.db.Order("created_at DESC").Find(&jobs).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": jobs})
}

func (h *HostHandler) CreateBackupJob(c *gin.Context) {
	var req BackupJob
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请填写备份任务名称"})
		return
	}
	if req.Type == "" {
		req.Type = "host_dir"
	}
	if req.BackupDir == "" {
		req.BackupDir = "/tmp/lazyops-backups"
	}
	if req.KeepCount <= 0 {
		req.KeepCount = 7
	}
	if req.DailyTime == "" {
		req.DailyTime = "03:00"
	}
	if err := h.db.Create(&req).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": req, "message": "备份策略已创建"})
}

func (h *HostHandler) DeleteBackupJob(c *gin.Context) {
	id := c.Param("id")
	if err := h.db.Delete(&BackupJob{}, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "已删除备份策略"})
}

func (h *HostHandler) RunBackupJobNow(c *gin.Context) {
	id := c.Param("id")
	var job BackupJob
	if err := h.db.First(&job, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "备份策略不存在"})
		return
	}
	rec := h.executeBackupJob(job)
	if rec.Status != "success" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "备份执行失败: " + rec.Output, "data": rec})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": fmt.Sprintf("备份成功：%s（大小 %s）", rec.FilePath, rec.FileSize), "data": rec})
}

func (h *HostHandler) ListBackupRecords(c *gin.Context) {
	var list []BackupRecord
	q := h.db.Order("executed_at DESC").Limit(100)
	if jid := strings.TrimSpace(c.Query("job_id")); jid != "" {
		q = q.Where("job_id = ?", jid)
	}
	if err := q.Find(&list).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": list})
}
