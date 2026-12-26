package connections

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
)

// ConnSortField defines the sorting dimension for active and historical connections.
type ConnSortField int

const (
	ConnSortDefault ConnSortField = iota
	ConnSortSpeed
	ConnSortTraffic
	ConnSortDuration
	ConnSortStart
	connSortFieldCount
)

// ConnFilterField defines which connection attribute text queries match against.
type ConnFilterField int

const (
	ConnFilterAll ConnFilterField = iota
	ConnFilterProcess
	ConnFilterSourceIP
	ConnFilterChain
	connFilterFieldCount
)

// ConnQuery holds the complete filter + sort specification shared by rendering,
// mouse hit-testing, keyboard selection, and batch close operations.
type ConnQuery struct {
	Text     string
	Field    ConnFilterField
	Protocol string // "", "tcp", "udp"
	SortBy   ConnSortField
	SortDesc bool
}

func (q ConnQuery) HasActiveFilter() bool {
	return strings.TrimSpace(q.Text) != "" || q.Protocol != "" || q.Field != ConnFilterAll
}

// HasEffectiveFilter reports whether the query actually narrows the connection list.
func (q ConnQuery) HasEffectiveFilter() bool {
	return strings.TrimSpace(q.Text) != "" || q.Protocol != ""
}

func (q ConnQuery) HasActiveCriteria() bool {
	return q.HasActiveFilter() || q.SortBy != ConnSortDefault
}

func (f ConnSortField) Label() string {
	switch f {
	case ConnSortSpeed:
		return i18n.T("conns.sort.speed")
	case ConnSortTraffic:
		return i18n.T("conns.sort.traffic")
	case ConnSortDuration:
		return i18n.T("conns.sort.duration")
	case ConnSortStart:
		return i18n.T("conns.sort.start")
	default:
		return i18n.T("conns.sort.default")
	}
}

func (f ConnFilterField) Label() string {
	switch f {
	case ConnFilterProcess:
		return i18n.T("conns.filter.field_process")
	case ConnFilterSourceIP:
		return i18n.T("conns.filter.field_source_ip")
	case ConnFilterChain:
		return i18n.T("conns.filter.field_chain")
	default:
		return i18n.T("conns.filter.field_all")
	}
}

func (s State) currentQuery() ConnQuery {
	return ConnQuery{
		Text:     s.filterList.FilterValue(),
		Field:    s.filterField,
		Protocol: s.protoFilter,
		SortBy:   s.sortField,
		SortDesc: s.sortDesc,
	}
}

func (s State) visibleSourceConnections() []model.Connection {
	switch s.connViewMode {
	case ConnViewActive:
		visible := s.visibleConnections()
		if visible == nil {
			return nil
		}
		return visible.Connections
	case ConnViewHistory:
		return s.visibleClosedConnections()
	default:
		return nil
	}
}

// 排序和筛选仅保存源快照下标。没有条件时直接访问源切片。
type connRows struct {
	source []model.Connection
	order  []int
}

func (r connRows) Len() int {
	if r.order == nil {
		return len(r.source)
	}
	return len(r.order)
}

func (r connRows) at(i int) *model.Connection {
	if r.order != nil {
		i = r.order[i]
	}
	return &r.source[i]
}

func (s State) filteredConnections() connRows {
	return s.queryCache.results(s.visibleSourceConnections(), s.connGen, s.currentQuery(), time.Now())
}

type connQueryCache struct {
	query   ConnQuery
	first   *model.Connection
	count   int
	gen     uint64
	expires time.Time
	sorted  []int
}

func (c *connQueryCache) reset() {
	if c != nil {
		*c = connQueryCache{}
	}
}

func (c *connQueryCache) results(conns []model.Connection, gen uint64, q ConnQuery, now time.Time) connRows {
	if c == nil || len(conns) == 0 || !q.HasActiveCriteria() {
		c.reset()
		return queryConnections(conns, q, now)
	}
	if c.first == &conns[0] && c.count == len(conns) && c.gen == gen && c.query == q && (c.expires.IsZero() || now.Before(c.expires)) {
		return connRows{conns, c.sorted}
	}
	var expires time.Time
	if q.SortBy == ConnSortDuration {
		expires = now.Truncate(time.Second).Add(time.Second)
	}
	rows := queryConnections(conns, q, now)
	*c = connQueryCache{query: q, first: &conns[0], count: len(conns), gen: gen, expires: expires, sorted: rows.order}
	return rows
}

func (s State) filteredConnCount() int {
	if !s.currentQuery().HasEffectiveFilter() {
		return len(s.visibleSourceConnections())
	}
	return s.filteredConnections().Len()
}

