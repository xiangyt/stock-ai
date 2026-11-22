package mcp

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"stock-ai/internal/config"
	"stock-ai/internal/db"
	"stock-ai/internal/model"
	"stock-ai/internal/service"

	gomcp "github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ========== tool 注册 ==========

func TestNewGetMarketBollTool_Schema(t *testing.T) {
	tool := newGetMarketBollTool()

	assert.Equal(t, "get_market_boll", tool.Name)
	assert.Contains(t, tool.Description, "above_mid_pct")
	for _, key := range []string{"days", "start", "end", "boards", "codes", "include_st", "max_points"} {
		assert.Contains(t, tool.InputSchema.Properties, key, "应声明参数 %s", key)
	}
	assert.NotContains(t, tool.InputSchema.Properties, "wework_id", "全市场公开数据不应要求用户身份")
}

func TestRegisterTools_MarketBollOptional(t *testing.T) {
	withSvc := NewStockMCPServer(config.MCPConfig{}, nil, nil, nil, service.NewMarketBollService())
	assert.NotNil(t, withSvc.mcp.ListTools()["get_market_boll"], "注入服务后应注册 tool")

	withoutSvc := NewStockMCPServer(config.MCPConfig{}, nil, nil, nil, nil)
	assert.Nil(t, withoutSvc.mcp.ListTools()["get_market_boll"], "未注入服务时不应注册 tool")
}

// ========== 参数解析 ==========

func TestBuildMarketBollQuery(t *testing.T) {
	req := newMarketBollRequest(map[string]any{
		"days":       float64(30), // MCP JSON 数值按 float64 传入
		"start":      " 2026-01-01 ",
		"end":        "2026-03-31",
		"boards":     "main, chinext,, star ",
		"codes":      "600519, 000001",
		"include_st": true,
		"max_points": float64(20),
	})

	q, maxPoints := buildMarketBollQuery(req)

	assert.Equal(t, "2026-01-01", q.Start)
	assert.Equal(t, "2026-03-31", q.End)
	assert.Equal(t, 30, q.Days)
	assert.Equal(t, []string{"main", "chinext", "star"}, q.Boards)
	assert.Equal(t, []string{"600519", "000001"}, q.Codes)
	assert.True(t, q.IncludeST)
	assert.Equal(t, 20, maxPoints)
}

func TestBuildMarketBollQuery_Defaults(t *testing.T) {
	q, maxPoints := buildMarketBollQuery(newMarketBollRequest(map[string]any{}))

	assert.Empty(t, q.Start)
	assert.Empty(t, q.End)
	assert.Equal(t, 0, q.Days, "0 交给 service 使用默认 60 个交易日")
	assert.Nil(t, q.Boards)
	assert.Nil(t, q.Codes)
	assert.False(t, q.IncludeST)
	assert.Equal(t, 0, maxPoints)
}

func TestBuildMarketBollQuery_NegativeMaxPoints(t *testing.T) {
	_, maxPoints := buildMarketBollQuery(newMarketBollRequest(map[string]any{"max_points": -5}))
	assert.Equal(t, 0, maxPoints, "负值应归零（0=不截断）")
}

func TestSplitCSVArg(t *testing.T) {
	assert.Nil(t, splitCSVArg(""))
	assert.Nil(t, splitCSVArg("  , , "))
	assert.Equal(t, []string{"a", "b"}, splitCSVArg(" a ,b,"))
}

// ========== 输出结构 ==========

func TestPctOf(t *testing.T) {
	assert.Equal(t, 0.0, pctOf(10, 0))
	assert.Equal(t, 25.0, pctOf(25, 100))
	assert.Equal(t, 33.33, pctOf(1, 3))
}

func TestRankPct(t *testing.T) {
	assert.Equal(t, 0.0, rankPct(nil, 1))
	assert.Equal(t, 33.3, rankPct([]float64{40, 60, 20}, 20))
	assert.Equal(t, 100.0, rankPct([]float64{1, 2, 3}, 9))
}

