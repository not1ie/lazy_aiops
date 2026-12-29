package cmdb

import (
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
	"github.com/lazyautoops/lazy-auto-ops/internal/security"
)

func (h *HostHandler) decryptESXiPassword(enc string) string {
	enc = strings.TrimSpace(enc)
	if enc == "" {
		return ""
	}
	if plain, err := security.Decrypt(h.secretKey, "cmdb.esxi.password", enc); err == nil {
		return plain
	}
	return enc
}

// ListESXiHosts 列出所有纳管的 ESXi 宿主机（不返回密码）
func (h *HostHandler) ListESXiHosts(c *gin.Context) {
	var hosts []ESXiHost
	if err := h.db.Order("created_at DESC").Find(&hosts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	for i := range hosts {
		hosts[i].Password = ""
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": hosts})
}

// CreateESXiHost 添加 ESXi 宿主机
func (h *HostHandler) CreateESXiHost(c *gin.Context) {
	var req ESXiHost
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	req.Host = strings.TrimSpace(req.Host)
	req.Name = firstNonEmpty(strings.TrimSpace(req.Name), req.Host)
	req.Username = firstNonEmpty(strings.TrimSpace(req.Username), "root")
	if req.Host == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "ESXi 地址不能为空"})
		return
	}
	if req.Port <= 0 {
		req.Port = 443
	}
	if req.SSHPort <= 0 {
		req.SSHPort = 22
	}
	plainPwd := strings.TrimSpace(req.Password)
	if plainPwd != "" {
		enc, err := security.Encrypt(h.secretKey, "cmdb.esxi.password", plainPwd)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "密码加密失败"})
			return
		}
		req.Password = enc
	}
	if req.Status == 0 {
		req.Status = 1
	}

	if err := h.db.Create(&req).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}

	// 新增后立即尝试同步一次硬件规格与水位
	if inv, err := collectESXiInventory(req, plainPwd); err == nil && inv != nil {
		h.saveESXiHostSnapshot(req.ID, inv.HostSnapshot)
		req = inv.HostSnapshot
	} else if err != nil {
		_ = h.db.Model(&ESXiHost{}).Where("id = ?", req.ID).Updates(map[string]interface{}{
			"status":        2,
			"status_reason": err.Error(),
		}).Error
		req.Status = 2
		req.StatusReason = err.Error()
	}

	req.Password = ""
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": req})
}

// UpdateESXiHost 更新 ESXi 宿主机
func (h *HostHandler) UpdateESXiHost(c *gin.Context) {
	id := c.Param("id")
	var current ESXiHost
	if err := h.db.First(&current, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "ESXi 宿主机不存在"})
		return
	}
	var req ESXiHost
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	updates := map[string]interface{}{
		"name":        firstNonEmpty(strings.TrimSpace(req.Name), strings.TrimSpace(req.Host)),
		"host":        strings.TrimSpace(req.Host),
		"port":        req.Port,
		"ssh_port":    req.SSHPort,
		"username":    firstNonEmpty(strings.TrimSpace(req.Username), "root"),
		"insecure":    req.Insecure,
		"status":      req.Status,
		"description": req.Description,
	}
	if req.Port <= 0 {
		updates["port"] = 443
	}
	if req.SSHPort <= 0 {
		updates["ssh_port"] = 22
	}
	if strings.TrimSpace(req.Password) != "" {
		enc, err := security.Encrypt(h.secretKey, "cmdb.esxi.password", strings.TrimSpace(req.Password))
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "密码加密失败"})
			return
		}
		updates["password"] = enc
	}
	if err := h.db.Model(&ESXiHost{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "更新成功"})
}

// DeleteESXiHost 删除 ESXi 宿主机
func (h *HostHandler) DeleteESXiHost(c *gin.Context) {
	id := c.Param("id")
	if err := h.db.Delete(&ESXiHost{}, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "删除成功"})
}

func (h *HostHandler) saveESXiHostSnapshot(id string, snap ESXiHost) {
	_ = h.db.Model(&ESXiHost{}).Where("id = ?", id).Updates(map[string]interface{}{
		"status":           snap.Status,
		"status_reason":    snap.StatusReason,
		"version":          snap.Version,
		"build":            snap.Build,
		"vendor":           snap.Vendor,
		"model":            snap.Model,
		"cpu_model":        snap.CPUModel,
		"cpu_cores":        snap.CPUCores,
		"cpu_threads":      snap.CPUThreads,
		"cpu_mhz":          snap.CPUMHz,
		"cpu_usage_mhz":    snap.CPUUsageMHz,
		"mem_total_mb":     snap.MemTotalMB,
		"mem_used_mb":      snap.MemUsedMB,
		"storage_total_gb": snap.StorageTotalGB,
		"storage_used_gb":  snap.StorageUsedGB,
		"vm_count":         snap.VMCount,
		"running_vm_count": snap.RunningVMCount,
		"uptime_sec":       snap.UptimeSec,
		"last_sync_at":     snap.LastSyncAt,
	}).Error
}

