package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"stock-ai/internal/db"
	"stock-ai/internal/model"
)

// ========== 纯函数单测 ==========

func TestBucketOfPercentB(t *testing.T) {
	cases := []struct {
		b    float64
		want int
	}{
		{-0.01, 0},
		{0, 1},
		{0.24, 1},
		{0.25, 2}, // ±1σ 下界归中下档
		{0.49, 2},
		{0.5, 3}, // 中轨归上侧，与 above_mid_count 自洽
		{0.74, 3},
		{0.75, 4}, // ±1σ 上界归上轨区
		{1, 4},    // 恰在上轨不算破轨
		{1.01, 5},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, bucketOfPercentB(c.b), "%B=%.2f", c.b)
	}
	// 边界常量必须与回显口径一致（±1σ）
	assert.InDelta(t, 0.25, MarketBollEdgeLower, 1e-12)
	assert.InDelta(t, 0.75, MarketBollEdgeUpper, 1e-12)
}

func TestBreakDepthBucket(t *testing.T) {
	cases := []struct {
		excess float64
		want   int
	}{
		{0.0001, 0},
		{0.1, 0},      // 切点归左档（右闭）
		{1.10 - 1, 0}, // b−1 的浮点误差必须被容差吸收
		{0.11, 1},
		{0.25, 1},
		{0.26, 2},
		{0.5, 2},
		{0.51, 3}, // 极端档，等价于强破轨
		{2.0, 3},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, breakDepthBucket(c.excess), "excess=%.17g", c.excess)
	}
	// 强破轨阈值由阶梯末档切点推导，不得两处独立硬编码
	assert.InDelta(t, 1+MarketBollBreakDepthEdge3, MarketBollStrongBreakUpper, 1e-12)
	assert.InDelta(t, -MarketBollBreakDepthEdge3, MarketBollStrongBreakLower, 1e-12)
}

func TestMarketBollParams_BucketEdges(t *testing.T) {
	svc := NewMarketBollServiceWithSource(&fakeMarketBollSource{})
	res, err := svc.Query(context.Background(), MarketBollQuery{})
	require.NoError(t, err)
	assert.Equal(t, []float64{0, 0.25, 0.5, 0.75, 1}, res.Params.BucketEdges)
	assert.Equal(t, MarketBollEdgeLower, res.Params.BucketEdges[1])
	assert.Equal(t, MarketBollEdgeUpper, res.Params.BucketEdges[3])
	assert.InDelta(t, MarketBollSqueezeThreshold, res.Params.SqueezeThreshold, 1e-12)
	assert.InDelta(t, MarketBollStrongBreakUpper, res.Params.StrongBreakUpper, 1e-12)
	assert.InDelta(t, MarketBollStrongBreakLower, res.Params.StrongBreakLower, 1e-12)
	assert.Equal(t, []float64{0, 0.10, 0.25, 0.50}, res.Params.BreakDepthEdges)
}

func TestPercentile(t *testing.T) {
	assert.Equal(t, float64(0), percentile(nil, 0.5))
	assert.Equal(t, 3.0, percentile([]float64{3}, 0.9))

	sorted := []float64{1, 2, 3, 4, 5}
	assert.InDelta(t, 3, percentile(sorted, 0.5), 1e-12)
	assert.InDelta(t, 1.4, percentile(sorted, 0.1), 1e-12)
	assert.InDelta(t, 4.6, percentile(sorted, 0.9), 1e-12)
	assert.InDelta(t, 1, percentile(sorted, 0), 1e-12)
	assert.InDelta(t, 5, percentile(sorted, 1), 1e-12)
}

