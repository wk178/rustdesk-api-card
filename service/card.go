package service

// 卡密版二开核心服务：卡密生成/核销、到期与设备上限、定时任务。
// 规则定版（2026-12-20）：
// - 时间卡注册/续费天数，新开默认 5 台；扩容卡只加台数、累加、不能单独注册。
// - 卡密生成后 180 天内必须兑换，过期自动作废；账号天数从兑换时刻起算。
// - 一卡一用：事务条件更新 unused->used 防并发。
// - 断档清零：过期超 7 天再兑时间卡，先清零设备上限回 5 再加天数。
// - 豁免：admin 账号、VIP用户组、wecker、长期用户组不禁用/不清零/设备不限。

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lejianwen/rustdesk-api/v2/model"
	"github.com/lejianwen/rustdesk-api/v2/utils"
	"gorm.io/gorm"
)

type CardService struct{}

const (
	DefaultDeviceLimit = 5
	CardRedeemWindow   = 180 * 24 * time.Hour // 卡密有效兑换期
	ClearGrace         = 7 * 24 * time.Hour   // 断档清零宽限
)

var (
	ErrCardInvalid   = errors.New("卡密无效")
	ErrCardExpired   = errors.New("卡密已过期作废")
	ErrCardDeviceReg = errors.New("扩容卡不能注册，请先用时间卡开户")
	ErrUserExpired   = errors.New("账号已到期，请续费后使用")
	ErrDeviceLimit   = errors.New("设备数量已达上限，请购买扩容卡或联系客服解绑旧设备")
	ErrUsernameTaken = errors.New("用户名已被占用")
	ErrUsernameRule  = errors.New("用户名只能用小写字母和数字，长度 2-32")
)

// ---------- 豁免与到期判断 ----------

// IsExempt 豁免账号：admin、wecker、VIP用户组、长期用户组。
func (s *CardService) IsExempt(u *model.User) bool {
	if u == nil || u.Id == 0 {
		return false
	}
	if u.Username == "admin" || u.Username == "wecker" {
		return true
	}
	if u.IsAdmin != nil && *u.IsAdmin {
		return true
	}
	if u.GroupId > 0 {
		g := &model.Group{}
		DB.Where("id = ?", u.GroupId).First(g)
		if g.Name == "VIP用户" || g.Name == "长期用户" {
			return true
		}
	}
	return false
}

// IsExpired 是否已到期（豁免与永久账号永不到期）。
func (s *CardService) IsExpired(u *model.User, now time.Time) bool {
	if u == nil || u.ExpireAt == 0 || s.IsExempt(u) {
		return false
	}
	return u.ExpireAt < now.Unix()
}

// EffectiveLimit 实际设备上限，0=不限。豁免账号不限。
func (s *CardService) EffectiveLimit(u *model.User) int {
	if s.IsExempt(u) {
		return 0
	}
	return u.DeviceLimit
}

func (s *CardService) log(action string, userId, cardId uint, detail string) {
	DB.Create(&model.CardLog{Action: action, UserId: userId, CardId: cardId, Detail: detail})
}

// ---------- 设备绑定 ----------

func (s *CardService) BoundCount(userId uint) int64 {
	var n int64
	DB.Model(&model.DeviceBinding{}).
		Where("user_id = ? and status in ?", userId, []string{model.BindingStatusActive, model.BindingStatusBlocked}).
		Count(&n)
	return n
}

// CheckAndBindDevice 登录时校验设备上限并绑定。uuid 为空（后台网页登录）不计台数。
func (s *CardService) CheckAndBindDevice(u *model.User, uuid, deviceId string) error {
	if uuid == "" {
		return nil
	}
	now := time.Now().Unix()
	b := &model.DeviceBinding{}
	DB.Where("user_id = ? and device_uuid = ?", u.Id, uuid).First(b)
	if b.Id > 0 {
		if b.Status == model.BindingStatusBlocked {
			return ErrDeviceLimit
		}
		if b.Status == model.BindingStatusUnbound {
			// 解绑过的设备重新登录按新设备处理
			if err := s.checkCapacity(u); err != nil {
				return err
			}
			DB.Model(b).Updates(map[string]interface{}{"status": model.BindingStatusActive, "device_id": deviceId, "last_seen": now})
			return nil
		}
		DB.Model(b).Updates(map[string]interface{}{"device_id": deviceId, "last_seen": now})
		return nil
	}
	if err := s.checkCapacity(u); err != nil {
		return err
	}
	return DB.Create(&model.DeviceBinding{
		UserId: u.Id, DeviceUuid: uuid, DeviceId: deviceId,
		Status: model.BindingStatusActive, FirstSeen: now, LastSeen: now,
	}).Error
}