// TestESXiHost 测试连接并立即刷新宿主机指标
func (h *HostHandler) TestESXiHost(c *gin.Context) {
	id := c.Param("id")
	var host ESXiHost
	if err := h.db.First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "ESXi 宿主机不存在"})
		return
	}
	plainPwd := h.decryptESXiPassword(host.Password)
	inv, err := collectESXiInventory(host, plainPwd)
	if err != nil {
		_ = h.db.Model(&ESXiHost{}).Where("id = ?", id).Updates(map[string]interface{}{
			"status":        2,
			"status_reason": err.Error(),
		}).Error
		c.JSON(http.StatusBadGateway, gin.H{"code": 502, "message": err.Error()})
		return
	}
	h.saveESXiHostSnapshot(id, inv.HostSnapshot)
	inv.HostSnapshot.Password = ""
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("连接成功：%s（%d 核 CPU / %.1f GB 内存 / %d 台虚拟机）", inv.HostSnapshot.Version, inv.HostSnapshot.CPUCores, float64(inv.HostSnapshot.MemTotalMB)/1024.0, inv.HostSnapshot.VMCount),
		"data":    inv.HostSnapshot,
	})
}

// GetESXiOverview 跨宿主机并发实时聚合视图（轻量级 vSphere 控制面总览）
func (h *HostHandler) GetESXiOverview(c *gin.Context) {
	filterHostID := strings.TrimSpace(c.Query("host_id"))
	var hosts []ESXiHost
	q := h.db.Order("created_at ASC")
	if filterHostID != "" {
		q = q.Where("id = ?", filterHostID)
	}
	if err := q.Find(&hosts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	var allVMs []ESXiVMItem
	var allDS []ESXiDatastoreItem
	var allNets []ESXiNetworkItem
	hostResults := make([]ESXiHost, len(hosts))
	sem := make(chan struct{}, 6)

	for i, item := range hosts {
		hostResults[i] = item
		hostResults[i].Password = ""
		if item.Status == 0 {
			continue
		}
		wg.Add(1)
		go func(idx int, target ESXiHost) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			plainPwd := h.decryptESXiPassword(target.Password)
			inv, err := collectESXiInventory(target, plainPwd)
			if err != nil {
				_ = h.db.Model(&ESXiHost{}).Where("id = ?", target.ID).Updates(map[string]interface{}{
					"status":        2,
					"status_reason": err.Error(),
				}).Error
				mu.Lock()
				hostResults[idx].Status = 2
				hostResults[idx].StatusReason = err.Error()
				mu.Unlock()
				return
			}
			h.saveESXiHostSnapshot(target.ID, inv.HostSnapshot)
			snap := inv.HostSnapshot
			snap.Password = ""
			mu.Lock()
			hostResults[idx] = snap
			allVMs = append(allVMs, inv.VMs...)
			allDS = append(allDS, inv.Datastores...)
			allNets = append(allNets, inv.Networks...)
			mu.Unlock()
		}(i, item)
	}
	wg.Wait()

	var onlineHosts, totalCores, totalVMs, runningVMs int
	var totalCPUMHz, usedCPUMHz, totalMemMB, usedMemMB int64
	var totalStorageGB, usedStorageGB float64
	for _, hr := range hostResults {
		if hr.Status == 1 {
			onlineHosts++
		}
		totalCores += hr.CPUCores
		totalCPUMHz += hr.CPUMHz
		usedCPUMHz += hr.CPUUsageMHz
		totalMemMB += hr.MemTotalMB
		usedMemMB += hr.MemUsedMB
		totalStorageGB += hr.StorageTotalGB
		usedStorageGB += hr.StorageUsedGB
		totalVMs += hr.VMCount
		runningVMs += hr.RunningVMCount
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"summary": gin.H{
				"total_hosts":      len(hostResults),
				"online_hosts":     onlineHosts,
				"total_cpu_cores":  totalCores,
				"total_cpu_mhz":    totalCPUMHz,
				"used_cpu_mhz":     usedCPUMHz,
				"total_mem_mb":     totalMemMB,
				"used_mem_mb":      usedMemMB,
				"total_storage_gb": round2(totalStorageGB),
				"used_storage_gb":  round2(usedStorageGB),
				"total_vms":        totalVMs,
				"running_vms":      runningVMs,
			},
			"hosts":      hostResults,
			"vms":        allVMs,
			"datastores": allDS,
			"networks":   allNets,
		},
	})
}

