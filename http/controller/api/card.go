package api

// 卡密版二开：客户卡密注册/兑换公开接口。
// 统一报错「卡密无效」（过期卡提示已过期作废）；图形验证码；失败限流锁定。

import (
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lejianwen/rustdesk-api/v2/global"
	"github.com/lejianwen/rustdesk-api/v2/http/response"
	"github.com/lejianwen/rustdesk-api/v2/model"
	"github.com/lejianwen/rustdesk-api/v2/service"
)

type Card struct{}

// ---- 失败限流：同 IP 10 分钟内失败 5 次锁定 10 分钟 ----
var (
	cardFailMu    sync.Mutex
	cardFailCount = map[string][]time.Time{}
	cardLockUntil = map[string]time.Time{}
)

func cardLocked(ip string) bool {
	cardFailMu.Lock()
	defer cardFailMu.Unlock()
	return time.Now().Before(cardLockUntil[ip])
}

func cardRecordFail(ip string) {
	cardFailMu.Lock()
	defer cardFailMu.Unlock()
	now := time.Now()
	var recent []time.Time
	for _, t := range cardFailCount[ip] {
		if now.Sub(t) < 10*time.Minute {
			recent = append(recent, t)
		}
	}
	recent = append(recent, now)
	cardFailCount[ip] = recent
	if len(recent) >= 5 {
		cardLockUntil[ip] = now.Add(10 * time.Minute)
		cardFailCount[ip] = nil
	}
}

func cardClearFail(ip string) {
	cardFailMu.Lock()
	defer cardFailMu.Unlock()
	delete(cardFailCount, ip)
}

// Notice 卡密兑换中心标签页文案：名称+内容管理员可改（见 service/card_tabs.go），
// 同时保留 notice/register_notice/announcement 旧字段兼容旧前端。
func (ct *Card) Notice(c *gin.Context) {
	tabs := service.AllService.CardService.CardTabs()
	byKey := map[string]service.CardTab{}
	for _, t := range tabs {
		byKey[t.Key] = t
	}
	response.Success(c, gin.H{
		"tabs":            tabs,
		"notice":          byKey["redeem"].Content,
		"register_notice": byKey["register"].Content,
		"announcement":    byKey["announcement"].Content,
	})
}

// Captcha 图形验证码（复用登录限流器的验证码）。
func (ct *Card) Captcha(c *gin.Context) {
	err, captcha := global.LoginLimiter.RequireCaptcha()
	if err != nil {
		response.Fail(c, 101, "验证码生成失败")
		return
	}
	err, b64 := global.LoginLimiter.DrawCaptcha(captcha.Content)
	if err != nil {
		response.Fail(c, 101, "验证码生成失败")
		return
	}
	response.Success(c, gin.H{"captcha": gin.H{"id": captcha.Id, "b64": b64}})
}

type cardPublicForm struct {
	Code            string `json:"code"`
	Username        string `json:"username"`
	Password        string `json:"password"`
	ConfirmPassword string `json:"confirm_password"`
	CaptchaId       string `json:"captcha_id"`
	Captcha         string `json:"captcha"`
}

func (ct *Card) guard(c *gin.Context, f *cardPublicForm, needCaptcha bool) bool {
	if cardLocked(c.ClientIP()) {
		response.Fail(c, 101, "操作太频繁，请稍后再试")
		return false
	}
	if needCaptcha {
		if f.CaptchaId == "" || f.Captcha == "" ||
			!global.LoginLimiter.VerifyCaptcha(f.CaptchaId, f.Captcha) {
			response.Fail(c, 101, "验证码错误")
			return false
		}
	}
	return true
}

// Check 查卡面（兑换前先显示是什么卡）。
func (ct *Card) Check(c *gin.Context) {
	f := &cardPublicForm{}
	if err := c.ShouldBindJSON(f); err != nil {
		response.Fail(c, 101, "卡密无效")
		return
	}
	if !ct.guard(c, f, false) {
		return
	}
	card, err := service.AllService.CardService.CardFace(f.Code)
	if err != nil {
		cardRecordFail(c.ClientIP())
		response.Fail(c, 101, err.Error())
		return
	}
	label := ""
	if card.Type == model.CardTypeTime {
		label = "时间卡"
	} else if card.Type == model.CardTypePermanent {
		label = "长期卡（不限时间、不限台数）"
	} else {
		label = "扩容卡"
	}
	response.Success(c, gin.H{
		"type": card.Type, "label": label, "days": card.Days,
		"device_delta": card.DeviceDelta, "expires_at": card.ExpiresAt,
	})
}