func TestMarketBollAxis(t *testing.T) {
	calendar := make([]int, 100)
	for i := range calendar {
		calendar[i] = 20260101 + i
	}

	// 默认：末尾 N 个交易日
	axis := marketBollAxis(calendar, 0, calendar[99], 60)
	require.Len(t, axis, 60)
	assert.Equal(t, calendar[40], axis[0])
	assert.Equal(t, calendar[99], axis[59])

	// 自定义区间
	axis = marketBollAxis(calendar, calendar[80], calendar[90], 60)
	require.Len(t, axis, 11)
	assert.Equal(t, calendar[80], axis[0])

	// 超长区间截断为最近 MarketBollMaxDays 个
	long := make([]int, 400)
	for i := range long {
		long[i] = 20260101 + i
	}
	axis = marketBollAxis(long, long[0], long[399], 60)
	assert.Len(t, axis, MarketBollMaxDays)
	assert.Equal(t, long[150], axis[0])
}

func TestMarketBollQueryStart(t *testing.T) {
	calendar := make([]int, 100)
	for i := range calendar {
		calendar[i] = 20260101 + i
	}
	axis := calendar[40:]
	assert.Equal(t, calendar[40-MarketBollWarmupDays], marketBollQueryStart(calendar, axis))
	assert.Equal(t, calendar[0], marketBollQueryStart(calendar, calendar[:5])) // 预热不足回退到最早
}

func TestBuildMarketBollPool(t *testing.T) {
	stocks := []model.Stock{
		{Code: "000001", Name: "平安银行", ListingBoard: model.BoardMain},
		{Code: "300001", Name: "创业板A", ListingBoard: model.BoardChiNext},
		{Code: "688001", Name: "科创板A", ListingBoard: model.BoardStar},
		{Code: "830001", Name: "*ST北交", ListingBoard: model.BoardBSE},
		{Code: "000002", Name: "ST主板", ListingBoard: model.BoardMain, DelistDate: "2026-06-01"},
		{Code: "000003", Name: "中小板", ListingBoard: model.BoardSME},
	}

	// 默认：全部 A 股、不含 ST、保留退市股（历史回溯）
	pool, err := buildMarketBollPool(stocks, MarketBollQuery{})
	require.NoError(t, err)
	assert.Len(t, pool, 4)
	assert.NotContains(t, pool, "830001")
	assert.NotContains(t, pool, "000002")
	assert.Contains(t, pool, "000003")

	// 上一行为默认全池，实际断言：主板（含中小板）且排除 ST
	pool, err = buildMarketBollPool(stocks, MarketBollQuery{Boards: []string{model.BoardMain}})
	require.NoError(t, err)
	assert.Len(t, pool, 2)
	assert.Contains(t, pool, "000001")
	assert.Contains(t, pool, "000003") // 中小板并入主板

	// 包含 ST + 指定代码
	pool, err = buildMarketBollPool(stocks, MarketBollQuery{IncludeST: true, Codes: []string{"000002"}})
	require.NoError(t, err)
	assert.Len(t, pool, 1)
	assert.Equal(t, "2026-06-01", pool["000002"].DelistDate)
}

func TestBuildMarketBollSeries_GroupsByCode(t *testing.T) {
	rows := []db.DailyCloseRow{
		{StockCode: "000001", TradeDate: 20260105, Close: 1000},
		{StockCode: "000001", TradeDate: 20260106, Close: 1010},
		{StockCode: "000001", TradeDate: 20260107, Close: 0}, // 脏数据应丢弃
		{StockCode: "600001", TradeDate: 20260105, Close: 2000},
		{StockCode: "600001", TradeDate: 20260106, Close: 2020},
	}
	pool := map[string]marketBollStockMeta{
		"000001": {},
		"600001": {},
	}
	got := buildMarketBollSeries(rows, pool)
	require.Len(t, got, 2)
	assert.Equal(t, "000001", got[0].Code)
	assert.Len(t, got[0].Dates, 2)
	assert.Len(t, got[0].PercentB, 2)
	assert.Len(t, got[0].BBW, 2)
	assert.Equal(t, "600001", got[1].Code)
}