func (s *CardService) checkCapacity(u *model.User) error {
	limit := s.EffectiveLimit(u)
	if limit == 0 {
		return nil
	}
	if s.BoundCount(u.Id) >= int64(limit) {
		return ErrDeviceLimit
	}
	return nil
}

// Unbind 管理员解绑设备。
func (s *CardService) Unbind(bindingId uint) error {
	b := &model.DeviceBinding{}
	DB.Where("id = ?", bindingId).First(b)
	if b.Id == 0 {
		return errors.New("绑定记录不存在")
	}
	err := DB.Model(b).Update("status", model.BindingStatusUnbound).Error
	if err == nil {
		s.log("unbind", b.UserId, 0, fmt.Sprintf("binding=%d device=%s", b.Id, b.DeviceId))
	}
	return err
}

func (s *CardService) Bindings(userId uint) []*model.DeviceBinding {
	var res []*model.DeviceBinding
	q := DB.Order("id desc")
	if userId > 0 {
		q = q.Where("user_id = ?", userId)
	}
	q.Find(&res)
	return res
}

// restoreBlocked 扩容后把 blocked 绑定按先后顺序恢复到上限内。
func (s *CardService) restoreBlocked(tx *gorm.DB, u *model.User) {
	limit := u.DeviceLimit
	if limit == 0 {
		tx.Model(&model.DeviceBinding{}).
			Where("user_id = ? and status = ?", u.Id, model.BindingStatusBlocked).
			Update("status", model.BindingStatusActive)
		return
	}
	var active int64
	tx.Model(&model.DeviceBinding{}).
		Where("user_id = ? and status = ?", u.Id, model.BindingStatusActive).Count(&active)
	room := int64(limit) - active
	if room <= 0 {
		return
	}
	var blocked []*model.DeviceBinding
	tx.Where("user_id = ? and status = ?", u.Id, model.BindingStatusBlocked).
		Order("first_seen asc, id asc").Limit(int(room)).Find(&blocked)
	for _, b := range blocked {
		tx.Model(b).Update("status", model.BindingStatusActive)
	}
}

// blockOverLimit 清零后把超出上限的绑定置 blocked（保留最早绑定的）。
func (s *CardService) blockOverLimit(tx *gorm.DB, u *model.User) {
	if u.DeviceLimit == 0 {
		return
	}
	var actives []*model.DeviceBinding
	tx.Where("user_id = ? and status = ?", u.Id, model.BindingStatusActive).
		Order("first_seen asc, id asc").Find(&actives)
	for i, b := range actives {
		if i >= u.DeviceLimit {
			tx.Model(b).Update("status", model.BindingStatusBlocked)
		}
	}
}

// ---------- 卡号 ----------

// 避开易看错的 0/O/1/l/I
const cardAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

func genCardCode() (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	chars := make([]byte, 16)
	for i, b := range raw {
		chars[i] = cardAlphabet[int(b)%len(cardAlphabet)]
	}
	return fmt.Sprintf("RD-%s-%s-%s-%s", chars[0:4], chars[4:8], chars[8:12], chars[12:16]), nil
}

func HashCardCode(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	h := sha256.Sum256([]byte(code))
	return hex.EncodeToString(h[:])
}

func maskCardCode(code string) string {
	parts := strings.Split(code, "-")
	if len(parts) != 5 {
		return "RD-****"
	}
	return fmt.Sprintf("RD-%s-****-****-%s", parts[1], parts[4])
}

// ---------- 生成 ----------

type GenerateResult struct {
	Batch     string   `json:"batch"`
	Codes     []string `json:"codes"` // 明文仅此一次
	ExpiresAt int64    `json:"expires_at"`
}

