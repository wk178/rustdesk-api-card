package admin

// 重置系统（v1.1.0，仅管理员）：恢复原始状态，只留 admin（密码不变），
// 重置前自动备份数据库。须输入 admin 密码确认。

import (
	"github.com/gin-gonic/gin"
	"github.com/lejianwen/rustdesk-api/v2/http/response"
	"github.com/lejianwen/rustdesk-api/v2/service"
)

type System struct{}

type systemResetForm struct {
	Password string `json:"password"`
}

func (ct *System) Reset(c *gin.Context) {
	f := &systemResetForm{}
	if err := c.ShouldBindJSON(f); err != nil || f.Password == "" {
		response.Fail(c, 101, "请输入 admin 密码确认重置")
		return
	}
	u := service.AllService.UserService.CurUser(c)
	backup, err := cardSvc().ResetSystem(u, f.Password)
	if err != nil {
		response.Fail(c, 101, err.Error())
		return
	}
	response.Success(c, gin.H{"backup": backup})
}
