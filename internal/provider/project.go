package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

type project struct {
	ID             string `json:"id"`
	Key            string `json:"key"`
	Name           string `json:"name"`
	Description    string `json:"description"`
	URL            string `json:"url"`
	ProjectTypeKey string `json:"projectTypeKey"`
	Archived       bool   `json:"archived"`
	Lead           *struct {
		AccountID string `json:"accountId"`
	} `json:"lead"`
}

type projectPage struct {
	Values []project `json:"values"`
	IsLast bool      `json:"isLast"`
}

func findProjects(ctx context.Context, c *client, query url.Values) ([]project, error) {
	query.Set("maxResults", "100")
	query.Set("expand", "description,lead,url")
	var projects []project
	for _, status := range []string{"live", "archived"} {
		query.Set("status", status)
		for start := 0; ; {
			query.Set("startAt", strconv.Itoa(start))
			var page projectPage
			if err := c.request(ctx, "GET", "/project/search", query, nil, &page); err != nil {
				return nil, err
			}
			for _, p := range page.Values {
				p.Archived = status == "archived"
				projects = append(projects, p)
			}
			if page.IsLast {
				break
			}
			if len(page.Values) == 0 {
				return nil, fmt.Errorf("Jira returned an empty non-final project page at offset %d", start)
			}
			start += len(page.Values)
		}
	}
	return projects, nil
}

func projectFields() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"key":                  {Type: schema.TypeString, Required: true},
		"name":                 {Type: schema.TypeString, Required: true},
		"project_type_key":     {Type: schema.TypeString, Required: true, ForceNew: true},
		"project_template_key": {Type: schema.TypeString, Required: true, ForceNew: true},
		"lead_account_id":      {Type: schema.TypeString, Required: true},
		"description":          {Type: schema.TypeString, Optional: true},
		"url":                  {Type: schema.TypeString, Optional: true},
		"archived":             {Type: schema.TypeBool, Optional: true, Default: false},
	}
}

func resourceProject() *schema.Resource {
	return &schema.Resource{
		CreateContext: createProject,
		ReadContext:   readProject,
		UpdateContext: updateProject,
		DeleteContext: deleteProject,
		Importer:      &schema.ResourceImporter{StateContext: schema.ImportStatePassthroughContext},
		Schema:        projectFields(),
	}
}

func projectPayload(d *schema.ResourceData, creating bool) map[string]interface{} {
	payload := map[string]interface{}{
		"key": d.Get("key"), "name": d.Get("name"), "leadAccountId": d.Get("lead_account_id"),
		"description": d.Get("description"), "url": d.Get("url"),
	}
	if creating {
		payload["projectTypeKey"] = d.Get("project_type_key")
		payload["projectTemplateKey"] = d.Get("project_template_key")
	}
	return payload
}

func createProject(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c := meta.(*client)
	var result struct {
		ID json.Number `json:"id"`
	}
	if err := c.request(ctx, "POST", "/project", nil, projectPayload(d, true), &result); err != nil {
		return diag.FromErr(err)
	}
	if result.ID == "" {
		return diag.Errorf("Jira created a project but did not return its ID; locate it manually before retrying")
	}
	d.SetId(result.ID.String())
	if d.Get("archived").(bool) {
		if err := c.request(ctx, "POST", "/project/"+d.Id()+"/archive", nil, nil, nil); err != nil {
			return diag.FromErr(err)
		}
	}
	return readProjectState(ctx, d, meta, true)
}

func readProject(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	return readProjectState(ctx, d, meta, false)
}

func readProjectState(ctx context.Context, d *schema.ResourceData, meta interface{}, creating bool) diag.Diagnostics {
	c := meta.(*client)
	query := url.Values{"id": {d.Id()}}
	projects, err := findProjects(ctx, c, query)
	if err != nil {
		return diag.FromErr(err)
	}
	if len(projects) == 0 {
		if creating {
			return diag.Errorf("Jira created project %q but it is not yet visible in project search; inspect Terraform state before retrying", d.Id())
		}
		d.SetId("")
		return nil
	}
	if len(projects) != 1 || projects[0].ID != d.Id() {
		return diag.Errorf("Jira returned unexpected projects for project ID %q", d.Id())
	}
	p := projects[0]
	if p.Lead == nil {
		return diag.Errorf("Jira did not return the lead for project %q", d.Id())
	}
	for k, v := range map[string]interface{}{
		"key": p.Key, "name": p.Name, "description": p.Description, "url": p.URL,
		"lead_account_id": p.Lead.AccountID, "archived": p.Archived, "project_type_key": p.ProjectTypeKey,
	} {
		if err := d.Set(k, v); err != nil {
			return diag.FromErr(err)
		}
	}
	return nil
}

