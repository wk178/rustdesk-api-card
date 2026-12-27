package model

// 卡密（卡密版二开新增）
// 明文只在生成时返回一次，库里只存 SHA-256 哈希。
const (
	CardTypeTime      = "time"      // 时间卡：注册/续费天数
	CardTypeDevice    = "device"    // 扩容卡：只加设备台数
	CardTypePermanent = "permanent" // 长期卡：不限时间 + 不限台数

	CardStatusUnused = "unused"
	CardStatusUsed   = "used"
	CardStatusVoid   = "void"
)

type Card struct {
	IdModel
	CodeHash     string `json:"-" gorm:"default:'';not null;uniqueIndex"`
	CodeMasked   string `json:"code_masked" gorm:"default:'';not null;"` // RD-XXXX-****-****-XXXX 仅供列表识别
	Type         string `json:"type" gorm:"default:'time';not null;index"`
	Days         int    `json:"days" gorm:"default:0;not null;"`
	DeviceDelta  int    `json:"device_delta" gorm:"default:0;not null;"`
	Status       string `json:"status" gorm:"default:'unused';not null;index"`
	Batch        string `json:"batch" gorm:"default:'';not null;index"`
	UserId       uint   `json:"user_id" gorm:"default:0;not null;index"`    // 兑换绑定账号
	Username     string `json:"username,omitempty" gorm:"-"`                // 列表填充，不入库
	UsedUsername string `json:"used_username" gorm:"default:'';not null;"`  // 兑换用户名快照：删用户后保留查账
	ExpiresAt    int64  `json:"expires_at" gorm:"default:0;not null;index"` // 兑换截止=生成+180天
	UsedAt       int64  `json:"used_at" gorm:"default:0;not null;"`
	Note         string `json:"note" gorm:"default:'';not null;"`
	TimeModel
}

type CardList struct {
	Cards []*Card `json:"list,omitempty"`
	Pagination
}

// 设备绑定：按账号计台数，超限拒绝新设备，不踢已绑定。
const (
	BindingStatusActive  = "active"
	BindingStatusBlocked = "blocked" // 清零后超限被限制，重新扩容恢复
	BindingStatusUnbound = "unbound" // 管理员解绑
)

type DeviceBinding struct {
	IdModel
	UserId     uint   `json:"user_id" gorm:"default:0;not null;index"`
	DeviceUuid string `json:"device_uuid" gorm:"default:'';not null;index"`
	DeviceId   string `json:"device_id" gorm:"default:'';not null;"`
	Status     string `json:"status" gorm:"default:'active';not null;index"`
	FirstSeen  int64  `json:"first_seen" gorm:"default:0;not null;"`
	LastSeen   int64  `json:"last_seen" gorm:"default:0;not null;"`
	TimeModel
}

// 卡密/授权审计日志
type CardLog struct {
	IdModel
	Action string `json:"action" gorm:"default:'';not null;index"` // generate/redeem/register/void/expire_disable/clear_limit/unbind/batch_*
	UserId uint   `json:"user_id" gorm:"default:0;not null;index"`
	CardId uint   `json:"card_id" gorm:"default:0;not null;index"`
	Detail string `json:"detail" gorm:"default:'';not null;"`
	TimeModel
}

// 系统设置键值表（卡密版二开：最新公告等）
type Setting struct {
	IdModel
	Key   string `json:"key" gorm:"default:'';not null;uniqueIndex"`
	Value string `json:"value" gorm:"type:text;default:'';not null;"`
	TimeModel
}
