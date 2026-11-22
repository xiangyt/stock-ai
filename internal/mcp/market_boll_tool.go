package mcp

import (
	"context"
	"strconv"
	"strings"

	"stock-ai/internal/service"

	gomcp "github.com/mark3labs/mcp-go/mcp"
)

// ========== 全市场 BOLL 宏观全景 ==========
//
// 与持仓/策略工具不同，本工具只读全市场公开聚合数据，不涉及任何用户私有数据，
// 因此不需要 wework_id 身份解析。
//
// 输出面向 LLM 做了压缩：
//   - 逐日时序用「列名 + 紧凑数组」而非 60~250 个完整对象，长区间可显著减少 token 消耗；
//   - 最后一个交易日单独给出完整明细（六档、非挤压破轨、深度阶梯、BBW 分位数、区间分位）；
//   - 口径阈值直接复用 service.MarketBollParams 回显，避免在 MCP 侧再硬编码一份。

// marketBollSeriesColumns 紧凑时序数组的列定义（顺序与 buildMarketBollSeriesRows 一致）。
var marketBollSeriesColumns = []string{
	"date",            // YYYY-MM-DD
	"above_mid_pct",   // 站上中轨（%B>0.5）占比，核心市场宽度指标
	"break_upper_pct", // 破上轨占比
	"break_lower_pct", // 破下轨占比
	"bbw_p50",         // BBW 横截面中位数，代表市场波动率
	"squeeze_pct",     // 波动率挤压（BBW < 阈值）占比
	"sample_count",    // 当日有效样本数，所有占比的分母
}

// newGetMarketBollTool 全市场 BOLL 宏观趋势查询工具。
func newGetMarketBollTool() gomcp.Tool {
	return gomcp.NewTool("get_market_boll",
		gomcp.WithDescription(
			"查询 A 股全市场 BOLL 宏观全景：逐交易日的 %B 六档占比、站上中轨占比、破上/下轨家数（含非挤压与强破轨口径）、BBW 波动率分位数。"+
				"基于前复权日K、固定 BOLL(20,2)，K线不足 33 根或已退市的股票不计入当日样本。"+
				"above_mid_pct（站上中轨占比）是最核心的市场宽度读数，0~100；bbw_p50 反映市场波动率高低。"+
				"默认最近 60 个交易日，最多 250；可用 start/end 指定区间，也可用 boards/codes 限定股票池。"+
				"这是全市场公开聚合数据，不需要 wework_id。全市场扫描计算较重，请避免高频调用。"),
		gomcp.WithNumber("days", gomcp.Description("观察交易日数，默认 60，最大 250；传了 start 时按区间优先")),
		gomcp.WithString("start", gomcp.Description("起始日期 YYYY-MM-DD，与 end 一起构成自定义区间（非交易日会按交易日历裁剪）")),
		gomcp.WithString("end", gomcp.Description("结束日期 YYYY-MM-DD，缺省为最新交易日")),
		gomcp.WithString("boards", gomcp.Description("板块白名单，逗号分隔：main/chinext/star/bse，空=全部 A 股")),
		gomcp.WithString("codes", gomcp.Description("自定义股票代码，逗号分隔（6位数字），空=全部")),
		gomcp.WithBoolean("include_st", gomcp.Description("是否包含 ST 股，默认 false（按当前股票简称判断）")),
		gomcp.WithNumber("max_points", gomcp.Description("时序明细最多返回多少个交易日，0=全部（默认）；长区间建议设 20~60，超出的部分保留最近的数据")),
	)
}

// handleGetMarketBoll 调用 MarketBollService 并返回紧凑 JSON。
func (s *StockMCPServer) handleGetMarketBoll(ctx context.Context, req gomcp.CallToolRequest) (*gomcp.CallToolResult, error) {
	if s.marketBoll == nil {
		return gomcp.NewToolResultError("BOLL 全景能力未启用：服务端未初始化 MarketBollService"), nil
	}

	q, maxPoints := buildMarketBollQuery(req)
	result, err := s.marketBoll.Query(ctx, q)
	if err != nil {
		return gomcp.NewToolResultError("查询市场 BOLL 全景失败: " + err.Error()), nil
	}
	return jsonResult(buildMarketBollPayload(result, maxPoints))
}

