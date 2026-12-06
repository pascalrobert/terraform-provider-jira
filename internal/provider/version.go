package provider

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

type version struct {
	ID          string `json:"id"`
	ProjectID   int64  `json:"projectId"`
	Name        string `json:"name"`
	Description string `json:"description"`
	StartDate   string `json:"startDate"`
	ReleaseDate string `json:"releaseDate"`
	Archived    bool   `json:"archived"`
	Released    bool   `json:"released"`
}

func validateProjectID(value interface{}, key string) ([]string, []error) {
	id, err := strconv.ParseInt(value.(string), 10, 64)
	if err != nil || id <= 0 {
		return nil, []error{fmt.Errorf("%s must be a positive numeric Jira project ID", key)}
	}
	return nil, nil
}

func validateDate(value interface{}, key string) ([]string, []error) {
	s := value.(string)
	if s != "" {
		if _, err := time.Parse("2006-01-02", s); err != nil {
			return nil, []error{fmt.Errorf("%s must be a date in YYYY-MM-DD format", key)}
		}
	}
	return nil, nil
}

func resourceVersion() *schema.Resource {
	return &schema.Resource{
		CreateContext: createVersion, ReadContext: readVersion, UpdateContext: updateVersion, DeleteContext: deleteVersion,
		Importer: &schema.ResourceImporter{StateContext: schema.ImportStatePassthroughContext},
		Schema: map[string]*schema.Schema{
			"project_id":   {Type: schema.TypeString, Required: true, ForceNew: true, ValidateFunc: validateProjectID},
			"name":         {Type: schema.TypeString, Required: true},
			"description":  {Type: schema.TypeString, Optional: true},
			"start_date":   {Type: schema.TypeString, Optional: true, ValidateFunc: validateDate},
			"release_date": {Type: schema.TypeString, Optional: true, ValidateFunc: validateDate},
			"archived":     {Type: schema.TypeBool, Optional: true, Default: false},
			"released":     {Type: schema.TypeBool, Optional: true, Default: false},
		},
	}
}

func versionPayload(d *schema.ResourceData, creating bool) map[string]interface{} {
	payload := map[string]interface{}{
		"name": d.Get("name"), "description": d.Get("description"),
		"archived": d.Get("archived"),
	}
	for _, field := range []struct{ schema, api string }{{"start_date", "startDate"}, {"release_date", "releaseDate"}} {
		date := d.Get(field.schema).(string)
		if date != "" {
			payload[field.api] = date
		} else if !creating {
			payload[field.api] = nil
		}
	}
	if creating {
		id, _ := strconv.ParseInt(d.Get("project_id").(string), 10, 64)
		payload["projectId"] = id
	} else {
		payload["released"] = d.Get("released")
	}
	return payload
}

func createVersion(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c := meta.(*client)
	var result version
	if err := c.request(ctx, "POST", "/version", nil, versionPayload(d, true), &result); err != nil {
		return diag.FromErr(err)
	}
	if result.ID == "" {
		return diag.Errorf("Jira created a version but did not return its ID; locate it manually before retrying")
	}
	d.SetId(result.ID)
	if d.Get("released").(bool) {
		if err := c.request(ctx, "PUT", "/version/"+url.PathEscape(d.Id()), nil, versionPayload(d, false), nil); err != nil {
			return diag.FromErr(err)
		}
	}
	return readVersionState(ctx, d, meta, true)
}

func readVersion(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	return readVersionState(ctx, d, meta, false)
}

func readVersionState(ctx context.Context, d *schema.ResourceData, meta interface{}, creating bool) diag.Diagnostics {
	var v version
	err := meta.(*client).request(ctx, "GET", "/version/"+url.PathEscape(d.Id()), nil, nil, &v)
	if notFound(err) {
		if creating {
			return diag.Errorf("Jira created version %q but it is not yet visible; inspect Terraform state before retrying", d.Id())
		}
		d.SetId("")
		return nil
	}
	if err != nil {
		return diag.FromErr(err)
	}
	if v.ID == "" || v.ProjectID <= 0 {
		return diag.Errorf("Jira returned a version without its ID or project ID")
	}
	for k, value := range map[string]interface{}{
		"project_id": strconv.FormatInt(v.ProjectID, 10), "name": v.Name, "description": v.Description,
		"start_date": v.StartDate, "release_date": v.ReleaseDate, "archived": v.Archived, "released": v.Released,
	} {
		if err := d.Set(k, value); err != nil {
			return diag.FromErr(err)
		}
	}
	return nil
}

func updateVersion(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	if err := meta.(*client).request(ctx, "PUT", "/version/"+url.PathEscape(d.Id()), nil, versionPayload(d, false), nil); err != nil {
		return diag.FromErr(err)
	}
	return readVersion(ctx, d, meta)
}

func deleteVersion(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	err := meta.(*client).request(ctx, "DELETE", "/version/"+url.PathEscape(d.Id()), nil, nil, nil)
	if err != nil && !notFound(err) {
		return diag.FromErr(err)
	}
	return nil
}
