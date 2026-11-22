package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"stock-ai/internal/db"
	"stock-ai/internal/model"
	"stock-ai/internal/service"
)

// stubMarketBollSource 实现 service.MarketBollDataSource，不依赖真实 DB
type stubMarketBollSource struct {
	latest int
	dates  []int
	rows   []db.DailyCloseRow
	stocks []model.Stock
}

func (s *stubMarketBollSource) LatestTradeDate() (int, error) { return s.latest, nil }

func (s *stubMarketBollSource) TradeDates(endDate, limit int) ([]int, error) {
	out := make([]int, 0, len(s.dates))
	for _, d := range s.dates {
		if endDate <= 0 || d <= endDate {
			out = append(out, d)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}

func (s *stubMarketBollSource) CloseSeries(startDate, endDate int, codes []string) ([]db.DailyCloseRow, error) {
	allowed := make(map[string]bool, len(codes))
	for _, c := range codes {
		allowed[c] = true
	}
	out := make([]db.DailyCloseRow, 0, len(s.rows))
	for _, r := range s.rows {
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

func (s *stubMarketBollSource) Stocks() ([]model.Stock, error) { return s.stocks, nil }

func newStubMarketBollSource() *stubMarketBollSource {
	dates := make([]int, 0, 100)
	d := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for len(dates) < 100 {
		if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
			dates = append(dates, d.Year()*10000+int(d.Month())*100+d.Day())
		}
		d = d.AddDate(0, 0, 1)
	}
	rows := make([]db.DailyCloseRow, 0, len(dates)*2)
	for _, code := range []string{"000001", "600001"} {
		for i, date := range dates {
			rows = append(rows, db.DailyCloseRow{
				StockCode: code, TradeDate: date, Close: 1000 + (i*7)%60,
			})
		}
	}
	return &stubMarketBollSource{
		latest: dates[len(dates)-1],
		dates:  dates,
		rows:   rows,
		stocks: []model.Stock{
			{Code: "000001", Name: "平安银行", ListingBoard: model.BoardMain},
			{Code: "600001", Name: "测试A", ListingBoard: model.BoardMain},
		},
	}
}

func newMarketBollTestRouter() (*gin.Engine, *service.MarketBollService) {
	gin.SetMode(gin.TestMode)
	svc := service.NewMarketBollServiceWithSource(newStubMarketBollSource())
	r := gin.New()
	r.GET("/api/v1/market-boll", NewMarketBollHandlerWithService(svc).Query)
	return r, svc
}

func doMarketBollGet(r *gin.Engine, target string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	r.ServeHTTP(w, req)
	return w
}

func TestMarketBollHandler_Query_OK(t *testing.T) {
	r, _ := newMarketBollTestRouter()
	w := doMarketBollGet(r, "/api/v1/market-boll?days=10&boards=main&codes=000001&include_st=true")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	var resp struct {
		Data struct {
			PoolCount int `json:"pool_count"`
			Params    struct {
				Boards           []string  `json:"boards"`
				Codes            []string  `json:"codes"`
				ExcludeST        bool      `json:"exclude_st"`
				Adjust           string    `json:"adjust"`
				BucketEdges      []float64 `json:"bucket_edges"`
				SqueezeThreshold float64   `json:"squeeze_threshold"`
				BreakDepthEdges  []float64 `json:"break_depth_edges"`
			} `json:"params"`
			Items []struct {
				Date                 string `json:"date"`
				SampleCount          int    `json:"sample_count"`
				Buckets              [6]int `json:"buckets"`
				BreakUpperNonSqueeze int    `json:"break_upper_nonsqueeze"`
				BreakLowerNonSqueeze int    `json:"break_lower_nonsqueeze"`
				StrongBreakUpper     int    `json:"strong_break_upper"`
				StrongBreakLower     int    `json:"strong_break_lower"`
				BreakDepthUpper      [4]int `json:"break_depth_upper"`
				BreakDepthLower      [4]int `json:"break_depth_lower"`
			} `json:"items"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Len(t, resp.Data.Items, 10)
	assert.Equal(t, 1, resp.Data.PoolCount)
	assert.Equal(t, []string{"000001"}, resp.Data.Params.Codes)
	assert.Equal(t, []string{"main"}, resp.Data.Params.Boards)
	assert.False(t, resp.Data.Params.ExcludeST)
	assert.Equal(t, "qfq", resp.Data.Params.Adjust)
	assert.Equal(t, []float64{0, 0.25, 0.5, 0.75, 1}, resp.Data.Params.BucketEdges)
	assert.Equal(t, []float64{0, 0.10, 0.25, 0.50}, resp.Data.Params.BreakDepthEdges)
	assert.InDelta(t, 0.05, resp.Data.Params.SqueezeThreshold, 1e-12)
	for _, item := range resp.Data.Items {
		assert.NotEmpty(t, item.Date)
		assert.Equal(t, 1, item.SampleCount)
		assert.Equal(t, 1, item.Buckets[0]+item.Buckets[1]+item.Buckets[2]+
			item.Buckets[3]+item.Buckets[4]+item.Buckets[5])
		assert.Equal(t, item.BreakUpperNonSqueeze,
			item.BreakDepthUpper[0]+item.BreakDepthUpper[1]+item.BreakDepthUpper[2]+item.BreakDepthUpper[3])
		assert.Equal(t, item.BreakLowerNonSqueeze,
			item.BreakDepthLower[0]+item.BreakDepthLower[1]+item.BreakDepthLower[2]+item.BreakDepthLower[3])
		assert.Equal(t, item.BreakDepthUpper[3], item.StrongBreakUpper)
		assert.Equal(t, item.BreakDepthLower[3], item.StrongBreakLower)
		assert.LessOrEqual(t, item.BreakUpperNonSqueeze, item.Buckets[5])
		assert.LessOrEqual(t, item.BreakLowerNonSqueeze, item.Buckets[0])
	}
}

func TestMarketBollHandler_Query_DefaultParams(t *testing.T) {
	r, _ := newMarketBollTestRouter()
	w := doMarketBollGet(r, "/api/v1/market-boll")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	var resp struct {
		Data struct {
			Items []json.RawMessage `json:"items"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Len(t, resp.Data.Items, 60) // 默认近 60 交易日
}

func TestMarketBollHandler_Query_BadParams(t *testing.T) {
	r, _ := newMarketBollTestRouter()
	cases := []struct {
		query string
		msg   string
	}{
		{"?days=abc", "days 必须为正整数"},
		{"?include_st=maybe", "include_st 必须为 true/false"},
		{"?boards=unknown", "不支持的板块"},
		{"?codes=abc", "6 位纯数字"},
	}
	for _, c := range cases {
		w := doMarketBollGet(r, "/api/v1/market-boll"+c.query)
		assert.Equal(t, http.StatusBadRequest, w.Code, c.query)
		assert.Contains(t, w.Body.String(), c.msg, c.query)
	}
}
