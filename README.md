# Terraform provider for Jira Cloud

Manage Jira Cloud projects, project versions and components using Terraform.
The provider uses the Jira Cloud REST API v3 and Atlassian account email/API
token authentication. It does not support Jira Server or Data Center.

## Local development

Install Go 1.25 or newer and Terraform, then build the provider:

```shell
mkdir -p "$HOME/terraform-providers"
go build -o "$HOME/terraform-providers/terraform-provider-jira" .
```

For a local, unpublished build, add this to your Terraform CLI configuration
(`~/.terraformrc` on macOS/Linux), replacing the directory with its absolute
path:

```hcl
provider_installation {
  dev_overrides {
    "terraform.local/local/jira" = "/absolute/path/to/terraform-providers"
  }
  direct {}
}
```

In the Terraform configuration, use the matching source address:

```hcl
terraform {
  required_providers {
    jira = {
      source = "terraform.local/local/jira"
    }
  }
}

provider "jira" {}
```

With the development override, run `terraform plan` or `terraform apply`
directly; `terraform init` cannot download this unpublished provider. The
source address is only an example and is not a published registry address.

Set `JIRA_URL`, `JIRA_EMAIL`, and `JIRA_API_TOKEN` in the environment. The
equivalent provider arguments are `url`, `email`, and `api_token`; the token is
sensitive. Use HTTPS for real Jira sites: HTTP sends credentials in plaintext.
Protect Terraform state and plan files, which can contain sensitive data.
The Jira account needs permission to browse and administer the projects and,
for creating, archiving, restoring, and deleting projects, the appropriate Jira
administration permissions.

## Resources

```hcl
resource "jira_project" "example" {
  key                  = "EXAMPLE"
  name                 = "Example"
  project_type_key     = "software"
  project_template_key = "com.pyxis.greenhopper.jira:gh-simplified-kanban-classic"
  lead_account_id      = "atlassian-account-id"
  description          = "Example project"
  archived             = false
}

resource "jira_version" "release" {
  project_id   = jira_project.example.id
  name         = "1.0"
  description  = "First release"
  start_date   = "2026-01-01"
  release_date = "2026-02-01"
  released     = false
  archived     = false
}

resource "jira_component" "backend" {
  project_key     = jira_project.example.key
  name            = "Backend"
  description     = "Backend services"
  lead_account_id = "atlassian-account-id"
  assignee_type   = "COMPONENT_LEAD"
}
```

### `jira_project`

Required: `key`, `name`, `project_type_key`, `project_template_key`, and
`lead_account_id`. Optional: `description`, `url`, and `archived` (default
`false`). The ID is Jira's numeric project ID. The type and template are
creation-only; changing either replaces the project. Choose a type and
[template](https://developer.atlassian.com/cloud/jira/platform/rest/v3/api-group-projects/#api-rest-api-3-project-post)
available on your Jira site.

Setting `archived` to `true` archives the project; setting it back to `false`
restores it. Destroying a project restores it first if necessary and then
places it in Jira's recycle bin. Archiving and restoring may require Jira
Premium/Enterprise and administrative permissions. Jira's project search
status filter is experimental; the provider searches both live and archived
projects and requires visibility into both.
If the account loses visibility to a managed project, Jira search may omit it;
Terraform can then treat it as deleted. Maintain browse permissions when
refreshing state.

### `jira_version`

Required: `project_id` (numeric Jira project ID) and `name`. Optional:
`description`, `start_date`, `release_date`, `released`, and `archived`.
Dates use `YYYY-MM-DD`; both booleans default to `false`. A version's project
cannot be changed without replacement. Jira does not accept `released` on
creation, so the provider releases it immediately afterward if requested.
Deleting a version without a replacement clears its associations with affected
and fixed versions on issues.

### `jira_component`

Required: `project_key` and `name`. Optional: `description`,
`lead_account_id`, and `assignee_type`. The assignee type defaults to
`PROJECT_DEFAULT`; other values are `PROJECT_LEAD`, `COMPONENT_LEAD`, and
`UNASSIGNED`. A component's project cannot be changed without replacement.
Deleting a component without a replacement removes it from associated issues.

## Data sources

```hcl
data "jira_project" "example" {
  project_id_or_key = "EXAMPLE"
}

data "jira_projects" "matching" {
  query = "Example" # optional Jira project name/key search
}

output "project_id" {
  value = data.jira_project.example.id
}

output "projects" {
  value = data.jira_projects.matching.projects
}
```

`jira_project` exposes `id`, `key`, `name`, `description`, `url`,
`project_type_key`, `lead_account_id`, and `archived`. `jira_projects` returns
all visible live and archived projects matching the optional query, paging
through Jira's results. Each item exposes `id`, `key`, `name`,
`project_type_key`, and `archived`.

## Import

Import using the numeric Jira ID:

```shell
terraform import jira_project.example 10000
terraform import jira_version.release 10001
terraform import jira_component.backend 10002
```

Jira does not return the original project template. Before importing a
project, configure its type and template and add the following to the project
resource to prevent replacement due to the unavailable template:

```hcl
lifecycle {
  ignore_changes = [project_template_key]
}
```

## Tests

`go test ./...` runs unit tests using a local mock Jira API. Run
`TF_ACC=1 go test ./...` to also exercise Terraform CLI create, update,
archive, restore, import, and destroy workflows against the mock; this requires
Terraform on `PATH`. No tests create real Jira projects.
