package resources

import _ "embed"

// 收款码种子图（v1.0.8）：原前端硬编码的微信/支付宝二维码，
// 升级迁移时导入数据库，之后在后台「收款码」页维护。

//go:embed payqr/pay-wechat.png
var PayWechatPng []byte

//go:embed payqr/pay-alipay.png
var PayAlipayPng []byte
