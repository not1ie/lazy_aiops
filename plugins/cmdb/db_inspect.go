package cmdb

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazyautoops/lazy-auto-ops/internal/security"
)

// DBProcessItem MySQL 活跃连接信息
type DBProcessItem struct {
	ID      string `json:"id"`
	User    string `json:"user"`
	Host    string `json:"host"`
	DB      string `json:"db"`
	Command string `json:"command"`
	Time    int64  `json:"time"`
	State   string `json:"state"`
	Info    string `json:"info"`
}

// DBTableSpaceItem 数据库表空间占用排行项
type DBTableSpaceItem struct {
	Schema    string  `json:"schema"`
	TableName string  `json:"table_name"`
	Engine    string  `json:"engine"`
	TableRows int64   `json:"table_rows"`
	DataMB    float64 `json:"data_mb"`
	IndexMB   float64 `json:"index_mb"`
	TotalMB   float64 `json:"total_mb"`
}

// InspectDatabase 数据库资产只读健康巡检（版本、连接数、活跃 ProcessList、表空间 Top 10）
func (h *HostHandler) InspectDatabase(c *gin.Context) {
	id := c.Param("id")
	var asset DatabaseAsset
	if err := h.db.First(&asset, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "数据库资产不存在"})
		return
	}

	dbType := strings.ToLower(strings.TrimSpace(asset.Type))
	if dbType == "" {
		dbType = "mysql"
	}
	if dbType != "mysql" && dbType != "mariadb" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": fmt.Sprintf("当前只读巡检仅支持 MySQL / MariaDB，暂不支持 %s", asset.Type)})
		return
	}

	plainPass := ""
	if strings.TrimSpace(asset.Password) != "" {
		if p, err := security.Decrypt(h.secretKey, "cmdb.database.password", asset.Password); err == nil {
			plainPass = p
		} else {
			plainPass = asset.Password
		}
	}

	host := strings.TrimSpace(asset.Host)
	port := asset.Port
	if port <= 0 {
		port = 3306
	}
	dbName := strings.TrimSpace(asset.Database)
	if dbName == "" {
		dbName = "information_schema"
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	dsn := fmt.Sprintf("%s:%s@tcp(%s)/%s?parseTime=true&loc=Local&timeout=5s&readTimeout=8s",
		strings.TrimSpace(asset.Username), plainPass, addr, dbName)

	targetDB, err := sql.Open("mysql", dsn)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "数据库驱动初始化失败: " + err.Error()})
		return
	}
	defer targetDB.Close()

	ctx, cancel := context.WithTimeout(c.Request.Context(), 12*time.Second)
	defer cancel()

	if err := targetDB.PingContext(ctx); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "无法连接至目标数据库（请检查账号密码或白名单）: " + err.Error()})
		return
	}

	var version string
	_ = targetDB.QueryRowContext(ctx, "SELECT VERSION()").Scan(&version)

	statusMap := map[string]string{}
	if rows, err := targetDB.QueryContext(ctx, "SHOW GLOBAL STATUS WHERE Variable_name IN ('Threads_connected','Threads_running','Uptime','Slow_queries','Questions','Aborted_connects')"); err == nil {
		for rows.Next() {
			var k, v string
			if rows.Scan(&k, &v) == nil {
				statusMap[k] = v
			}
		}
		_ = rows.Close()
	}

	maxConnections := 0
	if rows, err := targetDB.QueryContext(ctx, "SHOW VARIABLES LIKE 'max_connections'"); err == nil {
		if rows.Next() {
			var k, v string
			if rows.Scan(&k, &v) == nil {
				maxConnections, _ = strconv.Atoi(v)
			}
		}
		_ = rows.Close()
	}

	threadsConnected, _ := strconv.Atoi(statusMap["Threads_connected"])
	threadsRunning, _ := strconv.Atoi(statusMap["Threads_running"])
	uptimeSec, _ := strconv.ParseInt(statusMap["Uptime"], 10, 64)
	slowQueries, _ := strconv.ParseInt(statusMap["Slow_queries"], 10, 64)

	// 活跃连接 ProcessList（Top 30）
	processes := make([]DBProcessItem, 0)
	if rows, err := targetDB.QueryContext(ctx, "SHOW FULL PROCESSLIST"); err == nil {
		cols, _ := rows.Columns()
		vals := make([]sql.NullString, len(cols))
		ptrs := make([]interface{}, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		for rows.Next() && len(processes) < 30 {
			if rows.Scan(ptrs...) == nil {
				item := DBProcessItem{}
				for i, col := range cols {
					val := vals[i].String
					switch strings.ToLower(col) {
					case "id":
						item.ID = val
					case "user":
						item.User = val
					case "host":
						item.Host = val
					case "db":
						item.DB = val
					case "command":
						item.Command = val
					case "time":
						item.Time, _ = strconv.ParseInt(val, 10, 64)
					case "state":
						item.State = val
					case "info":
						if len(val) > 300 {
							val = val[:300] + "..."
						}
						item.Info = val
					}
				}
				processes = append(processes, item)
			}
		}
		_ = rows.Close()
	}

	// 表空间占用 Top 10（排除系统库）
	topTables := make([]DBTableSpaceItem, 0)
	tableSQL := `
		SELECT table_schema, table_name, IFNULL(engine,''), IFNULL(table_rows,0),
		       ROUND(IFNULL(data_length,0)/1024/1024, 2) AS data_mb,
		       ROUND(IFNULL(index_length,0)/1024/1024, 2) AS index_mb,
		       ROUND((IFNULL(data_length,0)+IFNULL(index_length,0))/1024/1024, 2) AS total_mb
		FROM information_schema.tables
		WHERE table_schema NOT IN ('information_schema','mysql','performance_schema','sys')
		ORDER BY (IFNULL(data_length,0)+IFNULL(index_length,0)) DESC
		LIMIT 10`
	if rows, err := targetDB.QueryContext(ctx, tableSQL); err == nil {
		for rows.Next() {
			var item DBTableSpaceItem
			if rows.Scan(&item.Schema, &item.TableName, &item.Engine, &item.TableRows, &item.DataMB, &item.IndexMB, &item.TotalMB) == nil {
				topTables = append(topTables, item)
			}
		}
		_ = rows.Close()
	}

	connUsagePct := 0.0
	if maxConnections > 0 {
		connUsagePct = math.Round((float64(threadsConnected)/float64(maxConnections))*1000) / 10
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"asset_id":          asset.ID,
			"asset_name":        asset.Name,
			"host":              asset.Host,
			"port":              port,
			"version":           version,
			"uptime_seconds":    uptimeSec,
			"uptime_human":      formatUptimeSeconds(uptimeSec),
			"threads_connected": threadsConnected,
			"threads_running":   threadsRunning,
			"max_connections":   maxConnections,
			"conn_usage_pct":    connUsagePct,
			"slow_queries":      slowQueries,
			"processes":         processes,
			"top_tables":        topTables,
			"inspected_at":      time.Now().Format("2006-01-02 15:04:05"),
		},
	})
}

