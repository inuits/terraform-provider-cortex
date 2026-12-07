package cortex

import (
	"context"
	"errors"
	"log"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/inuits/terraform-provider-cortex/internal/cortexapi"
)

// alertmanagerIDPrefix is the start of the resource ID; the tenant ID follows.
const alertmanagerIDPrefix = "alertmanager"

func resourceAlertmanager() *schema.Resource {
	return &schema.Resource{
		Description:   "This alertmanager resource enables you to manage Alertmanager configuration in Cortex.",
		CreateContext: resourceAlertsCreate,
		ReadContext:   resourceAlertsRead,
		// Updates use the same API as create.
		UpdateContext: resourceAlertsCreate,
		DeleteContext: resourceAlertsDelete,
		Importer: &schema.ResourceImporter{
			StateContext: resourceAlertsImport,
		},
		Schema: map[string]*schema.Schema{
			"tenant_id": &schema.Schema{
				Description: "Tenant ID, passed as X-Scope-OrgID HTTP header. If empty, the provider tenant ID is used.",
				Type:        schema.TypeString,
				Optional:    true,
				ForceNew:    true,
			},
			"alertmanager_config": &schema.Schema{
				Type:             schema.TypeString,
				Description:      "Content of the Alertmanager configuration.",
				Required:         true,
				Sensitive:        true,
				DiffSuppressFunc: suppressYAMLDiff,
			},
			"template_files": &schema.Schema{
				Description: "Alert templates.",
				Type:        schema.TypeMap,
				Optional:    true,
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
			},
		},
	}
}

func alertsClient(d *schema.ResourceData, m interface{}) (*cortexapi.Client, error) {
	return m.(cortexClientFunc)(d.Get("tenant_id").(string))
}

func resourceAlertsCreate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	cfg := cortexapi.AlertmanagerConfig{
		AlertmanagerConfig: d.Get("alertmanager_config").(string),
		TemplateFiles:      map[string]string{},
	}
	for k, v := range d.Get("template_files").(map[string]interface{}) {
		cfg.TemplateFiles[k] = v.(string)
	}

	cli, err := alertsClient(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	if err := cli.SetAlertmanagerConfig(ctx, cfg); err != nil {
		return diag.FromErr(err)
	}

	d.SetId(alertmanagerIDPrefix + d.Get("tenant_id").(string))

	return resourceAlertsRead(ctx, d, m)
}

func resourceAlertsDelete(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	cli, err := alertsClient(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	err = cli.DeleteAlertmanagerConfig(ctx)
	if err != nil && !errors.Is(err, cortexapi.ErrNotFound) {
		return diag.FromErr(err)
	}

	d.SetId("")
	return nil
}

func resourceAlertsRead(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	cli, err := alertsClient(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	cfg, err := cli.GetAlertmanagerConfig(ctx)
	if errors.Is(err, cortexapi.ErrNotFound) {
		log.Printf("[WARN] alertmanager config for tenant %q not found, removing from state", d.Get("tenant_id").(string))
		d.SetId("")
		return nil
	}
	if err != nil {
		return diag.FromErr(err)
	}

	if err := d.Set("alertmanager_config", cfg.AlertmanagerConfig); err != nil {
		return diag.FromErr(err)
	}
	if err := d.Set("template_files", cfg.TemplateFiles); err != nil {
		return diag.FromErr(err)
	}
	return nil
}

// resourceAlertsImport accepts the resource ID: "alertmanager" for the
// provider's tenant, or "alertmanager<tenant ID>" for another tenant.
func resourceAlertsImport(_ context.Context, d *schema.ResourceData, _ interface{}) ([]*schema.ResourceData, error) {
	id := d.Id()
	if !strings.HasPrefix(id, alertmanagerIDPrefix) {
		return nil, errors.New(`invalid ID: expected "alertmanager" for the provider's tenant, or "alertmanager<tenant ID>"`)
	}
	if tenantID := strings.TrimPrefix(id, alertmanagerIDPrefix); tenantID != "" {
		if err := d.Set("tenant_id", tenantID); err != nil {
			return nil, err
		}
	}
	return []*schema.ResourceData{d}, nil
}