// buildMarketBollQuery 解析 MCP 入参。参数校验（日期格式、代码、板块、窗口上限）由 service.Query 统一负责。
func buildMarketBollQuery(req gomcp.CallToolRequest) (service.MarketBollQuery, int) {
	q := service.MarketBollQuery{
		Start:     strings.TrimSpace(req.GetString("start", "")),
		End:       strings.TrimSpace(req.GetString("end", "")),
		Days:      req.GetInt("days", 0),
		Boards:    splitCSVArg(req.GetString("boards", "")),
		Codes:     splitCSVArg(req.GetString("codes", "")),
		IncludeST: req.GetBool("include_st", false),
	}
	maxPoints := req.GetInt("max_points", 0)
	if maxPoints < 0 {
		maxPoints = 0
	}
	return q, maxPoints
}

// splitCSVArg 解析逗号分隔参数，去空白与空项；空串返回 nil。
func splitCSVArg(s string) []string {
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
	if len(out) == 0 {
		return nil
	}
	return out
}

// ============================================================================
//  输出结构
// ============================================================================

// marketBollRange 实际生效的查询区间
type marketBollRange struct {
	Start       string `json:"start"`
	End         string `json:"end"`
	TradingDays int    `json:"trading_days"`
	PoolCount   int    `json:"pool_count"`
}

// marketBollBreak 单侧破轨的可信口径：
// All 是全样本破轨家数，NonSqueeze 剔除 Squeeze 假破轨，Strong 是深度阶梯末档，Depth 是 4 档超轨幅度分布。
type marketBollBreak struct {
	All        int    `json:"all"`
	NonSqueeze int    `json:"non_squeeze"`
	Strong     int    `json:"strong"`
	Depth      [4]int `json:"depth"`
}

// marketBollPercentile 最新读数在本次查询区间内的分位（0~100），纯统计、不含择时判断。
type marketBollPercentile struct {
	AboveMidPct   float64 `json:"above_mid_pct"`
	BBWP50        float64 `json:"bbw_p50"`
	BreakUpperPct float64 `json:"break_upper_pct"`
	BreakLowerPct float64 `json:"break_lower_pct"`
}

// marketBollLatest 最后一个交易日的完整横截面明细
type marketBollLatest struct {
	Date              string               `json:"date"`
	SampleCount       int                  `json:"sample_count"`
	AboveMidCount     int                  `json:"above_mid_count"`
	AboveMidPct       float64              `json:"above_mid_pct"`
	BucketsCount      [6]int               `json:"buckets_count"`
	BucketsPct        [6]float64           `json:"buckets_pct"`
	BreakUpper        marketBollBreak      `json:"break_upper"`
	BreakLower        marketBollBreak      `json:"break_lower"`
	NewBreakUpper     int                  `json:"new_break_upper"`
	NewBreakLower     int                  `json:"new_break_lower"`
	ExpandingPct      float64              `json:"expanding_pct"`
	SqueezePct        float64              `json:"squeeze_pct"`
	BBWP10            float64              `json:"bbw_p10"`
	BBWP25            float64              `json:"bbw_p25"`
	BBWP50            float64              `json:"bbw_p50"`
	BBWP75            float64              `json:"bbw_p75"`
	BBWP90            float64              `json:"bbw_p90"`
	PercentileInRange marketBollPercentile `json:"percentile_in_range"`
}

// marketBollPayload MCP 返回体
type marketBollPayload struct {
	Range          marketBollRange          `json:"range"`
	Params         service.MarketBollParams `json:"params"`
	SeriesColumns  []string                 `json:"series_columns"`
	Series         [][]any                  `json:"series"`
	SeriesReturned int                      `json:"series_returned"`
	SeriesTotal    int                      `json:"series_total"`
	Latest         *marketBollLatest        `json:"latest,omitempty"`
	Notes          []string                 `json:"notes"`
}

