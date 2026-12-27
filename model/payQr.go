package model

// 收款码（v1.0.8 新增）：图片存数据库，备份一并包含。
const (
	PayQrChannelWechat = "wechat"
	PayQrChannelAlipay = "alipay"
	PayQrChannelOther  = "other"
)

type PayQr struct {
	IdModel
	Name      string `json:"name" gorm:"default:'';not null;"`
	Channel   string `json:"channel" gorm:"default:'other';not null;index"` // wechat/alipay/other
	Enabled   bool   `json:"enabled" gorm:"default:1;not null;index"`
	Sort      int    `json:"sort" gorm:"default:0;not null;index"`
	Remark    string `json:"remark" gorm:"default:'';not null;"`
	Image     []byte `json:"-" gorm:"type:blob"`
	ImageType string `json:"image_type" gorm:"default:'';not null;"` // image/png, image/jpeg, image/webp
	ImageHash string `json:"-" gorm:"default:'';not null;"`          // sha256 hex，作 ETag/缓存版本
	TimeModel
}

type PayQrList struct {
	PayQrs []*PayQr `json:"list"`
	Pagination
}