func TestAggregateMarketBoll(t *testing.T) {
	axis := []int{20260105, 20260106, 20260107}
	stocks := []marketBollStockSeries{
		{
			Code:     "000001",
			Dates:    axis,
			PercentB: []float64{0.9, 0.9, 1.2},
			BBW:      []float64{0.04, 0.05, 0.09},
		},
		{
			Code:     "600001",
			Dates:    []int{20260106, 20260107},
			PercentB: []float64{-0.2, 0.0},
			BBW:      []float64{0.03, 0.05},
		},
		{
			Code:       "300001",
			DelistDate: "2026-01-06",
			Dates:      []int{20260104, 20260105, 20260106, 20260107}, // 首日仅作预热
			PercentB:   []float64{0.5, 0.6, 0.6, 0.6},
			BBW:        []float64{0.02, 0.02, 0.02, 0.02},
		},
	}

	points := aggregateMarketBoll(stocks, axis, 2)
	require.Len(t, points, 3)

	// 首日：A 只有 1 根 K 线（<2）被剔除；C 带预热根、未退市可计入
	assert.Equal(t, 1, points[0].SampleCount)
	assert.Equal(t, [6]int{0, 0, 0, 1, 0, 0}, points[0].Buckets)

	// 次日：A 上轨区；C 已退市不计入、B 首根不足。
	// 前一日同样需满足最小 K 线数，故 A 在 j=1 时不参与开口扩大/新增破轨统计。
	assert.Equal(t, 1, points[1].SampleCount)
	assert.Equal(t, [6]int{0, 0, 0, 0, 1, 0}, points[1].Buckets)
	assert.Equal(t, 0, points[1].NewBreakUpper)
	assert.Equal(t, 0, points[1].ExpandingCount)
	assert.Equal(t, 0, points[1].SqueezeCount)

	// 第三日：A 新增破上轨 + B 下轨区；退市股排除
	assert.Equal(t, 2, points[2].SampleCount)
	assert.Equal(t, [6]int{0, 1, 0, 0, 0, 1}, points[2].Buckets)
	assert.Equal(t, 1, points[2].AboveMidCount)
	assert.Equal(t, 1, points[2].NewBreakUpper)
	assert.Equal(t, 1, points[2].ExpandingCount)
	assert.InDelta(t, 0.07, points[2].BBWP50, 1e-12)
	assert.InDelta(t, 0.054, points[2].BBWP10, 1e-12)
	assert.InDelta(t, 0.086, points[2].BBWP90, 1e-12)
	assert.Equal(t, 0, points[0].NewBreakLower)

	// 非挤压 / 强破轨：A 在第三日破上轨（%B=1.2 < 1.5，BBW=0.09 非挤压）
	assert.Equal(t, 1, points[2].BreakUpperNonSqueeze)
	assert.Equal(t, 0, points[2].StrongBreakUpper)
	assert.Equal(t, 0, points[2].BreakLowerNonSqueeze)
	assert.Equal(t, 0, points[2].StrongBreakLower)
	assert.Equal(t, 0, points[2].SqueezeCount)
	assert.Equal(t, 1, points[0].SqueezeCount) // C 首日 BBW=0.02

	assertMarketBollInvariants(t, points)
}

