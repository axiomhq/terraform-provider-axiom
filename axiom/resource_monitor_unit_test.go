package axiom

import (
	"encoding/json"
	"fmt"
	"github.com/stretchr/testify/require"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/assert"

	"github.com/axiomhq/axiom-go/axiom"
)

func TestValidateMonitor_QueryFields(t *testing.T) {
	t.Parallel()

	base := MonitorResourceModel{
		Type: types.StringValue(axiom.MonitorTypeMatchEvent.String()),
	}

	t.Run("requires one query field", func(t *testing.T) {
		t.Parallel()

		diags := validateMonitor(base)
		assert.True(t, diags.HasError())
		assert.Contains(t, diags[0].Summary(), "Exactly one query field is required")
	})

	t.Run("rejects both query fields", func(t *testing.T) {
		t.Parallel()

		plan := base
		plan.APLQuery = types.StringValue("['events']")
		plan.MPLQuery = types.StringValue("`test-metrics`:`http_request_duration_seconds` | align to 1m using avg")

		diags := validateMonitor(plan)
		assert.True(t, diags.HasError())
		assert.Contains(t, diags[0].Summary(), "Exactly one query field is required")
	})

	t.Run("accepts apl query only", func(t *testing.T) {
		t.Parallel()

		plan := base
		plan.APLQuery = types.StringValue("['events']")

		diags := validateMonitor(plan)
		assert.False(t, diags.HasError())
	})

	t.Run("accepts mpl query only", func(t *testing.T) {
		t.Parallel()

		plan := base
		plan.MPLQuery = types.StringValue("`test-metrics`:`http_request_duration_seconds` | align to 1m using avg")

		diags := validateMonitor(plan)
		assert.False(t, diags.HasError())
	})
}

func TestFlattenMonitor_QueryPreference(t *testing.T) {
	t.Parallel()

	monitor := &axiom.Monitor{
		ID:        "monitor-id",
		Name:      "monitor-name",
		APLQuery:  "`test-metrics`:`http_request_duration_seconds` | align to 1m using avg",
		Type:      axiom.MonitorTypeThreshold,
		Operator:  axiom.Above,
		CreatedBy: "user-id",
	}

	t.Run("preserves mpl_query in state when originally configured", func(t *testing.T) {
		t.Parallel()

		currentState := MonitorResourceModel{
			MPLQuery: types.StringValue("`test-metrics`:`http_request_duration_seconds` | align to 1m using avg"),
		}

		state := flattenMonitor(monitor, &currentState)
		assert.True(t, state.APLQuery.IsNull())
		assert.Equal(t, "`test-metrics`:`http_request_duration_seconds` | align to 1m using avg", state.MPLQuery.ValueString())
	})

	t.Run("stores apl_query when no mpl_query preference exists", func(t *testing.T) {
		t.Parallel()

		state := flattenMonitor(monitor, nil)
		assert.Equal(t, "`test-metrics`:`http_request_duration_seconds` | align to 1m using avg", state.APLQuery.ValueString())
		assert.True(t, state.MPLQuery.IsNull())
	})

	t.Run("stores mpl_query when api only returns mpl_query", func(t *testing.T) {
		t.Parallel()

		mplOnlyMonitor := &axiom.Monitor{
			ID:        "monitor-id",
			Name:      "monitor-name",
			MPLQuery:  "`test-metrics`:`http_request_duration_seconds` | align to 1m using avg",
			Type:      axiom.MonitorTypeThreshold,
			Operator:  axiom.Above,
			CreatedBy: "user-id",
		}

		state := flattenMonitor(mplOnlyMonitor, nil)
		assert.True(t, state.APLQuery.IsNull())
		assert.Equal(t, "`test-metrics`:`http_request_duration_seconds` | align to 1m using avg", state.MPLQuery.ValueString())
	})
}

