package router

import (
	"github.com/gin-gonic/gin"
	"github.com/lejianwen/rustdesk-api/v2/global"
	"github.com/lejianwen/rustdesk-api/v2/http/controller/web"
	"net/http"
	"net/http/httputil"
	"net/url"
)

func WebInit(g *gin.Engine) {
	i := &web.Index{}
	g.GET("/", i.Index)

	if global.Config.App.WebClient == 1 {
		g.GET("/webclient-config/index.js", i.ConfigJs)
	}

	if global.Config.App.WebClient == 1 {
		noCache := func(c *gin.Context) {
			c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
			c.Next()
		}
		g.Group("/webclient", noCache).StaticFS("/", http.Dir(global.Config.Gin.ResourcesPath+"/web"))
		g.Group("/webclient2", noCache).StaticFS("/", http.Dir(global.Config.Gin.ResourcesPath+"/web"))
	}
	// 限速中继 hbbr-low 的 websocket 入口 21129 只绑本机，经此反代给 Web Client；
	// 被控端走21127时网页必须连同一 hbbr 实例才能配对（主版21117/21119由 nginx /ws/relay 转发）
	lowRelay, _ := url.Parse("http://127.0.0.1:21129")
	lowProxy := httputil.NewSingleHostReverseProxy(lowRelay)
	origDirector := lowProxy.Director
	lowProxy.Director = func(r *http.Request) {
		origDirector(r)
		r.URL.Path = "/"
		r.Host = lowRelay.Host
	}
	g.Any("/ws/low-relay", func(c *gin.Context) {
		lowProxy.ServeHTTP(c.Writer, c.Request)
	})
	g.StaticFS("/_admin", http.Dir(global.Config.Gin.ResourcesPath+"/admin"))
}
