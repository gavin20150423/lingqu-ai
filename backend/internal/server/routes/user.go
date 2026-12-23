package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// RegisterUserRoutes 注册用户相关路由（需要认证）
func RegisterUserRoutes(
	v1 *gin.RouterGroup,
	h *handler.Handlers,
	jwtAuth middleware.JWTAuthMiddleware,
	auditLog middleware.AuditLogMiddleware,
	settingService *service.SettingService,
	panelRateLimiter *middleware.PanelRateLimiter,
) {
	shopPublic := v1.Group("/shop")
	{
		shopPublic.GET("/categories", h.Shop.ListCategories)
		shopPublic.GET("/products", h.Shop.ListProducts)
		shopPublic.GET("/products/:id", h.Shop.GetProduct)
	}

	authenticated := v1.Group("")
	authenticated.Use(gin.HandlerFunc(jwtAuth))
	authenticated.Use(middleware.BackendModeUserGuard(settingService))
	// 面板全局按用户限流：防止单个账号高频刷接口打爆数据库
	authenticated.Use(panelRateLimiter.Global())
	// 用户管理面变更类操作入审计（含 TOTP 启用/禁用、step-up 验证、密码修改等安全事件）
	authenticated.Use(gin.HandlerFunc(auditLog))
	{
		shop := authenticated.Group("/shop")
		{
			shop.GET("/draw-progress", h.Shop.ListDrawProgress)
			shop.POST("/orders", h.Shop.CreateOrder)
			shop.GET("/orders", h.Shop.ListOrders)
			shop.GET("/orders/:id", h.Shop.GetOrder)
			shop.GET("/orders/:id/files/download.zip", h.Shop.DownloadOrderFilesZip)
			shop.GET("/orders/:id/files/:card_id/download", h.Shop.DownloadOrderFile)
		}
		// 用户接口
		user := authenticated.Group("/user")
		{
			user.GET("/profile", h.User.GetProfile)
			if h.MCPOAuth != nil {
				user.GET("/mcp/config", h.MCPOAuth.ConnectionConfig)
				user.GET("/mcp/grants", h.MCPOAuth.ListGrants)
				user.DELETE("/mcp/grants/:id", h.MCPOAuth.RevokeGrant)
				user.GET("/mcp/authorize", h.MCPOAuth.Preview)
				user.POST("/mcp/authorize", h.MCPOAuth.Decide)
			}
			user.PUT("/password", h.User.ChangePassword)
			user.PUT("", h.User.UpdateProfile)
			user.GET("/receipt-code", h.ReceiptCode.Get)
			user.POST("/receipt-code", h.ReceiptCode.Upload)
			user.DELETE("/receipt-code", h.ReceiptCode.Delete)
			user.GET("/withdrawals", h.Withdrawal.ListMine)
			user.POST("/withdrawals", h.Withdrawal.Submit)
			user.POST("/withdrawals/:id/cancel", h.Withdrawal.Cancel)
			user.GET("/aff", h.User.GetAffiliate)
			user.POST("/aff/transfer", h.User.TransferAffiliateQuota)
			user.POST("/account-bindings/email/send-code", h.User.SendEmailBindingCode)
			user.POST("/account-bindings/email", h.User.BindEmailIdentity)
			user.DELETE("/account-bindings/:provider", h.User.UnbindIdentity)
			user.POST("/auth-identities/bind/start", h.User.StartIdentityBinding)
			user.GET("/api-keys/:id/usage/daily", panelRateLimiter.Heavy(), h.Usage.GetMyAPIKeyDailyUsage)
			user.GET("/platform-quotas", h.User.GetMyPlatformQuotas)

			// 通知邮箱管理
			notifyEmail := user.Group("/notify-email")
			{
				notifyEmail.POST("/send-code", h.User.SendNotifyEmailCode)
				notifyEmail.POST("/verify", h.User.VerifyNotifyEmail)
				notifyEmail.PUT("/toggle", h.User.ToggleNotifyEmail)
				notifyEmail.DELETE("", h.User.RemoveNotifyEmail)
			}

			// TOTP 双因素认证
			totp := user.Group("/totp")
			{
				totp.GET("/status", h.Totp.GetStatus)
				totp.GET("/verification-method", h.Totp.GetVerificationMethod)
				totp.POST("/send-code", h.Totp.SendVerifyCode)
				totp.POST("/setup", h.Totp.InitiateSetup)
				totp.POST("/enable", h.Totp.Enable)
				totp.POST("/disable", h.Totp.Disable)
				// 敏感操作二次验证：授予当前会话一段时间的 step-up 权限
				totp.POST("/step-up", h.Totp.StepUp)
			}

			passkeys := user.Group("/passkeys")
			{
				passkeys.GET("", h.Passkey.List)
				passkeys.POST("/register/begin", h.Passkey.BeginRegistration)
				passkeys.POST("/register/finish", h.Passkey.FinishRegistration)
				passkeys.PATCH("/:id", h.Passkey.Rename)
				passkeys.DELETE("/:id", h.Passkey.Delete)
			}
		}

		// API Key管理
		keys := authenticated.Group("/keys")
		{
			keys.GET("", h.APIKey.List)
			keys.GET("/:id", h.APIKey.GetByID)
			keys.POST("", h.APIKey.Create)
			keys.PUT("/:id", h.APIKey.Update)
			keys.DELETE("/:id", h.APIKey.Delete)
		}

		accountShare := authenticated.Group("/account-share")
		{
			accountShare.GET("/mode-groups", h.AccountShareMode.ListModeGroups)
			accountShare.POST("/openai/auth-url", h.AccountShareMode.GenerateOpenAIAuthURL)
			accountShare.POST("/openai/exchange-code", h.AccountShareMode.ExchangeOpenAICode)
			accountShare.POST("/anthropic/auth-url", h.AccountShareMode.GenerateAnthropicAuthURL)
			accountShare.POST("/anthropic/exchange-code", h.AccountShareMode.ExchangeAnthropicCode)
			accountShare.GET("/proxies", h.AccountShareMode.ListAvailableProxies)
			accountShare.POST("/proxies", h.AccountShareMode.CreateProxy)
			accountShare.PUT("/proxies/:id", h.AccountShareMode.UpdateProxy)
			accountShare.DELETE("/proxies/:id", h.AccountShareMode.DeleteProxy)
			accountShare.GET("/listings", h.AccountShareMode.ListListings)
			accountShare.GET("/recommendations/usage-profile", h.AccountShareMode.GetRecommendationUsageProfile)
			accountShare.POST("/recommendations", h.AccountShareMode.RecommendListings)
			accountShare.GET("/listings/:id", h.AccountShareMode.GetListing)
			accountShare.GET("/listings/:id/my-spend", h.AccountShareMode.GetMySpendSummary)
			accountShare.GET("/listings/:id/reviews", h.AccountShareMode.ListListingReviews)
			accountShare.GET("/owners/:owner_id/reviews", h.AccountShareMode.ListOwnerReviews)
			accountShare.POST("/listings/:id/edit-session", h.AccountShareMode.BeginListingEdit)
			accountShare.POST("/listings/:id/edit-session/release", h.AccountShareMode.ReleaseListingEdit)
			accountShare.PATCH("/listings/:id", h.AccountShareMode.UpdateListing)
			accountShare.POST("/listings/:id/join", h.AccountShareMode.JoinListing)
			accountShare.GET("/queue/:apiKeyID", h.AccountShareMode.ListMembershipQueue)
			accountShare.PATCH("/queue", h.AccountShareMode.ReorderMembershipQueue)
			accountShare.PATCH("/memberships/:id/idle-timeout", h.AccountShareMode.UpdateMembershipIdleTimeout)
			accountShare.POST("/memberships/:id/end-intent", h.AccountShareMode.CreateEndMembershipIntent)
			accountShare.POST("/memberships/:id/end", h.AccountShareMode.EndMembership)
			accountShare.POST("/memberships/:id/review", h.AccountShareMode.SubmitReview)
		}

		// 用户可用分组（非管理员接口）
		groups := authenticated.Group("/groups")
		{
			groups.GET("/available", h.APIKey.GetAvailableGroups)
			groups.GET("/rates", h.APIKey.GetUserGroupRates)
		}

		// 用户可用渠道（非管理员接口）
		channels := authenticated.Group("/channels")
		{
			channels.GET("/available", h.AvailableChannel.List)
		}

		// 登录用户实际可用的模型。公开广场的开关、权限与这里相互独立。
		center := authenticated.Group("/model-center")
		center.Use(panelRateLimiter.Heavy())
		center.GET("", h.ModelPlaza.Center(h.Gateway, h.XiaoVideo))
		center.GET("/metrics", h.ModelPlaza.CenterMetrics(h.Gateway, h.Usage, h.XiaoVideo))

		// 使用记录（聚合统计属重查询，叠加更严格的按用户限流）
		usage := authenticated.Group("/usage")
		usage.Use(panelRateLimiter.Heavy())
		{
			usage.GET("", h.Usage.List)
			usage.GET("/chat-models", h.Usage.ChatModels(h.Gateway))
			usage.GET("/errors", h.Usage.ListErrors)
			usage.GET("/errors/:id", h.Usage.GetErrorDetail)
			usage.GET("/:id", h.Usage.GetByID)
			usage.GET("/stats", h.Usage.Stats)
			// User dashboard endpoints
			usage.GET("/dashboard/stats", h.Usage.DashboardStats)
			usage.GET("/dashboard/trend", h.Usage.DashboardTrend)
			usage.GET("/dashboard/models", h.Usage.DashboardModels)
			usage.GET("/dashboard/snapshot-v2", h.Usage.DashboardSnapshotV2)
			usage.POST("/dashboard/api-keys-usage", h.Usage.DashboardAPIKeysUsage)
		}

		// 公告（用户可见）
		announcements := authenticated.Group("/announcements")
		{
			announcements.GET("", h.Announcement.List)
			announcements.POST("/:id/read", h.Announcement.MarkRead)
		}

		conversations := authenticated.Group("/conversations")
		{
			conversations.GET("", h.Conversation.List)
			conversations.POST("", h.Conversation.Create)
			conversations.GET("/unread-count", h.Conversation.UnreadCount)
			conversations.GET("/:id", h.Conversation.Get)
			conversations.GET("/:id/messages", h.Conversation.ListMessages)
			conversations.POST("/:id/messages", h.Conversation.AddMessage)
			conversations.POST("/:id/read", h.Conversation.MarkRead)
			conversations.POST("/:id/close", h.Conversation.Close)
		}

		// 卡密兑换
		redeem := authenticated.Group("/redeem")
		{
			redeem.POST("", h.Redeem.Redeem)
			redeem.GET("/history", h.Redeem.GetHistory)
		}

		// 用户订阅
		subscriptions := authenticated.Group("/subscriptions")
		{
			subscriptions.GET("", h.Subscription.List)
			subscriptions.GET("/active", h.Subscription.GetActive)
			subscriptions.GET("/progress", h.Subscription.GetProgress)
			subscriptions.GET("/summary", h.Subscription.GetSummary)
			// 剩余重置卡张数
			subscriptions.GET("/reset-cards", h.Subscription.GetResetCardBalance)
			// 消耗一张重置卡，把日/周用量清零（月度不动）
			subscriptions.POST("/:id/reset-card", h.Subscription.UseResetCard)
		}

		// 渠道监控（用户只读）
		monitors := authenticated.Group("/channel-monitors")
		{
			monitors.GET("", h.ChannelMonitor.List)
			monitors.GET("/:id/status", h.ChannelMonitor.GetStatus)
		}

		// Use the scoped user handlers, never the unfiltered admin variants.
		monitorV2 := authenticated.Group("/channel-monitor-v2")
		monitorV2.Use(panelRateLimiter.Heavy(), channelMonitorModeV2Guard(settingService))
		{
			monitorV2.GET("/dimensions", h.ChannelMonitorV2.Dimensions)
			monitorV2.GET("/quality", h.ChannelMonitorV2.QualityReports)
			monitorV2.GET("/quality/preview", h.ChannelMonitorV2.QualityReports)
			monitorV2.GET("/snapshot", h.ChannelMonitorV2.Snapshot)
			monitorV2.GET("/models", h.ChannelMonitorV2.Models)
			monitorV2.GET("/matrix", h.ChannelMonitorV2.Matrix)
			monitorV2.GET("/errors", h.ChannelMonitorV2.Errors)
			monitorV2.GET("/users", h.ChannelMonitorV2.Users)
		}

		if lib := h.MediaLibrary; lib != nil {
			media := authenticated.Group("/media-library")
			media.GET("", lib.List)
			media.POST("", lib.Upload)
			media.POST("/from-video", lib.FromVideo)
			media.PUT("/overage", lib.Overage)
			media.GET("/:id", lib.Get)
			media.PATCH("/:id", lib.Edit)
			media.DELETE("/:id", lib.Delete)
			media.POST("/:id/access-quote", lib.AccessQuote)
			media.POST("/:id/direct", lib.Direct)
			media.POST("/:id/content", lib.Content)
			media.GET("/:id/content", lib.Content)
			media.HEAD("/:id/content", lib.Content)
			media.GET("/:id/thumbnail", lib.Thumbnail)
			media.PATCH("/:id/thumbnail", lib.SetThumbnail)
		}

		// The standalone browser workbench uses the current session and keeps the
		// selected API credential on the server side.
		if h.VideoWorkbench != nil {
			video := authenticated.Group("/video")
			{
				video.GET("/bootstrap", h.VideoWorkbench.Bootstrap)
				video.GET("/models", h.VideoWorkbench.Models)
				video.GET("/capabilities", h.VideoWorkbench.Capabilities)
				video.POST("/uploads", h.VideoWorkbench.Upload)
				video.GET("/uploads/:media_id/content", h.VideoWorkbench.MediaContent)
				video.GET("/history", h.VideoWorkbench.History)
				video.POST("/jobs", h.VideoWorkbench.Create)
				video.GET("/jobs", h.VideoWorkbench.List)
				video.GET("/jobs/:job_id", h.VideoWorkbench.Get)
				video.POST("/jobs/:job_id/cancel", h.VideoWorkbench.Cancel)
				video.DELETE("/jobs/:job_id", h.VideoWorkbench.Cancel)
				video.GET("/jobs/:job_id/result", h.VideoWorkbench.Result)
				video.GET("/jobs/:job_id/content", h.VideoWorkbench.Content)
			}
		}

	}
}