// TestMonitorThresholdLevels runs axiom_monitor against a fake v2 monitors API
// that follows the threshold levels contract: levels come back sorted from
// least to most severe, threshold (tolerance on anomaly monitors) is the most
// severe level's value, a monitor without levels reads back as one unnamed
// level, an empty thresholds list removes the levels, and a request without
// thresholds on a monitor with more than one level is rejected.
func TestMonitorThresholdLevels(t *testing.T) {
	for _, env := range []string{"AXIOM_URL", "AXIOM_TOKEN", "AXIOM_ORG_ID", "AXIOM_EDGE_URL", "AXIOM_EDGE", "AXIOM_API_TOKEN", "AXIOM_BASE_URL"} {
		t.Setenv(env, "")
	}

	var mu sync.Mutex
	stored := map[string]map[string]any{}
	var requests []map[string]any
	severities := []string{"info", "warning", "error", "critical"}

	// levelKey is the field holding the most severe level's value.
	levelKey := func(m map[string]any) string {
		if m["type"] == "AnomalyDetection" {
			return "tolerance"
		}
		return "threshold"
	}
	respond := func(w http.ResponseWriter, m map[string]any) {
		out := maps.Clone(m)
		if out["thresholds"] == nil {
			out["thresholds"] = []any{map[string]any{"value": out[levelKey(out)]}}
		}
		writeJSON(w, http.StatusOK, out)
	}
	write := func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		requests = append(requests, maps.Clone(body))
		id := r.PathValue("id")
		if r.Method == http.MethodPost {
			id = fmt.Sprintf("monitor-%d", len(requests))
		} else if stored[id] == nil {
			writeError(w, http.StatusNotFound, "monitor not found")
			return
		}
		body["id"] = id
		if levels, ok := body["thresholds"].([]any); ok && len(levels) == 0 {
			// An empty list removes the levels, leaving threshold or tolerance.
			delete(body, "thresholds")
		} else if ok {
			slices.SortFunc(levels, func(a, b any) int {
				return slices.Index(severities, a.(map[string]any)["severity"].(string)) -
					slices.Index(severities, b.(map[string]any)["severity"].(string))
			})
			body[levelKey(body)] = levels[len(levels)-1].(map[string]any)["value"]
		} else if old, _ := stored[id]["thresholds"].([]any); len(old) > 1 {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("monitor has %d threshold levels, set thresholds to change them", len(old)))
			return
		}
		stored[id] = body
		respond(w, body)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v2/monitors", write)
	mux.HandleFunc("PUT /v2/monitors/{id}", write)
	mux.HandleFunc("GET /v2/monitors/{id}", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if m := stored[r.PathValue("id")]; m != nil {
			respond(w, m)
		} else {
			writeError(w, http.StatusNotFound, "monitor not found")
		}
	})
	mux.HandleFunc("DELETE /v2/monitors/{id}", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		delete(stored, r.PathValue("id"))
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /v2/labels/assignments", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Targets []labelTarget `json:"targets"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		writeJSON(w, http.StatusOK, []labelAssignment{{Target: body.Targets[0], LabelIDs: []string{}}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	configWith := func(monitorType, operator, levels string) string {
		if operator != "" {
			operator = fmt.Sprintf("operator = %q", operator)
		}
		return fmt.Sprintf(`
provider "axiom" {
  api_token = "xaat-test"
  base_url  = %q
}
resource "axiom_monitor" "test" {
  name      = "cpu"
  type      = %q
  apl_query = "['metrics'] | summarize avg(cpu)"
  %s
  %s
}
data "axiom_monitor" "test" {
  id = axiom_monitor.test.id
}
`, srv.URL, monitorType, operator, levels)
	}
	config := func(levels string) string { return configWith("Threshold", "Above", levels) }
	// Written most severe first; the API returns them least severe first.
	twoLevels := func(critical string) string {
		return `thresholds = [
    { name = "Page on-call", severity = "critical", value = ` + critical + `, recovery = 90 },
    { name = "Heads up", severity = "warning", value = 80 },
  ]`
	}
	const res = "axiom_monitor.test"
	// lastRequest checks the level fields of the last monitor write.
	lastRequest := func(want string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			mu.Lock()
			defer mu.Unlock()
			last := requests[len(requests)-1]
			fields := map[string]any{"threshold": last["threshold"]}
			for _, key := range []string{"thresholds", "tolerance"} {
				if value, sent := last[key]; sent {
					fields[key] = value
				}
			}
			if got, _ := json.Marshal(fields); string(got) != "{"+want+"}" {
				return fmt.Errorf("last request sent %s, want {%s}", got, want)
			}
			return nil
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"axiom": providerserver.NewProtocol6WithError(NewAxiomProvider()),
		},
		Steps: []resource.TestStep{
			{
				Config: config(``),
				Check:  resource.TestCheckResourceAttr(res, "threshold", "0"),
			},
			{
				Config: configWith("MatchEvent", "", ``),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "type", "MatchEvent"),
					resource.TestCheckResourceAttr(res, "threshold", "0"),
					resource.TestCheckNoResourceAttr(res, "thresholds"),
				),
			},
			{
				Config:      configWith("MatchEvent", "", twoLevels("95")),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`thresholds are only supported on Threshold and AnomalyDetection monitors,\s+not\s+MatchEvent`),
			},
			{
				Config:      configWith("Threshold", "", twoLevels("95")),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`thresholds on Threshold monitors need operator Above, AboveOrEqual, Below,\s+BelowOrEqual, got ""`),
			},
			{
				Config: config(`thresholds = [
    { name = "Page on-call", severity = "critical", value = 95 },
    { name = "Wake someone", severity = "critical", value = 99 },
  ]`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Threshold level severity "critical" is used more than once`),
			},
			{
				Config: config(`thresholds = [
    { name = "Page on-call", severity = "critical", value = 95 },
    { name = "Page on-call", severity = "error", value = 90 },
  ]`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Threshold level name "Page on-call" is used more than once`),
			},
			{
				// An existing threshold-only config sends no thresholds and
				// plans no diff against the unnamed level the API returns.
				Config: config(`threshold = 95`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "threshold", "95"),
					resource.TestCheckNoResourceAttr(res, "thresholds"),
					func(*terraform.State) error {
						mu.Lock()
						defer mu.Unlock()
						for _, r := range requests {
							if _, ok := r["thresholds"]; ok {
								return fmt.Errorf("threshold-only config sent thresholds: %v", r["thresholds"])
							}
						}
						return nil
					},
				),
			},
			{
				Config:      config(`threshold = 95` + "\n" + twoLevels("95")),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Attribute "thresholds" cannot be specified when "threshold" is\s+specified`),
			},
			{
				Config: config(twoLevels("95")),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "threshold", "95"),
					resource.TestCheckResourceAttr(res, "thresholds.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(res, "thresholds.*", map[string]string{
						"name": "Page on-call", "severity": "critical", "value": "95", "recovery": "90",
					}),
					resource.TestCheckTypeSetElemNestedAttrs(res, "thresholds.*", map[string]string{
						"name": "Heads up", "severity": "warning", "value": "80",
					}),
					resource.TestCheckResourceAttr("data.axiom_monitor.test", "threshold", "95"),
					resource.TestCheckResourceAttr("data.axiom_monitor.test", "thresholds.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs("data.axiom_monitor.test", "thresholds.*", map[string]string{
						"name": "Page on-call", "severity": "critical", "value": "95", "recovery": "90",
					}),
				),
			},
			{ResourceName: res, ImportState: true, ImportStateVerify: true},
			{
				// threshold follows the most severe level as it moves.
				Config: config(twoLevels("97")),
				Check:  resource.TestCheckResourceAttr(res, "threshold", "97"),
			},
			{
				// A level value unknown until apply plans threshold as unknown.
				Config: config(`thresholds = [
    { name = "Page on-call", severity = "critical", value = terraform_data.level.output },
    { name = "Heads up", severity = "warning", value = 80 },
  ]
}
resource "terraform_data" "level" {
  input = 99`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "threshold", "99"),
					resource.TestCheckResourceAttr(res, "thresholds.#", "2"),
				),
			},
			{
				// Removing thresholds removes the levels with an empty list,
				// sent with the configured threshold.
				Config: config(`threshold = 90`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "threshold", "90"),
					resource.TestCheckNoResourceAttr(res, "thresholds"),
					resource.TestCheckNoResourceAttr("data.axiom_monitor.test", "thresholds"),
					lastRequest(`"threshold":90,"thresholds":[]`),
				),
			},
			{
				// With levels gone, a threshold-only update sends no thresholds.
				Config: config(`threshold = 85`),
				Check:  lastRequest(`"threshold":85`),
			},
			{Config: config(twoLevels("95"))},
			{
				// With neither attribute set, threshold becomes 0.
				Config: config(``),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "threshold", "0"),
					resource.TestCheckNoResourceAttr(res, "thresholds"),
					lastRequest(`"threshold":0,"thresholds":[]`),
				),
			},
			{
				// One named level, as the Console can leave a monitor, is
				// removed the same way.
				PreConfig: func() {
					mu.Lock()
					defer mu.Unlock()
					for _, m := range stored {
						m["threshold"] = 95.0
						m["thresholds"] = []any{map[string]any{"name": "CPU", "severity": "critical", "value": 95.0}}
					}
				},
				Config: config(`threshold = 95`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(res, "thresholds"),
					lastRequest(`"threshold":95,"thresholds":[]`),
				),
			},
		},
	})

	// Anomaly monitors keep the most severe level's value in tolerance.
	anomaly := func(levels string) string {
		return configWith("AnomalyDetection", "Above", "compare_days = 1\n"+levels)
	}
	anomalyLevels := func(critical string) string {
		return `thresholds = [
    { name = "Page on-call", severity = "critical", value = ` + critical + ` },
    { name = "Heads up", severity = "warning", value = 2, recovery = 1.5 },
  ]`
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"axiom": providerserver.NewProtocol6WithError(NewAxiomProvider()),
		},
		Steps: []resource.TestStep{
			{
				// An existing tolerance-only config sends no thresholds.
				Config: anomaly(`tolerance = 2`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "tolerance", "2"),
					resource.TestCheckNoResourceAttr(res, "thresholds"),
					lastRequest(`"threshold":0,"tolerance":2`),
				),
			},
			{
				Config: anomaly(anomalyLevels("3")),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "tolerance", "3"),
					lastRequest(`"threshold":0,"thresholds":[{"name":"Heads up","recovery":1.5,"severity":"warning","value":2},`+
						`{"name":"Page on-call","severity":"critical","value":3}],"tolerance":3`),
					resource.TestCheckResourceAttr(res, "threshold", "0"),
					resource.TestCheckTypeSetElemNestedAttrs(res, "thresholds.*", map[string]string{
						"name": "Heads up", "severity": "warning", "value": "2", "recovery": "1.5",
					}),
					resource.TestCheckResourceAttr("data.axiom_monitor.test", "tolerance", "3"),
					resource.TestCheckResourceAttr("data.axiom_monitor.test", "thresholds.#", "2"),
				),
			},
			{ResourceName: res, ImportState: true, ImportStateVerify: true},
			{
				// tolerance follows the most severe level as it moves.
				Config: anomaly(anomalyLevels("4.5")),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "tolerance", "4.5"),
					lastRequest(`"threshold":0,"thresholds":[{"name":"Heads up","recovery":1.5,"severity":"warning","value":2},`+
						`{"name":"Page on-call","severity":"critical","value":4.5}],"tolerance":4.5`),
				),
			},
			{
				Config:      anomaly(`tolerance = 3` + "\n" + anomalyLevels("3")),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Attribute "thresholds" cannot be specified when "tolerance" is\s+specified`),
			},
			{
				Config:      configWith("AnomalyDetection", "AboveOrEqual", "compare_days = 1\n"+anomalyLevels("3")),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`thresholds on AnomalyDetection monitors need operator Above, Below, got\s+"AboveOrEqual"`),
			},
			{
				// A warning level of 2 must be below the critical level.
				Config:      anomaly(anomalyLevels("2")),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`the warning\s+level has 2 and the critical level 2`),
			},
			{
				Config:      anomaly(anomalyLevels("101")),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`"Page\s+on-call"\s+has\s+value\s+101;\s+AnomalyDetection\s+values\s+must\s+be\s+greater\s+than\s+0\s+and\s+at\s+most\s+100`),
			},
			{
				Config: anomaly(`thresholds = [
    { name = "Heads up", severity = "warning", value = 2, recovery = 2.5 },
  ]`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`"Heads\s+up"\s+has\s+recovery\s+2.5;\s+AnomalyDetection\s+recovery\s+must\s+be\s+from\s+0\s+to\s+the\s+level's\s+value\s+2`),
			},
			{
				// Removing thresholds removes the levels with an empty list,
				// sent with the configured tolerance.
				Config: anomaly(`tolerance = 2.5`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "tolerance", "2.5"),
					resource.TestCheckNoResourceAttr(res, "thresholds"),
					lastRequest(`"threshold":0,"thresholds":[],"tolerance":2.5`),
				),
			},
			{Config: anomaly(anomalyLevels("3"))},
			{
				// The API needs a tolerance once the levels are gone.
				Config:      anomaly(``),
				ExpectError: regexp.MustCompile(`An AnomalyDetection monitor needs tolerance, or thresholds to derive it`),
			},
			{
				// The API rejects a type change of a monitor with levels.
				Config:      config(anomalyLevels("3")),
				ExpectError: regexp.MustCompile(`This AnomalyDetection monitor has threshold levels, whose values mean\s+something else on a Threshold monitor`),
			},
			{
				// Removing thresholds in the same change clears the levels first.
				Config: config(`threshold = 7`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "type", "Threshold"),
					resource.TestCheckResourceAttr(res, "tolerance", "0"),
					resource.TestCheckNoResourceAttr(res, "thresholds"),
					lastRequest(`"threshold":7,"thresholds":[]`),
				),
			},
		},
	})

	// Per-level notifiers, sent in configuration order; the API leaves out an empty list.
	notifierLevels := func(critical, warning string) string {
		return `thresholds = [
    { name = "Page on-call", severity = "critical", value = 95, recovery = 90` + critical + ` },
    { name = "Heads up", severity = "warning", value = 80` + warning + ` },
  ]`
	}
	const sentLevels = `"threshold":95,"thresholds":[{"name":"Heads up","severity":"warning","value":80},` +
		`{"name":"Page on-call",%s"recovery":90,"severity":"critical","value":95}]`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"axiom": providerserver.NewProtocol6WithError(NewAxiomProvider()),
		},
		Steps: []resource.TestStep{
			{
				Config: config(notifierLevels(`, notifier_ids = ["pager", "opsgenie"]`, ``)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckTypeSetElemNestedAttrs(res, "thresholds.*", map[string]string{
						"name": "Page on-call", "notifier_ids.#": "2",
					}),
					resource.TestCheckTypeSetElemNestedAttrs(res, "thresholds.*", map[string]string{
						"name": "Page on-call", "notifier_ids.0": "pager", "notifier_ids.1": "opsgenie",
					}),
					resource.TestCheckTypeSetElemNestedAttrs("data.axiom_monitor.test", "thresholds.*", map[string]string{
						"name": "Page on-call", "notifier_ids.#": "2",
					}),
					lastRequest(fmt.Sprintf(sentLevels, `"notifierIds":["pager","opsgenie"],`)),
				),
			},
			{ResourceName: res, ImportState: true, ImportStateVerify: true},
			{
				// An empty list means the monitor's notifiers, like no list.
				// It reads back empty, with no diff.
				Config: config(notifierLevels(`, notifier_ids = ["pager"]`, `, notifier_ids = []`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckTypeSetElemNestedAttrs(res, "thresholds.*", map[string]string{
						"name": "Heads up", "notifier_ids.#": "0",
					}),
					lastRequest(fmt.Sprintf(sentLevels, `"notifierIds":["pager"],`)),
				),
			},
			{
				Config: config(notifierLevels(``, ``)),
				Check:  lastRequest(fmt.Sprintf(sentLevels, ``)),
			},
		},
	})
}