// PowerControlESXiVM 虚拟机电源控制（开机/优雅关机/强制断电/重启/挂起）
func (h *HostHandler) PowerControlESXiVM(c *gin.Context) {
	id := c.Param("id")
	vmRef := c.Param("vmRef")
	var req struct {
		Action string `json:"action" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请指定电源动作"})
		return
	}
	var host ESXiHost
	if err := h.db.First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "ESXi 宿主机不存在"})
		return
	}
	msg, err := powerControlESXiVM(host, h.decryptESXiPassword(host.Password), vmRef, req.Action)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": msg})
}

// ReconfigureESXiVM 调整虚拟机 CPU/内存/备注
func (h *HostHandler) ReconfigureESXiVM(c *gin.Context) {
	id := c.Param("id")
	vmRef := c.Param("vmRef")
	var req struct {
		NumCPU     int32  `json:"num_cpu"`
		MemoryMB   int64  `json:"memory_mb"`
		Annotation string `json:"annotation"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	var host ESXiHost
	if err := h.db.First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "ESXi 宿主机不存在"})
		return
	}
	if err := reconfigureESXiVM(host, h.decryptESXiPassword(host.Password), vmRef, req.NumCPU, req.MemoryMB, req.Annotation); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "修改配置失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "虚拟机配置已更新"})
}

// ListESXiVMSnapshots 获取虚拟机快照树
func (h *HostHandler) ListESXiVMSnapshots(c *gin.Context) {
	id := c.Param("id")
	vmRef := c.Param("vmRef")
	var host ESXiHost
	if err := h.db.First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "ESXi 宿主机不存在"})
		return
	}
	list, err := listESXiVMSnapshots(host, h.decryptESXiPassword(host.Password), vmRef)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"code": 502, "message": "获取快照列表失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": list})
}

// CreateESXiVMSnapshot 创建虚拟机快照
func (h *HostHandler) CreateESXiVMSnapshot(c *gin.Context) {
	id := c.Param("id")
	vmRef := c.Param("vmRef")
	var req struct {
		Name        string `json:"name" binding:"required"`
		Description string `json:"description"`
		Memory      bool   `json:"memory"`
		Quiesce     bool   `json:"quiesce"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请填写快照名称"})
		return
	}
	var host ESXiHost
	if err := h.db.First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "ESXi 宿主机不存在"})
		return
	}
	msg, err := createESXiVMSnapshot(host, h.decryptESXiPassword(host.Password), vmRef, req.Name, req.Description, req.Memory, req.Quiesce)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": msg})
}

// RevertESXiVMSnapshot 恢复到指定快照
func (h *HostHandler) RevertESXiVMSnapshot(c *gin.Context) {
	id := c.Param("id")
	vmRef := c.Param("vmRef")
	var req struct {
		SnapRef string `json:"snap_ref" binding:"required"`
		SnapID  int32  `json:"snap_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	var host ESXiHost
	if err := h.db.First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "ESXi 宿主机不存在"})
		return
	}
	msg, err := revertESXiVMSnapshot(host, h.decryptESXiPassword(host.Password), vmRef, req.SnapRef, req.SnapID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": msg})
}

