package cortex

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/inuits/terraform-provider-cortex/internal/cortexapi"
)

func resourceRules() *schema.Resource {
	return &schema.Resource{
		Description:   "This resource enables you to manage rule groups inside a cortex cluster.",
		CreateContext: resourceRulesCreate,
		ReadContext:   resourceRulesRead,
		UpdateContext: resourceRulesUpdate,
		DeleteContext: resourceRulesDelete,
		Importer: &schema.ResourceImporter{
			StateContext: resourceRulesImport,
		},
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
				Description:      "Rule group content, in Prometheus rule group YAML format. Must contain a `name`.",
				Type:             schema.TypeString,
				Required:         true,
				DiffSuppressFunc: suppressRuleGroupDiff,
				StateFunc:        normaliseYAMLState,
				ValidateDiagFunc: validateRuleGroup,
			},
		},
	}
}

func validateRuleGroup(v interface{}, path cty.Path) diag.Diagnostics {
	if _, err := cortexapi.ParseRuleGroup(v.(string)); err != nil {
		return diag.Diagnostics{{
			Severity:      diag.Error,
			Summary:       err.Error(),
			AttributePath: path,
		}}
	}
	return nil
}

// rulesID builds the resource ID: <group name>/<namespace>/<tenant ID>.
func rulesID(name, namespace, tenantID string) string {
	return fmt.Sprintf("%s/%s/%s", name, namespace, tenantID)
}

// parseRulesID splits an ID made by rulesID: the group name is everything
// before the first slash, the tenant ID everything after the last slash and
// the namespace, which may itself contain slashes, everything in between.
// With a single slash the tenant ID is empty.
func parseRulesID(id string) (name, namespace, tenantID string, err error) {
	first := strings.Index(id, "/")
	last := strings.LastIndex(id, "/")
	switch {
	case first <= 0:
	case first == last:
		name, namespace = id[:first], id[first+1:]
	default:
		name, namespace, tenantID = id[:first], id[first+1:last], id[last+1:]
	}
	if name == "" || namespace == "" {
		return "", "", "", fmt.Errorf("invalid ID %q: expected <group name>/<namespace>/<tenant ID>, or <group name>/<namespace> for the provider's tenant", id)
	}
	return name, namespace, tenantID, nil
}

func rulesClient(d *schema.ResourceData, m interface{}) (*cortexapi.Client, error) {
	return m.(cortexClientFunc)(d.Get("tenant_id").(string))
}

func resourceRulesCreate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	var (
		namespace = d.Get("namespace").(string)
		content   = d.Get("content").(string)
	)

	ruleGroup, err := cortexapi.ParseRuleGroup(content)
	if err != nil {
		return diag.FromErr(err)
	}

	cli, err := rulesClient(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	if err := cli.SetRuleGroup(ctx, namespace, []byte(content)); err != nil {
		return diag.FromErr(err)
	}

	d.SetId(rulesID(ruleGroup.Name, namespace, d.Get("tenant_id").(string)))

	return resourceRulesRead(ctx, d, m)
}

// resourceRulesUpdate pushes the new content. Normally a rename is planned as a
// replacement by forceNewOnRuleGroupRename, but when the content was unknown at
// plan time the name can still change here: then the old group is deleted so it
// is not left behind in Cortex.
func resourceRulesUpdate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	oldName, _, _, err := parseRulesID(d.Id())
	if err != nil {
		return diag.FromErr(err)
	}
	namespace := d.Get("namespace").(string)

	diags := resourceRulesCreate(ctx, d, m)
	if diags.HasError() {
		return diags
	}

	newName, _, _, _ := parseRulesID(d.Id())
	if newName == oldName {
		return diags
	}

	cli, err := rulesClient(d, m)
	if err != nil {
		return append(diags, diag.FromErr(err)...)
	}

	err = cli.DeleteRuleGroup(ctx, namespace, oldName)
	if err != nil && !errors.Is(err, cortexapi.ErrNotFound) {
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
	rg, err := cortexapi.ParseRuleGroup(content)
	if err != nil {
		return ""
	}
	return rg.Name
}

func resourceRulesDelete(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	groupName, _, _, err := parseRulesID(d.Id())
	if err != nil {
		return diag.FromErr(err)
	}
	namespace := d.Get("namespace").(string)

	cli, err := rulesClient(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	err = cli.DeleteRuleGroup(ctx, namespace, groupName)
	if err != nil && !errors.Is(err, cortexapi.ErrNotFound) {
		return diag.FromErr(err)
	}

	d.SetId("")
	return nil
}

func resourceRulesRead(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	groupName, _, _, err := parseRulesID(d.Id())
	if err != nil {
		return diag.FromErr(err)
	}
	namespace := d.Get("namespace").(string)

	cli, err := rulesClient(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	body, err := cli.GetRuleGroup(ctx, namespace, groupName)
	if errors.Is(err, cortexapi.ErrNotFound) {
		log.Printf("[WARN] rule group %q in namespace %q not found, removing from state", groupName, namespace)
		d.SetId("")
		return nil
	}
	if err != nil {
		return diag.FromErr(err)
	}

	normalised, err := formatYAML(string(body))
	if err != nil {
		return diag.FromErr(fmt.Errorf("unable to parse rule group returned by Cortex: %w", err))
	}

	if err := d.Set("content", normalised); err != nil {
		return diag.FromErr(err)
	}
	return nil
}

// resourceRulesImport accepts the resource ID format, see parseRulesID. For a
// namespace containing slashes, end the ID with a slash to use the provider's
// tenant: <group name>/<namespace>/.
func resourceRulesImport(_ context.Context, d *schema.ResourceData, _ interface{}) ([]*schema.ResourceData, error) {
	name, namespace, tenantID, err := parseRulesID(d.Id())
	if err != nil {
		return nil, err
	}
	d.SetId(rulesID(name, namespace, tenantID))
	if err := d.Set("namespace", namespace); err != nil {
		return nil, err
	}
	if tenantID != "" {
		if err := d.Set("tenant_id", tenantID); err != nil {
			return nil, err
		}
	}
	return []*schema.ResourceData{d}, nil
}
