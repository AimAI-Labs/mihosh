package rules

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidateType(t *testing.T) {
	assert.True(t, ValidateType("DOMAIN-SUFFIX"))
	assert.True(t, ValidateType("ip-cidr6"))
	assert.True(t, ValidateType("CUSTOM-RULE-1"))
	assert.False(t, ValidateType(""))
	assert.False(t, ValidateType("1INVALID"))
	assert.False(t, ValidateType("BAD_TYPE"))
}

func TestValidateFields(t *testing.T) {
	tests := []struct {
		name      string
		ruleType  string
		payload   string
		proxy     string
		noResolve bool
		wantKey   string
	}{
		{"valid domain suffix", "DOMAIN-SUFFIX", "github.com", "Proxy", false, ""},
		{"valid match empty payload", "MATCH", "", "DIRECT", false, ""},
		{"valid ip cidr6", "IP-CIDR6", "2001:db8::/32", "DIRECT", true, ""},
		{"valid port range", "DST-PORT", "80-443", "Proxy", false, ""},
		{"valid geoip", "GEOIP", "cn", "DIRECT", false, ""},
		{"valid geosite", "GEOSITE", "google_ads.v1", "REJECT", false, ""},
		{"missing payload", "DOMAIN", "", "DIRECT", false, "rules.add_err_payload"},
		{"comma injection", "DOMAIN", "a.com,b.com", "DIRECT", false, "rules.add_err_comma"},
		{"bad ip", "IP-CIDR", "not-a-cidr", "DIRECT", false, "rules.add_err_ip"},
		{"bad port", "DST-PORT", "70000", "DIRECT", false, "rules.add_err_port"},
		{"domain whitespace", "DOMAIN-KEYWORD", "bad host", "DIRECT", false, "rules.add_err_domain"},
		{"bad geoip", "GEOIP", "CHN", "DIRECT", false, "rules.add_err_geoip"},
		{"bad geosite", "GEOSITE", "-bad", "DIRECT", false, "rules.add_err_geosite"},
		{"process whitespace", "PROCESS-NAME", "my app", "DIRECT", false, "rules.add_err_process"},
		{"empty proxy", "MATCH", "", "", false, "rules.add_err_proxy"},
		{"invalid type", "BAD_TYPE", "x", "DIRECT", false, "rules.add_err_type"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			key, err := ValidateFields(tc.ruleType, tc.payload, tc.proxy, tc.noResolve)
			if tc.wantKey == "" {
				assert.NoError(t, err)
				assert.Empty(t, key)
			} else {
				assert.Error(t, err)
				assert.Equal(t, tc.wantKey, key)
			}
		})
	}
}