func queryConnections(conns []model.Connection, q ConnQuery, now time.Time) connRows {
	if len(conns) == 0 || !q.HasActiveCriteria() {
		return connRows{source: conns}
	}
	order := make([]int, 0, len(conns))
	matcher := compileConnFilter(q)
	for i := range conns {
		if matcher.matches(&conns[i]) {
			order = append(order, i)
		}
	}
	if q.SortBy != ConnSortDefault && len(order) > 1 {
		// 每条记录只解析一次时间，排序时无需反复哈希或读取整条连接。
		var starts []time.Time
		var values []int64
		if q.SortBy == ConnSortStart {
			starts = make([]time.Time, len(conns))
			for _, i := range order {
				starts[i] = parseConnStart(conns[i].Start)
			}
		} else {
			values = make([]int64, len(conns))
			for _, i := range order {
				c := &conns[i]
				switch q.SortBy {
				case ConnSortSpeed:
					values[i] = c.DownloadSpeed + c.UploadSpeed
				case ConnSortTraffic:
					values[i] = c.Download + c.Upload
				case ConnSortDuration:
					values[i] = int64(durationFromConnStart(c, parseConnStart(c.Start), now))
				}
			}
		}
		slices.SortFunc(order, func(i, j int) int {
			var result int
			if starts != nil {
				result = starts[i].Compare(starts[j])
			} else {
				result = cmp.Compare(values[i], values[j])
			}
			if result == 0 {
				return i - j
			}
			if q.SortDesc {
				return -result
			}
			return result
		})
	}
	return connRows{conns, order}
}

func parseConnStart(raw string) time.Time {
	if raw == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t
	}
	return time.Time{}
}

func durationFromConnStart(conn *model.Connection, start, now time.Time) time.Duration {
	if start.IsZero() {
		return 0
	}
	end := now
	if !conn.ClosedAt.IsZero() {
		end = conn.ClosedAt
	}
	d := end.Sub(start)
	if d < 0 {
		return 0
	}
	return d
}

type connFilterTerm struct {
	field    ConnFilterField
	text     string
	protocol bool
}

type connFilter struct {
	protocol string
	terms    []connFilterTerm
}

// 没有结构化前缀时保留整句（包括中间的空格）。有前缀时各项按 AND 匹配。
func compileConnFilter(q ConnQuery) connFilter {
	f := connFilter{protocol: q.Protocol}
	text := strings.ToLower(strings.TrimSpace(q.Text))
	if text == "" {
		return f
	}
	structured := false
	for tok := range strings.FieldsSeq(text) {
		term := connFilterTerm{field: q.Field, text: tok}
		if p, v, ok := strings.Cut(tok, ":"); ok {
			switch p {
			case "proc", "process":
				term.field = ConnFilterProcess
			case "src", "ip", "source":
				term.field = ConnFilterSourceIP
			case "proto", "protocol", "net":
				term.protocol = true
			case "chain", "proxy":
				term.field = ConnFilterChain
			default:
				f.terms = append(f.terms, term)
				continue
			}
			structured = true
			if v == "" {
				continue
			}
			term.text = v
		}
		f.terms = append(f.terms, term)
	}
	if !structured {
		f.terms = []connFilterTerm{{field: q.Field, text: text}}
	}
	return f
}

func (f connFilter) matches(conn *model.Connection) bool {
	if f.protocol != "" && !strings.EqualFold(conn.Metadata.Network, f.protocol) {
		return false
	}
	for _, term := range f.terms {
		if term.protocol {
			if !strings.EqualFold(conn.Metadata.Network, term.text) {
				return false
			}
		} else if !matchConnField(conn, term.field, term.text) {
			return false
		}
	}
	return true
}

func matchConnField(conn *model.Connection, field ConnFilterField, filter string) bool {
	if filter == "" {
		return true
	}
	switch field {
	case ConnFilterProcess:
		return common.ContainsLower(conn.Metadata.Process, filter) ||
			common.ContainsLower(conn.Metadata.ProcessPath, filter)
	case ConnFilterSourceIP:
		return common.ContainsLower(conn.Metadata.SourceIP, filter)
	case ConnFilterChain:
		if len(conn.Chains) == 0 {
			return strings.Contains("direct", filter)
		}
		return containsAnyLower(conn.Chains, filter)
	default:
		return connMatchesFilter(conn, filter)
	}
}

// connMatchesFilter 检查连接是否匹配通用过滤词（涵盖主机、目标/来源 IP、进程、协议、规则和代理链）
func connMatchesFilter(conn *model.Connection, filter string) bool {
	if filter == "" {
		return true
	}
	if common.ContainsLower(conn.Metadata.Host, filter) ||
		common.ContainsLower(conn.Rule, filter) ||
		common.ContainsLower(conn.RulePayload, filter) ||
		common.ContainsLower(conn.Metadata.DestinationIP, filter) ||
		common.ContainsLower(conn.Metadata.SourceIP, filter) ||
		common.ContainsLower(conn.Metadata.Process, filter) ||
		common.ContainsLower(conn.Metadata.ProcessPath, filter) ||
		common.ContainsLower(conn.Metadata.Network, filter) {
		return true
	}
	if len(conn.Chains) == 0 && strings.Contains("direct", filter) {
		return true
	}
	return containsAnyLower(conn.Chains, filter)
}