// TestAggregateMarketBoll_NonSqueezeAndStrongBreak 覆盖三条口径：
//  1. Squeeze 样本的破轨仍计入 Buckets（分母不丢），但不进非挤压 / 强破轨计数；
//  2. 强破轨阈值用严格不等号（%B=1.5 / -0.5 恰好不算）；
//  3. Buckets ⊇ 非挤压破轨 ⊇ 强破轨 的包含关系。
func TestAggregateMarketBoll_NonSqueezeAndStrongBreak(t *testing.T) {
	axis := []int{20260105, 20260106, 20260107}
	cases := []struct {
		code string
		b, w float64
	}{
		{"000001", 2.0, 0.02},  // Squeeze 破上轨：%B 分母塌缩的假信号
		{"000002", 1.2, 0.08},  // 正常破上轨
		{"000003", 1.8, 0.10},  // 强破上轨
		{"000004", 1.5, 0.09},  // 恰好在上侧阈值，严格 > 故不计强破轨
		{"000005", -1.0, 0.01}, // Squeeze 破下轨
		{"000006", -0.2, 0.06}, // 正常破下轨
		{"000007", -0.8, 0.12}, // 强破下轨
		{"000008", -0.5, 0.09}, // 恰好在下侧阈值，严格 < 故不计强破轨
		{"000009", 0.6, 0.07},  // 中上档，非破轨
	}
	stocks := make([]marketBollStockSeries, 0, len(cases))
	for _, c := range cases {
		stocks = append(stocks, marketBollStockSeries{
			Code:     c.code,
			Dates:    []int{axis[0]},
			PercentB: []float64{c.b},
			BBW:      []float64{c.w},
		})
	}

	points := aggregateMarketBoll(stocks, axis, 1)
	require.Len(t, points, 3)
	p := points[0]

	assert.Equal(t, 9, p.SampleCount)
	assert.Equal(t, [6]int{4, 0, 0, 1, 0, 4}, p.Buckets)
	assert.Equal(t, 5, p.AboveMidCount)
	assert.Equal(t, 2, p.SqueezeCount)
	assert.Equal(t, 3, p.BreakUpperNonSqueeze)
	assert.Equal(t, 3, p.BreakLowerNonSqueeze)
	assert.Equal(t, 1, p.StrongBreakUpper)
	assert.Equal(t, 1, p.StrongBreakLower)
	assert.Equal(t, 0, p.NewBreakUpper)
	assert.Equal(t, 0, p.NewBreakLower)
	assert.Equal(t, [4]int{0, 1, 1, 1}, p.BreakDepthUpper)
	assert.Equal(t, [4]int{0, 1, 1, 1}, p.BreakDepthLower)
	assertMarketBollInvariants(t, points)

	// 输出轴其余交易日无数据，所有计数必须为 0
	for _, q := range points[1:] {
		assert.Equal(t, 0, q.SampleCount)
		assert.Equal(t, [6]int{}, q.Buckets)
		assert.Equal(t, 0, q.BreakUpperNonSqueeze)
		assert.Equal(t, [4]int{}, q.BreakDepthLower)
	}
}

// TestAggregateMarketBoll_BreakDepthDistribution 验证破轨深度四档的切点归属与对称性。
// 上侧按 %B−1、下侧按 −%B 用同一组切点分档，Squeeze 样本不进任何一档。
func TestAggregateMarketBoll_BreakDepthDistribution(t *testing.T) {
	axis := []int{20260105}
	upper := []float64{1.05, 1.10, 1.11, 1.25, 1.26, 1.50, 1.51} // 期望档位 0,0,1,1,2,2,3
	lower := []float64{-0.05, -0.10, -0.11, -0.25, -0.26, -0.50, -0.51}
	cases := make([]marketBollStockSeries, 0, 17)
	add := func(b, w float64) {
		cases = append(cases, marketBollStockSeries{
			Code:     fmt.Sprintf("%06d", len(cases)+1),
			Dates:    axis,
			PercentB: []float64{b},
			BBW:      []float64{w},
		})
	}
	for _, b := range upper {
		add(b, 0.09) // 非挤压
	}
	for _, b := range lower {
		add(b, 0.09)
	}
	add(2.0, 0.02)  // Squeeze 破上轨：不进阶梯
	add(-1.0, 0.01) // Squeeze 破下轨：不进阶梯
	add(0.6, 0.07)  // 中上档：非破轨

	points := aggregateMarketBoll(cases, axis, 1)
	require.Len(t, points, 1)
	p := points[0]

	assert.Equal(t, 17, p.SampleCount)
	assert.Equal(t, [6]int{8, 0, 0, 1, 0, 8}, p.Buckets)
	assert.Equal(t, 2, p.SqueezeCount)
	assert.Equal(t, 7, p.BreakUpperNonSqueeze)
	assert.Equal(t, 7, p.BreakLowerNonSqueeze)
	assert.Equal(t, [4]int{2, 2, 2, 1}, p.BreakDepthUpper)
	assert.Equal(t, [4]int{2, 2, 2, 1}, p.BreakDepthLower)
	assert.Equal(t, 1, p.StrongBreakUpper)
	assert.Equal(t, 1, p.StrongBreakLower)
	assertMarketBollInvariants(t, points)
}

// ========== Service 全链路单测（fake 数据源） ==========

