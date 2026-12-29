package cmdb

import "time"

// ESXiHost 独立 ESXi / vCenter 宿主机接入配置（内置轻量级 vSphere 控制面）
type ESXiHost struct {
	BaseModel
	Name           string     `gorm:"size:128" json:"name"`
	Host           string     `gorm:"size:128;index" json:"host"`
	Port           int        `gorm:"default:443" json:"port"`
	SSHPort        int        `gorm:"default:22" json:"ssh_port"`
	Username       string     `gorm:"size:64;default:root" json:"username"`
	Password       string     `gorm:"size:512" json:"password,omitempty"`
	Insecure       bool       `gorm:"default:true" json:"insecure"`
	Status         int        `gorm:"default:1" json:"status"` // 1:在线 2:异常 0:禁用
	StatusReason   string     `gorm:"size:512" json:"status_reason"`
	Description    string     `gorm:"size:512" json:"description"`
	Version        string     `gorm:"size:128" json:"version"`
	Build          string     `gorm:"size:64" json:"build"`
	Vendor         string     `gorm:"size:128" json:"vendor"`
	Model          string     `gorm:"size:128" json:"model"`
	CPUModel       string     `gorm:"size:128" json:"cpu_model"`
	CPUCores       int        `json:"cpu_cores"`
	CPUThreads     int        `json:"cpu_threads"`
	CPUMHz         int64      `json:"cpu_mhz"`
	CPUUsageMHz    int64      `json:"cpu_usage_mhz"`
	MemTotalMB     int64      `json:"mem_total_mb"`
	MemUsedMB      int64      `json:"mem_used_mb"`
	StorageTotalGB float64    `json:"storage_total_gb"`
	StorageUsedGB  float64    `json:"storage_used_gb"`
	VMCount        int        `json:"vm_count"`
	RunningVMCount int        `json:"running_vm_count"`
	UptimeSec      int64      `json:"uptime_sec"`
	LastSyncAt     *time.Time `json:"last_sync_at,omitempty"`
}

// ESXiVMItem 跨宿主机聚合视图中的虚拟机实时条目
type ESXiVMItem struct {
	HostID        string  `json:"host_id"`
	HostName      string  `json:"host_name"`
	HostAddr      string  `json:"host_addr"`
	MoRef         string  `json:"moref"`
	Name          string  `json:"name"`
	PowerState    string  `json:"power_state"` // poweredOn, poweredOff, suspended
	GuestOS       string  `json:"guest_os"`
	GuestState    string  `json:"guest_state"`
	ToolsStatus   string  `json:"tools_status"`
	IPAddress     string  `json:"ip_address"`
	NumCPU        int32   `json:"num_cpu"`
	MemoryMB      int32   `json:"memory_mb"`
	CPUUsageMHz   int32   `json:"cpu_usage_mhz"`
	MemUsageMB    int32   `json:"mem_usage_mb"`
	StorageUsedGB float64 `json:"storage_used_gb"`
	StorageProvGB float64 `json:"storage_prov_gb"`
	UptimeSec     int32   `json:"uptime_sec"`
	SnapshotCount int     `json:"snapshot_count"`
	Annotation    string  `json:"annotation"`
	IsTemplate    bool    `json:"is_template"`
}

// ESXiDatastoreItem 数据存储池实时状态
type ESXiDatastoreItem struct {
	HostID      string  `json:"host_id"`
	HostName    string  `json:"host_name"`
	Name        string  `json:"name"`
	Type        string  `json:"type"`
	Accessible  bool    `json:"accessible"`
	CapacityGB  float64 `json:"capacity_gb"`
	FreeGB      float64 `json:"free_gb"`
	UsedGB      float64 `json:"used_gb"`
	UsePercent  float64 `json:"use_percent"`
	URL         string  `json:"url"`
}

// ESXiNetworkItem 虚拟网络/端口组实时状态
type ESXiNetworkItem struct {
	HostID   string `json:"host_id"`
	HostName string `json:"host_name"`
	Name     string `json:"name"`
	MoRef    string `json:"moref"`
	VMCount  int    `json:"vm_count"`
}

// ESXiSnapshotItem 虚拟机快照条目
type ESXiSnapshotItem struct {
	ID          int32  `json:"id"`
	MoRef       string `json:"moref"`
	Name        string `json:"name"`
	Description string `json:"description"`
	CreateTime  string `json:"create_time"`
	State       string `json:"state"`
	IsCurrent   bool   `json:"is_current"`
	Depth       int    `json:"depth"`
}
