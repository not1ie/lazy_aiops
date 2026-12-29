package cmdb

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type BaseModel struct {
	ID        string         `gorm:"primaryKey;size:36" json:"id"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
}

func (b *BaseModel) BeforeCreate(tx *gorm.DB) error {
	if b.ID == "" {
		b.ID = uuid.New().String()
	}
	return nil
}

func (h *Host) BeforeCreate(tx *gorm.DB) error {
	if h.ID == "" {
		h.ID = uuid.New().String()
	}
	return nil
}

func (g *HostGroup) BeforeCreate(tx *gorm.DB) error {
	if g.ID == "" {
		g.ID = uuid.New().String()
	}
	return nil
}

func (c *Credential) BeforeCreate(tx *gorm.DB) error {
	if c.ID == "" {
		c.ID = uuid.New().String()
	}
	return nil
}

func (n *NetworkDevice) BeforeCreate(tx *gorm.DB) error {
	if n.ID == "" {
		n.ID = uuid.New().String()
	}
	return nil
}

// Host 主机
type Host struct {
	BaseModel
	Name         string      `gorm:"size:128" json:"name"`
	IP           string      `gorm:"size:64;index" json:"ip"`
	Port         int         `gorm:"default:22" json:"port"`
	OS           string      `gorm:"size:64" json:"os"`
	Status       int         `gorm:"default:1" json:"status"` // 1:在线 0:离线 2:维护
	LastCheckAt  *time.Time  `json:"last_check_at"`
	LastOnlineAt *time.Time  `json:"last_online_at"`
	StatusReason string      `gorm:"size:256" json:"status_reason"`
	GroupID      string      `gorm:"size:36" json:"group_id"`
	Group        *HostGroup  `gorm:"foreignKey:GroupID" json:"group,omitempty"`
	CredentialID string      `gorm:"size:36" json:"credential_id"`
	Credential   *Credential `gorm:"foreignKey:CredentialID" json:"credential,omitempty"`
	CPU          string      `gorm:"size:64" json:"cpu"`
	Memory       string      `gorm:"size:64" json:"memory"`
	Disk         string      `gorm:"size:128" json:"disk"`
	Tags         string      `gorm:"size:256" json:"tags"`
	Description  string      `gorm:"size:512" json:"description"`
}

// NetworkDevice 网络设备资产（交换机/防火墙）
type NetworkDevice struct {
	BaseModel
	Name            string      `gorm:"size:128" json:"name"`
	DeviceType      string      `gorm:"size:32;index:idx_network_type_ip" json:"device_type"` // switch, firewall
	Vendor          string      `gorm:"size:64" json:"vendor"`
	Model           string      `gorm:"size:64" json:"model"`
	IP              string      `gorm:"size:64;index:idx_network_type_ip" json:"ip"`
	ManagePort      int         `gorm:"default:22" json:"manage_port"`
	SNMPVersion     string      `gorm:"size:16;default:v2c" json:"snmp_version"` // v1, v2c, v3
	SNMPCommunity   string      `gorm:"size:128" json:"snmp_community"`
	SNMPPort        int         `gorm:"default:161" json:"snmp_port"`
	SNMPUser        string      `gorm:"size:64" json:"snmp_user"`
	SNMPAuthProto   string      `gorm:"size:16" json:"snmp_auth_proto"` // MD5, SHA
	SNMPAuthPass    string      `gorm:"size:128" json:"snmp_auth_pass,omitempty"`
	SNMPPrivProto   string      `gorm:"size:16" json:"snmp_priv_proto"` // DES, AES
	SNMPPrivPass    string      `gorm:"size:128" json:"snmp_priv_pass,omitempty"`
	CredentialID    string      `gorm:"size:36" json:"credential_id"`
	Credential      *Credential `gorm:"foreignKey:CredentialID" json:"credential,omitempty"`
	Location        string      `gorm:"size:128" json:"location"`
	Rack            string      `gorm:"size:64" json:"rack"`
	SerialNumber    string      `gorm:"size:128" json:"serial_number"`
	FirmwareVersion string      `gorm:"size:128" json:"firmware_version"`
	Status          int         `gorm:"default:1" json:"status"` // 1:在线 0:离线 2:告警
	LastCheckAt     *time.Time  `json:"last_check_at"`
	LastOnlineAt    *time.Time  `json:"last_online_at"`
	StatusReason    string      `gorm:"size:256" json:"status_reason"`
	Tags            string      `gorm:"size:256" json:"tags"`
	Description     string      `gorm:"size:512" json:"description"`
}

// HostGroup 主机分组
type HostGroup struct {
	BaseModel
	Name        string `gorm:"size:64;uniqueIndex" json:"name"`
	Description string `gorm:"size:256" json:"description"`
	ParentID    string `gorm:"size:36" json:"parent_id"`
}

// Credential 凭据
type Credential struct {
	BaseModel
	Name       string `gorm:"size:64" json:"name"`
	Type       string `gorm:"size:32" json:"type"` // password, key
	Username   string `gorm:"size:64" json:"username"`
	Password   string `gorm:"size:256" json:"password,omitempty"`
	PrivateKey string `gorm:"type:text" json:"private_key,omitempty"`
	Passphrase string `gorm:"size:256" json:"passphrase,omitempty"`
	AccessKey  string `gorm:"size:256" json:"access_key,omitempty"`
	SecretKey  string   `gorm:"size:256" json:"secret_key,omitempty"`
	Notes      string   `gorm:"size:512" json:"notes,omitempty"`
	HostCount  int      `gorm:"-" json:"host_count"`
	HostNames  []string `gorm:"-" json:"host_names,omitempty"`
}

// DatabaseAsset 数据库资产
type DatabaseAsset struct {
	BaseModel
	Name        string `gorm:"size:128" json:"name"`
	Type        string `gorm:"size:32" json:"type"` // mysql, postgres, redis, mongodb, oracle
	Host        string `gorm:"size:128" json:"host"`
	Port        int    `gorm:"default:3306" json:"port"`
	Username    string `gorm:"size:64" json:"username"`
	Password    string `gorm:"size:256" json:"password,omitempty"`
	Database    string `gorm:"size:128" json:"database"`
	Environment string `gorm:"size:32" json:"environment"` // dev, test, prod
	Owner       string `gorm:"size:64" json:"owner"`
	Tags        string `gorm:"size:256" json:"tags"`
	Status          int        `gorm:"default:1" json:"status"` // 1:正常 2:不可用 0:禁用
	StatusReason    string     `gorm:"size:256" json:"status_reason"`
	LastCheckAt     *time.Time `json:"last_check_at,omitempty"`
	SlowLogEnabled  bool       `gorm:"default:false" json:"slow_log_enabled"`
	Description     string     `gorm:"size:512" json:"description"`
}

// CloudAccount 云账号
type CloudAccount struct {
	BaseModel
	Name         string     `gorm:"size:128" json:"name"`
	Company      string     `gorm:"size:128;index" json:"company"` // 公司主体
	Provider     string     `gorm:"size:32" json:"provider"`       // tencent, baidu, aliyun, huawei, aws
	AuthType     string     `gorm:"size:32;default:ak_sk" json:"auth_type"`
	AccessKey    string     `gorm:"size:256" json:"access_key,omitempty"`
	SecretKey    string     `gorm:"size:256" json:"secret_key,omitempty"`
	RoleARN      string     `gorm:"size:256" json:"role_arn,omitempty"`
	Region       string     `gorm:"size:64" json:"region"`
	Status       int        `gorm:"default:1" json:"status"` // 1:启用 0:禁用 2:异常
	StatusReason string     `gorm:"size:512" json:"status_reason"`
	LastSyncAt   *time.Time `json:"last_sync_at,omitempty"`
	Description  string     `gorm:"size:512" json:"description"`
}

// CloudResource 云资源
type CloudResource struct {
	BaseModel
	AccountID    string        `gorm:"size:36;index" json:"account_id"`
	Account      *CloudAccount `gorm:"foreignKey:AccountID" json:"account,omitempty"`
	Provider     string        `gorm:"size:32;index" json:"provider"`
	ResourceID   string        `gorm:"size:128;index" json:"resource_id"`
	Name         string        `gorm:"size:256" json:"name"`
	Type         string        `gorm:"size:32;index" json:"type"`     // ecs, rds, oss, domain, redis, slb, vpc, other
	Category     string        `gorm:"size:32;index" json:"category"` // 规范化分类: ecs, rds, oss, domain, redis, slb, other
	Region       string        `gorm:"size:64" json:"region"`
	Zone         string        `gorm:"size:64" json:"zone"`
	IP           string        `gorm:"size:128" json:"ip"`
	PublicIP     string        `gorm:"size:128" json:"public_ip"`
	PrivateIP    string        `gorm:"size:128" json:"private_ip"`
	Endpoint     string        `gorm:"size:256" json:"endpoint"`
	Status       string        `gorm:"size:64" json:"status"`
	Spec         string        `gorm:"size:256" json:"spec"`
	OSOrEngine   string        `gorm:"size:128" json:"os_or_engine"`
	ChargeType      string        `gorm:"size:32" json:"charge_type"` // PrePaid, PostPaid, Domain, etc.
	AutoRenew       *bool         `json:"auto_renew,omitempty"`       // nil:未知 true:已开启自动续费 false:未开启/手动续费
	AutoRenewPeriod int           `json:"auto_renew_period,omitempty"` // 自动续费周期（月）
	CreatedTime     *time.Time    `json:"created_time,omitempty"`
	ExpiredAt    *time.Time    `gorm:"index" json:"expired_at,omitempty"`
	SyncedAt     *time.Time    `json:"synced_at,omitempty"`
	Tags         string        `gorm:"size:512" json:"tags"`
	Project      string        `gorm:"size:128;index" json:"project"`
	Remark       string        `gorm:"size:512" json:"remark"`
	RenewStatus  string        `gorm:"size:32;index" json:"renew_status"` // "", renewed, ignored
	Extra        string        `gorm:"type:text" json:"extra,omitempty"`
	ExpireDays   *int          `gorm:"-" json:"expire_days,omitempty"`
	ExpireStatus string        `gorm:"-" json:"expire_status"` // expired, expiring_7, expiring_30, normal, none
}

// CloudInspectionSchedule 云资源每日自动巡检与预警推送配置（单条全局配置）
type CloudInspectionSchedule struct {
	BaseModel
	Enabled          bool       `gorm:"default:true" json:"enabled"`
	DailyTime        string     `gorm:"size:16;default:'09:00'" json:"daily_time"` // HH:MM
	ExpiryWarnDays   int        `gorm:"default:30" json:"expiry_warn_days"`
	RunwayWarnMonths float64    `gorm:"default:2" json:"runway_warn_months"`
	LowBalanceAmount float64    `gorm:"default:5000" json:"low_balance_amount"`
	IncludeBilling   bool       `gorm:"default:true" json:"include_billing"`
	LastRunDate      string     `gorm:"size:16" json:"last_run_date"`
	LastRunAt        *time.Time `json:"last_run_at,omitempty"`
	LastStatus       string     `gorm:"size:32" json:"last_status"` // success, skipped, failed
	LastSummary      string     `gorm:"size:512" json:"last_summary"`
}

// CloudDNSSnapshot 云解析 DNS 变更前快照（支持一键回滚）
type CloudDNSSnapshot struct {
	BaseModel
	AccountID  string `gorm:"size:36;index" json:"account_id"`
	ResourceID string `gorm:"size:36;index" json:"resource_id"`
	DomainName string `gorm:"size:256;index" json:"domain_name"`
	RecordID   string `gorm:"size:128;index" json:"record_id"`
	RR         string `gorm:"size:128" json:"rr"`
	Type       string `gorm:"size:32" json:"type"`
	Value      string `gorm:"size:512" json:"value"`
	TTL        int    `gorm:"default:600" json:"ttl"`
	Action     string `gorm:"size:32" json:"action"` // before_update, before_delete, before_rollback
	Operator   string `gorm:"size:64" json:"operator"`
	RolledBack bool   `gorm:"default:false" json:"rolled_back"`
}

// CloudRenewalRecord 云资源在线续费审计记录
type CloudRenewalRecord struct {
	BaseModel
	AccountID       string     `gorm:"size:36;index" json:"account_id"`
	AccountName     string     `gorm:"size:128" json:"account_name"`
	ResourceID      string     `gorm:"size:36;index" json:"resource_id"`
	CloudInstanceID string     `gorm:"size:128" json:"cloud_instance_id"`
	ResourceName    string     `gorm:"size:256" json:"resource_name"`
	Category        string     `gorm:"size:32" json:"category"`
	Period          int        `json:"period"`
	PeriodUnit      string     `gorm:"size:16" json:"period_unit"` // Month | Year
	QuotedAmount    float64    `json:"quoted_amount"`
	OrderID         string     `gorm:"size:128" json:"order_id"`
	OldExpiredAt    *time.Time `json:"old_expired_at,omitempty"`
	NewExpiredAt    *time.Time `json:"new_expired_at,omitempty"`
	Status          string     `gorm:"size:32" json:"status"` // success | failed
	Message         string     `gorm:"size:512" json:"message"`
	Operator        string     `gorm:"size:64" json:"operator"`
}