func TestBuildMarketBollPayload(t *testing.T) {
	res := sampleMarketBollResult()

	got := buildMarketBollPayload(res, 0)

	// 区间与口径回显
	assert.Equal(t, "2026-01-01", got.Range.Start)
	assert.Equal(t, "2026-01-04", got.Range.End)
	assert.Equal(t, 4, got.Range.TradingDays)
	assert.Equal(t, 5000, got.Range.PoolCount)
	assert.Equal(t, []float64{0, 0.25, 0.5, 0.75, 1}, got.Params.BucketEdges)
	assert.Equal(t, []float64{0, 0.1, 0.25, 0.5}, got.Params.BreakDepthEdges)
	assert.Equal(t, marketBollSeriesColumns, got.SeriesColumns)
	assert.Equal(t, 4, got.SeriesTotal)
	assert.Equal(t, 4, got.SeriesReturned)
	assert.Len(t, got.Notes, 5)

	// 首行是空样本日，所有占比必须是 0 而不是 NaN
	assert.Equal(t, "2026-01-01", got.Series[0][0])
	assert.Equal(t, 0.0, got.Series[0][1])
	assert.Equal(t, 0, got.Series[0][6])
	// 末行百分比换算：40/200 = 20%，30/200 = 15%，40/200 = 20%
	lastRow := got.Series[3]
	assert.Equal(t, "2026-01-04", lastRow[0])
	assert.Equal(t, 20.0, lastRow[1])
	assert.Equal(t, 15.0, lastRow[2])
	assert.Equal(t, 20.0, lastRow[3])
	assert.Equal(t, 0.15, lastRow[4])
	assert.Equal(t, 10.0, lastRow[5])
	assert.Equal(t, 200, lastRow[6])

	// 最新交易日完整明细
	require.NotNil(t, got.Latest)
	latest := got.Latest
	assert.Equal(t, "2026-01-04", latest.Date)
	assert.Equal(t, 200, latest.SampleCount)
	assert.Equal(t, 20.0, latest.AboveMidPct)
	assert.Equal(t, [6]float64{20, 0, 0, 0, 0, 15}, latest.BucketsPct)
	assert.Equal(t, 30, latest.BreakUpper.All)
	assert.Equal(t, 25, latest.BreakUpper.NonSqueeze)
	assert.Equal(t, 4, latest.BreakUpper.Strong)
	assert.Equal(t, [4]int{8, 7, 6, 4}, latest.BreakUpper.Depth)
	assert.Equal(t, 35, latest.BreakLower.NonSqueeze)
	assert.Equal(t, [4]int{10, 10, 12, 3}, latest.BreakLower.Depth)
	assert.Equal(t, 25.0, latest.ExpandingPct)
	assert.Equal(t, 10.0, latest.SqueezePct)
	assert.Equal(t, 0.15, latest.BBWP50)

	// 区间分位只基于有效样本日（首日 sample_count=0 应被排除）
	assert.Equal(t, 33.3, latest.PercentileInRange.AboveMidPct)
	assert.Equal(t, 66.7, latest.PercentileInRange.BBWP50)
	assert.Equal(t, 66.7, latest.PercentileInRange.BreakUpperPct)
	assert.Equal(t, 100.0, latest.PercentileInRange.BreakLowerPct)
}

func TestBuildMarketBollPayload_Truncate(t *testing.T) {
	got := buildMarketBollPayload(sampleMarketBollResult(), 2)

	assert.Equal(t, 4, got.SeriesTotal)
	assert.Equal(t, 2, got.SeriesReturned)
	assert.Equal(t, "2026-01-03", got.Series[0][0], "截断后应保留最近的交易日")
	assert.Equal(t, "2026-01-04", got.Series[1][0])
	require.NotNil(t, got.Latest)
	assert.Equal(t, "2026-01-04", got.Latest.Date, "latest 不受截断影响")
	assert.Len(t, got.Notes, 6, "截断时应追加说明")
}

func TestBuildMarketBollPayload_NoData(t *testing.T) {
	res := &service.MarketBollResult{Items: []service.MarketBollPoint{}}

	got := buildMarketBollPayload(res, 0)

	assert.Equal(t, 0, got.SeriesTotal)
	assert.Equal(t, 0, got.SeriesReturned)
	assert.NotNil(t, got.Series, "空结果也要序列化为 []")
	assert.Nil(t, got.Latest)
}

// ========== handler 端到端（fake 数据源，无需 DB） ==========

func TestHandleGetMarketBoll_EndToEnd(t *testing.T) {
	svc := service.NewMarketBollServiceWithSource(newFakeMarketBollSource())
	srv := NewStockMCPServer(config.MCPConfig{}, nil, nil, nil, svc)

	res, err := srv.handleGetMarketBoll(context.Background(),
		newMarketBollRequest(map[string]any{"max_points": float64(5)}))
	require.NoError(t, err)
	require.NotNil(t, res)
	assert.False(t, res.IsError)
	require.Len(t, res.Content, 1)

	text, ok := res.Content[0].(gomcp.TextContent)
	require.True(t, ok, "结果应为文本 JSON")
	var got marketBollPayload
	require.NoError(t, json.Unmarshal([]byte(text.Text), &got))

	assert.Equal(t, 45, got.SeriesTotal)
	assert.Equal(t, 5, got.SeriesReturned, "max_points 生效")
	assert.Equal(t, 7, len(got.SeriesColumns))
	assert.Len(t, got.Series[0], 7, "每行必须与列数一致")
	require.NotNil(t, got.Latest)
	assert.Equal(t, 2, got.Latest.SampleCount, "两只股票均满足 33 根K线门槛")
	assert.Equal(t, 2, got.Range.PoolCount)
	assert.Equal(t, []float64{0, 0.25, 0.5, 0.75, 1}, got.Params.BucketEdges)
	assert.Equal(t, "qfq", got.Params.Adjust)
}

func TestHandleGetMarketBoll_ServiceMissing(t *testing.T) {
	srv := NewStockMCPServer(config.MCPConfig{}, nil, nil, nil, nil)

	res, err := srv.handleGetMarketBoll(context.Background(), newMarketBollRequest(map[string]any{}))
	require.NoError(t, err)
	assert.True(t, res.IsError)
}

