package web

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/lejianwen/rustdesk-api/v2/global"
)

type Index struct {
}

func (i *Index) Index(c *gin.Context) {
	c.Redirect(302, "/_admin/")
}

func (i *Index) ConfigJs(c *gin.Context) {
	rd := global.Config.Rustdesk
	// 网页默认中继注入21117；实际连接按RelayResponse端口选入口(21127走/ws/low-relay,21117走/ws/relay)
	webRelay := rd.RelayServer
	if idx := strings.LastIndex(webRelay, ":"); idx > 0 {
		webRelay = webRelay[:idx]
	}
	webRelay += ":21117"
	// 网页客户端读 localStorage 的键：api-server / custom-rendezvous-server / relay-server / key
	// 每次打开强制覆盖，避免旧的官方服务器残留值导致连注册服务器失败
	tmp := fmt.Sprintf(`localStorage.setItem('api-server', %s);
const ws2_prefix = 'wc-';
localStorage.setItem(ws2_prefix+'api-server', %s);
localStorage.setItem('custom-rendezvous-server', %s);
localStorage.setItem(ws2_prefix+'custom-rendezvous-server', %s);
localStorage.setItem('relay-server', %s);
localStorage.setItem(ws2_prefix+'relay-server', %s);
localStorage.setItem('key', %s);
localStorage.setItem(ws2_prefix+'key', %s);
window.webclient_magic_queryonline = %d;
window.ws_host = %s;
`,
		strconv.Quote(rd.ApiServer), strconv.Quote(rd.ApiServer),
		strconv.Quote(rd.IdServer), strconv.Quote(rd.IdServer),
		strconv.Quote(webRelay), strconv.Quote(webRelay),
		strconv.Quote(strings.TrimSpace(rd.Key)), strconv.Quote(strings.TrimSpace(rd.Key)),
		rd.WebclientMagicQueryonline, strconv.Quote(rd.WsHost))

	c.Header("Content-Type", "application/javascript")
	c.Header("Cache-Control", "no-store")
	c.String(200, tmp)
}
