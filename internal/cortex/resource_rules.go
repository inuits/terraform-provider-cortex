package cortex

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/grafana/cortex-tools/pkg/client"
	"github.com/grafana/cortex-tools/pkg/rules/rwrulefmt"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"gopkg.in/yaml.v3"
)

func resourceRules() *schema.Resource {
	return &schema.Resource{
		Description:   "This resource enables you to manage rule groups inside a cortex cluster.",
		CreateContext: resourceRulesCreate,
		ReadContext:   resourceRulesRead,
		UpdateContext: resourceRulesUpdate,
		DeleteContext: resourceRulesDelete,
		// The rule group name is part of the resource ID and of the Cortex API
		// path, so renaming a group means replacing it.
		CustomizeDiff: forceNewOnRuleGroupRename,
		Schema: map[string]*schema.Schema{
			"tenant_id": &schema.Schema{
				Description: "Tenant ID, passed as X-Scope-OrgID HTTP header. If empty, the provider tenant ID is used.",
				ForceNew:    true,
				Optional:    true,
				Type:        schema.TypeString,
			},
			"namespace": &schema.Schema{
				Description: "The namespace of the rule group.",
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
			},
			"content": &schema.Schema{
				Description:      "Rule group content.",
				Type:             schema.TypeString,
				Required:         true,
				DiffSuppressFunc: suppressRuleGroupDiff,
				StateFunc:        normaliseYAMLState,
			},
		},
	}
}

func resourceRulesCreate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	var (
		c         = m.(cortexClientFunc)
		namespace = d.Get("namespace").(string)
		content   = d.Get("content").(string)
		tenantID  string
	)

	if data, ok := d.GetOk("tenant_id"); ok {
		tenantID = data.(string)
	}

	cli, err := c(tenantID)
	if err != nil {
		return diag.FromErr(err)
	}

	var ruleGroup rwrulefmt.RuleGroup
	err = yaml.Unmarshal([]byte(content), &ruleGroup)
	if err != nil {
		return diag.FromErr(err)
	}

	err = cli.CreateRuleGroup(ctx, namespace, ruleGroup)
	if err != nil {
		return diag.FromErr(err)
	}

	d.SetId(fmt.Sprintf("%s/%s/%s", ruleGroup.Name, namespace, tenantID))

	return resourceRulesRead(ctx, d, m)
}

// resourceRulesUpdate pushes the new content. Normally a rename is planned as a
// replacement by forceNewOnRuleGroupRename, but when the content was unknown at
// plan time the name can still change here: then the old group is deleted so it
// is not left behind in Cortex.
func resourceRulesUpdate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	oldName := strings.Split(d.Id(), "/")[0]

	diags := resourceRulesCreate(ctx, d, m)
	if diags.HasError() {
		return diags
	}

	newName := strings.Split(d.Id(), "/")[0]
	if newName == oldName {
		return diags
	}

	var (
		c         = m.(cortexClientFunc)
		namespace = d.Get("namespace").(string)
		tenantID  string
	)
	if data, ok := d.GetOk("tenant_id"); ok {
		tenantID = data.(string)
	}

	cli, err := c(tenantID)
	if err != nil {
		return append(diags, diag.FromErr(err)...)
	}

	err = cli.DeleteRuleGroup(ctx, namespace, oldName)
	if err != nil && !errors.Is(err, client.ErrResourceNotFound) {
		return append(diags, diag.Errorf("rule group renamed to %q, but deleting the old group %q failed: %s", newName, oldName, err)...)
	}

	return diags
}

// forceNewOnRuleGroupRename plans a replacement when the name in content
// changes.
func forceNewOnRuleGroupRename(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	if d.Id() == "" || !d.HasChange("content") || !d.NewValueKnown("content") {
		return nil
	}
	oldContent, newContent := d.GetChange("content")
	if ruleGroupName(oldContent.(string)) != ruleGroupName(newContent.(string)) {
		return d.ForceNew("content")
	}
	return nil
}

func ruleGroupName(content string) string {
	var rg rwrulefmt.RuleGroup
	if err := yaml.Unmarshal([]byte(content), &rg); err != nil {
		return ""
	}
	return rg.Name
}

func resourceRulesDelete(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	var (
		c         = m.(cortexClientFunc)
		namespace = d.Get("namespace").(string)
		groupName = strings.Split(d.Id(), "/")[0]
		tenantID  string
		diags     diag.Diagnostics
	)

	if data, ok := d.GetOk("tenant_id"); ok {
		tenantID = data.(string)
	}

	cli, err := c(tenantID)
	if err != nil {
		return diag.FromErr(err)
	}

	err = cli.DeleteRuleGroup(ctx, namespace, groupName)
	if err != nil && !errors.Is(err, client.ErrResourceNotFound) {
		return diag.FromErr(err)
	}

	d.SetId("")

	return diags
}

func resourceRulesRead(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	var (
		c         = m.(cortexClientFunc)
		namespace = d.Get("namespace").(string)
		groupName = strings.Split(d.Id(), "/")[0]
		tenantID  string
		diags     diag.Diagnostics
	)

	if data, ok := d.GetOk("tenant_id"); ok {
		tenantID = data.(string)
	}

	cli, err := c(tenantID)
	if err != nil {
		return diag.FromErr(err)
	}

	rg, err := cli.GetRuleGroup(ctx, namespace, groupName)
	if errors.Is(err, client.ErrResourceNotFound) {
		log.Printf("[WARN] rule group %q in namespace %q not found, removing from state", groupName, namespace)
		d.SetId("")
		return diags
	}
	if err != nil {
		return diag.FromErr(err)
	}

	out, err := yaml.Marshal(rg)
	if err != nil {
		return diag.FromErr(err)
	}

	normalised, err := formatYAML(string(out))
	if err != nil {
		return diag.FromErr(err)
	}

	d.Set("content", normalised)

	return diags
}