func TestMonitorMetadata(t *testing.T) {
	t.Parallel()

	plan := func(metadata types.Map) MonitorResourceModel {
		return MonitorResourceModel{
			Type:     types.StringValue(axiom.MonitorTypeMatchEvent.String()),
			APLQuery: types.StringValue("['events']"),
			Metadata: metadata,
		}
	}
	tests := []struct {
		name     string
		metadata types.Map
		want     map[string]string
	}{
		// A nil map is not sent, so the API keeps the stored metadata.
		{"omitted keeps the stored metadata", types.MapNull(types.StringType), nil},
		{"unknown keeps the stored metadata", types.MapUnknown(types.StringType), nil},
		{"empty removes the metadata", types.MapValueMust(types.StringType, map[string]attr.Value{}), map[string]string{}},
		{"values are sent", types.MapValueMust(types.StringType, map[string]attr.Value{"team": types.StringValue("atlas")}), map[string]string{"team": "atlas"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			monitor, diags := extractMonitorResourceModel(t.Context(), plan(tt.metadata))
			assert.False(t, diags.HasError(), diags)
			assert.Equal(t, tt.want, monitor.Metadata)
		})
	}

	t.Run("a monitor without metadata reads as an empty map", func(t *testing.T) {
		t.Parallel()

		state := flattenMonitor(&axiom.Monitor{Type: axiom.MonitorTypeMatchEvent}, nil)
		assert.Equal(t, types.MapValueMust(types.StringType, map[string]attr.Value{}), state.Metadata)
		state = flattenMonitor(&axiom.Monitor{Type: axiom.MonitorTypeMatchEvent, Metadata: map[string]string{"team": "atlas"}}, nil)
		assert.Equal(t, types.MapValueMust(types.StringType, map[string]attr.Value{"team": types.StringValue("atlas")}), state.Metadata)
	})
}

