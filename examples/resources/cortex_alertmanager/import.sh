# Import ID: "alertmanager" for the provider's tenant_id ...
terraform import cortex_alertmanager.main alertmanager

# ... or "alertmanager<tenant ID>" for another tenant, here "team-a".
terraform import cortex_alertmanager.main alertmanagerteam-a
