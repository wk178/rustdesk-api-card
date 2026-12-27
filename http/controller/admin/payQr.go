package admin

// 收款码管理（v1.0.8，仅管理员）：图片存数据库，预览图走鉴权接口。

import (
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/lejianwen/rustdesk-api/v2/http/response"
	"github.com/lejianwen/rustdesk-api/v2/model"
	"github.com/lejianwen/rustdesk-api/v2/service"
)

type PayQr struct{}

type payQrForm struct {
	Id        uint   `json:"id"`
	Name      string `json:"name"`
	Channel   string `json:"channel"`
	Enabled   bool   `json:"enabled"`
	Sort      int    `json:"sort"`
	Remark    string `json:"remark"`
	ImageData string `json:"image_data"`
}

func payQrView(q *model.PayQr) gin.H {
	return gin.H{
		"id": q.Id, "name": q.Name, "channel": q.Channel, "enabled": q.Enabled,
		"sort": q.Sort, "remark": q.Remark, "image_type": q.ImageType,
		"image_url":  service.PayQrImageUrl(q, true),
		"created_at": q.CreatedAt, "updated_at": q.UpdatedAt,
	}
}

func (ct *PayQr) List(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "50"))
	res := cardSvc().PayQrList(uint(page), uint(pageSize))
	list := make([]gin.H, 0, len(res.PayQrs))
	for _, q := range res.PayQrs {
		list = append(list, payQrView(q))
	}
	response.Success(c, gin.H{"list": list, "total": res.Total, "page": res.Page, "page_size": res.PageSize})
}

func (ct *PayQr) Create(c *gin.Context) {
	f := &payQrForm{}
	if err := c.ShouldBindJSON(f); err != nil {
		response.Fail(c, 101, "参数错误")
		return
	}
	q := &model.PayQr{Name: f.Name, Channel: f.Channel, Enabled: f.Enabled, Sort: f.Sort, Remark: f.Remark}
	if err := cardSvc().PayQrCreate(q, f.ImageData); err != nil {
		response.Fail(c, 101, err.Error())
		return
	}
	response.Success(c, payQrView(q))
}

func (ct *PayQr) Update(c *gin.Context) {
	f := &payQrForm{}
	if err := c.ShouldBindJSON(f); err != nil || f.Id == 0 {
		response.Fail(c, 101, "参数错误")
		return
	}
	q := &model.PayQr{IdModel: model.IdModel{Id: f.Id}, Name: f.Name, Channel: f.Channel,
		Enabled: f.Enabled, Sort: f.Sort, Remark: f.Remark}
	if err := cardSvc().PayQrUpdate(q, f.ImageData); err != nil {
		response.Fail(c, 101, err.Error())
		return
	}
	response.Success(c, payQrView(cardSvc().PayQrInfo(f.Id)))
}

func (ct *PayQr) Delete(c *gin.Context) {
	f := &payQrForm{}
	if err := c.ShouldBindJSON(f); err != nil || f.Id == 0 {
		response.Fail(c, 101, "参数错误")
		return
	}
	if err := cardSvc().PayQrDelete(f.Id); err != nil {
		response.Fail(c, 101, err.Error())
		return
	}
	response.Success(c, nil)
}

// Image 管理员预览图（鉴权，含停用码）。
func (ct *PayQr) Image(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	q := cardSvc().PayQrInfo(uint(id))
	if q.Id == 0 || len(q.Image) == 0 {
		c.Status(404)
		return
	}
	servePayQrImage(c, q)
}

func servePayQrImage(c *gin.Context, q *model.PayQr) {
	etag := `"` + q.ImageHash + `"`
	c.Header("ETag", etag)
	c.Header("Cache-Control", "public, max-age=86400")
	if c.GetHeader("If-None-Match") == etag {
		c.Status(304)
		return
	}
	ct := q.ImageType
	if ct == "" {
		ct = "image/png"
	}
	c.Data(200, ct, q.Image)
}