func TestMessageTemplate_RoundTrip(t *testing.T) {
	t.Parallel()

	assert.Nil(t, extractMessageTemplate(nil), "no message_template sends none, which removes a stored template")
	assert.Nil(t, flattenMessageTemplate(nil))
	assert.Nil(t, flattenMessageTemplate(&axiom.MonitorMessageTemplate{}))

	// A body-only template reads back with a null title, matching a config that leaves title out.
	got := flattenMessageTemplate(&axiom.MonitorMessageTemplate{Body: "**{{.Value}}**"})
	assert.Equal(t, &MonitorMessageTemplateModel{Title: types.StringNull(), Body: types.StringValue("**{{.Value}}**")}, got)
	assert.Equal(t, &axiom.MonitorMessageTemplate{Body: "**{{.Value}}**"}, extractMessageTemplate(got))
}

func TestExtractMonitor_RejectsEmptyMessageTemplate(t *testing.T) {
	t.Parallel()

	base := MonitorResourceModel{
		Type:            types.StringValue("Threshold"),
		APLQuery:        types.StringValue("['events'] | summarize count()"),
		IntervalMinutes: types.Int64Value(5),
		RangeMinutes:    types.Int64Value(5),
		Threshold:       types.Float64Value(1),
		Operator:        types.StringValue("Above"),
	}
	for name, tmpl := range map[string]*MonitorMessageTemplateModel{
		"both empty": {Title: types.StringValue(""), Body: types.StringNull()},
		"empty body": {Title: types.StringValue("t"), Body: types.StringValue("")},
		"both null":  {Title: types.StringNull(), Body: types.StringNull()},
	} {
		plan := base
		plan.MessageTemplate = tmpl
		_, diags := extractMonitorResourceModel(t.Context(), plan)
		assert.True(t, diags.HasError(), name)
	}

	plan := base
	plan.MessageTemplate = &MonitorMessageTemplateModel{Title: types.StringNull(), Body: types.StringValue("b")}
	m, diags := extractMonitorResourceModel(t.Context(), plan)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, &axiom.MonitorMessageTemplate{Body: "b"}, m.MessageTemplate)
}
