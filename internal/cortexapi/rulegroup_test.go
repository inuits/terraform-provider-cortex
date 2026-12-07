package cortexapi

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func mustParse(t *testing.T, s string) *RuleGroup {
	t.Helper()
	rg, err := ParseRuleGroup(s)
	require.NoError(t, err)
	return rg
}

func TestParseRuleGroup(t *testing.T) {
	_, err := ParseRuleGroup("rules: []")
	require.EqualError(t, err, "invalid rule group: name is required")

	_, err = ParseRuleGroup("name: [")
	require.Error(t, err)

	_, err = ParseRuleGroup("name: x\nrules:\n- alert: a\n  labels: [1, 2]")
	require.Error(t, err)

	rg := mustParse(t, "name: x\nrules:\n- alert: a\n  expr: up == 0\n  labels:\n    page: true\n    n: 1")
	require.Equal(t, "x", rg.Name)
	require.Equal(t, scalarMap{"page": "true", "n": "1"}, rg.Rules[0].Labels)
}

func TestEqualRuleGroups(t *testing.T) {
	base := `name: g
interval: 1m
rules:
- alert: A
  expr: up == 0
  for: 1h
  labels:
    severity: critical
    page: "true"
  annotations:
    summary: down`

	tests := []struct {
		name  string
		other string
		equal bool
	}{
		{"identical", base, true},
		{"formatting and quoting", `name: "g"
interval: '1m'
rules:
  - alert: 'A'
    expr: "up == 0"
    for: 1h
    labels: {severity: critical, page: true}
    annotations:
      summary: down`, true},
		{"durations in other units", `name: g
interval: 60s
rules:
- alert: A
  expr: up == 0
  for: 60m
  labels:
    severity: critical
    page: "true"
  annotations:
    summary: down`, true},
		{"extra rule", `name: g
interval: 1m
rules:
- alert: A
  expr: up == 0
  for: 1h
  labels:
    severity: critical
    page: "true"
  annotations:
    summary: down
- record: r
  expr: vector(1)
  labels: {}
  annotations: {}`, false},
		{"other name", "name: h" + base[len("name: g"):], false},
		{"other interval", `name: g
interval: 2m
rules:
- alert: A
  expr: up == 0
  for: 1h
  labels:
    severity: critical
    page: "true"
  annotations:
    summary: down`, false},
		{"other expr", `name: g
interval: 1m
rules:
- alert: A
  expr: up == 1
  for: 1h
  labels:
    severity: critical
    page: "true"
  annotations:
    summary: down`, false},
		{"other label", `name: g
interval: 1m
rules:
- alert: A
  expr: up == 0
  for: 1h
  labels:
    severity: warning
    page: "true"
  annotations:
    summary: down`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.equal, EqualRuleGroups(mustParse(t, base), mustParse(t, tt.other)))
		})
	}
}

func TestEmptyMapsEqualMissing(t *testing.T) {
	a := mustParse(t, "name: g\nrules:\n- record: r\n  expr: vector(1)\n  labels: {}\n  annotations: {}")
	b := mustParse(t, "name: g\nrules:\n- record: r\n  expr: vector(1)")
	require.True(t, EqualRuleGroups(a, b))
}

func TestNewFieldsAreCompared(t *testing.T) {
	a := mustParse(t, "name: g\nlimit: 5\nquery_offset: 90s\nrules:\n- alert: a\n  expr: x\n  keep_firing_for: 120s")
	b := mustParse(t, "name: g\nlimit: 5\nquery_offset: 1m30s\nrules:\n- alert: a\n  expr: x\n  keep_firing_for: 2m")
	require.True(t, EqualRuleGroups(a, b))

	c := mustParse(t, "name: g\nlimit: 6\nquery_offset: 90s\nrules:\n- alert: a\n  expr: x\n  keep_firing_for: 120s")
	require.False(t, EqualRuleGroups(a, c))

	zero := mustParse(t, "name: g\nlimit: 0\ninterval: 0s\nrules: []")
	none := mustParse(t, "name: g")
	require.True(t, EqualRuleGroups(zero, none))
}

func TestNormaliseDuration(t *testing.T) {
	require.Equal(t, normaliseDuration("1h"), normaliseDuration("60m"))
	require.Equal(t, normaliseDuration("1h30m"), normaliseDuration("90m"))
	require.Equal(t, normaliseDuration("1d"), normaliseDuration("24h"))
	require.Equal(t, normaliseDuration("1w"), normaliseDuration("7d"))
	require.Equal(t, normaliseDuration("1s"), normaliseDuration("1000ms"))
	require.Equal(t, scalar(""), normaliseDuration("0s"))
	require.Equal(t, scalar("soon"), normaliseDuration("soon"))
}