func updateProject(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c := meta.(*client)
	id := d.Id()
	old, newArchived := d.GetChange("archived")
	wasArchived, archived := old.(bool), newArchived.(bool)
	if wasArchived && !archived {
		if err := c.request(ctx, "POST", "/project/"+id+"/restore", nil, nil, nil); err != nil {
			return diag.FromErr(err)
		}
	}
	if d.HasChanges("key", "name", "lead_account_id", "description", "url") {
		if err := c.request(ctx, "PUT", "/project/"+id, nil, projectPayload(d, false), nil); err != nil {
			return diag.FromErr(err)
		}
	}
	if !wasArchived && archived {
		if err := c.request(ctx, "POST", "/project/"+id+"/archive", nil, nil, nil); err != nil {
			return diag.FromErr(err)
		}
	}
	return readProject(ctx, d, meta)
}

func deleteProject(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c := meta.(*client)
	if d.Get("archived").(bool) {
		err := c.request(ctx, "POST", "/project/"+d.Id()+"/restore", nil, nil, nil)
		if err != nil && !notFound(err) {
			return diag.FromErr(err)
		}
	}
	err := c.request(ctx, "DELETE", "/project/"+d.Id(), url.Values{"enableUndo": {"true"}}, nil, nil)
	if err != nil && !notFound(err) {
		return diag.FromErr(err)
	}
	return nil
}

func dataProject() *schema.Resource {
	return &schema.Resource{
		ReadContext: readDataProject,
		Schema: map[string]*schema.Schema{
			"project_id_or_key": {Type: schema.TypeString, Required: true},
			"key":               {Type: schema.TypeString, Computed: true},
			"name":              {Type: schema.TypeString, Computed: true},
			"description":       {Type: schema.TypeString, Computed: true},
			"url":               {Type: schema.TypeString, Computed: true},
			"project_type_key":  {Type: schema.TypeString, Computed: true},
			"lead_account_id":   {Type: schema.TypeString, Computed: true},
			"archived":          {Type: schema.TypeBool, Computed: true},
		},
	}
}

func readDataProject(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c := meta.(*client)
	identifier := d.Get("project_id_or_key").(string)
	query := url.Values{}
	if _, err := strconv.ParseInt(identifier, 10, 64); err == nil {
		query.Set("id", identifier)
	} else {
		query.Set("keys", identifier)
	}
	projects, err := findProjects(ctx, c, query)
	if err != nil {
		return diag.FromErr(err)
	}
	if len(projects) != 1 {
		return diag.Errorf("Jira returned %d projects for %q; expected exactly one", len(projects), identifier)
	}
	p := projects[0]
	if p.ID == "" {
		return diag.Errorf("Jira returned a project without an ID")
	}
	d.SetId(p.ID)
	lead := ""
	if p.Lead != nil {
		lead = p.Lead.AccountID
	}
	for k, v := range map[string]interface{}{
		"key": p.Key, "name": p.Name, "description": p.Description, "url": p.URL,
		"project_type_key": p.ProjectTypeKey, "lead_account_id": lead, "archived": p.Archived,
	} {
		if err := d.Set(k, v); err != nil {
			return diag.FromErr(err)
		}
	}
	return nil
}

func dataProjects() *schema.Resource {
	return &schema.Resource{
		ReadContext: readDataProjects,
		Schema: map[string]*schema.Schema{
			"query": {Type: schema.TypeString, Optional: true},
			"projects": {Type: schema.TypeList, Computed: true, Elem: &schema.Resource{Schema: map[string]*schema.Schema{
				"id":               {Type: schema.TypeString, Computed: true},
				"key":              {Type: schema.TypeString, Computed: true},
				"name":             {Type: schema.TypeString, Computed: true},
				"project_type_key": {Type: schema.TypeString, Computed: true},
				"archived":         {Type: schema.TypeBool, Computed: true},
			}}},
		},
	}
}

func readDataProjects(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	query := url.Values{}
	if text := d.Get("query").(string); text != "" {
		query.Set("query", text)
	}
	projects, err := findProjects(ctx, meta.(*client), query)
	if err != nil {
		return diag.FromErr(err)
	}
	values := make([]map[string]interface{}, 0, len(projects))
	for _, p := range projects {
		values = append(values, map[string]interface{}{
			"id": p.ID, "key": p.Key, "name": p.Name,
			"project_type_key": p.ProjectTypeKey, "archived": p.Archived,
		})
	}
	if err := d.Set("projects", values); err != nil {
		return diag.FromErr(err)
	}
	d.SetId("projects")
	return nil
}
