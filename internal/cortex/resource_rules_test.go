package cortex

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/inuits/terraform-provider-cortex/internal/cortexapi"
	"github.com/stretchr/testify/require"
)

const testCortexAddress = "http://127.0.0.1:8080"

const watchdogContent = `name: watchdog
rules:
- alert: watchdog
  expr: vector(1)
  for: 20m`

func TestAccRule_Basic(t *testing.T) {
	resourceID := "cortex_rules.watchdog"

	resource.Test(t, resource.TestCase{
		ProviderFactories: testAccProviderFactories,
		PreCheck:          func() { testAccPreCheck(t, "default", "watchdog") },
		CheckDestroy:      testAccCheckRuleGroupGone("default", "watchdog"),
		Steps: []resource.TestStep{
			{
				Config: testRuleConfig("watchdog", "default", watchdogContent),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceID, "id", "watchdog/default/"),
					resource.TestCheckResourceAttr(resourceID, "namespace", "default"),
					testAccCheckResourceContent(resourceID, watchdogContent),
					testAccCheckRuleGroupInCortex("default", "watchdog", watchdogContent),
				),
			},
		},
	})
}

func TestAccRule_YAMLFormatCausesNoChanges(t *testing.T) {
	ruleContent := `name: watchdog
rules:
- alert: watchdog
  expr: vector(1)
  for: 20m
  labels:
    unquoted_bool: true
    single_quoted_bool: 'true'
    double_quoted_bool: "true"
    unquoted_string: string
    single_quoted_string: 'string'
    double_quoted_string: "string"
    multi_line_string: |-
      Some description
      Link https://github.com`
	ruleConfig := testRuleConfig("watchdog", "default", ruleContent)

	resource.Test(t, resource.TestCase{
		ProviderFactories: testAccProviderFactories,
		PreCheck:          func() { testAccPreCheck(t, "default", "watchdog") },
		Steps: []resource.TestStep{
			{
				Config: ruleConfig,
			},
			{
				Config:   ruleConfig,
				PlanOnly: true,
			},
		},
	})
}

// Durations that Cortex rewrites (60m -> 1h) must not cause a diff.
func TestAccRule_DurationNotationCausesNoChanges(t *testing.T) {
	ruleContent := `name: watchdog
interval: 60s
rules:
- alert: watchdog
  expr: vector(1)
  for: 60m
  keep_firing_for: 120s`
	ruleConfig := testRuleConfig("watchdog", "default", ruleContent)

	resource.Test(t, resource.TestCase{
		ProviderFactories: testAccProviderFactories,
		PreCheck:          func() { testAccPreCheck(t, "default", "watchdog") },
		Steps: []resource.TestStep{
			{
				Config: ruleConfig,
			},
			{
				Config:   ruleConfig,
				PlanOnly: true,
			},
		},
	})
}

// Regression test for https://github.com/inuits/terraform-provider-cortex/issues/18:
// a rule group deleted outside Terraform must be recreated, not fail with
// "requested resource not found".
func TestAccRule_DeletedOutsideTerraform(t *testing.T) {
	ruleConfig := testRuleConfig("watchdog", "default", watchdogContent)

	resource.Test(t, resource.TestCase{
		ProviderFactories: testAccProviderFactories,
		PreCheck:          func() { testAccPreCheck(t, "default", "watchdog") },
		Steps: []resource.TestStep{
			{
				Config: ruleConfig,
			},
			{
				PreConfig: func() {
					require.NoError(t, testClient(t).DeleteRuleGroup(context.Background(), "default", "watchdog"))
				},
				Config:             ruleConfig,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: ruleConfig,
			},
		},
	})
}

// Renaming a rule group must remove the old group from Cortex.
func TestAccRule_Rename(t *testing.T) {
	newContent := `name: watchdog-renamed
rules:
- alert: watchdog
  expr: vector(1)
  for: 20m`

	resource.Test(t, resource.TestCase{
		ProviderFactories: testAccProviderFactories,
		PreCheck: func() {
			testAccPreCheck(t, "default", "watchdog")
			testAccPreCheck(t, "default", "watchdog-renamed")
		},
		CheckDestroy: testAccCheckRuleGroupGone("default", "watchdog-renamed"),
		Steps: []resource.TestStep{
			{
				Config: testRuleConfig("watchdog", "default", watchdogContent),
			},
			{
				Config: testRuleConfig("watchdog", "default", newContent),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("cortex_rules.watchdog", "id", "watchdog-renamed/default/"),
					testAccCheckRuleGroupInCortex("default", "watchdog-renamed", newContent),
					testAccCheckRuleGroupGone("default", "watchdog"),
				),
			},
		},
	})
}