// Generate 批量生成卡密。count 上限 1000。
func (s *CardService) Generate(cardType string, days, deviceDelta, count int, batch, note string) (*GenerateResult, error) {
	if cardType != model.CardTypeTime && cardType != model.CardTypeDevice && cardType != model.CardTypePermanent {
		return nil, errors.New("卡类型不正确")
	}
	if cardType == model.CardTypeTime && days <= 0 {
		return nil, errors.New("时间卡天数必须大于 0")
	}
	if cardType == model.CardTypeDevice && deviceDelta <= 0 {
		return nil, errors.New("扩容卡台数必须大于 0")
	}
	if cardType == model.CardTypePermanent {
		days, deviceDelta = 0, 0 // 长期卡无面额：兑换后 expire_at=0、device_limit=0
	}
	if count <= 0 || count > 1000 {
		return nil, errors.New("生成数量须在 1-1000 之间")
	}
	now := time.Now()
	if strings.TrimSpace(batch) == "" {
		label := "时间卡"
		if cardType == model.CardTypeDevice {
			label = "扩容卡"
		} else if cardType == model.CardTypePermanent {
			label = "长期卡"
		}
		batch = now.Format("20060102") + "-" + label
	}
	expiresAt := now.Add(CardRedeemWindow).Unix()
	res := &GenerateResult{Batch: batch, ExpiresAt: expiresAt}
	err := DB.Transaction(func(tx *gorm.DB) error {
		for i := 0; i < count; i++ {
			for attempt := 0; attempt < 10; attempt++ {
				code, err := genCardCode()
				if err != nil {
					return err
				}
				card := &model.Card{
					CodeHash: HashCardCode(code), CodeMasked: maskCardCode(code),
					Type: cardType, Days: days, DeviceDelta: deviceDelta,
					Status: model.CardStatusUnused, Batch: batch,
					ExpiresAt: expiresAt, Note: note,
				}
				if err := tx.Create(card).Error; err != nil {
					if strings.Contains(err.Error(), "UNIQUE") || strings.Contains(err.Error(), "duplicate") {
						continue // 撞号重试
					}
					return err
				}
				res.Codes = append(res.Codes, code)
				break
			}
		}
		if len(res.Codes) != count {
			return errors.New("生成失败，请重试")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.log("generate", 0, 0, fmt.Sprintf("batch=%s type=%s days=%d delta=%d count=%d", batch, cardType, days, deviceDelta, count))
	return res, nil
}

// ---------- 查询卡面 / 列表 / 统计 ----------

// FindCard 按明文卡号查卡（不核销）。不存在返回 nil。
func (s *CardService) FindCard(code string) *model.Card {
	c := &model.Card{}
	DB.Where("code_hash = ?", HashCardCode(code)).First(c)
	if c.Id == 0 {
		return nil
	}
	return c
}

// CardFace 兑换前查卡面：统一报错，过期卡单独提示。
func (s *CardService) CardFace(code string) (*model.Card, error) {
	c := s.FindCard(code)
	if c == nil || c.Status != model.CardStatusUnused {
		return nil, ErrCardInvalid
	}
	if c.ExpiresAt > 0 && c.ExpiresAt < time.Now().Unix() {
		return nil, ErrCardExpired
	}
	return c, nil
}

func (s *CardService) Stats() map[string]int64 {
	res := map[string]int64{"total": 0, "unused": 0, "used": 0, "void": 0}
	var total int64
	DB.Model(&model.Card{}).Count(&total)
	res["total"] = total
	for _, st := range []string{model.CardStatusUnused, model.CardStatusUsed, model.CardStatusVoid} {
		var n int64
		DB.Model(&model.Card{}).Where("status = ?", st).Count(&n)
		res[st] = n
	}
	return res
}

type CardQuery struct {
	Batch  string
	Type   string
	Status string
	Code   string // 卡号片段（匹配掩码）
}

func (s *CardService) List(page, pageSize uint, q CardQuery) *model.CardList {
	res := &model.CardList{}
	res.Page = int64(page)
	res.PageSize = int64(pageSize)
	tx := DB.Model(&model.Card{})
	if q.Batch != "" {
		tx = tx.Where("batch like ?", "%"+q.Batch+"%")
	}
	if q.Type != "" {
		tx = tx.Where("type = ?", q.Type)
	}
	if q.Status != "" {
		tx = tx.Where("status = ?", q.Status)
	}
	if q.Code != "" {
		tx = tx.Where("code_masked like ?", "%"+strings.ToUpper(q.Code)+"%")
	}
	tx.Count(&res.Total)
	tx.Scopes(Paginate(page, pageSize)).Order("id desc").Find(&res.Cards)
	// 填充兑换人用户名
	for _, c := range res.Cards {
		if c.UserId > 0 {
			u := AllService.UserService.InfoById(c.UserId)
			c.Username = u.Username
		}
		if c.Username == "" {
			// 用户已删：显示兑换时用户名快照
			c.Username = c.UsedUsername
		}
	}
	return res
}

// ExportUnused 导出未使用卡清单（掩码+面额+截止日；明文生成时已给过，库里无明文）。
// 注：发货明文在生成结果里导出；此处导出对账清单。
func (s *CardService) ExportUnused(batch string) []*model.Card {
	var res []*model.Card
	q := DB.Where("status = ?", model.CardStatusUnused).Order("id asc")
	if batch != "" {
		q = q.Where("batch = ?", batch)
	}
	q.Find(&res)
	return res
}

// VoidBatch 批量作废（仅未使用卡；已使用留对账不可作废）。
func (s *CardService) VoidBatch(ids []uint) (int64, error) {
	r := DB.Model(&model.Card{}).
		Where("id in ? and status = ?", ids, model.CardStatusUnused).
		Update("status", model.CardStatusVoid)
	if r.Error == nil {
		s.log("void", 0, 0, fmt.Sprintf("ids=%v affected=%d", ids, r.RowsAffected))
	}
	return r.RowsAffected, r.Error
}

// DeleteVoid 删除已作废卡。
func (s *CardService) DeleteVoid(ids []uint) (int64, error) {
	r := DB.Where("id in ? and status = ?", ids, model.CardStatusVoid).Delete(&model.Card{})
	return r.RowsAffected, r.Error
}

// ---------- 核销：注册 / 兑换 ----------

func validUsername(name string) bool {
	if len(name) < 2 || len(name) > 32 {
		return false
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

type Receipt struct {
	Username    string `json:"username"`
	ExpireAt    int64  `json:"expire_at"`
	DeviceLimit int    `json:"device_limit"`
	CardType    string `json:"card_type"`
	Days        int    `json:"days,omitempty"`
	DeviceDelta int    `json:"device_delta,omitempty"`
	Cleared     bool   `json:"cleared,omitempty"` // 断档清零已发生
	Message     string `json:"message"`
}

// consumeCard 事务内条件更新卡状态，防并发一卡多用。返回更新后的卡。
func consumeCard(tx *gorm.DB, code string, userId uint, username string, now time.Time) (*model.Card, error) {
	c := &model.Card{}
	tx.Where("code_hash = ?", HashCardCode(code)).First(c)
	if c.Id == 0 {
		return nil, ErrCardInvalid
	}
	if c.Status != model.CardStatusUnused {
		return nil, ErrCardInvalid
	}
	if c.ExpiresAt > 0 && c.ExpiresAt < now.Unix() {
		return nil, ErrCardExpired
	}
	r := tx.Model(&model.Card{}).
		Where("id = ? and status = ?", c.Id, model.CardStatusUnused).
		Updates(map[string]interface{}{
			"status": model.CardStatusUsed, "user_id": userId, "used_at": now.Unix(), "used_username": username,
		})
	if r.Error != nil {
		return nil, r.Error
	}
	if r.RowsAffected != 1 {
		return nil, ErrCardInvalid
	}
	c.Status = model.CardStatusUsed
	c.UserId = userId
	c.UsedUsername = username
	c.UsedAt = now.Unix()
	return c, nil
}

// RegisterByCard 卡密注册：认时间卡（默认 5 台）与长期卡（永久、不限台数）。
func (s *CardService) RegisterByCard(code, username, password string) (*Receipt, error) {
	username = strings.ToLower(strings.TrimSpace(username))
	if !validUsername(username) {
		return nil, ErrUsernameRule
	}
	if len(password) < 4 || len(password) > 32 {
		return nil, errors.New("密码长度须在 4-32 之间")
	}
	// 先查卡面类型，给扩容卡明确提示（不消耗）
	face, err := s.CardFace(code)
	if err != nil {
		return nil, err
	}
	if face.Type != model.CardTypeTime && face.Type != model.CardTypePermanent {
		return nil, ErrCardDeviceReg
	}
	if AllService.UserService.IsUsernameExistsLocal(username) {
		return nil, ErrUsernameTaken
	}
	now := time.Now()
	var receipt *Receipt
	err = DB.Transaction(func(tx *gorm.DB) error {
		// 事务内再查重名，防并发同名
		var exist int64
		tx.Model(&model.User{}).Where("username = ?", username).Count(&exist)
		if exist > 0 {
			return ErrUsernameTaken
		}
		hash, err := utils.EncryptPassword(password)
		if err != nil {
			return err
		}
		isAdmin := false
		expireAt := now.Add(time.Duration(face.Days) * 24 * time.Hour).Unix()
		deviceLimit := DefaultDeviceLimit
		if face.Type == model.CardTypePermanent {
			expireAt, deviceLimit = 0, 0
		}
		groupId, err := cardGroupId(tx, face.Type, face.Days)
		if err != nil {
			return err
		}
		if groupId == 0 {
			groupId = 1
		}
		u := &model.User{
			Username: username, Nickname: username, Password: hash,
			GroupId: groupId, IsAdmin: &isAdmin, Status: model.COMMON_STATUS_ENABLE,
			ExpireAt:    expireAt,
			DeviceLimit: deviceLimit,
		}
		if err := tx.Create(u).Error; err != nil {
			return err
		}
		if face.Type == model.CardTypePermanent {
			// device_limit 列默认 5，GORM 建号时 0 会被默认值覆盖，须显式改回 0=不限
			if err := tx.Model(&model.User{}).Where("id = ?", u.Id).
				Updates(map[string]interface{}{"expire_at": 0, "device_limit": 0}).Error; err != nil {
				return err
			}
			u.ExpireAt, u.DeviceLimit = 0, 0
		}
		card, err := consumeCard(tx, code, u.Id, username, now)
		if err != nil {
			return err // 回滚，用户不建、卡不消耗
		}
		receipt = &Receipt{
			Username: username, ExpireAt: u.ExpireAt, DeviceLimit: u.DeviceLimit,
			CardType: card.Type, Days: card.Days,
			Message: "注册成功，请联系卖家索取客户端软件，安装后用本账号登录",
		}
		tx.Create(&model.CardLog{Action: "register", UserId: u.Id, CardId: card.Id,
			Detail: fmt.Sprintf("days=%d expire_at=%d", card.Days, u.ExpireAt)})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return receipt, nil
}

// RedeemByCard 卡密兑换：两类自动识别。调用方已校验账号密码。
func (s *CardService) RedeemByCard(code string, u *model.User) (*Receipt, error) {
	face, err := s.CardFace(code)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	exempt := s.IsExempt(u) // 事务外判定，避免事务内查组名与 SQLite 写锁互等
	var receipt *Receipt
	err = DB.Transaction(func(tx *gorm.DB) error {
		// 事务内重读用户，避免并发兑换互相覆盖
		cur := &model.User{}
		if err := tx.Where("id = ?", u.Id).First(cur).Error; err != nil {
			return err
		}
		card, err := consumeCard(tx, code, cur.Id, cur.Username, now)
		if err != nil {
			return err
		}
		_ = face
		updates := map[string]interface{}{}
		cleared := false
		if card.Type == model.CardTypePermanent {
			// 长期卡：到期改永久、台数改不限、恢复启用
			cur.ExpireAt = 0
			cur.DeviceLimit = 0
			updates["expire_at"] = 0
			updates["device_limit"] = 0
			updates["status"] = model.COMMON_STATUS_ENABLE
		} else if card.Type == model.CardTypeTime {
			// 断档清零：过期超 7 天先清零回 5（豁免不清零）
			if !exempt && cur.ExpireAt > 0 &&
				now.Unix()-cur.ExpireAt > int64(ClearGrace/time.Second) &&
				cur.DeviceLimit > DefaultDeviceLimit {
				cur.DeviceLimit = DefaultDeviceLimit
				updates["device_limit"] = cur.DeviceLimit
				cleared = true
			}
			base := now
			if cur.ExpireAt > now.Unix() {
				base = time.Unix(cur.ExpireAt, 0) // 未到期续费叠加
			}
			cur.ExpireAt = base.Add(time.Duration(card.Days) * 24 * time.Hour).Unix()
			updates["expire_at"] = cur.ExpireAt
			updates["status"] = model.COMMON_STATUS_ENABLE // 续费恢复启用
		} else {
			// 扩容卡：只加台数，不改到期/状态（过期兑扩容账号仍停用）
			if cur.DeviceLimit == 0 && !exempt {
				// 已是不限则保持不限
			} else if !exempt {
				cur.DeviceLimit += card.DeviceDelta
				updates["device_limit"] = cur.DeviceLimit
			}
		}
		if !exempt && card.Type != model.CardTypeDevice {
			gid, err := cardGroupId(tx, card.Type, card.Days)
			if err != nil {
				return err
			}
			if gid > 0 {
				cur.GroupId = gid
				updates["group_id"] = gid
			}
		}
		if len(updates) > 0 {
			if err := tx.Model(&model.User{}).Where("id = ?", cur.Id).Updates(updates).Error; err != nil {
				return err
			}
		}
		if cleared {
			s.blockOverLimit(tx, cur)
		}
		if card.Type == model.CardTypeDevice || card.Type == model.CardTypePermanent {
			s.restoreBlocked(tx, cur)
		}
		msg := "兑换成功"
		if cleared {
			msg = "兑换成功，扩容已清零回 5 台"
		}
		receipt = &Receipt{
			Username: cur.Username, ExpireAt: cur.ExpireAt, DeviceLimit: cur.DeviceLimit,
			CardType: card.Type, Days: card.Days, DeviceDelta: card.DeviceDelta,
			Cleared: cleared, Message: msg,
		}
		tx.Create(&model.CardLog{Action: "redeem", UserId: cur.Id, CardId: card.Id,
			Detail: fmt.Sprintf("type=%s days=%d delta=%d cleared=%v expire_at=%d limit=%d",
				card.Type, card.Days, card.DeviceDelta, cleared, cur.ExpireAt, cur.DeviceLimit)})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return receipt, nil
}

// QueryRegisterResult 查询注册结果：卡号+用户名+密码核对后返回回执。
func (s *CardService) QueryRegisterResult(code, username, password string) (*Receipt, error) {
	c := s.FindCard(code)
	if c == nil || c.Status != model.CardStatusUsed || c.UserId == 0 {
		return nil, ErrCardInvalid
	}
	u := AllService.UserService.InfoByUsernamePassword(strings.ToLower(strings.TrimSpace(username)), password)
	if u.Id == 0 || u.Id != c.UserId {
		return nil, ErrCardInvalid
	}
	return &Receipt{
		Username: u.Username, ExpireAt: u.ExpireAt, DeviceLimit: u.DeviceLimit,
		CardType: c.Type, Days: c.Days,
		Message: "账号已注册成功，请联系卖家索取客户端软件，安装后用本账号登录",
	}, nil
}

// ---------- 批量用户操作 / 预警 / 仪表盘 ----------

// BatchRenew 批量续费（加天数；永久账号跳过）。
func (s *CardService) BatchRenew(ids []uint, days int) (int, error) {
	if days <= 0 {
		return 0, errors.New("天数必须大于 0")
	}
	now := time.Now()
	n := 0
	for _, id := range ids {
		u := AllService.UserService.InfoById(id)
		if u.Id == 0 || s.IsExempt(u) || u.ExpireAt == 0 {
			continue
		}
		base := now
		if u.ExpireAt > now.Unix() {
			base = time.Unix(u.ExpireAt, 0)
		}
		DB.Model(&model.User{}).Where("id = ?", id).Updates(map[string]interface{}{
			"expire_at": base.Add(time.Duration(days) * 24 * time.Hour).Unix(),
			"status":    model.COMMON_STATUS_ENABLE,
		})
		n++
	}
	s.log("batch_renew", 0, 0, fmt.Sprintf("ids=%v days=%d affected=%d", ids, days, n))
	return n, nil
}

func (s *CardService) BatchSetStatus(ids []uint, status model.StatusCode) int {
	n := 0
	for _, id := range ids {
		u := AllService.UserService.InfoById(id)
		if u.Id == 0 {
			continue
		}
		if status == model.COMMON_STATUS_DISABLED && s.IsExempt(u) {
			continue // 豁免不批量禁用
		}
		// 禁用不删 token：保留在库里，页面不显示；重新启用后未过期的仍可用。
		DB.Model(&model.User{}).Where("id = ?", id).Update("status", status)
		n++
	}
	s.log("batch_status", 0, 0, fmt.Sprintf("ids=%v status=%d affected=%d", ids, status, n))
	return n
}

func (s *CardService) BatchSetQuota(ids []uint, limit int) int {
	n := 0
	for _, id := range ids {
		u := AllService.UserService.InfoById(id)
		if u.Id == 0 || s.IsExempt(u) {
			continue
		}
		DB.Model(&model.User{}).Where("id = ?", id).Update("device_limit", limit)
		u.DeviceLimit = limit
		DB.Transaction(func(tx *gorm.DB) error {
			s.restoreBlocked(tx, u)
			s.blockOverLimit(tx, u)
			return nil
		})
		n++
	}
	s.log("batch_quota", 0, 0, fmt.Sprintf("ids=%v limit=%d affected=%d", ids, limit, n))
	return n
}

// ExpiryWarnings 到期预警：bucket = expired|7d|30d
func (s *CardService) ExpiryWarnings(bucket string) []*model.User {
	now := time.Now().Unix()
	q := DB.Model(&model.User{}).Where("expire_at > 0")
	switch bucket {
	case "expired":
		q = q.Where("expire_at < ?", now)
	case "7d":
		q = q.Where("expire_at >= ? and expire_at < ?", now, now+7*86400)
	default: // 30d
		q = q.Where("expire_at >= ? and expire_at < ?", now, now+30*86400)
	}
	var users []*model.User
	q.Order("expire_at asc").Find(&users)
	res := users[:0]
	for _, u := range users {
		if !s.IsExempt(u) {
			res = append(res, u)
		}
	}
	return res
}

// Dashboard 仪表盘统计。
func (s *CardService) Dashboard() map[string]interface{} {
	now := time.Now()
	nowUnix := now.Unix()
	count := func(q *gorm.DB) int64 { var n int64; q.Count(&n); return n }

	usersTotal := count(DB.Model(&model.User{}))
	usersEnabled := count(DB.Model(&model.User{}).Where("status = ?", model.COMMON_STATUS_ENABLE))
	usersDisabled := count(DB.Model(&model.User{}).Where("status = ?", model.COMMON_STATUS_DISABLED))
	registeredDevices := count(DB.Model(&model.Peer{}))
	// 在线：peer 5 分钟内有心跳
	onlineDevices := count(DB.Model(&model.Peer{}).Where("last_online_time > ?", nowUnix-300))

	// 到期分布（排除豁免在应用层过滤太重，这里按 expire_at 统计，豁免账号 expire_at 应为 0）
	expired := count(DB.Model(&model.User{}).Where("expire_at > 0 and expire_at < ?", nowUnix))
	within7 := count(DB.Model(&model.User{}).Where("expire_at >= ? and expire_at < ?", nowUnix, nowUnix+7*86400))
	within30 := count(DB.Model(&model.User{}).Where("expire_at >= ? and expire_at < ?", nowUnix+7*86400, nowUnix+30*86400))
	over30 := count(DB.Model(&model.User{}).Where("expire_at >= ?", nowUnix+30*86400))
	permanent := count(DB.Model(&model.User{}).Where("expire_at = 0"))

	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	// audit_conns.created_at 为 timestamp 类型，按本地日期字符串比较
	todayConns := count(DB.Model(&model.AuditConn{}).
		Where("action = ? and created_at >= ?", model.AuditActionNew, dayStart.Format("2006-01-02 15:04:05")))
	totalConns := count(DB.Model(&model.AuditConn{}).Where("action = ?", model.AuditActionNew))

	// 最近 30 天趋势
	type dayCount struct {
		Day string
		N   int64
	}
	trend := make([]map[string]interface{}, 0, 30)
	for i := 29; i >= 0; i-- {
		d := dayStart.AddDate(0, 0, -i)
		next := d.AddDate(0, 0, 1)
		n := count(DB.Model(&model.AuditConn{}).
			Where("action = ? and created_at >= ? and created_at < ?",
				model.AuditActionNew, d.Format("2006-01-02 15:04:05"), next.Format("2006-01-02 15:04:05")))
		logins := count(DB.Model(&model.LoginLog{}).
			Where("created_at >= ? and created_at < ?",
				d.Format("2006-01-02 15:04:05"), next.Format("2006-01-02 15:04:05")))
		trend = append(trend, map[string]interface{}{"day": d.Format("01-02"), "conns": n, "logins": logins})
	}

	var recentConns []*model.AuditConn
	DB.Where("action = ?", model.AuditActionNew).Order("id desc").Limit(10).Find(&recentConns)
	expiringSoon := s.ExpiryWarnings("7d")
	if len(expiringSoon) > 10 {
		expiringSoon = expiringSoon[:10]
	}

	return map[string]interface{}{
		"online_devices":     onlineDevices,
		"registered_devices": registeredDevices,
		"users_total":        usersTotal,
		"users_enabled":      usersEnabled,
		"users_disabled":     usersDisabled,
		"expire_within_7d":   within7,
		"expired":            expired,
		"today_conns":        todayConns,
		"total_conns":        totalConns,
		"expiry_distribution": map[string]int64{
			"expired": expired, "within_7d": within7, "within_30d": within30,
			"over_30d": over30, "permanent": permanent,
		},
		"trend_30d":     trend,
		"recent_conns":  recentConns,
		"expiring_soon": expiringSoon,
		"card_stats":    s.Stats(),
	}
}

// ---------- 定时任务 ----------

// RunHourlyJobs 每小时：清理过期/重复 token、到期禁用+删令牌、断档清零、过期卡作废。
func (s *CardService) RunHourlyJobs(now time.Time) {
	nowUnix := now.Unix()
	AllService.UserService.CleanupUserTokens(now)
	// 1) 过期未用卡作废
	r := DB.Model(&model.Card{}).
		Where("status = ? and expires_at > 0 and expires_at < ?", model.CardStatusUnused, nowUnix).
		Update("status", model.CardStatusVoid)
	if r.RowsAffected > 0 {
		s.log("card_auto_void", 0, 0, fmt.Sprintf("affected=%d", r.RowsAffected))
	}
	// 2) 到期禁用（不删 token，保留在库里、页面不显示；豁免跳过）
	var expiredUsers []*model.User
	DB.Where("expire_at > 0 and expire_at < ? and status = ?", nowUnix, model.COMMON_STATUS_ENABLE).
		Find(&expiredUsers)
	for _, u := range expiredUsers {
		if s.IsExempt(u) {
			continue
		}
		DB.Model(&model.User{}).Where("id = ?", u.Id).Update("status", model.COMMON_STATUS_DISABLED)
		s.log("expire_disable", u.Id, 0, fmt.Sprintf("expire_at=%d", u.ExpireAt))
	}
	// 3) 过期超 7 天清零设备上限回 5
	var clearUsers []*model.User
	DB.Where("expire_at > 0 and expire_at < ? and device_limit > ?", nowUnix-int64(ClearGrace/time.Second), DefaultDeviceLimit).
		Find(&clearUsers)
	for _, u := range clearUsers {
		if s.IsExempt(u) {
			continue
		}
		DB.Transaction(func(tx *gorm.DB) error {
			tx.Model(&model.User{}).Where("id = ?", u.Id).Update("device_limit", DefaultDeviceLimit)
			u.DeviceLimit = DefaultDeviceLimit
			s.blockOverLimit(tx, u)
			return nil
		})
		s.log("clear_limit", u.Id, 0, "device_limit reset to 5")
	}
}

// StartCron 启动每小时定时任务（启动时先跑一次）。
func (s *CardService) StartCron() {
	go func() {
		s.RunHourlyJobs(time.Now())
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for t := range ticker.C {
			s.RunHourlyJobs(t)
		}
	}()
}

// Announcement 最新公告（设置表 key=announcement，标签页文案见 card_tabs.go）。
func (s *CardService) Announcement() string {
	return getSetting("announcement")
}

func (s *CardService) SaveAnnouncement(v string) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		return setSetting(tx, "announcement", v)
	})
}
