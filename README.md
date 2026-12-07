# Terraform Provider Cortex

[![Latest release](https://img.shields.io/github/v/release/inuits/terraform-provider-cortex)](https://github.com/inuits/terraform-provider-cortex/releases)

This provider enables the provisioning of [cortex](https://cortexmetrics.io).

- [Documentation](https://registry.terraform.io/providers/inuits/cortex/latest/docs)

## Manually building the provider

```shell
make build
````

To install into `~/.terraform.d/plugins`:

```shell
make install
```

## Development

## Acceptance tests

Terraform acceptance tests run a local Cortex instance.
```shell
make cortex-up
make testacc
make cortex-down
```

## Ad-hoc testing

For fast feedback loop during development you can run arbitrary Terraform plans using a locally built provider. To run
these plans against dockerized Cortex instance you can use Terraform development overrides.

To enable Terraform logs and configure development overrides:
```shell
make dev.tfrc
source tools/setup-env.sh
```

Build the provider and run some terraform, e.g one of the provided examples:
```shell
make build
terraform init
terraform -chdir=examples apply
```

Remove local Terraform state:
```shell
make clean
```

## Debugging

Start the provider in debug mode, for example under [Delve](https://github.com/go-delve/delve):
```shell
dlv debug . -- -debug
# or without a debugger:
go run . -debug
```

The provider prints a `TF_REATTACH_PROVIDERS=...` line. Export it in another shell and run Terraform there; Terraform then
uses the running provider instead of starting its own:
```shell
export TF_REATTACH_PROVIDERS='{"registry.terraform.io/inuits/cortex":{...}}'
terraform plan
```

Set `TF_LOG=DEBUG` to see every request to Cortex, including retries.

## Retries

Requests that fail with a network error or with HTTP 429, 500, 502, 503 or 504 are retried at most 3 times, waiting 1, 2
and 4 seconds (or as long as the `Retry-After` header asks, up to 30 seconds). Other errors, such as 400 for invalid
rules, fail immediately.
