package model

import "time"

// ChartData 图表历史数据
type ChartData struct {
	SpeedUpHistory   []int64     // 上传速度历史 (bytes/s)
	SpeedDownHistory []int64     // 下载速度历史 (bytes/s)
	SpeedTimestamps  []time.Time // 速度采样时间戳（与上传/下载序列对齐）
	MemoryHistory    []int64     // 内存使用历史 (bytes)
	MemoryOSLimit    int64       // 内存系统限制 (bytes)
	ConnCountHistory []int       // 连接数历史
	MaxPoints        int         // 最大数据点数量

	up, down, memory history[int64]
	timestamps       history[time.Time]
	counts           history[int]
}

// NewChartData 创建新的图表数据
func NewChartData(maxPoints int) *ChartData {
	if maxPoints <= 0 {
		maxPoints = 60 // 默认60个数据点
	}
	return &ChartData{
		SpeedUpHistory:   []int64{},
		SpeedDownHistory: []int64{},
		SpeedTimestamps:  []time.Time{},
		MemoryHistory:    []int64{},
		ConnCountHistory: []int{},
		MaxPoints:        maxPoints,
	}
}

// AddSpeedData 添加速度数据点
func (c *ChartData) AddSpeedData(upload, download int64) {
	c.AddSpeedDataAt(upload, download, time.Now())
}

// AddSpeedDataAt 添加带时间戳的速度数据点
func (c *ChartData) AddSpeedDataAt(upload, download int64, at time.Time) {
	c.SpeedUpHistory = c.up.add(c.SpeedUpHistory, upload, c.MaxPoints)
	c.SpeedDownHistory = c.down.add(c.SpeedDownHistory, download, c.MaxPoints)
	c.SpeedTimestamps = c.timestamps.add(c.SpeedTimestamps, at, c.MaxPoints)
}

// AddMemoryData 添加内存数据点
func (c *ChartData) AddMemoryData(memory int64) {
	c.MemoryHistory = c.memory.add(c.MemoryHistory, memory, c.MaxPoints)
}

// AddMemorySample 添加内存使用与系统限制采样。
func (c *ChartData) AddMemorySample(memory, osLimit int64) {
	c.AddMemoryData(memory)
	c.MemoryOSLimit = osLimit
}

// AddConnCountData 添加连接数数据点
func (c *ChartData) AddConnCountData(count int) {
	c.ConnCountHistory = c.counts.add(c.ConnCountHistory, count, c.MaxPoints)
}

// 保持对外的时间顺序切片连续。按需扩容，窗口填满后利用尾部余量分批搬移，
// 避免每个采样点都复制整段历史，或反复分配新的底层数组。
type history[T any] []T

func (h *history[T]) add(window []T, value T, limit int) []T {
	if limit <= 0 {
		return window[:0]
	}
	if len(window) >= limit {
		window = window[len(window)-limit+1:]
	}
	if len(window) == cap(window) {
		if len(*h) <= len(window) {
			size := max(32, 2*len(window))
			if size >= limit {
				size = limit + min(64, limit/4)
			}
			*h = make([]T, size)
		}
		copy(*h, window)
		window = (*h)[:len(window)]
	}
	return append(window, value)
}
