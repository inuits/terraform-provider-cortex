package cortex

import (
	"log"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/inuits/terraform-provider-cortex/internal/cortexapi"
	"gopkg.in/yaml.v3"
)

func formatYAML(input string) (string, error) {
	var rg interface{}
	err := yaml.Unmarshal([]byte(input), &rg)
	if err != nil {
		return "", err
	}
	out, err := yaml.Marshal(rg)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func normaliseYAMLState(v interface{}) string {
	normalised, err := formatYAML(v.(string))
	if err != nil {
		return v.(string)
	}
	return normalised
}

func suppressYAMLDiff(_, old, new string, _ *schema.ResourceData) bool {
	olds, err := formatYAML(old)
	if err != nil {
		return false
	}
	news, err := formatYAML(new)
	if err != nil {
		return false
	}
	return olds == news
}

// suppressRuleGroupDiff hides differences Cortex does not care about, such as
// formatting, quoting and duration notation.
func suppressRuleGroupDiff(_, old, new string, _ *schema.ResourceData) bool {
	if old == new {
		return true
	}
	oldRG, err := cortexapi.ParseRuleGroup(old)
	if err != nil {
		log.Printf("[DEBUG] cannot parse old rule group: %s\n%s", err, old)
		return false
	}
	newRG, err := cortexapi.ParseRuleGroup(new)
	if err != nil {
		log.Printf("[DEBUG] cannot parse new rule group: %s\n%s", err, new)
		return false
	}
	return cortexapi.EqualRuleGroups(oldRG, newRG)
}
