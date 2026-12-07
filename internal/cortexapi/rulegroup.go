package cortexapi

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"time"

	"gopkg.in/yaml.v3"
)

// RuleGroup holds the fields of a Prometheus rule group that Cortex stores
// and that are compared to decide whether a rule group changed.
type RuleGroup struct {
	Name        string `yaml:"name"`
	Interval    scalar `yaml:"interval"`
	QueryOffset scalar `yaml:"query_offset"`
	Limit       scalar `yaml:"limit"`
	Rules       []Rule `yaml:"rules"`
}

// Rule is an alerting or recording rule.
type Rule struct {
	Record        scalar    `yaml:"record"`
	Alert         scalar    `yaml:"alert"`
	Expr          scalar    `yaml:"expr"`
	For           scalar    `yaml:"for"`
	KeepFiringFor scalar    `yaml:"keep_firing_for"`
	Labels        scalarMap `yaml:"labels"`
	Annotations   scalarMap `yaml:"annotations"`
}

// scalar keeps a YAML scalar as written, so true, 'true' and "true" are all
// the string "true", like Cortex stores them.
type scalar string

func (s *scalar) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.ScalarNode {
		return fmt.Errorf("line %d: expected a single value", n.Line)
	}
	if n.Tag == "!!null" {
		*s = ""
		return nil
	}
	*s = scalar(n.Value)
	return nil
}

// scalarMap is a map of scalars, such as labels and annotations.
type scalarMap map[string]string

func (m *scalarMap) UnmarshalYAML(n *yaml.Node) error {
	if n.Tag == "!!null" {
		*m = nil
		return nil
	}
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: expected a map", n.Line)
	}
	out := make(scalarMap, len(n.Content)/2)
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if v.Kind != yaml.ScalarNode {
			return fmt.Errorf("line %d: value of %q must be a single value", v.Line, k.Value)
		}
		out[k.Value] = v.Value
	}
	*m = out
	return nil
}

// ParseRuleGroup parses a rule group and checks that it has a name.
func ParseRuleGroup(content string) (*RuleGroup, error) {
	var rg RuleGroup
	if err := yaml.Unmarshal([]byte(content), &rg); err != nil {
		return nil, fmt.Errorf("invalid rule group: %w", err)
	}
	if rg.Name == "" {
		return nil, errors.New("invalid rule group: name is required")
	}
	return &rg, nil
}

// EqualRuleGroups reports whether two rule groups are the same for Cortex:
// durations are compared by value (60m equals 1h), scalars by text (true
// equals "true") and empty maps equal missing ones.
func EqualRuleGroups(a, b *RuleGroup) bool {
	return reflect.DeepEqual(a.normalised(), b.normalised())
}

func (rg *RuleGroup) normalised() RuleGroup {
	out := RuleGroup{
		Name:        rg.Name,
		Interval:    normaliseDuration(rg.Interval),
		QueryOffset: normaliseDuration(rg.QueryOffset),
		Limit:       normaliseInt(rg.Limit),
	}
	for _, r := range rg.Rules {
		r.For = normaliseDuration(r.For)
		r.KeepFiringFor = normaliseDuration(r.KeepFiringFor)
		if len(r.Labels) == 0 {
			r.Labels = nil
		}
		if len(r.Annotations) == 0 {
			r.Annotations = nil
		}
		out.Rules = append(out.Rules, r)
	}
	return out
}

// promDuration matches the Prometheus duration format, e.g. 1h30m or 90s.
var promDuration = regexp.MustCompile(`^(?:(\d+)y)?(?:(\d+)w)?(?:(\d+)d)?(?:(\d+)h)?(?:(\d+)m)?(?:(\d+)s)?(?:(\d+)ms)?$`)

var promDurationUnits = []time.Duration{
	365 * 24 * time.Hour, 7 * 24 * time.Hour, 24 * time.Hour,
	time.Hour, time.Minute, time.Second, time.Millisecond,
}

// normaliseDuration turns a Prometheus duration into nanoseconds, with zero
// as empty. A value that is not a duration is kept as written.
func normaliseDuration(s scalar) scalar {
	if s == "" {
		return ""
	}
	m := promDuration.FindStringSubmatch(string(s))
	if m == nil {
		return s
	}
	var d time.Duration
	for i, unit := range promDurationUnits {
		if m[i+1] == "" {
			continue
		}
		n, err := strconv.ParseInt(m[i+1], 10, 64)
		if err != nil {
			return s
		}
		d += time.Duration(n) * unit
	}
	if d == 0 {
		return ""
	}
	return scalar(strconv.FormatInt(int64(d), 10))
}

// normaliseInt treats 0 as unset, like Cortex does for limit.
func normaliseInt(s scalar) scalar {
	n, err := strconv.ParseInt(string(s), 10, 64)
	if err != nil {
		return s
	}
	if n == 0 {
		return ""
	}
	return scalar(strconv.FormatInt(n, 10))
}