func formatUptimeSeconds(sec int64) string {
	if sec <= 0 {
		return "-"
	}
	days := sec / 86400
	hours := (sec % 86400) / 3600
	mins := (sec % 3600) / 60
	if days > 0 {
		return fmt.Sprintf("%d 天 %d 小时", days, hours)
	}
	if hours > 0 {
		return fmt.Sprintf("%d 小时 %d 分钟", hours, mins)
	}
	return fmt.Sprintf("%d 分钟", mins)
}

// SyncDatabasesFromCloudRDS 将云资源中已同步的 RDS 实例一键导入数据库资产（自动去重）
func (h *HostHandler) SyncDatabasesFromCloudRDS(c *gin.Context) {
	var cloudRDS []CloudResource
	if err := h.db.Where("category = ? OR type = ?", "rds", "rds").Find(&cloudRDS).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	if len(cloudRDS) == 0 {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "云资源中暂无 RDS 实例，请先同步云账号资产", "data": gin.H{"created": 0, "skipped": 0}})
		return
	}

	var existing []DatabaseAsset
	_ = h.db.Find(&existing).Error
	existsByHost := make(map[string]bool, len(existing))
	for _, db := range existing {
		k := strings.ToLower(strings.TrimSpace(db.Host))
		if k != "" {
			existsByHost[k] = true
		}
	}

	created := 0
	skipped := 0
	for _, r := range cloudRDS {
		endpoint := strings.TrimSpace(firstNonEmpty(r.Endpoint, r.PrivateIP, r.PublicIP, r.IP))
		if endpoint == "" {
			skipped++
			continue
		}
		if existsByHost[strings.ToLower(endpoint)] {
			skipped++
			continue
		}
		dbType := "mysql"
		port := 3306
		engLower := strings.ToLower(r.OSOrEngine)
		if strings.Contains(engLower, "postgres") {
			dbType = "postgres"
			port = 5432
		} else if strings.Contains(engLower, "sqlserver") {
			dbType = "sqlserver"
			port = 1433
		}
		asset := DatabaseAsset{
			Name:        firstNonEmpty(r.Name, r.ResourceID),
			Type:        dbType,
			Host:        endpoint,
			Port:        port,
			Environment: "prod",
			Tags:        strings.TrimSpace(strings.Join([]string{r.Provider, r.Region, r.Project}, ",")),
			Status:      1,
			Description: firstNonEmpty(r.Remark, fmt.Sprintf("云 RDS 自动导入 (%s / %s)", r.ResourceID, r.OSOrEngine)),
		}
		if err := h.db.Create(&asset).Error; err == nil {
			existsByHost[strings.ToLower(endpoint)] = true
			created++
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("云 RDS 导入完成：新增 %d 个，已存在跳过 %d 个（补充账号密码后即可执行只读巡检）", created, skipped),
		"data":    gin.H{"created": created, "skipped": skipped, "total_cloud_rds": len(cloudRDS)},
	})
}

