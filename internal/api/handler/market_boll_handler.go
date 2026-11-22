package handler

import (
	"net/http"
	"strconv"
	"strings"

	"stock-ai/internal/service"

	"github.com/gin-gonic/gin"
)

// ========== 全市场 BOLL 宏观趋势 ==========

// MarketBollHandler 全市场 BOLL 横截面聚合查询（实时计算，不落表）
type MarketBollHandler struct {
	svc *service.MarketBollService
}

func NewMarketBollHandler() *MarketBollHandler {
	return &MarketBollHandler{svc: service.NewMarketBollService()}
}

// NewMarketBollHandlerWithService 注入服务实例（单测 / 自定义数据源场景）
func NewMarketBollHandlerWithService(svc *service.MarketBollService) *MarketBollHandler {
	return &MarketBollHandler{svc: svc}
}

// Query 全市场 BOLL 宽度时序
//
// GET /api/v1/market-boll?days=60&start=&end=&boards=main&codes=600519,000001&include_st=false
//
//   - days: 最近 N 个交易日（默认 60，最大 250）；start/end 同时传入时优先按自定义区间
//   - start/end: YYYY-MM-DD
//   - boards: 逗号分隔 main/chinext/star/bse，空 = 全部 A 股
//   - codes: 逗号分隔 6 位代码，空 = 全部
//   - include_st: 默认 false（按 stocks.Name 含 ST 排除）
func (h *MarketBollHandler) Query(c *gin.Context) {
	q := service.MarketBollQuery{
		Start:  strings.TrimSpace(c.Query("start")),
		End:    strings.TrimSpace(c.Query("end")),
		Boards: splitMarketBollCSV(c.Query("boards")),
		Codes:  splitMarketBollCSV(c.Query("codes")),
	}

	if v := strings.TrimSpace(c.Query("days")); v != "" {
		days, err := strconv.Atoi(v)
		if err != nil || days <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "days 必须为正整数"})
			return
		}
		q.Days = days
	}
	if v := strings.TrimSpace(c.Query("include_st")); v != "" {
		include, err := strconv.ParseBool(v)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "include_st 必须为 true/false"})
			return
		}
		q.IncludeST = include
	}

	result, err := h.svc.Query(c.Request.Context(), q)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": result})
}

// splitMarketBollCSV 解析逗号分隔参数，去空白与空项
func splitMarketBollCSV(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if v := strings.TrimSpace(p); v != "" {
			out = append(out, v)
		}
	}
	return out
}
