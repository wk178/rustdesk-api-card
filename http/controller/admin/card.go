package admin

// 卡密版二开：后台卡密管理 / 仪表盘 / 到期预警 / 批量操作 / 设备解绑接口。

import (
	"encoding/csv"
	"fmt"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lejianwen/rustdesk-api/v2/http/response"
	"github.com/lejianwen/rustdesk-api/v2/model"
	"github.com/lejianwen/rustdesk-api/v2/service"
)

type Card struct{}

func cardSvc() *service.CardService { return service.AllService.CardService }

type cardGenerateForm struct {
	Type        string `json:"type"`
	Days        int    `json:"days"`
	DeviceDelta int    `json:"device_delta"`
	Count       int    `json:"count"`
	Batch       string `json:"batch"`
	Note        string `json:"note"`
}

// Generate 生成卡密，明文只返回一次。
func (ct *Card) Generate(c *gin.Context) {
	f := &cardGenerateForm{}
	if err := c.ShouldBindJSON(f); err != nil {
		response.Fail(c, 101, "参数错误")
		return
	}
	res, err := cardSvc().Generate(f.Type, f.Days, f.DeviceDelta, f.Count, f.Batch, f.Note)
	if err != nil {
		response.Fail(c, 101, err.Error())
		return
	}
	response.Success(c, res)
}

func (ct *Card) List(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	res := cardSvc().List(uint(page), uint(pageSize), service.CardQuery{
		Batch: c.Query("batch"), Type: c.Query("type"),
		Status: c.Query("status"), Code: c.Query("code"),
	})
	response.Success(c, res)
}

func (ct *Card) Stats(c *gin.Context) {
	response.Success(c, cardSvc().Stats())
}

// ExportUnused 导出未使用卡对账清单 CSV（含兑换截止日）。
func (ct *Card) ExportUnused(c *gin.Context) {
	cards := cardSvc().ExportUnused(c.Query("batch"))
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", "attachment; filename=cards-unused.csv")
	w := csv.NewWriter(c.Writer)
	w.Write([]string{"card_masked", "batch", "type", "days", "device_delta", "redeem_deadline", "note"})
	for _, card := range cards {
		w.Write([]string{card.CodeMasked, card.Batch, card.Type,
			strconv.Itoa(card.Days), strconv.Itoa(card.DeviceDelta),
			time.Unix(card.ExpiresAt, 0).Format("2006-01-02 15:04:05"), card.Note})
	}
	w.Flush()
}

type idsForm struct {
	Ids []uint `json:"ids"`
}

func (ct *Card) VoidBatch(c *gin.Context) {
	f := &idsForm{}
	if err := c.ShouldBindJSON(f); err != nil || len(f.Ids) == 0 {
		response.Fail(c, 101, "参数错误")
		return
	}
	n, err := cardSvc().VoidBatch(f.Ids)
	if err != nil {
		response.Fail(c, 101, err.Error())
		return
	}
	response.Success(c, gin.H{"affected": n})
}

func (ct *Card) DeleteVoid(c *gin.Context) {
	f := &idsForm{}
	if err := c.ShouldBindJSON(f); err != nil || len(f.Ids) == 0 {
		response.Fail(c, 101, "参数错误")
		return
	}
	n, err := cardSvc().DeleteVoid(f.Ids)
	if err != nil {
		response.Fail(c, 101, err.Error())
		return
	}
	response.Success(c, gin.H{"affected": n})
}

// Dashboard 仪表盘统计。
func (ct *Card) Dashboard(c *gin.Context) {
	response.Success(c, cardSvc().Dashboard())
}

// ExpiryWarnings 到期预警 bucket=expired|7d|30d
func (ct *Card) ExpiryWarnings(c *gin.Context) {
	users := cardSvc().ExpiryWarnings(c.DefaultQuery("bucket", "7d"))
	response.Success(c, gin.H{"list": users, "total": len(users)})
}

type batchRenewForm struct {
	Ids  []uint `json:"ids"`
	Days int    `json:"days"`
}

func (ct *Card) BatchRenew(c *gin.Context) {
	f := &batchRenewForm{}
	if err := c.ShouldBindJSON(f); err != nil || len(f.Ids) == 0 {
		response.Fail(c, 101, "参数错误")
		return
	}
	n, err := cardSvc().BatchRenew(f.Ids, f.Days)
	if err != nil {
		response.Fail(c, 101, err.Error())
		return
	}
	response.Success(c, gin.H{"affected": n})
}

func (ct *Card) BatchEnable(c *gin.Context)  { ct.batchStatus(c, model.COMMON_STATUS_ENABLE) }
func (ct *Card) BatchDisable(c *gin.Context) { ct.batchStatus(c, model.COMMON_STATUS_DISABLED) }
func (ct *Card) batchStatus(c *gin.Context, status model.StatusCode) {
	f := &idsForm{}
	if err := c.ShouldBindJSON(f); err != nil || len(f.Ids) == 0 {
		response.Fail(c, 101, "参数错误")
		return
	}
	response.Success(c, gin.H{"affected": cardSvc().BatchSetStatus(f.Ids, status)})
}

