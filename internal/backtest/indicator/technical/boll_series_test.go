package technical

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"stock-ai/internal/model"
)

// assertFloatSeriesEqual 逐点比较序列，允许双方同时为 NaN（带宽非正处的 %B）。
func assertFloatSeriesEqual(t *testing.T, want, got []float64) {
	t.Helper()
	require.Len(t, got, len(want))
	for i := range want {
		if math.IsNaN(want[i]) || math.IsNaN(got[i]) {
			assert.True(t, math.IsNaN(want[i]) && math.IsNaN(got[i]), "idx %d NaN 不一致", i)
			continue
		}
		assert.InDelta(t, want[i], got[i], 1e-12, "idx %d", i)
	}
}

// TestBuildBOLLSeries_MatchesBuildBOLL 验证抽出后的公共函数与原信号入口完全等价，
// 保证「全市场宏观统计」与「选股 BOLL 信号」使用同一套 %B / BBW 口径。
func TestBuildBOLLSeries_MatchesBuildBOLL(t *testing.T) {
	closesCent := make([]int, 40)
	for i := range closesCent {
		closesCent[i] = 1000 + i*7 + (i%5)*3 // 单位：分，oldest-first
	}

	// buildBOLL 要求 klines[0] = 最新
	klines := make([]*model.DailyKline, len(closesCent))
	closesYuan := make([]float64, len(closesCent))
	for i, c := range closesCent {
		klines[len(closesCent)-1-i] = &model.DailyKline{Close: c}
		closesYuan[i] = float64(c) / 100.0
	}

	got := buildBOLL(klines)
	want := BuildBOLLSeries(closesYuan, BollDefaultN, BollDefaultK)

	require.Len(t, got.ClosePrice, len(closesCent))
	assertFloatSeriesEqual(t, want.MB, got.MB)
	assertFloatSeriesEqual(t, want.UP, got.UP)
	assertFloatSeriesEqual(t, want.DN, got.DN)
	assertFloatSeriesEqual(t, want.PercentB, got.PercentB)
	assertFloatSeriesEqual(t, want.BandWidth, got.BandWidth)
	assertFloatSeriesEqual(t, closesYuan, got.ClosePrice)
}

// TestBuildBOLLSeries_ConstantPrices 常量序列 STD=0：上下轨与中轨重合，
// %B 因带宽非正记为 NaN，BBW=0。
func TestBuildBOLLSeries_ConstantPrices(t *testing.T) {
	closes := []float64{10, 10, 10, 10, 10}
	r := BuildBOLLSeries(closes, 3, 2)

	assert.InDelta(t, 10, r.MB[4], 1e-12)
	assert.InDelta(t, 10, r.UP[4], 1e-12)
	assert.InDelta(t, 10, r.DN[4], 1e-12)
	assert.True(t, math.IsNaN(r.PercentB[4]), "带宽为 0 时 %B 应为 NaN")
	assert.InDelta(t, 0, r.BandWidth[4], 1e-12)
}

// TestBuildBOLLSeries_LinearPrices 线性序列手算校验（n=3, k=2）。
// 等间距窗口内 close−MB = 1、STD = sqrt(2/3)，
// 故 %B = 0.5 + 1/(2·k·STD)，BBW = 2·k·STD/MB。
func TestBuildBOLLSeries_LinearPrices(t *testing.T) {
	closes := []float64{1, 2, 3, 4, 5}
	r := BuildBOLLSeries(closes, 3, 2)

	std := math.Sqrt(2.0 / 3.0)
	spread := 2 * 2 * std // 2·k·STD
	assert.InDelta(t, 4, r.MB[4], 1e-12)
	assert.InDelta(t, 4+spread/2, r.UP[4], 1e-12)
	assert.InDelta(t, 4-spread/2, r.DN[4], 1e-12)
	assert.InDelta(t, 0.5+1/spread, r.PercentB[4], 1e-12)
	assert.InDelta(t, spread/4, r.BandWidth[4], 1e-12)
}

// TestBuildBOLLSeries_DefaultParamsFallback n/k 非法时回退到默认 20/2。
func TestBuildBOLLSeries_DefaultParamsFallback(t *testing.T) {
	closes := make([]float64, 35)
	for i := range closes {
		closes[i] = 20 + float64(i%7)
	}
	got := BuildBOLLSeries(closes, 0, 0)
	want := BuildBOLLSeries(closes, BollDefaultN, BollDefaultK)

	assertFloatSeriesEqual(t, want.MB, got.MB)
	assertFloatSeriesEqual(t, want.PercentB, got.PercentB)
	assertFloatSeriesEqual(t, want.BandWidth, got.BandWidth)
}

// TestBuildBOLLSeries_ShortSeries 短序列不 panic，且所有序列与入参等长。
func TestBuildBOLLSeries_ShortSeries(t *testing.T) {
	r := BuildBOLLSeries([]float64{12.5}, BollDefaultN, BollDefaultK)
	assert.Len(t, r.MB, 1)
	assert.Len(t, r.UP, 1)
	assert.Len(t, r.DN, 1)
	assert.Len(t, r.PercentB, 1)
	assert.Len(t, r.BandWidth, 1)
	assert.InDelta(t, 12.5, r.MB[0], 1e-12)
}
