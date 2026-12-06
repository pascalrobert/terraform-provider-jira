package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func New() *schema.Provider {
	return &schema.Provider{
		Schema: map[string]*schema.Schema{
			"url":       {Type: schema.TypeString, Required: true, DefaultFunc: schema.EnvDefaultFunc("JIRA_URL", nil), Description: "Jira Cloud site URL."},
			"email":     {Type: schema.TypeString, Required: true, DefaultFunc: schema.EnvDefaultFunc("JIRA_EMAIL", nil), Description: "Atlassian account email."},
			"api_token": {Type: schema.TypeString, Required: true, Sensitive: true, DefaultFunc: schema.EnvDefaultFunc("JIRA_API_TOKEN", nil), Description: "Atlassian API token."},
		},
		ResourcesMap: map[string]*schema.Resource{
			"jira_project":   resourceProject(),
			"jira_version":   resourceVersion(),
			"jira_component": resourceComponent(),
		},
		DataSourcesMap: map[string]*schema.Resource{
			"jira_project":  dataProject(),
			"jira_projects": dataProjects(),
		},
		ConfigureContextFunc: func(_ context.Context, d *schema.ResourceData) (interface{}, diag.Diagnostics) {
			c, err := newClient(d.Get("url").(string), d.Get("email").(string), d.Get("api_token").(string))
			if err != nil {
				return nil, diag.FromErr(err)
			}
			if c.email == "" || c.token == "" {
				return nil, diag.FromErr(fmt.Errorf("email and api_token must not be empty"))
			}
			return c, nil
		},
	}
}
