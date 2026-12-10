package axiom

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/stretchr/testify/assert"
)

func TestCorrelationResourceLifecycle(t *testing.T) {
	for _, env := range []string{"AXIOM_URL", "AXIOM_TOKEN", "AXIOM_ORG_ID", "AXIOM_EDGE_URL", "AXIOM_EDGE", "AXIOM_API_TOKEN", "AXIOM_BASE_URL"} {
		t.Setenv(env, "")
	}

	createdAt := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	updatedAt := time.Date(2026, 12, 10, 11, 30, 0, 0, time.UTC)
	var mu sync.Mutex
	stored := map[string]map[string]any{}

	write := func(current string, w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var body struct {
			Name           string `json:"name"`
			Slug           string `json:"slug"`
			LogsDataset    string `json:"logsDataset"`
			TracesDataset  string `json:"tracesDataset"`
			MetricsDataset string `json:"metricsDataset"`
		}
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&body); err != nil {
			t.Error(err)
			writeError(w, http.StatusBadRequest, "invalid correlation")
			return
		}
		if body.LogsDataset == "" && body.TracesDataset == "" && body.MetricsDataset == "" {
			writeError(w, http.StatusBadRequest, "at least one dataset is required")
			return
		}
		if body.LogsDataset != "" && (body.LogsDataset == body.TracesDataset || body.LogsDataset == body.MetricsDataset) ||
			body.TracesDataset != "" && body.TracesDataset == body.MetricsDataset {
			writeError(w, http.StatusBadRequest, "Dataset "+body.LogsDataset+" is selected more than once")
			return
		}
		if r.Method == http.MethodPut && stored[current] == nil {
			writeError(w, http.StatusNotFound, "Correlation not found")
			return
		}
		if stored[body.Slug] != nil && body.Slug != current {
			writeError(w, http.StatusConflict, "A correlation with this slug already exists")
			return
		}
		for slug, existing := range stored {
			if slug == current || slug == body.Slug {
				continue
			}
			for _, dataset := range []string{body.LogsDataset, body.TracesDataset, body.MetricsDataset} {
				if dataset == "" {
					continue
				}
				if existing["logsDataset"] == dataset || existing["tracesDataset"] == dataset || existing["metricsDataset"] == dataset {
					writeError(w, http.StatusConflict, `Dataset is already in correlation "Payments"`)
					return
				}
			}
		}
		created := createdAt
		if previous := stored[current]; previous != nil {
			created = previous["createdAt"].(time.Time)
		}
		if r.Method == http.MethodPut {
			delete(stored, current)
		}
		item := map[string]any{
			"name":      body.Name,
			"slug":      body.Slug,
			"createdAt": created,
			"updatedAt": updatedAt,
		}
		if r.Method == http.MethodPost {
			item["updatedAt"] = createdAt
		}
		if body.LogsDataset != "" {
			item["logsDataset"] = body.LogsDataset
		}
		if body.TracesDataset != "" {
			item["tracesDataset"] = body.TracesDataset
		}
		if body.MetricsDataset != "" {
			item["metricsDataset"] = body.MetricsDataset
		}
		stored[body.Slug] = item
		status := http.StatusOK
		if r.Method == http.MethodPost {
			status = http.StatusCreated
		}
		writeJSON(w, status, item)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /v2/correlations", func(w http.ResponseWriter, r *http.Request) {
		write("", w, r)
	})
	mux.HandleFunc("PUT /v2/correlations/{slug}", func(w http.ResponseWriter, r *http.Request) {
		write(r.PathValue("slug"), w, r)
	})
	mux.HandleFunc("GET /v2/correlations/{slug}", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		item := stored[r.PathValue("slug")]
		if item == nil {
			writeError(w, http.StatusNotFound, "Correlation not found")
			return
		}
		writeJSON(w, http.StatusOK, item)
	})
	mux.HandleFunc("DELETE /v2/correlations/{slug}", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		slug := r.PathValue("slug")
		if stored[slug] == nil {
			writeError(w, http.StatusNotFound, "Correlation not found")
			return
		}
		delete(stored, slug)
		w.WriteHeader(http.StatusNoContent)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	config := func(name, slug, extra string) string {
		return fmt.Sprintf(`
provider "axiom" {
  api_token = "xaat-test-correlation"
  base_url  = %q
}
resource "axiom_correlation" "test" {
  name = %q
  slug = %q
  %s
}
`, srv.URL, name, slug, extra)
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"axiom": providerserver.NewProtocol6WithError(NewAxiomProvider()),
		},
		Steps: []resource.TestStep{
			{
				Config:      config("Checkout", "Checkout", `logs_dataset = "checkout-logs"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Slug must match`),
			},
			{
				Config:      config("Checkout", "checkout", ""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Set at least one of logs_dataset, traces_dataset, or metrics_dataset`),
			},
			{
				Config:      config("Checkout", "checkout", "logs_dataset = \"checkout-logs\"\n  traces_dataset = \"checkout-logs\""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`same dataset twice`),
			},
			{
				Config: config("Checkout", "checkout", "logs_dataset = \"checkout-logs\"\n  traces_dataset = \"checkout-traces\""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_correlation.test", "id", "checkout"),
					resource.TestCheckResourceAttr("axiom_correlation.test", "name", "Checkout"),
					resource.TestCheckResourceAttr("axiom_correlation.test", "slug", "checkout"),
					resource.TestCheckResourceAttr("axiom_correlation.test", "logs_dataset", "checkout-logs"),
					resource.TestCheckResourceAttr("axiom_correlation.test", "traces_dataset", "checkout-traces"),
					resource.TestCheckNoResourceAttr("axiom_correlation.test", "metrics_dataset"),
					resource.TestCheckResourceAttr("axiom_correlation.test", "created_at", "2026-12-10T10:00:00Z"),
					resource.TestCheckResourceAttr("axiom_correlation.test", "updated_at", "2026-12-10T10:00:00Z"),
				),
			},
			{ResourceName: "axiom_correlation.test", ImportState: true, ImportStateVerify: true},
			{
				Config: config("Checkout v2", "checkout", "logs_dataset = \"checkout-logs\"\n  metrics_dataset = \"checkout-metrics\""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_correlation.test", "name", "Checkout v2"),
					resource.TestCheckResourceAttr("axiom_correlation.test", "logs_dataset", "checkout-logs"),
					resource.TestCheckResourceAttr("axiom_correlation.test", "metrics_dataset", "checkout-metrics"),
					resource.TestCheckNoResourceAttr("axiom_correlation.test", "traces_dataset"),
					resource.TestCheckResourceAttr("axiom_correlation.test", "created_at", "2026-12-10T10:00:00Z"),
					resource.TestCheckResourceAttr("axiom_correlation.test", "updated_at", "2026-12-10T11:30:00Z"),
				),
			},
			{
				PreConfig: func() {
					mu.Lock()
					defer mu.Unlock()
					stored["payments"] = map[string]any{
						"name":        "Payments",
						"slug":        "payments",
						"createdAt":   createdAt,
						"updatedAt":   createdAt,
						"logsDataset": "payments-logs",
					}
				},
				Config:      config("Checkout v2", "payments", "logs_dataset = \"checkout-logs\""),
				ExpectError: regexp.MustCompile(`A correlation with this slug already exists`),
			},
			{
				Config: config("Checkout v2", "checkout-v2", "logs_dataset = \"checkout-logs\"\n  metrics_dataset = \"checkout-metrics\""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_correlation.test", "id", "checkout-v2"),
					resource.TestCheckResourceAttr("axiom_correlation.test", "slug", "checkout-v2"),
					resource.TestCheckResourceAttr("axiom_correlation.test", "metrics_dataset", "checkout-metrics"),
				),
			},
			{
				PreConfig: func() {
					mu.Lock()
					defer mu.Unlock()
					delete(stored, "checkout-v2")
				},
				Config: config("Checkout v2", "checkout-v2", "logs_dataset = \"checkout-logs\"\n  metrics_dataset = \"checkout-metrics\""),
				Check:  resource.TestCheckResourceAttr("axiom_correlation.test", "id", "checkout-v2"),
			},
		},
	})

	mu.Lock()
	defer mu.Unlock()
	delete(stored, "payments")
	assert.Empty(t, stored)
}
