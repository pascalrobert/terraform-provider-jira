package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func TestTerraformVersionAndComponentLifecycle(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("set TF_ACC=1 to run Terraform CLI integration tests")
	}
	var mu sync.Mutex
	objects := map[string]map[string]interface{}{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		path := r.URL.Path
		kind := ""
		switch path {
		case "/rest/api/3/version", "/rest/api/3/version/42":
			kind = "version"
		case "/rest/api/3/component", "/rest/api/3/component/55":
			kind = "component"
		default:
			t.Errorf("unexpected path %s", path)
			http.Error(w, "unexpected path", http.StatusInternalServerError)
			return
		}
		switch r.Method {
		case "POST":
			object := map[string]interface{}{}
			if err := json.NewDecoder(r.Body).Decode(&object); err != nil {
				t.Error(err)
			}
			if kind == "version" {
				object["id"] = "42"
				object["released"] = false
			} else {
				object["id"] = "55"
			}
			objects[kind] = object
			json.NewEncoder(w).Encode(object)
		case "GET":
			object, ok := objects[kind]
			if !ok {
				http.NotFound(w, r)
				return
			}
			json.NewEncoder(w).Encode(object)
		case "PUT":
			var changes map[string]interface{}
			if err := json.NewDecoder(r.Body).Decode(&changes); err != nil {
				t.Error(err)
			}
			for key, value := range changes {
				objects[kind][key] = value
			}
			json.NewEncoder(w).Encode(objects[kind])
		case "DELETE":
			delete(objects, kind)
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected method %s", r.Method)
			http.Error(w, "unexpected method", http.StatusInternalServerError)
		}
	}))
	defer server.Close()
	config := func(name, date string, released bool) string {
		return fmt.Sprintf(`
	provider "jira" {
	  url = %q
	  email = "user"
	  api_token = "token"
	}
	resource "jira_version" "example" {
	  project_id = "100"
	  name = %q
	  description = "Version"
	  start_date = %q
	  released = %t
	}
	resource "jira_component" "example" {
	  project_key = "ABC"
	  name = %q
	  description = "Component"
	  assignee_type = "PROJECT_DEFAULT"
	}
	`, server.URL, name, date, released, name)
	}
	resource.UnitTest(t, resource.TestCase{
		ProviderFactories: map[string]func() (*schema.Provider, error){"jira": func() (*schema.Provider, error) { return New(), nil }},
		Steps: []resource.TestStep{
			{Config: config("First", "2026-01-02", false), Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("jira_version.example", "name", "First"),
				resource.TestCheckResourceAttr("jira_component.example", "name", "First"),
			)},
			{Config: config("Second", "", true), Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("jira_version.example", "name", "Second"),
				resource.TestCheckResourceAttr("jira_version.example", "released", "true"),
				resource.TestCheckResourceAttr("jira_version.example", "start_date", ""),
				resource.TestCheckResourceAttr("jira_component.example", "name", "Second"),
			)},
			{ResourceName: "jira_version.example", ImportState: true, ImportStateVerify: true},
			{ResourceName: "jira_component.example", ImportState: true, ImportStateVerify: true},
		},
	})
}

func TestTerraformProjectLifecycle(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("set TF_ACC=1 to run Terraform CLI integration tests")
	}
	var mu sync.Mutex
	created, archived := false, false
	name := "Example"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method + " " + r.URL.Path {
		case "POST /rest/api/3/project":
			created = true
			fmt.Fprint(w, `{"id":123,"key":"ABC"}`)
		case "GET /rest/api/3/project/search":
			values := []map[string]interface{}{}
			if created && (r.URL.Query().Get("status") == "archived") == archived {
				values = append(values, map[string]interface{}{
					"id": "123", "key": "ABC", "name": name, "projectTypeKey": "software",
					"lead": map[string]string{"accountId": "lead"}, "description": "A project",
				})
			}
			json.NewEncoder(w).Encode(map[string]interface{}{"isLast": true, "values": values})
		case "PUT /rest/api/3/project/123":
			var payload struct {
				Name string `json:"name"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			name = payload.Name
			fmt.Fprint(w, `{}`)
		case "POST /rest/api/3/project/123/archive":
			archived = true
			w.WriteHeader(http.StatusNoContent)
		case "POST /rest/api/3/project/123/restore":
			archived = false
			w.WriteHeader(http.StatusNoContent)
		case "DELETE /rest/api/3/project/123":
			if archived {
				http.Error(w, "archived", http.StatusBadRequest)
				return
			}
			created = false
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			http.Error(w, "unexpected request", http.StatusInternalServerError)
		}
	}))
	defer server.Close()
	config := func(name string, archived bool) string {
		return fmt.Sprintf(`
provider "jira" {
  url = %q
  email = "user"
  api_token = "token"
}
resource "jira_project" "example" {
  key = "ABC"
  name = %q
  project_type_key = "software"
  project_template_key = "example-template"
  lead_account_id = "lead"
  description = "A project"
  archived = %t
}
data "jira_project" "example" {
  project_id_or_key = jira_project.example.key
}
data "jira_projects" "all" {
  depends_on = [jira_project.example]
}
`, server.URL, name, archived)
	}
	checks := func(name, archived string) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr("jira_project.example", "name", name),
			resource.TestCheckResourceAttr("jira_project.example", "archived", archived),
			resource.TestCheckResourceAttr("data.jira_project.example", "archived", archived),
			resource.TestCheckResourceAttr("data.jira_projects.all", "projects.#", "1"),
			resource.TestCheckResourceAttr("data.jira_projects.all", "projects.0.archived", archived),
		)
	}
	resource.UnitTest(t, resource.TestCase{
		ProviderFactories: map[string]func() (*schema.Provider, error){"jira": func() (*schema.Provider, error) { return New(), nil }},
		Steps: []resource.TestStep{
			{Config: config("Example", false), Check: checks("Example", "false")},
			{Config: config("Example", true), Check: checks("Example", "true")},
			{Config: config("Updated", false), Check: checks("Updated", "false")},
			{Config: config("Updated", true), Check: checks("Updated", "true")},
			{ResourceName: "jira_project.example", ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"project_template_key"}},
		},
	})
}
