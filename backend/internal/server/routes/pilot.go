package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

// An explicit route list, not a proxy. Never forward raw paths, user headers,
// credentials, direct repricing, lease or dispatch endpoints, or live events.
func registerPilotRoutes(parent *gin.RouterGroup, h *handler.Handlers, stepUp middleware.StepUpAuthMiddleware) {
	g := parent.Group("/pilot", func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		if c.GetString("auth_method") != "jwt" {
			c.Abort()
			response.Forbidden(c, "请使用管理员账号登录")
			return
		}
		c.Next()
	})
	resolve := admin.PilotResolver()
	current := func(fn func(*admin.PilotAdmin, *gin.Context)) gin.HandlerFunc {
		return func(c *gin.Context) { fn(resolve(), c) }
	}
	bind := func(fn func(*admin.PilotAdmin, string) gin.HandlerFunc, path string) gin.HandlerFunc {
		return func(c *gin.Context) { fn(resolve(), path)(c) }
	}
	g.GET("/status", current((*admin.PilotAdmin).Status))
	g.GET("/tasks", func(c *gin.Context) { resolve().Tasks(h.ChannelMonitorV2.TaskPlans)(c) })
	g.POST("/tasks/:task", gin.HandlerFunc(stepUp), current((*admin.PilotAdmin).ChangeTask))
	g.GET("/settlement", h.Admin.Channel.PilotSettlement)
	g.POST("/compare", func(c *gin.Context) { resolve().CompareWithPricing(c, h.Admin.Channel, h.Admin.Account) })
	g.POST("/trial", gin.HandlerFunc(stepUp), current((*admin.PilotAdmin).Trial))
	g.GET("/price-review", current((*admin.PilotAdmin).Prices))
	g.POST("/price-review", gin.HandlerFunc(stepUp), current((*admin.PilotAdmin).Prices))
	for _, path := range []string{"channel-balances/config", "notification/settings", "runtime/settings"} {
		g.GET("/"+path, bind((*admin.PilotAdmin).Operations, path))
	}
	for method, paths := range map[string][]string{
		"PUT":    {"channel-balances/settings", "channel-balances/accounts/:id", "notification/config", "runtime/config"},
		"POST":   {"channel-balances/accounts", "channel-balances/accounts/refresh", "channel-balances/accounts/:id/refresh", "notification/test"},
		"DELETE": {"channel-balances/accounts/:id"},
	} {
		for _, path := range paths {
			g.Handle(method, "/"+path, gin.HandlerFunc(stepUp), bind((*admin.PilotAdmin).Operations, path))
		}
	}
	g.GET("/membership", bind((*admin.PilotAdmin).Membership, "membership"))
	g.POST("/groups", gin.HandlerFunc(stepUp), bind((*admin.PilotAdmin).Membership, "groups"))
	for _, path := range []string{"groups/:id/dynamic", "channels/:id/scheduling", "channels/:id/dynamic-group"} {
		g.PUT("/"+path, gin.HandlerFunc(stepUp), bind((*admin.PilotAdmin).Membership, path))
	}
	for _, endpoint := range []string{
		"dashboard", "dispatch-records", "dashboard/groups/:id/timelines",
		"dashboard/channels/:id/cache-metrics", "groups/:id/config", "channels/:id/config",
		"channel-balances/overview",
		"cost-management/overview", "cost-management/history", "video-price-monitor/overview",
		"daily-profit/overview", "daily-profit/trend", "notification/config",
		"runtime/config", "snapshot/status", "system/diagnostics",
	} {
		g.GET("/"+endpoint, bind((*admin.PilotAdmin).Read, endpoint))
	}
	for _, endpoint := range []string{"groups/:id/config", "channels/:id/config"} {
		g.PUT("/"+endpoint, gin.HandlerFunc(stepUp), bind((*admin.PilotAdmin).Update, endpoint))
	}
	g.POST("/channels/:id/probe", gin.HandlerFunc(stepUp), bind((*admin.PilotAdmin).Action, "channels/:id/probe"))
}
