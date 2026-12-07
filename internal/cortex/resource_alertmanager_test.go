package cortex

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/inuits/terraform-provider-cortex/internal/cortexapi"
	"github.com/stretchr/testify/require"
)

const testAlertmanagerConfig = `route:
  group_by: ['alertname']
  group_wait: 30s
  receiver: 'web.hook'
receivers:
- name: 'web.hook'
  webhook_configs:
  - url: 'http://127.0.0.1:5001/'`

func testAlertmanagerResource(config string) string {
	return fmt.Sprintf(`
resource "cortex_alertmanager" "main" {
  template_files = {
    default_template = "{{ define \"__alertmanager\" }}AlertManager{{ end }}"
  }
  alertmanager_config = <<EOT
%s
EOT
}
`, config)
}

func TestAccAlertmanager_Basic(t *testing.T) {
	resource.Test(t, resource.TestCase{
		ProviderFactories: testAccProviderFactories,
		PreCheck:          func() { testAccAlertmanagerPreCheck(t) },
		CheckDestroy:      testAccCheckAlertmanagerGone,
		Steps: []resource.TestStep{
			{
				Config: testAlertmanagerResource(testAlertmanagerConfig),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("cortex_alertmanager.main", "id", "alertmanager"),
					resource.TestCheckResourceAttr("cortex_alertmanager.main", "template_files.%", "1"),
					testAccCheckAlertmanagerInCortex,
				),
			},
			{
				// Formatting only: no changes.
				Config:   testAlertmanagerResource(testAlertmanagerConfig + "\n\n"),
				PlanOnly: true,
			},
			{
				ResourceName:      "cortex_alertmanager.main",
				ImportState:       true,
				ImportStateId:     "alertmanager",
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccAlertmanager_DeletedOutsideTerraform(t *testing.T) {
	config := testAlertmanagerResource(testAlertmanagerConfig)

	resource.Test(t, resource.TestCase{
		ProviderFactories: testAccProviderFactories,
		PreCheck:          func() { testAccAlertmanagerPreCheck(t) },
		CheckDestroy:      testAccCheckAlertmanagerGone,
		Steps: []resource.TestStep{
			{
				Config: config,
			},
			{
				PreConfig: func() {
					require.NoError(t, testClient(t).DeleteAlertmanagerConfig(context.Background()))
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check:  testAccCheckAlertmanagerInCortex,
			},
		},
	})
}

func testAccAlertmanagerPreCheck(t *testing.T) {
	_, err := testClient(t).GetAlertmanagerConfig(context.Background())
	require.ErrorIs(t, err, cortexapi.ErrNotFound, "test precondition failed: an Alertmanager configuration already exists")
}

func testAccCheckAlertmanagerInCortex(*terraform.State) error {
	c, err := cortexapi.New(cortexapi.Config{Address: testCortexAddress})
	if err != nil {
		return err
	}
	cfg, err := c.GetAlertmanagerConfig(context.Background())
	if err != nil {
		return err
	}
	if !suppressYAMLDiff("", cfg.AlertmanagerConfig, testAlertmanagerConfig, nil) {
		return fmt.Errorf("unexpected Alertmanager configuration in Cortex:\n%s", cfg.AlertmanagerConfig)
	}
	if len(cfg.TemplateFiles) != 1 {
		return fmt.Errorf("expected 1 template file in Cortex, got %d", len(cfg.TemplateFiles))
	}
	return nil
}

func testAccCheckAlertmanagerGone(*terraform.State) error {
	c, err := cortexapi.New(cortexapi.Config{Address: testCortexAddress})
	if err != nil {
		return err
	}
	_, err = c.GetAlertmanagerConfig(context.Background())
	if errors.Is(err, cortexapi.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return errors.New("Alertmanager configuration still exists in Cortex")
}
