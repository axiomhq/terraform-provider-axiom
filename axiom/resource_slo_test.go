package axiom

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync"
	"testing"

	"github.com/axiomhq/axiom-go/axiom"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/assert"
)

func TestOrderSLOAlerts(t *testing.T) {
	prior := []sloAlertModel{
		{ID: types.StringValue("b"), Type: types.StringValue("burn_rate")},
		{ID: types.StringUnknown(), Type: types.StringValue("new_group")},
	}
	got := []axiom.SLOAlert{{ID: "x", Type: "new_group"}, {ID: "b", Type: "burn_rate"}, {ID: "z", Type: "slo_failing"}}
	ordered := orderSLOAlerts(prior, got)
	var ids []string
	for _, a := range ordered {
		ids = append(ids, a.ID)
	}
	assert.Equal(t, []string{"b", "x", "z"}, ids)
}

func TestSLOResourceLifecycle(t *testing.T) {
	for _, env := range []string{"AXIOM_URL", "AXIOM_TOKEN", "AXIOM_ORG_ID", "AXIOM_EDGE_URL", "AXIOM_EDGE", "AXIOM_API_TOKEN", "AXIOM_BASE_URL"} {
		t.Setenv(env, "")
	}
	var mu sync.Mutex
	var stored map[string]any
	var bodies []map[string]any
	nextAlert := 0
	mux := http.NewServeMux()
	handler := func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method != http.MethodPost && stored == nil {
			writeError(w, 404, "slo not found")
			return
		}
		switch r.Method {
		case http.MethodPost, http.MethodPut:
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			bodies = append(bodies, body)
			alerts, _ := body["alerts"].([]any)
			for _, a := range alerts {
				alert := a.(map[string]any)
				if alert["id"] == nil {
					nextAlert++
					alert["id"] = fmt.Sprintf("mon_%d", nextAlert)
				}
			}
			if body["labelIds"] == nil {
				body["labelIds"] = []any{}
			}
			body["id"] = "slo_test"
			body["createdAt"] = "2026-01-01T00:00:00Z"
			body["createdBy"] = "usr_test"
			stored = body
			writeJSON(w, 200, stored)
		case http.MethodGet:
			writeJSON(w, 200, stored)
		case http.MethodDelete:
			stored = nil
			w.WriteHeader(204)
		default:
			w.WriteHeader(405)
		}
	}
	mux.HandleFunc("/v2/slos", handler)
	mux.HandleFunc("/v2/slos/slo_test", handler)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	config := func(body string) string {
		return fmt.Sprintf(`provider "axiom" {
  api_token = "xaat-local-test"
  base_url = %q
}
resource "axiom_slo" "test" {
  %s
}`, srv.URL, body)
	}
	base := `name = "Checkout availability"
  interval_minutes = 5
  sli = {
    queries = [{ name = "sli", query = "['logs'] | summarize good = countif(status < 500), total = count()" }]
  }`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"axiom": providerserver.NewProtocol6WithError(NewAxiomProvider()),
		},
		Steps: []resource.TestStep{
			{
				Config: config(base + `
  description = "Checkout"
  target = 99.5
  window_days = 14
  second_delay = 10
  backfill_days = 7
  labels = []
  alerts = [
    { type = "burn_rate", burn_rate = 10, window_minutes = 60, interval_minutes = 5, notifier_ids = ["ntf_1"] },
    { type = "slo_failing", interval_minutes = 10, name = "Budget gone", notify_every_run = true, trigger_from_n_runs = 3, trigger_after_n_positive_results = 2, second_delay = 30, include_chart = true, message_title_template = "{{.Title}}", metadata = { team = "a" }, labels = ["lbl_1"], disabled_until = "2030-01-01T00:00:00Z" },
  ]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_slo.test", "id", "slo_test"),
					resource.TestCheckResourceAttr("axiom_slo.test", "target", "99.5"),
					resource.TestCheckResourceAttr("axiom_slo.test", "window_days", "14"),
					resource.TestCheckResourceAttr("axiom_slo.test", "sli.kind", "event"),
					resource.TestCheckResourceAttr("axiom_slo.test", "alerts.0.id", "mon_1"),
					resource.TestCheckResourceAttr("axiom_slo.test", "alerts.1.id", "mon_2"),
					resource.TestCheckResourceAttr("axiom_slo.test", "alerts.0.burn_rate", "10"),
					resource.TestCheckResourceAttr("axiom_slo.test", "alerts.1.name", "Budget gone"),
					resource.TestCheckResourceAttr("axiom_slo.test", "alerts.1.notify_every_run", "true"),
					resource.TestCheckResourceAttr("axiom_slo.test", "alerts.1.trigger_from_n_runs", "3"),
					resource.TestCheckResourceAttr("axiom_slo.test", "alerts.1.second_delay", "30"),
					resource.TestCheckResourceAttr("axiom_slo.test", "alerts.1.include_chart", "true"),
					resource.TestCheckResourceAttr("axiom_slo.test", "alerts.1.metadata.team", "a"),
					resource.TestCheckResourceAttr("axiom_slo.test", "alerts.1.labels.0", "lbl_1"),
				),
			},
			{
				ResourceName:            "axiom_slo.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"backfill_days"},
			},
			{
				Config: config(base + `
  disabled = true
  alerts = [
    { type = "burn_rate", burn_rate = 10, window_minutes = 60, interval_minutes = 5, notifier_ids = ["ntf_1"] },
    { type = "stopped_reporting", window_minutes = 30, interval_minutes = 10 },
  ]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_slo.test", "disabled", "true"),
					resource.TestCheckResourceAttr("axiom_slo.test", "target", "99.9"),
					resource.TestCheckResourceAttr("axiom_slo.test", "alerts.0.id", "mon_1"),
					resource.TestCheckResourceAttr("axiom_slo.test", "alerts.1.id", "mon_3"),
					func(*terraform.State) error {
						mu.Lock()
						defer mu.Unlock()
						last := bodies[len(bodies)-1]
						second := last["alerts"].([]any)[1].(map[string]any)
						assert.Equal(t, "stopped_reporting", second["type"])
						// The new alert must not take the settings of the slo_failing alert it replaced at that index.
						for _, k := range []string{"name", "notifyEveryRun", "triggerFromNRuns", "secondDelay", "includeChart", "messageTitleTemplate", "disabledUntil"} {
							assert.Nil(t, second[k], k)
						}
						assert.Empty(t, second["metadata"], "metadata")
						assert.Empty(t, second["labelIds"], "labelIds")
						return nil
					},
				),
			},
			{
				Config: config(base + `
  alerts = [
    { type = "burn_rate", burn_rate = 10, window_minutes = 60, interval_minutes = 5, name = "Fast burn", alert_on_no_data = true },
    { type = "burn_rate", burn_rate = 6, window_minutes = 360, interval_minutes = 30 },
  ]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_slo.test", "alerts.0.id", "mon_1"),
					resource.TestCheckResourceAttr("axiom_slo.test", "alerts.1.id", "mon_4"),
				),
			},
			{
				// Removing the first alert keeps the second as it was: its own monitor, and not the first alert's settings.
				Config: config(base + `
  alerts = [
    { type = "burn_rate", burn_rate = 6, window_minutes = 360, interval_minutes = 30 },
  ]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_slo.test", "alerts.#", "1"),
					resource.TestCheckResourceAttr("axiom_slo.test", "alerts.0.id", "mon_4"),
					resource.TestCheckNoResourceAttr("axiom_slo.test", "alerts.0.name"),
					func(*terraform.State) error {
						mu.Lock()
						defer mu.Unlock()
						only := bodies[len(bodies)-1]["alerts"].([]any)[0].(map[string]any)
						assert.Equal(t, "mon_4", only["id"])
						assert.Nil(t, only["name"])
						assert.Nil(t, only["alertOnNoData"])
						return nil
					},
				),
			},
			{
				Config: config(`name = "Latency"
  interval_minutes = 1
  sli = {
    kind = "time"
    condition = { operator = "<", threshold = 800 }
    queries = [{ name = "sli", query = "['logs'] | summarize p95 = percentile(duration, 95)", query_type = "apl" }]
  }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_slo.test", "sli.kind", "time"),
					resource.TestCheckResourceAttr("axiom_slo.test", "sli.condition.operator", "<"),
					resource.TestCheckResourceAttr("axiom_slo.test", "sli.condition.threshold", "800"),
					resource.TestCheckResourceAttr("axiom_slo.test", "sli.queries.0.query_type", "apl"),
					resource.TestCheckResourceAttr("axiom_slo.test", "alerts.#", "0"),
				),
			},
		},
	})
}

func TestSLOResourceValidation(t *testing.T) {
	cfg := func(body string) string {
		return `provider "axiom" {
  api_token = "xaat-local-test"
  base_url = "http://127.0.0.1:1"
}
resource "axiom_slo" "test" {
  name = "x"
  interval_minutes = 1
  ` + body + `
}`
	}
	cases := map[string]struct{ body, err string }{
		"time needs condition":    {`sli = { kind = "time", queries = [{ name = "sli", query = "q" }] }`, "needs a condition"},
		"event rejects condition": {`sli = { condition = { operator = "<", threshold = 1 }, queries = [{ name = "sli", query = "q" }] }`, "does not take a condition"},
		"triggers": {`sli = { queries = [{ name = "sli", query = "q" }] }
  alerts = [{ type = "new_group", interval_minutes = 1, trigger_from_n_runs = 1, trigger_after_n_positive_results = 2 }]`, "cannot be more than"},
		"burn rate needs rate": {`sli = { queries = [{ name = "sli", query = "q" }] }
  alerts = [{ type = "burn_rate", window_minutes = 5, interval_minutes = 1 }]`, "positive burn_rate"},
		"budget needs window": {`sli = { queries = [{ name = "sli", query = "q" }] }
  alerts = [{ type = "budget_rate", budget_percent = 2, interval_minutes = 1 }]`, "needs window_minutes"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
					"axiom": providerserver.NewProtocol6WithError(NewAxiomProvider()),
				},
				Steps: []resource.TestStep{{Config: cfg(c.body), PlanOnly: true, ExpectError: regexp.MustCompile(c.err)}},
			})
		})
	}
}

func TestSLOResourceSchemaIsValid(t *testing.T) {
	srv, err := providerserver.NewProtocol6WithError(NewAxiomProvider())()
	assert.NoError(t, err)
	resp, err := srv.GetProviderSchema(t.Context(), &tfprotov6.GetProviderSchemaRequest{})
	assert.NoError(t, err)
	assert.Empty(t, resp.Diagnostics)
	assert.Contains(t, resp.ResourceSchemas, "axiom_slo")
}