func TestHandleGetMarketBoll_InvalidParam(t *testing.T) {
	svc := service.NewMarketBollServiceWithSource(newFakeMarketBollSource())
	srv := NewStockMCPServer(config.MCPConfig{}, nil, nil, nil, svc)

	res, err := srv.handleGetMarketBoll(context.Background(),
		newMarketBollRequest(map[string]any{"days": float64(999)}))
	require.NoError(t, err)
	assert.True(t, res.IsError, "超过 250 交易日上限应返回可读错误")
}

// ========== 测试数据 ==========

func newMarketBollRequest(args map[string]any) gomcp.CallToolRequest {
	return gomcp.CallToolRequest{
		Params: gomcp.CallToolParams{Name: "get_market_boll", Arguments: args},
	}
}

// sampleMarketBollResult 构造 4 天数据：首日无样本，其余 3 天读数递增/回落，用于验证换算与分位。
func sampleMarketBollResult() *service.MarketBollResult {
	mk := func(date string, sample int) service.MarketBollPoint {
		return service.MarketBollPoint{Date: date, SampleCount: sample}
	}
	d1 := mk("2026-01-01", 0)
	d2 := mk("2026-01-02", 100)
	d2.AboveMidCount, d2.Buckets[5], d2.Buckets[0], d2.BBWP50 = 40, 10, 20, 0.10
	d3 := mk("2026-01-03", 100)
	d3.AboveMidCount, d3.Buckets[5], d3.Buckets[0], d3.BBWP50 = 60, 20, 10, 0.20
	d4 := mk("2026-01-04", 200)
	d4.AboveMidCount, d4.Buckets[5], d4.Buckets[0] = 40, 30, 40
	d4.BreakUpperNonSqueeze, d4.BreakLowerNonSqueeze = 25, 35
	d4.BreakDepthUpper = [4]int{8, 7, 6, 4}
	d4.BreakDepthLower = [4]int{10, 10, 12, 3}
	d4.StrongBreakUpper, d4.StrongBreakLower = 4, 3
	d4.ExpandingCount, d4.SqueezeCount = 50, 20
	d4.BBWP10, d4.BBWP25, d4.BBWP50, d4.BBWP75, d4.BBWP90 = 0.05, 0.10, 0.15, 0.20, 0.30

	return &service.MarketBollResult{
		StartDate: "2026-01-01",
		EndDate:   "2026-01-04",
		PoolCount: 5000,
		Params: service.MarketBollParams{
			BucketEdges:     []float64{0, 0.25, 0.5, 0.75, 1},
			BreakDepthEdges: []float64{0, 0.1, 0.25, 0.5},
		},
		Items: []service.MarketBollPoint{d1, d2, d3, d4},
	}
}

// fakeMarketBollSource 生成 45 根波动收盘价的全市场数据，供 handler 端到端测试使用。
type fakeMarketBollSource struct {
	dates  []int
	stocks []model.Stock
	rows   []db.DailyCloseRow
}

func newFakeMarketBollSource() *fakeMarketBollSource {
	dates := make([]int, 45)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range dates {
		d := base.AddDate(0, 0, i)
		dates[i] = d.Year()*10000 + int(d.Month())*100 + d.Day()
	}

	stocks := []model.Stock{
		{Code: "000001", Name: "平安银行", ListingBoard: model.BoardMain},
		{Code: "600519", Name: "贵州茅台", ListingBoard: model.BoardMain},
	}
	rows := make([]db.DailyCloseRow, 0, len(dates)*len(stocks))
	for _, st := range stocks { // 按 code 升序，与 DAO 的 ORDER BY 一致
		for _, d := range dates {
			closeCent := 1000 + (d%7)*10
			if st.Code == "600519" {
				closeCent = 2000 + (d%5)*15
			}
			rows = append(rows, db.DailyCloseRow{StockCode: st.Code, TradeDate: d, Close: closeCent})
		}
	}
	return &fakeMarketBollSource{dates: dates, stocks: stocks, rows: rows}
}

func (f *fakeMarketBollSource) LatestTradeDate() (int, error) {
	return f.dates[len(f.dates)-1], nil
}

func (f *fakeMarketBollSource) TradeDates(endDate, limit int) ([]int, error) {
	out := make([]int, 0, len(f.dates))
	for _, d := range f.dates {
		if endDate <= 0 || d <= endDate {
			out = append(out, d)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}

func (f *fakeMarketBollSource) CloseSeries(startDate, endDate int, codes []string) ([]db.DailyCloseRow, error) {
	codeSet := make(map[string]bool, len(codes))
	for _, c := range codes {
		codeSet[c] = true
	}
	out := make([]db.DailyCloseRow, 0, len(f.rows))
	for _, r := range f.rows {
		if r.TradeDate < startDate || r.TradeDate > endDate {
			continue
		}
		if len(codeSet) > 0 && !codeSet[r.StockCode] {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func (f *fakeMarketBollSource) Stocks() ([]model.Stock, error) {
	return f.stocks, nil
}