func TestAccRule_Import(t *testing.T) {
	resource.Test(t, resource.TestCase{
		ProviderFactories: testAccProviderFactories,
		PreCheck:          func() { testAccPreCheck(t, "default", "watchdog") },
		Steps: []resource.TestStep{
			{
				Config: testRuleConfig("watchdog", "default", watchdogContent),
			},
			{
				// Full ID, as stored in state.
				ResourceName:      "cortex_rules.watchdog",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Short form without tenant.
				ResourceName:      "cortex_rules.watchdog",
				ImportState:       true,
				ImportStateId:     "watchdog/default",
				ImportStateVerify: true,
			},
		},
	})
}

// Namespaces may contain slashes.
func TestAccRule_ImportNamespaceWithSlash(t *testing.T) {
	resource.Test(t, resource.TestCase{
		ProviderFactories: testAccProviderFactories,
		PreCheck:          func() { testAccPreCheck(t, "team/a", "watchdog") },
		CheckDestroy:      testAccCheckRuleGroupGone("team/a", "watchdog"),
		Steps: []resource.TestStep{
			{
				Config: testRuleConfig("watchdog", "team/a", watchdogContent),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("cortex_rules.watchdog", "id", "watchdog/team/a/"),
					testAccCheckRuleGroupInCortex("team/a", "watchdog", watchdogContent),
				),
			},
			{
				ResourceName:      "cortex_rules.watchdog",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccRule_InvalidContent(t *testing.T) {
	resource.Test(t, resource.TestCase{
		ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      testRuleConfig("noname", "default", "rules:\n- alert: x\n  expr: vector(1)"),
				ExpectError: regexp.MustCompile("name is required"),
			},
		},
	})
}

func testRuleConfig(name, namespace, content string) string {
	return fmt.Sprintf(`
resource "cortex_rules" "%s" {
  namespace = %q
  content   = <<EOT
%s
EOT
}
`, name, namespace, content)
}

func testClient(t *testing.T) *cortexapi.Client {
	c, err := cortexapi.New(cortexapi.Config{Address: testCortexAddress})
	require.NoError(t, err)
	return c
}

func testAccPreCheck(t *testing.T, namespace, name string) {
	_, err := testClient(t).GetRuleGroup(context.Background(), namespace, name)
	require.ErrorIs(t, err, cortexapi.ErrNotFound, "test precondition failed: rule group '%s/%s' already exists", namespace, name)
}

// testAccCheckResourceContent checks the content stored in state.
func testAccCheckResourceContent(resourceName, wantContent string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("not found: %s", resourceName)
		}
		return compareRuleGroups(rs.Primary.Attributes["content"], wantContent)
	}
}

// testAccCheckRuleGroupInCortex checks the rule group stored in Cortex.
func testAccCheckRuleGroupInCortex(namespace, name, wantContent string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		c, err := cortexapi.New(cortexapi.Config{Address: testCortexAddress})
		if err != nil {
			return err
		}
		body, err := c.GetRuleGroup(context.Background(), namespace, name)
		if err != nil {
			return fmt.Errorf("rule group %s/%s: %w", namespace, name, err)
		}
		return compareRuleGroups(string(body), wantContent)
	}
}

func testAccCheckRuleGroupGone(namespace, name string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		c, err := cortexapi.New(cortexapi.Config{Address: testCortexAddress})
		if err != nil {
			return err
		}
		_, err = c.GetRuleGroup(context.Background(), namespace, name)
		if errors.Is(err, cortexapi.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		return fmt.Errorf("rule group %s/%s still exists in Cortex", namespace, name)
	}
}

func compareRuleGroups(got, want string) error {
	gotRG, err := cortexapi.ParseRuleGroup(got)
	if err != nil {
		return err
	}
	wantRG, err := cortexapi.ParseRuleGroup(want)
	if err != nil {
		return err
	}
	if !cortexapi.EqualRuleGroups(gotRG, wantRG) {
		return fmt.Errorf("unexpected rule group content:\n%s\nwant:\n%s", got, want)
	}
	return nil
}
