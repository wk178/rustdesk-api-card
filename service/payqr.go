package service

// 收款码（v1.0.8）：管理员在后台维护，图片存数据库；
// 前台卡密购买页取启用码同渠道全部按排序展示，不轮换。

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/lejianwen/rustdesk-api/v2/model"
	"github.com/lejianwen/rustdesk-api/v2/resources"
)

const PayQrImageMaxBytes = 2 << 20 // 2MB

var payQrAllowedTypes = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/webp": true,
}

// DecodePayQrImage 解析 data URL 并校验类型/大小（拒 SVG 防脚本注入）。
// 以文件头嗅探为准，不信任声明的 MIME。
func DecodePayQrImage(dataUrl string) ([]byte, string, error) {
	dataUrl = strings.TrimSpace(dataUrl)
	if dataUrl == "" {
		return nil, "", errors.New("请选择收款码图片")
	}
	b64 := dataUrl
	if strings.HasPrefix(dataUrl, "data:") {
		i := strings.Index(dataUrl, ",")
		if i < 0 {
			return nil, "", errors.New("图片格式不正确")
		}
		b64 = dataUrl[i+1:]
	}
	img, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil {
		return nil, "", errors.New("图片格式不正确")
	}
	if len(img) == 0 {
		return nil, "", errors.New("请选择收款码图片")
	}
	if len(img) > PayQrImageMaxBytes {
		return nil, "", errors.New("图片不能超过 2MB")
	}
	ct := http.DetectContentType(img)
	if i := strings.Index(ct, ";"); i >= 0 {
		ct = ct[:i]
	}
	if !payQrAllowedTypes[ct] {
		return nil, "", errors.New("只支持 PNG/JPG/WebP 图片")
	}
	return img, ct, nil
}

func payQrHash(img []byte) string {
	h := sha256.Sum256(img)
	return hex.EncodeToString(h[:])
}

func validatePayQr(q *model.PayQr) error {
	q.Name = strings.TrimSpace(q.Name)
	if q.Name == "" {
		return errors.New("名称不能为空")
	}
	switch q.Channel {
	case model.PayQrChannelWechat, model.PayQrChannelAlipay, model.PayQrChannelOther:
	default:
		return errors.New("渠道不正确")
	}
	return nil
}

// PayQrList 管理员列表，按排序、ID 升序。
func (s *CardService) PayQrList(page, pageSize uint) *model.PayQrList {
	if page == 0 {
		page = 1
	}
	if pageSize == 0 {
		pageSize = 50
	}
	res := &model.PayQrList{}
	res.Page = int64(page)
	res.PageSize = int64(pageSize)
	tx := DB.Model(&model.PayQr{})
	tx.Count(&res.Total)
	tx.Order("sort asc, id asc").Scopes(Paginate(page, pageSize)).Find(&res.PayQrs)
	return res
}

// PayQrPublicList 前台只见启用码，同渠道全部按排序展示。
func (s *CardService) PayQrPublicList() []*model.PayQr {
	var res []*model.PayQr
	DB.Where("enabled = ?", true).Order("sort asc, id asc").Find(&res)
	return res
}

func (s *CardService) PayQrInfo(id uint) *model.PayQr {
	q := &model.PayQr{}
	DB.Where("id = ?", id).First(q)
	return q
}

// PayQrCreate 新增，图片必填。
func (s *CardService) PayQrCreate(q *model.PayQr, imageData string) error {
	if err := validatePayQr(q); err != nil {
		return err
	}
	img, ct, err := DecodePayQrImage(imageData)
	if err != nil {
		return err
	}
	q.Image, q.ImageType, q.ImageHash = img, ct, payQrHash(img)
	return DB.Create(q).Error
}

// PayQrUpdate 编辑，imageData 为空不换图。
func (s *CardService) PayQrUpdate(q *model.PayQr, imageData string) error {
	if err := validatePayQr(q); err != nil {
		return err
	}
	cur := s.PayQrInfo(q.Id)
	if cur.Id == 0 {
		return errors.New("ItemNotFound")
	}
	updates := map[string]interface{}{
		"name": q.Name, "channel": q.Channel, "enabled": q.Enabled,
		"sort": q.Sort, "remark": q.Remark,
	}
	if strings.TrimSpace(imageData) != "" {
		img, ct, err := DecodePayQrImage(imageData)
		if err != nil {
			return err
		}
		updates["image"] = img
		updates["image_type"] = ct
		updates["image_hash"] = payQrHash(img)
	}
	return DB.Model(&model.PayQr{}).Where("id = ?", q.Id).Updates(updates).Error
}

func (s *CardService) PayQrDelete(id uint) error {
	return DB.Delete(&model.PayQr{}, id).Error
}

// PayQrImageUrl 图片接口相对路径，带内容哈希作缓存版本。
func PayQrImageUrl(q *model.PayQr, admin bool) string {
	prefix := "/api/card/pay-qr/image/"
	if admin {
		prefix = "/api/admin/pay_qr/image/"
	}
	v := q.ImageHash
	if len(v) > 12 {
		v = v[:12]
	}
	return fmt.Sprintf("%s%d?v=%s", prefix, q.Id, v)
}

// SeedPayQrs 升级迁移：表为空时导入原硬编码微信/支付宝码（启用），购买页不空白。
// 只在版本迁移时调用，管理员删光后重启不会重新导入。
func (s *CardService) SeedPayQrs() error {
	var n int64
	if err := DB.Model(&model.PayQr{}).Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	seeds := []*model.PayQr{
		{Name: "微信", Channel: model.PayQrChannelWechat, Enabled: true, Sort: 1,
			Image: resources.PayWechatPng, ImageType: "image/png", ImageHash: payQrHash(resources.PayWechatPng)},
		{Name: "支付宝", Channel: model.PayQrChannelAlipay, Enabled: true, Sort: 2,
			Image: resources.PayAlipayPng, ImageType: "image/png", ImageHash: payQrHash(resources.PayAlipayPng)},
	}
	for _, q := range seeds {
		if err := DB.Create(q).Error; err != nil {
			return err
		}
	}
	return nil
}
