package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func TestProviderSchema(t *testing.T) {
	if err := New().InternalValidate(); err != nil {
		t.Fatal(err)
	}
}

func TestProjectSearchPaginationAndArchive(t *testing.T) {
	var calls []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, ok := r.BasicAuth()
		if !ok || user != "user" || password != "token" {
			t.Error("missing basic authentication")
		}
		if r.URL.Path != "/rest/api/3/project/search" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("expand") != "description,lead,url" || q.Get("maxResults") != "100" {
			t.Errorf("unexpected search options: %v", q)
		}
		calls = append(calls, q.Get("status")+":"+q.Get("startAt"))
		switch calls[len(calls)-1] {
		case "live:0":
			fmt.Fprint(w, `{"isLast":false,"values":[{"id":"1","key":"A"}]}`)
		case "live:1":
			fmt.Fprint(w, `{"isLast":true,"values":[{"id":"2","key":"B"}]}`)
		case "archived:0":
			fmt.Fprint(w, `{"isLast":true,"values":[{"id":"3","key":"C"}]}`)
		default:
			t.Errorf("unexpected page: %v", q)
		}
	}))
	defer s.Close()
	c, err := newClient(s.URL, "user", "token")
	if err != nil {
		t.Fatal(err)
	}
	got, err := findProjects(context.Background(), c, url.Values{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(calls, []string{"live:0", "live:1", "archived:0"}) || len(got) != 3 || got[0].Archived || got[1].Archived || !got[2].Archived {
		t.Fatalf("unexpected search results: %#v; calls %v", got, calls)
	}
}

func TestProjectSearchRejectsBrokenPagination(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"isLast":false,"values":[]}`)
	}))
	defer s.Close()
	c, _ := newClient(s.URL, "user", "token")
	_, err := findProjects(context.Background(), c, url.Values{})
	if err == nil || !strings.Contains(err.Error(), "empty non-final") {
		t.Fatalf("expected pagination error, got %v", err)
	}
}

func TestCreateProjectRetainsIDOnArchiveFailure(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/3/project":
			var body map[string]interface{}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if body["projectTemplateKey"] != "template" || body["projectTypeKey"] != "software" {
				t.Errorf("project template not sent: %v", body)
			}
			fmt.Fprint(w, `{"id":123,"key":"ABC"}`)
		case "/rest/api/3/project/123/archive":
			http.Error(w, "permission denied", http.StatusForbidden)
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
		}
	}))
	defer s.Close()
	c, _ := newClient(s.URL, "user", "token")
	d := schema.TestResourceDataRaw(t, resourceProject().Schema, map[string]interface{}{
		"key": "ABC", "name": "Example", "project_type_key": "software",
		"project_template_key": "template", "lead_account_id": "lead", "archived": true,
	})
	diags := createProject(context.Background(), d, c)
	if !diags.HasError() || d.Id() != "123" {
		t.Fatalf("expected error and retained ID; got %v, %q", diags, d.Id())
	}
}

func TestCreateRetainsIDWhenObjectNotYetVisible(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			fmt.Fprint(w, `{"id":"123"}`)
			return
		}
		if r.URL.Path == "/rest/api/3/project/search" {
			fmt.Fprint(w, `{"isLast":true,"values":[]}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer s.Close()
	c, _ := newClient(s.URL, "user", "token")
	tests := []struct {
		name   string
		res    *schema.Resource
		values map[string]interface{}
	}{
		{"project", resourceProject(), map[string]interface{}{"key": "ABC", "name": "Example", "project_type_key": "software", "project_template_key": "template", "lead_account_id": "lead"}},
		{"version", resourceVersion(), map[string]interface{}{"project_id": "100", "name": "Example"}},
		{"component", resourceComponent(), map[string]interface{}{"project_key": "ABC", "name": "Example"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := schema.TestResourceDataRaw(t, tt.res.Schema, tt.values)
			diags := tt.res.CreateContext(context.Background(), d, c)
			if !diags.HasError() || d.Id() != "123" {
				t.Fatalf("expected error and retained ID; got %v, %q", diags, d.Id())
			}
		})
	}
}

func TestCreateVersionReleasesAfterCreate(t *testing.T) {
	var requests []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		switch r.Method + " " + r.URL.Path {
		case "POST /rest/api/3/version":
			var payload map[string]interface{}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			if payload["projectId"] != float64(100) {
				t.Errorf("incorrect project ID: %v", payload)
			}
			if _, found := payload["released"]; found {
				t.Error("released is not supported on creation")
			}
			fmt.Fprint(w, `{"id":"42"}`)
		case "PUT /rest/api/3/version/42":
			var payload map[string]interface{}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			if payload["released"] != true {
				t.Errorf("version was not released: %v", payload)
			}
			fmt.Fprint(w, `{}`)
		case "GET /rest/api/3/version/42":
			fmt.Fprint(w, `{"id":"42","projectId":100,"name":"1.0","released":true}`)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer s.Close()
	c, _ := newClient(s.URL, "user", "token")
	d := schema.TestResourceDataRaw(t, resourceVersion().Schema, map[string]interface{}{
		"project_id": "100", "name": "1.0", "released": true,
	})
	diags := createVersion(context.Background(), d, c)
	if diags.HasError() || d.Id() != "42" || !d.Get("released").(bool) {
		t.Fatalf("unexpected create result: %v, %q", diags, d.Id())
	}
	if !reflect.DeepEqual(requests, []string{"POST /rest/api/3/version", "PUT /rest/api/3/version/42", "GET /rest/api/3/version/42"}) {
		t.Fatalf("unexpected calls: %v", requests)
	}
}

func TestComponentClearsLeadAndRefreshes(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PUT" {
			var payload map[string]interface{}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			if payload["leadAccountId"] != "" {
				t.Errorf("lead must be explicitly cleared: %v", payload)
			}
		} else if r.Method == "GET" {
			fmt.Fprint(w, `{"id":"55","project":"ABC","name":"Backend","assigneeType":"PROJECT_DEFAULT"}`)
		} else {
			t.Errorf("unexpected method %s", r.Method)
		}
	}))
	defer s.Close()
	c, _ := newClient(s.URL, "user", "token")
	d := schema.TestResourceDataRaw(t, resourceComponent().Schema, map[string]interface{}{
		"project_key": "ABC", "name": "Backend",
	})
	d.SetId("55")
	diags := updateComponent(context.Background(), d, c)
	if diags.HasError() || d.Get("lead_account_id") != "" {
		t.Fatalf("unexpected update result: %v", diags)
	}
}

func TestAPIErrorsAndRedirects(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rest/api/3/redirect" {
			http.Redirect(w, r, "/rest/api/3/target", http.StatusFound)
			return
		}
		http.Error(w, "denied", http.StatusForbidden)
	}))
	defer s.Close()
	c, _ := newClient(s.URL, "user", "token")
	for _, path := range []string{"/redirect", "/denied"} {
		if err := c.request(context.Background(), "GET", path, nil, nil, nil); err == nil {
			t.Errorf("expected error for %s", path)
		}
	}
}
