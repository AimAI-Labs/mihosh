package model

// SiteTest 网站测试数据
type SiteTest struct {
	Name    string // 网站名称
	URL     string // 测试URL
	Icon    string // 显示图标（emoji或符号）
	Delay   int    // 延迟（毫秒），0表示未测试或失败
	Testing bool   // 是否正在测试
	Error   string // 错误信息（如"timeout"）
}

// SiteTestConfig persists a user-configured latency test target.
type SiteTestConfig struct {
	Name string `mapstructure:"name" yaml:"name" json:"name"`
	URL  string `mapstructure:"url" yaml:"url" json:"url"`
	Icon string `mapstructure:"icon,omitempty" yaml:"icon,omitempty" json:"icon,omitempty"`
}

// CustomUnlockProbe defines a user-configured HTTP unlock check endpoint.
type CustomUnlockProbe struct {
	Name         string `mapstructure:"name" yaml:"name" json:"name"`
	URL          string `mapstructure:"url" yaml:"url" json:"url"`
	ExpectStatus int    `mapstructure:"expect_status,omitempty" yaml:"expect_status,omitempty" json:"expect_status,omitempty"`
	MatchText    string `mapstructure:"match_text,omitempty" yaml:"match_text,omitempty" json:"match_text,omitempty"`
}

// ResolveSiteTests converts custom site configurations into SiteTest entries,
// falling back to DefaultSiteTests when none are configured.
func ResolveSiteTests(custom []SiteTestConfig) []SiteTest {
	if len(custom) == 0 {
		return DefaultSiteTests()
	}
	out := make([]SiteTest, 0, len(custom))
	for _, item := range custom {
		icon := item.Icon
		if icon == "" {
			icon = "●"
		}
		out = append(out, SiteTest{
			Name: item.Name,
			URL:  item.URL,
			Icon: icon,
		})
	}
	return out
}

// DefaultSiteTests 返回预设的网站测试列表
func DefaultSiteTests() []SiteTest {
	return []SiteTest{
		{
			Name: "Apple",
			URL:  "http://www.apple.com/library/test/success.html",
			Icon: "\ue711",
		},
		{
			Name: "GitHub",
			URL:  "http://github.com",
			Icon: "\uea84",
		},
		{
			Name: "Google",
			URL:  "http://www.gstatic.com/generate_204",
			Icon: "\uf1a0",
		},
		{
			Name: "Youtube",
			URL:  "http://www.youtube.com/generate_204",
			Icon: "\uf16a",
		},
		{
			Name: "Cloudflare",
			URL:  "http://www.cloudflare.com",
			Icon: "\uf0c2",
		},
		{
			Name: "Baidu",
			URL:  "http://www.baidu.com",
			Icon: "\uf1b0",
		},
		{
			Name: "X",
			URL:  "https://x.com",
			Icon: "\uf099",
		},
		{
			Name: "ChatGPT",
			URL:  "https://api.openai.com",
			Icon: "✿",
		},
		{
			Name: "Claude",
			URL:  "https://api.anthropic.com",
			Icon: "✶",
		},
		{
			Name: "jsDelivr",
			URL:  "https://cdn.jsdelivr.net",
			Icon: "\uf1b2",
		},
		{
			Name: "npmjs",
			URL:  "https://registry.npmjs.org",
			Icon: "\ue71e",
		},
	}
}
