package provider

import (
	"context"
	"net/url"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

type component struct {
	ID           string `json:"id"`
	Project      string `json:"project"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	AssigneeType string `json:"assigneeType"`
	Lead         *struct {
		AccountID string `json:"accountId"`
	} `json:"lead"`
}

func resourceComponent() *schema.Resource {
	return &schema.Resource{
		CreateContext: createComponent, ReadContext: readComponent, UpdateContext: updateComponent, DeleteContext: deleteComponent,
		Importer: &schema.ResourceImporter{StateContext: schema.ImportStatePassthroughContext},
		Schema: map[string]*schema.Schema{
			"project_key":     {Type: schema.TypeString, Required: true, ForceNew: true},
			"name":            {Type: schema.TypeString, Required: true},
			"description":     {Type: schema.TypeString, Optional: true},
			"lead_account_id": {Type: schema.TypeString, Optional: true},
			"assignee_type":   {Type: schema.TypeString, Optional: true, Default: "PROJECT_DEFAULT", ValidateFunc: validation.StringInSlice([]string{"PROJECT_DEFAULT", "PROJECT_LEAD", "COMPONENT_LEAD", "UNASSIGNED"}, false)},
		},
	}
}

func componentPayload(d *schema.ResourceData, creating bool) map[string]interface{} {
	payload := map[string]interface{}{
		"name": d.Get("name"), "description": d.Get("description"),
		"leadAccountId": d.Get("lead_account_id"), "assigneeType": d.Get("assignee_type"),
	}
	if creating {
		payload["project"] = d.Get("project_key")
	}
	return payload
}

func createComponent(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	var result component
	if err := meta.(*client).request(ctx, "POST", "/component", nil, componentPayload(d, true), &result); err != nil {
		return diag.FromErr(err)
	}
	if result.ID == "" {
		return diag.Errorf("Jira created a component but did not return its ID; locate it manually before retrying")
	}
	d.SetId(result.ID)
	return readComponentState(ctx, d, meta, true)
}

func readComponent(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	return readComponentState(ctx, d, meta, false)
}

func readComponentState(ctx context.Context, d *schema.ResourceData, meta interface{}, creating bool) diag.Diagnostics {
	var c component
	err := meta.(*client).request(ctx, "GET", "/component/"+url.PathEscape(d.Id()), nil, nil, &c)
	if notFound(err) {
		if creating {
			return diag.Errorf("Jira created component %q but it is not yet visible; inspect Terraform state before retrying", d.Id())
		}
		d.SetId("")
		return nil
	}
	if err != nil {
		return diag.FromErr(err)
	}
	if c.ID == "" || c.Project == "" {
		return diag.Errorf("Jira returned a component without its ID or project key")
	}
	lead := ""
	if c.Lead != nil {
		lead = c.Lead.AccountID
	}
	for k, value := range map[string]interface{}{
		"project_key": c.Project, "name": c.Name, "description": c.Description,
		"lead_account_id": lead, "assignee_type": c.AssigneeType,
	} {
		if err := d.Set(k, value); err != nil {
			return diag.FromErr(err)
		}
	}
	return nil
}

func updateComponent(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	if err := meta.(*client).request(ctx, "PUT", "/component/"+url.PathEscape(d.Id()), nil, componentPayload(d, false), nil); err != nil {
		return diag.FromErr(err)
	}
	return readComponent(ctx, d, meta)
}

func deleteComponent(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	err := meta.(*client).request(ctx, "DELETE", "/component/"+url.PathEscape(d.Id()), nil, nil, nil)
	if err != nil && !notFound(err) {
		return diag.FromErr(err)
	}
	return nil
}
