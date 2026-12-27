package model

type UserToken struct {
	IdModel
	UserId     uint   `json:"user_id" gorm:"default:0;not null;index"`
	Source     string `json:"source" gorm:"default:'';not null;index"` // webadmin, app, webclient
	DeviceUuid string `json:"device_uuid" gorm:"default:'';not null;index"`
	DeviceId   string `json:"device_id" gorm:"default:'';not null;index"`
	Hostname   string `json:"hostname" gorm:"default:'';not null;"`
	Ip         string `json:"ip" gorm:"default:'';not null;"`
	Platform   string `json:"platform" gorm:"default:'';not null;"`
	Token      string `json:"token" gorm:"default:'';not null;index"`
	ExpiredAt  int64  `json:"expired_at" gorm:"default:0;not null;"`
	LastUsedAt int64  `json:"last_used_at" gorm:"default:0;not null;"`
	TimeModel
}

type UserTokenList struct {
	UserTokens []UserToken `json:"list"`
	Pagination
}
