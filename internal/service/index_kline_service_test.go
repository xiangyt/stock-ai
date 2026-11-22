package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"stock-ai/internal/adapter"
)

func TestIndexNames_IncludesCSIAll(t *testing.T) {
	assert.Equal(t, "中证全指", indexNames[adapter.IndexCSIAll])
	assert.Len(t, indexNames, 5, "原 4 个指数 + 中证全指")
}

func TestIndexDataSource(t *testing.T) {
	assert.Equal(t, indexSourceEastMoney, indexDataSource(adapter.IndexCSIAll))
	for _, code := range []string{
		adapter.IndexSH000001, adapter.IndexSZ399001,
		adapter.IndexHS300, adapter.IndexSH399006,
	} {
		assert.Equal(t, indexSourceTHS, indexDataSource(code), "指数 %s", code)
	}
}

// fakeFetcher 记录调用并返回固定日线，避免在单测中访问外网。
type fakeFetcher struct {
	called int
	code   string
	start  time.Time
	end    time.Time
	err    error
}

func (f *fakeFetcher) fetch(_ context.Context, code string, start, end time.Time) ([]adapter.StockPriceDaily, error) {
	f.called++
	f.code, f.start, f.end = code, start, end
	if f.err != nil {
		return nil, f.err
	}
	return []adapter.StockPriceDaily{
		{Code: code, Date: "2026-01-06", Open: 100050, High: 101000, Low: 99000, Close: 100500},
		{Code: code, Date: "2026-01-05", Open: 99000, High: 100000, Low: 98000, Close: 99500},
		{Code: code, Date: "2026-01-07", Open: 0, High: 0, Low: 0, Close: 0}, // Close<=0 应被过滤
	}, nil
}

func TestIndexKLineService_Daily_RoutesByCode(t *testing.T) {
	cases := []struct {
		code     string
		wantName string
		wantTHS  int
		wantEM   int
	}{
		{adapter.IndexCSIAll, "中证全指", 0, 1},
		{adapter.IndexSH000001, "上证指数", 1, 0},
		{adapter.IndexHS300, "沪深300", 1, 0},
	}
	for _, c := range cases {
		thsFake, emFake := &fakeFetcher{}, &fakeFetcher{}
		svc := newIndexKLineServiceWithFetchers(thsFake.fetch, emFake.fetch)
		res, err := svc.Daily(context.Background(), c.code, "2026-01-01", "2026-01-31")
		require.NoError(t, err, "指数 %s", c.code)

		assert.Equal(t, c.code, res.Code)
		assert.Equal(t, c.wantName, res.Name)
		assert.Equal(t, c.wantTHS, thsFake.called, "指数 %s ths 调用次数", c.code)
		assert.Equal(t, c.wantEM, emFake.called, "指数 %s eastmoney 调用次数", c.code)

		// 分 → 元、按日期升序、过滤 Close<=0
		require.Len(t, res.Items, 2)
		assert.Equal(t, "2026-01-05", res.Items[0].Date)
		assert.Equal(t, "2026-01-06", res.Items[1].Date)
		assert.InDelta(t, 995.00, res.Items[0].Close, 1e-9)
		assert.InDelta(t, 1000.50, res.Items[1].Open, 1e-9)
	}
}

func TestIndexKLineService_Daily_DefaultCodeAndValidation(t *testing.T) {
	thsFake, emFake := &fakeFetcher{}, &fakeFetcher{}
	svc := newIndexKLineServiceWithFetchers(thsFake.fetch, emFake.fetch)

	// 空 code 回落到上证指数
	res, err := svc.Daily(context.Background(), "", "2026-01-01", "2026-01-31")
	require.NoError(t, err)
	assert.Equal(t, adapter.IndexSH000001, res.Code)
	assert.Equal(t, 1, thsFake.called)
	assert.Equal(t, 0, emFake.called)

	// 非法代码、日期格式、倒序区间都应在请求前被拒绝
	before := thsFake.called + emFake.called
	for _, c := range []struct{ code, start, end string }{
		{"999999", "2026-01-01", "2026-01-31"},
		{adapter.IndexCSIAll, "2026/01/01", "2026-01-31"},
		{adapter.IndexCSIAll, "2026-02-01", "2026-01-01"},
	} {
		_, err := svc.Daily(context.Background(), c.code, c.start, c.end)
		assert.Error(t, err, "%+v", c)
	}
	assert.Equal(t, before, thsFake.called+emFake.called, "校验失败不应调用数据源")
}

func TestIndexKLineService_Daily_FetcherError(t *testing.T) {
	thsFake := &fakeFetcher{}
	emFake := &fakeFetcher{err: errors.New("upstream 502")}
	svc := newIndexKLineServiceWithFetchers(thsFake.fetch, emFake.fetch)

	_, err := svc.Daily(context.Background(), adapter.IndexCSIAll, "2026-01-01", "2026-01-31")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "中证全指")
	assert.Contains(t, err.Error(), "upstream 502")
	assert.Equal(t, 0, thsFake.called, "中证全指不应回落到 ths")
}