type fakeMarketBollSource struct {
	latest int
	dates  []int
	rows   []db.DailyCloseRow
	stocks []model.Stock
}

func (f *fakeMarketBollSource) LatestTradeDate() (int, error) { return f.latest, nil }

func (f *fakeMarketBollSource) TradeDates(endDate, limit int) ([]int, error) {
	var out []int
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
	allowed := make(map[string]bool, len(codes))
	for _, c := range codes {
		allowed[c] = true
	}
	var out []db.DailyCloseRow
	for _, r := range f.rows {
		if r.TradeDate < startDate || r.TradeDate > endDate {
			continue
		}
		if len(codes) > 0 && !allowed[r.StockCode] {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func (f *fakeMarketBollSource) Stocks() ([]model.Stock, error) { return f.stocks, nil }

func makeMarketBollCalendar(n int) []int {
	out := make([]int, 0, n)
	d := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for len(out) < n {
		if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
			out = append(out, d.Year()*10000+int(d.Month())*100+d.Day())
		}
		d = d.AddDate(0, 0, 1)
	}
	return out
}

func makeMarketBollRows(dates []int, codes []string) []db.DailyCloseRow {
	rows := make([]db.DailyCloseRow, 0, len(dates)*len(codes))
	for _, code := range codes { // codes 需按字典序传入，模拟 DAO 的排序
		for i, d := range dates {
			rows = append(rows, db.DailyCloseRow{
				StockCode: code,
				TradeDate: d,
				Close:     1000 + (i*7)%60, // 分
			})
		}
	}
	return rows
}

func newFakeMarketBollSource() (*fakeMarketBollSource, []int) {
	dates := makeMarketBollCalendar(100)
	codes := []string{"000001", "300001", "600001"}
	return &fakeMarketBollSource{
		latest: dates[len(dates)-1],
		dates:  dates,
		rows:   makeMarketBollRows(dates, codes),
		stocks: []model.Stock{
			{Code: "000001", Name: "平安银行", ListingBoard: model.BoardMain},
			{Code: "600001", Name: "测试A", ListingBoard: model.BoardMain},
			{Code: "300001", Name: "*ST测试", ListingBoard: model.BoardChiNext},
		},
	}, dates
}

func TestMarketBollService_Query_Default60Days(t *testing.T) {
	src, dates := newFakeMarketBollSource()
	svc := NewMarketBollServiceWithSource(src)

	res, err := svc.Query(context.Background(), MarketBollQuery{})
	require.NoError(t, err)
	require.Len(t, res.Items, MarketBollDefaultDays)
	assert.Equal(t, db.FormatTradeDate(dates[40]), res.StartDate)
	assert.Equal(t, db.FormatTradeDate(dates[99]), res.EndDate)
	assert.Equal(t, 2, res.PoolCount) // ST 股被排除
	assert.Equal(t, 20, res.Params.BollN)
	assert.Equal(t, 2, res.Params.BollK)
	assert.Equal(t, 33, res.Params.MinKlines)
	assert.Equal(t, "qfq", res.Params.Adjust)
	assert.True(t, res.Params.ExcludeST)

	for _, p := range res.Items {
		require.Equal(t, 2, p.SampleCount, "日期 %s 应有 2 只有效样本", p.Date)
		sum := 0
		for _, c := range p.Buckets {
			sum += c
		}
		assert.Equal(t, sum, p.SampleCount)
		assert.Greater(t, p.BBWP50, 0.0)
		// 样本只有 2 只时插值可能产生 1e-17 量级舍入误差，留出容差
		assert.GreaterOrEqual(t, p.BBWP90+1e-12, p.BBWP50)
		assert.GreaterOrEqual(t, p.BBWP50+1e-12, p.BBWP10)
	}
}

func TestMarketBollService_Query_CustomRangeAndPool(t *testing.T) {
	src, dates := newFakeMarketBollSource()
	svc := NewMarketBollServiceWithSource(src)

	// 自定义区间 20 个交易日
	res, err := svc.Query(context.Background(), MarketBollQuery{
		Start: db.FormatTradeDate(dates[80]),
		End:   db.FormatTradeDate(dates[99]),
	})
	require.NoError(t, err)
	require.Len(t, res.Items, 20)
	assert.Equal(t, db.FormatTradeDate(dates[80]), res.StartDate)

	// 板块 + 自定义代码过滤
	res, err = svc.Query(context.Background(), MarketBollQuery{
		Days:   10,
		Boards: []string{model.BoardMain},
		Codes:  []string{"600001"},
	})
	require.NoError(t, err)
	require.Len(t, res.Items, 10)
	assert.Equal(t, 1, res.PoolCount)
	assert.Equal(t, []string{"600001"}, res.Params.Codes)
	for _, p := range res.Items {
		assert.Equal(t, 1, p.SampleCount)
	}

	// 包含 ST 时池扩为 3
	res, err = svc.Query(context.Background(), MarketBollQuery{Days: 5, IncludeST: true})
	require.NoError(t, err)
	assert.Equal(t, 3, res.PoolCount)
	assert.False(t, res.Params.ExcludeST)
	for _, p := range res.Items {
		assert.Equal(t, 3, p.SampleCount)
	}
}

func TestMarketBollService_Query_Validation(t *testing.T) {
	src, _ := newFakeMarketBollSource()
	svc := NewMarketBollServiceWithSource(src)
	ctx := context.Background()

	_, err := svc.Query(ctx, MarketBollQuery{Days: MarketBollMaxDays + 1})
	assert.ErrorContains(t, err, "最多")

	_, err = svc.Query(ctx, MarketBollQuery{Start: "2026/01/01"})
	assert.ErrorContains(t, err, "格式错误")

	_, err = svc.Query(ctx, MarketBollQuery{Start: "2026-12-31", End: "2026-01-01"})
	assert.ErrorContains(t, err, "不能晚于")

	_, err = svc.Query(ctx, MarketBollQuery{Codes: []string{"abc"}})
	assert.ErrorContains(t, err, "6 位纯数字")

	_, err = svc.Query(ctx, MarketBollQuery{Boards: []string{"unknown"}})
	assert.ErrorContains(t, err, "不支持的板块")
}

func TestMarketBollService_Query_NoData(t *testing.T) {
	svc := NewMarketBollServiceWithSource(&fakeMarketBollSource{})
	res, err := svc.Query(context.Background(), MarketBollQuery{})
	require.NoError(t, err)
	assert.Empty(t, res.Items)
	assert.Equal(t, 0, res.PoolCount)
}

// assertMarketBollInvariants 逐行校验聚合口径的恒等式，所有聚合测试共用：
//   - sample_count = Σ六档（占比分母）
//   - Σ破轨深度阶梯 = 非挤压破轨数 ≤ 对应破轨档
//   - 阶梯末档 = 强破轨计数
func assertMarketBollInvariants(t *testing.T, points []MarketBollPoint) {
	t.Helper()
	for i, p := range points {
		sum := 0
		for _, c := range p.Buckets {
			sum += c
		}
		assert.Equal(t, sum, p.SampleCount, "第 %d 行 sample_count", i)

		upper, lower := 0, 0
		for _, c := range p.BreakDepthUpper {
			upper += c
		}
		for _, c := range p.BreakDepthLower {
			lower += c
		}
		assert.Equal(t, p.BreakUpperNonSqueeze, upper, "第 %d 行 Σ上侧深度", i)
		assert.Equal(t, p.BreakLowerNonSqueeze, lower, "第 %d 行 Σ下侧深度", i)
		assert.Equal(t, p.BreakDepthUpper[3], p.StrongBreakUpper, "第 %d 行 强破上轨", i)
		assert.Equal(t, p.BreakDepthLower[3], p.StrongBreakLower, "第 %d 行 强破下轨", i)
		assert.LessOrEqual(t, p.BreakUpperNonSqueeze, p.Buckets[5], "第 %d 行", i)
		assert.LessOrEqual(t, p.BreakLowerNonSqueeze, p.Buckets[0], "第 %d 行", i)
	}
}