// buildMarketBollPayload 把 service 结果转换为 LLM 友好的紧凑结构。
func buildMarketBollPayload(res *service.MarketBollResult, maxPoints int) marketBollPayload {
	items := res.Items
	payload := marketBollPayload{
		Range: marketBollRange{
			Start:       res.StartDate,
			End:         res.EndDate,
			TradingDays: len(items),
			PoolCount:   res.PoolCount,
		},
		Params:        res.Params,
		SeriesColumns: marketBollSeriesColumns,
		Series:        make([][]any, 0, len(items)),
		SeriesTotal:   len(items),
		Notes: []string{
			"所有 *_pct 字段单位为 %，分母为当日有效样本数（K线不足 33 根、当日无数据、已退市均不纳入）。",
			"buckets 六档顺序为 破下轨 / 下轨区 / 中下 / 中上 / 上轨区 / 破上轨，切点见 params.bucket_edges。",
			"break_upper/lower.depth 为非挤压破轨按超轨幅度分 4 档（轻度/中度/重度/极端），切点见 params.break_depth_edges；strong 即末档。",
			"percentile_in_range 是最新读数在本次查询区间内的分位，不是全历史分位。",
			"数据为前复权日K、固定 BOLL(20,2)；ST 按当前股票简称判断，历史戴帽/摘帽存在近似。",
		},
	}

	// 时序起点：max_points > 0 时只保留最近 N 个交易日（latest 仍取全区间最后一日）
	start := 0
	if maxPoints > 0 && len(items) > maxPoints {
		start = len(items) - maxPoints
	}
	for _, p := range items[start:] {
		payload.Series = append(payload.Series, []any{
			p.Date,
			pctOf(p.AboveMidCount, p.SampleCount),
			pctOf(p.Buckets[5], p.SampleCount),
			pctOf(p.Buckets[0], p.SampleCount),
			round(p.BBWP50, 4),
			pctOf(p.SqueezeCount, p.SampleCount),
			p.SampleCount,
		})
	}
	payload.SeriesReturned = len(payload.Series)
	if start > 0 {
		payload.Notes = append(payload.Notes,
			"series 已按 max_points 截断，仅保留最近 "+strconv.Itoa(payload.SeriesReturned)+" 个交易日；series_total 为区间全部交易日数。")
	}

	if len(items) == 0 {
		return payload
	}

	last := items[len(items)-1]
	latest := &marketBollLatest{
		Date:          last.Date,
		SampleCount:   last.SampleCount,
		AboveMidCount: last.AboveMidCount,
		AboveMidPct:   pctOf(last.AboveMidCount, last.SampleCount),
		BreakUpper: marketBollBreak{
			All:        last.Buckets[5],
			NonSqueeze: last.BreakUpperNonSqueeze,
			Strong:     last.StrongBreakUpper,
			Depth:      last.BreakDepthUpper,
		},
		BreakLower: marketBollBreak{
			All:        last.Buckets[0],
			NonSqueeze: last.BreakLowerNonSqueeze,
			Strong:     last.StrongBreakLower,
			Depth:      last.BreakDepthLower,
		},
		NewBreakUpper: last.NewBreakUpper,
		NewBreakLower: last.NewBreakLower,
		ExpandingPct:  pctOf(last.ExpandingCount, last.SampleCount),
		SqueezePct:    pctOf(last.SqueezeCount, last.SampleCount),
		BBWP10:        round(last.BBWP10, 4),
		BBWP25:        round(last.BBWP25, 4),
		BBWP50:        round(last.BBWP50, 4),
		BBWP75:        round(last.BBWP75, 4),
		BBWP90:        round(last.BBWP90, 4),
	}
	for i := range last.Buckets {
		latest.BucketsCount[i] = last.Buckets[i]
		latest.BucketsPct[i] = pctOf(last.Buckets[i], last.SampleCount)
	}

	// 区间分位仅基于有效样本日（sample_count > 0），避免空数据日拉低分位
	aboveVals, bbwVals, buVals, blVals := make([]float64, 0, len(items)),
		make([]float64, 0, len(items)), make([]float64, 0, len(items)), make([]float64, 0, len(items))
	for _, p := range items {
		if p.SampleCount <= 0 {
			continue
		}
		aboveVals = append(aboveVals, pctOf(p.AboveMidCount, p.SampleCount))
		bbwVals = append(bbwVals, p.BBWP50)
		buVals = append(buVals, pctOf(p.Buckets[5], p.SampleCount))
		blVals = append(blVals, pctOf(p.Buckets[0], p.SampleCount))
	}
	latest.PercentileInRange = marketBollPercentile{
		AboveMidPct:   rankPct(aboveVals, latest.AboveMidPct),
		BBWP50:        rankPct(bbwVals, last.BBWP50),
		BreakUpperPct: rankPct(buVals, pctOf(last.Buckets[5], last.SampleCount)),
		BreakLowerPct: rankPct(blVals, pctOf(last.Buckets[0], last.SampleCount)),
	}

	payload.Latest = latest
	return payload
}

// pctOf 家数转百分比（保留 2 位），分母为 0 时返回 0。
func pctOf(part, total int) float64 {
	if total <= 0 {
		return 0
	}
	return round(float64(part)/float64(total)*100, 2)
}

// rankPct 计算 x 在 values 中的「小于等于占比」分位（0~100，保留 1 位）。
func rankPct(values []float64, x float64) float64 {
	if len(values) == 0 {
		return 0
	}
	n := 0
	for _, v := range values {
		if v <= x {
			n++
		}
	}
	return round(float64(n)/float64(len(values))*100, 1)
}