// RemoveESXiVMSnapshot 删除指定快照
func (h *HostHandler) RemoveESXiVMSnapshot(c *gin.Context) {
	id := c.Param("id")
	vmRef := c.Param("vmRef")
	var req struct {
		SnapRef        string `json:"snap_ref" binding:"required"`
		SnapID         int32  `json:"snap_id"`
		RemoveChildren bool   `json:"remove_children"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	var host ESXiHost
	if err := h.db.First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "ESXi 宿主机不存在"})
		return
	}
	msg, err := removeESXiVMSnapshot(host, h.decryptESXiPassword(host.Password), vmRef, req.SnapRef, req.SnapID, req.RemoveChildren)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": msg})
}

// GetESXiVMConsole 获取虚拟机 WebMKS 控制台票据与直连入口
func (h *HostHandler) GetESXiVMConsole(c *gin.Context) {
	id := c.Param("id")
	vmRef := c.Param("vmRef")
	var host ESXiHost
	if err := h.db.First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "ESXi 宿主机不存在"})
		return
	}
	info, err := acquireESXiConsoleInfo(host, h.decryptESXiPassword(host.Password), vmRef)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"code": 502, "message": "获取控制台信息失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": info})
}

// AdoptESXiVMToHost 将已获取 IP 的 ESXi 虚拟机一键纳管进 CMDB 主机资产
func (h *HostHandler) AdoptESXiVMToHost(c *gin.Context) {
	var req struct {
		Name         string `json:"name" binding:"required"`
		IP           string `json:"ip" binding:"required"`
		Port         int    `json:"port"`
		OS           string `json:"os"`
		CPU          int    `json:"cpu"`
		Memory       int    `json:"memory"`
		CredentialID string `json:"credential_id"`
		Description  string `json:"description"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "虚拟机名称和 IP 不能为空"})
		return
	}
	if req.Port <= 0 {
		req.Port = 22
	}

	var existing Host
	if err := h.db.Where("ip = ?", strings.TrimSpace(req.IP)).First(&existing).Error; err == nil {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "该 IP 已存在于 CMDB 主机列表中", "data": existing, "existed": true})
		return
	}

	cpuStr := ""
	if req.CPU > 0 {
		cpuStr = fmt.Sprintf("%d核", req.CPU)
	}
	memStr := ""
	if req.Memory > 0 {
		if req.Memory >= 1024 {
			memStr = fmt.Sprintf("%.0fGB", float64(req.Memory)/1024.0)
		} else {
			memStr = fmt.Sprintf("%dMB", req.Memory)
		}
	}
	newHost := Host{
		Name:         strings.TrimSpace(req.Name),
		IP:           strings.TrimSpace(req.IP),
		Port:         req.Port,
		OS:           strings.TrimSpace(req.OS),
		CPU:          cpuStr,
		Memory:       memStr,
		CredentialID: strings.TrimSpace(req.CredentialID),
		Status:       1,
		Description:  firstNonEmpty(strings.TrimSpace(req.Description), "来源: ESXi 虚拟化中心一键纳管"),
	}
	if err := h.db.Create(&newHost).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "纳管失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "已成功纳管到 CMDB 主机资产", "data": newHost, "existed": false})
}

// ListESXiDatastoreISOs 浏览指定宿主机（或单个 Datastore）中的 ISO 镜像
func (h *HostHandler) ListESXiDatastoreISOs(c *gin.Context) {
	id := c.Param("id")
	dsName := strings.TrimSpace(c.Query("datastore"))
	var host ESXiHost
	if err := h.db.First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "ESXi 宿主机不存在"})
		return
	}
	isos, err := listESXiDatastoreISOs(host, h.decryptESXiPassword(host.Password), dsName)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"code": 502, "message": "浏览 ISO 镜像失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": isos})
}

// MountESXiVMIso 挂载或弹出虚拟机 ISO 光盘
func (h *HostHandler) MountESXiVMIso(c *gin.Context) {
	id := c.Param("id")
	vmRef := c.Param("vmRef")
	var req struct {
		ISOPath string `json:"iso_path"`
		Eject   bool   `json:"eject"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	var host ESXiHost
	if err := h.db.First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "ESXi 宿主机不存在"})
		return
	}
	if err := mountESXiVMIso(host, h.decryptESXiPassword(host.Password), vmRef, req.ISOPath, req.Eject); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "光驱操作失败: " + err.Error()})
		return
	}
	msg := "已挂载 ISO 镜像"
	if req.Eject || strings.TrimSpace(req.ISOPath) == "" {
		msg = "已弹出虚拟光盘"
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": msg})
}

// CloneESXiVM 克隆虚拟机
func (h *HostHandler) CloneESXiVM(c *gin.Context) {
	id := c.Param("id")
	vmRef := c.Param("vmRef")
	var req struct {
		NewName string `json:"new_name" binding:"required"`
		PowerOn bool   `json:"power_on"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.NewName) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请填写新虚拟机名称"})
		return
	}
	var host ESXiHost
	if err := h.db.First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "ESXi 宿主机不存在"})
		return
	}
	if err := cloneESXiVM(host, h.decryptESXiPassword(host.Password), vmRef, req.NewName, req.PowerOn); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": fmt.Sprintf("已克隆新虚拟机 %s", req.NewName)})
}

// CreateESXiVM 在指定 ESXi 宿主机上一键新建虚拟机
func (h *HostHandler) CreateESXiVM(c *gin.Context) {
	id := c.Param("id")
	var req CreateESXiVMParams
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请填写虚拟机名称和目标存储池"})
		return
	}
	var host ESXiHost
	if err := h.db.First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "ESXi 宿主机不存在"})
		return
	}
	vmRef, err := createESXiVM(host, h.decryptESXiPassword(host.Password), req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("虚拟机 %s 创建成功", req.Name),
		"data":    gin.H{"moref": vmRef},
	})
}
