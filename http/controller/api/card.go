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

// Notice 兑换页提醒文案（定版）。
const CardNotice = "购买前请看清：\n" +
	"1. 时间卡管使用天数，新开账号默认可绑 5 台设备；扩容卡只增加设备台数，不增加天数，不能单独注册账号。\n" +
	"2. 时间卡到期后账号停用，设备上限再高也不能登录连接；扩容卡不能代替续费。\n" +
	"3. 扩容台数随时间卡有效：未到期续费，扩容台数保留；账号已过期超过 7 天再续费，设备上限清零回默认 5 台，需重新购买扩容卡。过期 7 天内续费，扩容台数保留。\n" +
	"4. 清零后原来绑定的设备记录保留，但超过 5 台的设备将被限制登录，重新扩容后可恢复使用。\n" +
	"5. 换电脑、重装系统可能被识别为新设备，占用设备名额；名额不够时可购买扩容卡，不提供解绑服务。\n" +
	"6. 卡密有效兑换期为生成后 180 天，过期作废，请收到后尽快兑换；已兑换账号的使用天数从兑换日起算，不受此限。\n" +
	"7. 卡密一经兑换不可退换，请确认账号无误后再兑换；兑换到他人账号无法找回。"

const CardRegisterNotice = "新客户注册须知：\n" +
	"1. 本页用时间卡注册新账号，扩容卡不能注册。注册成功即开始计算天数，请确认现在就要使用再注册。\n" +
	"2. 用户名只能用小写字母和数字，注册后不能修改，请想好再填；密码请牢记，忘记需联系卖家重置。\n" +
	"3. 新账号默认可绑 5 台设备，超过 5 台的设备将被限制登录，台数不够可另购扩容卡。\n" +
	"4. 注册成功后请联系卖家索取客户端软件：主动连接别人的电脑装标准版，只被连接的电脑装 SOS 版。每台设备都得用刚注册的用户名和密码登录才能连接。\n" +
	"5. 账号到期后将停用，被控端将退回未登录状态，续费后也要重新登录才能恢复，请及时续费免去麻烦。续费请用时间卡在本页「老用户续期」里兑换，卡密注册成功即刻失效，不要重复注册新账号。"

func (ct *Card) Notice(c *gin.Context) {
	response.Success(c, gin.H{"notice": CardNotice, "register_notice": CardRegisterNotice, "announcement": service.AllService.CardService.Announcement()})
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
