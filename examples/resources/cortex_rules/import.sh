# Import ID: <group name>/<namespace>/<tenant ID>.
# Leave the tenant ID empty (keep the trailing slash) to use the provider's tenant_id.
terraform import cortex_rules.watchdog watchdog/default/

# Rule group "watchdog" in namespace "default" of tenant "team-a".
terraform import cortex_rules.watchdog watchdog/default/team-a
