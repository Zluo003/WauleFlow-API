package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/gin-gonic/gin"
)

// RegisterOfficialSkillRoutes 注册面向客户端的公开官方技能库目录与免登录下载路由。
func RegisterOfficialSkillRoutes(v1 *gin.RouterGroup, h *handler.Handlers) {
	if h == nil || h.OfficialSkill == nil {
		return
	}
	os := v1.Group("/official-skills")
	{
		os.GET("", h.OfficialSkill.List)
		os.GET("/:slug/download", h.OfficialSkill.Download)
		os.HEAD("/:slug/download", h.OfficialSkill.Download)
	}
}
