package router

import (
	"stock-ai/internal/api/handler"
	"stock-ai/internal/middleware"
	"stock-ai/internal/service"

	"github.com/gin-gonic/gin"
)

// RegisterMarketBollRoutes 注册全市场 BOLL 宏观趋势路由
func RegisterMarketBollRoutes(apiV1 *gin.RouterGroup, authSvc *service.AuthService) {
	h := handler.NewMarketBollHandler()
	apiV1.GET("/market-boll", middleware.AuthRequired(authSvc), h.Query)
}
