package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// SetBotOpsRouter registers the isolated Bot Ops & Audit Console (智械审计台) routes.
func SetBotOpsRouter(r *gin.Engine) {
	// 1. Restricted Bot API (HMAC-SHA256 + timestamp + nonce replay guard + scope check)
	botV1 := r.Group("/api/bot-ops/v1")
	botV1.Use(middleware.RouteTag("bot-ops"), middleware.DisableCache())
	{
		botV1.GET("/health", middleware.BotOpsAuth(), controller.BotOpsHealth)

		adminOps := botV1.Group("/admin")
		adminOps.Use(middleware.BotOpsAuth(model.BotScopeAdminQuota))
		{
			adminOps.GET("/users/resolve", controller.BotOpsResolveUsers)
			adminOps.GET("/users/:id/ledger", controller.BotOpsUserLedger)
			adminOps.POST("/quota/adjust", controller.BotOpsAdminAdjustQuota)
			adminOps.POST("/quota/transfer", controller.BotOpsAdminTransferQuota)
			adminOps.POST("/bindings/bind", controller.BotOpsAdminDirectBind)
		}

		bindOps := botV1.Group("/bindings")
		bindOps.Use(middleware.BotOpsAuth(model.BotScopeGroupCheckin, model.BotScopeRandomDrop))
		{
			bindOps.POST("/claim", controller.BotOpsClaimBinding)
			bindOps.POST("/unbind", controller.BotOpsUnbindIdentity)
			bindOps.GET("/me", controller.BotOpsGetBindingMe)
		}

		botV1.POST("/users/checkin", middleware.BotOpsAuth(model.BotScopeGroupCheckin), controller.BotOpsGroupCheckin)
		botV1.POST("/rewards/random-drop", middleware.BotOpsAuth(model.BotScopeRandomDrop), controller.BotOpsRandomDrop)
	}

	// 2. Logged-in User Self-Service Binding Endpoints
	userBinding := r.Group("/api/user/bot-binding")
	userBinding.Use(middleware.RouteTag("api"), middleware.DisableCache(), middleware.UserAuth())
	{
		userBinding.GET("/status", controller.UserGetBotBindingStatus)
		userBinding.POST("/token", middleware.CriticalRateLimit(), controller.UserCreateBotBindToken)
		userBinding.DELETE("/:protocol", middleware.CriticalRateLimit(), controller.UserUnbindBotProtocol)
	}

	// 3. Admin "智械审计台" (Bot Audit Console) Endpoints (RootAuth protected)
	adminConsole := r.Group("/api/admin/bot-ops")
	adminConsole.Use(middleware.RouteTag("api"), middleware.DisableCache(), middleware.RootAuth())
	{
		adminConsole.GET("/overview", controller.AdminBotOpsOverview)
		adminConsole.GET("/audit-logs", controller.AdminBotOpsListAuditLogs)
		adminConsole.GET("/audit-logs/:op_id/revert-preview", controller.AdminBotOpsRevertPreview)
		adminConsole.POST("/audit-logs/:op_id/revert", controller.AdminBotOpsRevert)

		adminConsole.GET("/clients", controller.AdminBotOpsListClients)
		adminConsole.POST("/clients", controller.AdminBotOpsCreateClient)
		adminConsole.PUT("/clients/:id", controller.AdminBotOpsUpdateClient)
		adminConsole.POST("/clients/:id/rotate-secret", controller.AdminBotOpsRotateClientSecret)
		adminConsole.DELETE("/clients/:id", controller.AdminBotOpsDeleteClient)

		adminConsole.GET("/bindings", controller.AdminBotOpsListBindings)
		adminConsole.DELETE("/bindings/:id", controller.AdminBotOpsForceUnbind)

		adminConsole.GET("/settings", controller.AdminBotOpsGetSettings)
		adminConsole.PUT("/settings", controller.AdminBotOpsUpdateSettings)
	}
}
