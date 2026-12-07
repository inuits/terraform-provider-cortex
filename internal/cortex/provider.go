// Copyright 2021 The Terraform Provider Cortex developers
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package cortex

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/logging"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/inuits/terraform-provider-cortex/internal/cortexapi"
)

const (
	EnvCortexAddress  = "CORTEX_ADDRESS"
	EnvCortexApiKey   = "CORTEX_API_KEY"
	EnvCortexTenantId = "CORTEX_TENANT_ID"
)

// Provider returns the Cortex provider. version is used in the User-Agent.
func Provider(version string) *schema.Provider {
	p := &schema.Provider{
		Schema: map[string]*schema.Schema{
			"address": {
				Type:        schema.TypeString,
				Required:    true,
				DefaultFunc: schema.EnvDefaultFunc(EnvCortexAddress, ""),
				Description: "Address of the Cortex cluster. Can also be set with the `CORTEX_ADDRESS` environment variable.",
			},
			"api_key": {
				Type:        schema.TypeString,
				Optional:    true,
				Sensitive:   true,
				DefaultFunc: schema.EnvDefaultFunc(EnvCortexApiKey, ""),
				Description: "API key, used as basic auth password. Can also be set with the `CORTEX_API_KEY` environment variable.",
			},
			"tenant_id": {
				Type:        schema.TypeString,
				Optional:    true,
				DefaultFunc: schema.EnvDefaultFunc(EnvCortexTenantId, ""),
				Description: "Tenant ID, passed as X-Scope-OrgID HTTP header. Can also be set with the `CORTEX_TENANT_ID` environment variable.",
			},
		},
		ResourcesMap: map[string]*schema.Resource{
			"cortex_rules":        resourceRules(),
			"cortex_alertmanager": resourceAlertmanager(),
		},
	}
	p.ConfigureContextFunc = func(ctx context.Context, d *schema.ResourceData) (interface{}, diag.Diagnostics) {
		return providerConfigure(ctx, d, p.UserAgent("terraform-provider-cortex", version))
	}
	return p
}

func providerConfigure(_ context.Context, d *schema.ResourceData, userAgent string) (interface{}, diag.Diagnostics) {
	var (
		address         = d.Get("address").(string)
		apiKey          = d.Get("api_key").(string)
		defaultTenantID = d.Get("tenant_id").(string)
	)

	// One HTTP client for all requests, logging them with TF_LOG=DEBUG.
	httpClient := &http.Client{
		Timeout:   60 * time.Second,
		Transport: logging.NewTransport("Cortex", http.DefaultTransport),
	}

	// Check the address once, so a typo fails at configure time.
	if _, err := cortexapi.New(cortexapi.Config{Address: address}); err != nil {
		return nil, diag.FromErr(fmt.Errorf("invalid provider configuration: %w", err))
	}

	var f cortexClientFunc = func(tenantID string) (*cortexapi.Client, error) {
		if tenantID == "" {
			tenantID = defaultTenantID
		}
		return cortexapi.New(cortexapi.Config{
			Address:    address,
			TenantID:   tenantID,
			APIKey:     apiKey,
			UserAgent:  userAgent,
			HTTPClient: httpClient,
		})
	}

	return f, nil
}

// cortexClientFunc returns a client for a tenant; an empty tenant means the
// provider's tenant_id.
type cortexClientFunc func(tenantID string) (*cortexapi.Client, error)