type batchQuotaForm struct {
	Ids   []uint `json:"ids"`
	Limit int    `json:"limit"`
}

func (ct *Card) BatchQuota(c *gin.Context) {
	f := &batchQuotaForm{}
	if err := c.ShouldBindJSON(f); err != nil || len(f.Ids) == 0 || f.Limit < 0 {
		response.Fail(c, 101, "参数错误")
		return
	}
	response.Success(c, gin.H{"affected": cardSvc().BatchSetQuota(f.Ids, f.Limit)})
}

// ExportUsers 导出用户 CSV（含到期与设备上限）。
func (ct *Card) ExportUsers(c *gin.Context) {
	res := service.AllService.UserService.List(1, 100000, nil)
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", "attachment; filename=users.csv")
	w := csv.NewWriter(c.Writer)
	w.Write([]string{"id", "username", "group_id", "status", "expire_at", "device_limit", "bound", "remark", "created_at"})
	for _, u := range res.Users {
		expire := "永久有效"
		if u.ExpireAt > 0 {
			expire = time.Unix(u.ExpireAt, 0).Format("2006-01-02 15:04:05")
		}
		limit := "不限"
		if u.DeviceLimit > 0 {
			limit = strconv.Itoa(u.DeviceLimit)
		}
		w.Write([]string{fmt.Sprint(u.Id), u.Username, fmt.Sprint(u.GroupId), fmt.Sprint(u.Status),
			expire, limit, fmt.Sprint(cardSvc().BoundCount(u.Id)), u.Remark,
			time.Time(u.CreatedAt).Format("2006-01-02 15:04:05")})
	}
	w.Flush()
}

// Bindings 设备绑定列表 ?user_id=
func (ct *Card) Bindings(c *gin.Context) {
	uid, _ := strconv.Atoi(c.DefaultQuery("user_id", "0"))
	response.Success(c, gin.H{"list": cardSvc().Bindings(uint(uid))})
}

type unbindForm struct {
	Id uint `json:"id"`
}

func (ct *Card) Unbind(c *gin.Context) {
	f := &unbindForm{}
	if err := c.ShouldBindJSON(f); err != nil || f.Id == 0 {
		response.Fail(c, 101, "参数错误")
		return
	}
	if err := cardSvc().Unbind(f.Id); err != nil {
		response.Fail(c, 101, err.Error())
		return
	}
	response.Success(c, nil)
}

// BoundCounts 各用户已绑台数 map[user_id]count，供用户列表显示。
func (ct *Card) BoundCounts(c *gin.Context) {
	res := map[string]int64{}
	for _, b := range cardSvc().Bindings(0) {
		if b.Status == model.BindingStatusActive || b.Status == model.BindingStatusBlocked {
			res[strconv.Itoa(int(b.UserId))]++
		}
	}
	response.Success(c, res)
}

// Announcement 读取最新公告（管理员）。
func (ct *Card) Announcement(c *gin.Context) {
	response.Success(c, gin.H{"announcement": cardSvc().Announcement()})
}

// SaveAnnouncement 保存最新公告（管理员，兼容旧接口；新后台走标签页文案接口）。
func (ct *Card) SaveAnnouncement(c *gin.Context) {
	var f struct {
		Announcement string `json:"announcement"`
	}
	if err := c.ShouldBindJSON(&f); err != nil {
		response.Fail(c, 101, "参数错误")
		return
	}
	if err := cardSvc().SaveAnnouncement(f.Announcement); err != nil {
		response.Fail(c, 101, "保存失败")
		return
	}
	response.Success(c, gin.H{"announcement": f.Announcement})
}

// Tabs 读取卡密兑换中心标签页文案（管理员，含默认值供恢复默认）。
func (ct *Card) Tabs(c *gin.Context) {
	response.Success(c, gin.H{"tabs": cardSvc().CardTabs(), "download_url": cardSvc().DownloadUrl()})
}

// SaveTabs 保存标签页文案（管理员）：名称/内容留空回落默认，公告内容留空保持空。
func (ct *Card) SaveTabs(c *gin.Context) {
	var f struct {
		Tabs        []service.CardTab `json:"tabs"`
		DownloadUrl *string           `json:"download_url"`
	}
	if err := c.ShouldBindJSON(&f); err != nil {
		response.Fail(c, 101, "参数错误")
		return
	}
	if f.DownloadUrl != nil {
		if err := cardSvc().SaveDownloadUrl(*f.DownloadUrl); err != nil {
			response.Fail(c, 101, err.Error())
			return
		}
	}
	if len(f.Tabs) > 0 {
		if err := cardSvc().SaveCardTabs(f.Tabs); err != nil {
			response.Fail(c, 101, err.Error())
			return
		}
	}
	response.Success(c, gin.H{"tabs": cardSvc().CardTabs(), "download_url": cardSvc().DownloadUrl()})
}