// UsernameCheck 用户名查重。
func (ct *Card) UsernameCheck(c *gin.Context) {
	name := strings.ToLower(strings.TrimSpace(c.Query("username")))
	exists := service.AllService.UserService.IsUsernameExistsLocal(name)
	response.Success(c, gin.H{"username": name, "exists": exists})
}

// Register 卡密注册。
func (ct *Card) Register(c *gin.Context) {
	f := &cardPublicForm{}
	if err := c.ShouldBindJSON(f); err != nil {
		response.Fail(c, 101, "参数错误")
		return
	}
	if !ct.guard(c, f, true) {
		return
	}
	if f.Password != f.ConfirmPassword {
		response.Fail(c, 101, "两次密码不一致")
		return
	}
	receipt, err := service.AllService.CardService.RegisterByCard(f.Code, f.Username, f.Password)
	if err != nil {
		cardRecordFail(c.ClientIP())
		response.Fail(c, 101, err.Error())
		return
	}
	cardClearFail(c.ClientIP())
	response.Success(c, receipt)
}

// Redeem 卡密兑换（校验账号密码后核销）。
func (ct *Card) Redeem(c *gin.Context) {
	f := &cardPublicForm{}
	if err := c.ShouldBindJSON(f); err != nil {
		response.Fail(c, 101, "参数错误")
		return
	}
	if !ct.guard(c, f, true) {
		return
	}
	u := service.AllService.UserService.InfoByUsernamePassword(
		strings.ToLower(strings.TrimSpace(f.Username)), f.Password)
	if u.Id == 0 {
		cardRecordFail(c.ClientIP())
		response.Fail(c, 101, "用户名或密码错误")
		return
	}
	receipt, err := service.AllService.CardService.RedeemByCard(f.Code, u)
	if err != nil {
		cardRecordFail(c.ClientIP())
		response.Fail(c, 101, err.Error())
		return
	}
	cardClearFail(c.ClientIP())
	response.Success(c, receipt)
}

// QueryResult 查询注册结果。
func (ct *Card) QueryResult(c *gin.Context) {
	f := &cardPublicForm{}
	if err := c.ShouldBindJSON(f); err != nil {
		response.Fail(c, 101, "卡密无效")
		return
	}
	if !ct.guard(c, f, true) {
		return
	}
	receipt, err := service.AllService.CardService.QueryRegisterResult(f.Code, f.Username, f.Password)
	if err != nil {
		cardRecordFail(c.ClientIP())
		response.Fail(c, 101, err.Error())
		return
	}
	response.Success(c, receipt)
}

// PayQrs 公开收款码列表（v1.0.8）：只暴露启用码，同渠道全部按排序展示。
func (ct *Card) PayQrs(c *gin.Context) {
	qs := service.AllService.CardService.PayQrPublicList()
	list := make([]gin.H, 0, len(qs))
	for _, q := range qs {
		list = append(list, gin.H{
			"id": q.Id, "name": q.Name, "channel": q.Channel, "sort": q.Sort,
			"image_url": service.PayQrImageUrl(q, false),
		})
	}
	response.Success(c, gin.H{"list": list})
}

// PayQrImage 公开收款码图片：只给启用码，ETag 缓存。
func (ct *Card) PayQrImage(c *gin.Context) {
	id := 0
	for _, ch := range c.Param("id") {
		if ch < '0' || ch > '9' {
			break
		}
		id = id*10 + int(ch-'0')
	}
	q := service.AllService.CardService.PayQrInfo(uint(id))
	if q.Id == 0 || !q.Enabled || len(q.Image) == 0 {
		c.Status(404)
		return
	}
	etag := `"` + q.ImageHash + `"`
	c.Header("ETag", etag)
	c.Header("Cache-Control", "public, max-age=86400")
	if c.GetHeader("If-None-Match") == etag {
		c.Status(304)
		return
	}
	ct2 := q.ImageType
	if ct2 == "" {
		ct2 = "image/png"
	}
	c.Data(200, ct2, q.Image)
}