// KillDatabaseProcess 一键 Kill MySQL/MariaDB 慢查询或锁表会话
func (h *HostHandler) KillDatabaseProcess(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		ProcessID int64 `json:"process_id" binding:"required"`
		QueryOnly bool  `json:"query_only"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.ProcessID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请提供合法的正整数会话 ID"})
		return
	}

	var asset DatabaseAsset
	if err := h.db.First(&asset, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "数据库资产不存在"})
		return
	}
	dbType := strings.ToLower(strings.TrimSpace(asset.Type))
	if dbType != "" && dbType != "mysql" && dbType != "mariadb" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "当前仅支持 MySQL / MariaDB Kill 会话"})
		return
	}

	plainPass := ""
	if strings.TrimSpace(asset.Password) != "" {
		if p, err := security.Decrypt(h.secretKey, "cmdb.database.password", asset.Password); err == nil {
			plainPass = p
		} else {
			plainPass = asset.Password
		}
	}
	port := asset.Port
	if port <= 0 {
		port = 3306
	}
	dbName := strings.TrimSpace(asset.Database)
	if dbName == "" {
		dbName = "information_schema"
	}
	addr := net.JoinHostPort(strings.TrimSpace(asset.Host), strconv.Itoa(port))
	dsn := fmt.Sprintf("%s:%s@tcp(%s)/%s?parseTime=true&loc=Local&timeout=5s&readTimeout=8s",
		strings.TrimSpace(asset.Username), plainPass, addr, dbName)

	targetDB, err := sql.Open("mysql", dsn)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "数据库驱动初始化失败: " + err.Error()})
		return
	}
	defer targetDB.Close()

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	stmt := fmt.Sprintf("KILL %d", req.ProcessID)
	if req.QueryOnly {
		stmt = fmt.Sprintf("KILL QUERY %d", req.ProcessID)
	}
	if _, err := targetDB.ExecContext(ctx, stmt); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": fmt.Sprintf("执行 %s 失败: %v", stmt, err)})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": fmt.Sprintf("已成功执行 %s 止血", stmt)})
}
