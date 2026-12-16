package axiom

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/tidwall/gjson"

	ax "github.com/axiomhq/axiom-go/axiom"
)

func TestAccAxiomResources_basic(t *testing.T) {
	client, err := ax.NewClient()
	assert.NoError(t, err)

	resource.Test(t, resource.TestCase{
		PreCheck: func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"axiom": providerserver.NewProtocol6WithError(NewAxiomProvider()),
		},
		CheckDestroy: testAccCheckAxiomResourcesDestroyed(client),
		Steps: []resource.TestStep{
			{
				Config: testAccAxiomDatasetConfig_basic(),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckAxiomResourcesExist(client, "axiom_dataset.test"),
					testAccCheckAxiomResourcesExist(client, "axiom_dataset.test_without_description"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "name", "terraform-provider-dataset"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "description", "A test dataset"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "kind", "axiom:events:v1"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "use_retention_period", "false"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "retention_days", "0"),
					resource.TestCheckResourceAttr("axiom_virtual_field.test", "name", "VF"),
					resource.TestCheckResourceAttr("axiom_virtual_field.test", "description", "my virtual field"),
					resource.TestCheckResourceAttr("axiom_virtual_field.test", "expression", "a * b"),
					testAccCheckAxiomResourcesExist(client, "axiom_monitor.test_monitor"),
					testAccCheckAxiomResourcesExist(client, "axiom_monitor.test_monitor_without_description"),
					resource.TestCheckResourceAttr("axiom_monitor.test_monitor", "name", "test monitor"),
					testAccCheckAxiomResourcesExist(client, "axiom_notifier.slack_test"),
					resource.TestCheckResourceAttr("axiom_notifier.slack_test", "name", "slack_test"),
					testAccCheckAxiomResourcesExist(client, "axiom_token.test_token"),
					testAccCheckAxiomResourcesExist(client, "axiom_token.test_token_without_description"),
					resource.TestCheckResourceAttr("axiom_token.test_token", "name", "test_token"),
					resource.TestCheckResourceAttr("axiom_token.test_token", "description", "test_token"),
					resource.TestCheckResourceAttr("axiom_token.test_token", "expires_at", "2027-06-29T13:02:54Z"),
					resource.TestCheckResourceAttr("axiom_token.test_token", "dataset_capabilities.new-dataset.ingest.0", "create"),
					resource.TestCheckResourceAttr("axiom_token.test_token", "org_capabilities.api_tokens.0", "read"),
					testAccCheckAxiomResourcesExist(client, "axiom_token.dataset_token"),
					resource.TestCheckResourceAttr("axiom_token.dataset_token", "name", "dataset only token"),
					resource.TestCheckResourceAttr("axiom_token.dataset_token", "description", "Can only access a single dataset"),
					resource.TestCheckResourceAttr("axiom_token.dataset_token", "expires_at", "2027-06-29T13:02:54Z"),
					resource.TestCheckResourceAttr("axiom_token.dataset_token", "dataset_capabilities.new-dataset.ingest.0", "create"),
					resource.TestCheckResourceAttr("axiom_token.dataset_token", "dataset_capabilities.new-dataset.query.0", "read"),
				),
			},
		},
	})
}

func TestAccAxiomResources_data(t *testing.T) {
	client, err := ax.NewClient()
	assert.NoError(t, err)

	emailToAssert := "test@axiom.co"
	n, err := client.Notifiers.Create(context.Background(), ax.Notifier{Name: "my notifier", Properties: ax.NotifierProperties{Email: &ax.EmailConfig{
		Emails: []string{emailToAssert},
	}}})
	assert.NoError(t, err)

	defer func() {
		assert.NoError(t, client.Notifiers.Delete(context.Background(), n.ID))
	}()

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"axiom": providerserver.NewProtocol6WithError(NewAxiomProvider()),
		},
		CheckDestroy: testAccCheckAxiomResourcesDestroyed(client),
		Steps: []resource.TestStep{
			{
				Config: `
					provider "axiom" {
						api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
						base_url  = "` + os.Getenv("AXIOM_URL") + `"
					}

					data "axiom_notifier" "my-notifier" {
						id = "` + n.ID + `"
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.axiom_notifier.my-notifier", "properties.email.emails.#", "1"),
					resource.TestCheckResourceAttr("data.axiom_notifier.my-notifier", "properties.email.emails.0", emailToAssert),
				),
			},
		},
	})
}

func TestAccAxiomDataset_kind(t *testing.T) {
	client, err := ax.NewClient()
	assert.NoError(t, err)

	resource.Test(t, resource.TestCase{
		PreCheck: func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"axiom": providerserver.NewProtocol6WithError(NewAxiomProvider()),
		},
		CheckDestroy: testAccCheckAxiomResourcesDestroyed(client),
		Steps: []resource.TestStep{
			{
				Config: `
					provider "axiom" {
						api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
						base_url  = "` + os.Getenv("AXIOM_URL") + `"
					}

					resource "axiom_dataset" "test_otel_metrics" {
						name = "test-otel-metrics-` + uuid.NewString() + `"
						kind = "otel:metrics:v1"
						description = "Test OTEL metrics dataset"
					}

					resource "axiom_dataset" "test_otel_traces" {
						name = "test-otel-traces-` + uuid.NewString() + `"
						kind = "otel:traces:v1"
						description = "Test OTEL traces dataset"
					}

					resource "axiom_dataset" "test_otel_logs" {
						name = "test-otel-logs-` + uuid.NewString() + `"
						kind = "otel:logs:v1"
						description = "Test OTEL logs dataset"
					}

					resource "axiom_dataset" "test_default_kind" {
						name = "test-default-kind-` + uuid.NewString() + `"
						description = "Test dataset with default kind"
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					testAccCheckAxiomResourcesExist(client, "axiom_dataset.test_otel_metrics"),
					resource.TestCheckResourceAttr("axiom_dataset.test_otel_metrics", "kind", "otel:metrics:v1"),
					testAccCheckResourcesCreatesCorrectValues(client, "axiom_dataset.test_otel_metrics", "kind", "kind"),

					testAccCheckAxiomResourcesExist(client, "axiom_dataset.test_otel_traces"),
					resource.TestCheckResourceAttr("axiom_dataset.test_otel_traces", "kind", "otel:traces:v1"),
					testAccCheckResourcesCreatesCorrectValues(client, "axiom_dataset.test_otel_traces", "kind", "kind"),

					testAccCheckAxiomResourcesExist(client, "axiom_dataset.test_otel_logs"),
					resource.TestCheckResourceAttr("axiom_dataset.test_otel_logs", "kind", "otel:logs:v1"),
					testAccCheckResourcesCreatesCorrectValues(client, "axiom_dataset.test_otel_logs", "kind", "kind"),

					testAccCheckAxiomResourcesExist(client, "axiom_dataset.test_default_kind"),
					resource.TestCheckResourceAttr("axiom_dataset.test_default_kind", "kind", "axiom:events:v1"),
					testAccCheckResourcesCreatesCorrectValues(client, "axiom_dataset.test_default_kind", "kind", "kind"),
				),
			},
		},
	})
}

func TestAccAxiomResources_resolvable(t *testing.T) {
	client, err := ax.NewClient()
	assert.NoError(t, err)

	datasetName := "new-dataset-resolvable-" + uuid.NewString()

	config := func(includeChart string) string {
		return `
					provider "axiom" {
						api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
						base_url  = "` + os.Getenv("AXIOM_URL") + `"
					}

					resource "axiom_dataset" "test" {
						name        = "` + datasetName + `"
						description = "A test dataset"
					}

					resource "axiom_monitor" "new_monitor" {
						depends_on       = [axiom_dataset.test]

						name             = "test monitor"
						description      = "new_monitor updated"
						apl_query        = <<EOT
							['` + datasetName + `']
							| summarize count()
							EOT
						interval_minutes = 5
						operator         = "Above"
						range_minutes    = 5
						threshold        = 1
						alert_on_no_data = false
						notify_by_group  = true
						resolvable 		 = true
						` + includeChart + `
						type = "Threshold"
					}
				`
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"axiom": providerserver.NewProtocol6WithError(NewAxiomProvider()),
		},
		CheckDestroy: testAccCheckAxiomResourcesDestroyed(client),
		Steps: []resource.TestStep{
			{
				Config: config("include_chart = true"),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckResourcesCreatesCorrectValues(client, "axiom_monitor.new_monitor", "resolvable", "resolvable"),
					testAccCheckResourcesCreatesCorrectValues(client, "axiom_monitor.new_monitor", "notify_by_group", "notifyByGroup"),
					testAccCheckResourcesCreatesCorrectValues(client, "axiom_monitor.new_monitor", "include_chart", "includeChart"),
				),
			},
			{
				// Leaving include_chart out turns the chart off again.
				Config: config(""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_monitor.new_monitor", "include_chart", "false"),
					func(s *terraform.State) error {
						monitor, err := client.Monitors.Get(context.Background(), s.RootModule().Resources["axiom_monitor.new_monitor"].Primary.ID)
						if err != nil {
							return err
						}
						if monitor.IncludeChart {
							return fmt.Errorf("includeChart is still true in Axiom")
						}
						return nil
					},
				),
			},
		},
	})
}

func TestAccAxiomResources_monitor_query_validation(t *testing.T) {
	client, err := ax.NewClient()
	assert.NoError(t, err)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"axiom": providerserver.NewProtocol6WithError(NewAxiomProvider()),
		},
		CheckDestroy: testAccCheckAxiomResourcesDestroyed(client),
		Steps: []resource.TestStep{
			{
				Config: `
					provider "axiom" {
						api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
						base_url  = "` + os.Getenv("AXIOM_URL") + `"
					}

					resource "axiom_dataset" "test" {
						name = "monitor-query-validation"
					}

					resource "axiom_monitor" "test_monitor" {
						depends_on = [axiom_dataset.test]

						name             = "monitor query validation"
						apl_query        = "['monitor-query-validation']"
						mpl_query        = "monitor-query-validation:http_request_duration_seconds | align to 1m using avg"
						type             = "MatchEvent"
					}
				`,
				ExpectError: regexp.MustCompile(`(?i)(exactly one of apl_query or mpl_query must be configured|invalid attribute combination)`),
			},
		},
	})
}

func TestAccAxiomResources_monitor_mpl_query_roundtrip(t *testing.T) {
	client, err := ax.NewClient()
	assert.NoError(t, err)

	datasetName := "monitor-mpl-query-" + uuid.NewString()
	monitorName := "monitor-mpl-query-" + uuid.NewString()

	queryV1 := fmt.Sprintf("`%s`:`http_request_duration_seconds` | align to 1m using avg", datasetName)
	queryV2 := fmt.Sprintf("`%s`:`http_request_duration_seconds` | align to 5s using avg", datasetName)

	configV1 := testAccAxiomMonitorMPLQueryConfig(datasetName, monitorName, queryV1)
	configV2 := testAccAxiomMonitorMPLQueryConfig(datasetName, monitorName, queryV2)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"axiom": providerserver.NewProtocol6WithError(NewAxiomProvider()),
		},
		CheckDestroy: testAccCheckAxiomResourcesDestroyed(client),
		Steps: []resource.TestStep{
			{
				Config: configV1,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_monitor.test_monitor", "name", monitorName),
					resource.TestCheckResourceAttr("axiom_monitor.test_monitor", "mpl_query", queryV1),
					resource.TestCheckNoResourceAttr("axiom_monitor.test_monitor", "apl_query"),
				),
			},
			{
				Config: configV1,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_monitor.test_monitor", "mpl_query", queryV1),
					resource.TestCheckNoResourceAttr("axiom_monitor.test_monitor", "apl_query"),
				),
			},
			{
				Config: configV2,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_monitor.test_monitor", "mpl_query", queryV2),
					resource.TestCheckNoResourceAttr("axiom_monitor.test_monitor", "apl_query"),
				),
			},
			{
				Config: configV2,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_monitor.test_monitor", "mpl_query", queryV2),
					resource.TestCheckNoResourceAttr("axiom_monitor.test_monitor", "apl_query"),
				),
			},
		},
	})
}

// TestAccAxiom_RecreateAfterAPIDeletion tests the behavior of the Axiom provider
// when a monitor is deleted via the Axiom API (outside Terraform) and then Terraform
// attempts to reapply the configuration.
// Note: The Axiom provider currently fails with a 404 error when the monitor is deleted
// outside Terraform, which is not ideal. It should handle 404 errors by marking the resource
// as absent and allowing Terraform to recreate it.
func TestAccAxiomResources_recreate_after_api_deletion(t *testing.T) {
	client, err := ax.NewClient()
	assert.NoError(t, err)

	// Define the dataset and monitor names for consistent reference
	datasetName := "new-dataset-recreate-" + uuid.NewString() // Add a random suffix to avoid conflicts
	monitorName := "test-monitor-recreate-" + uuid.NewString()

	// Define the Terraform configuration for the test
	config := `
		provider "axiom" {
			api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
			base_url  = "` + os.Getenv("AXIOM_URL") + `"
		}

		resource "axiom_dataset" "test" {
			name        = "` + datasetName + `"
			description = "A test dataset for recreate test"
		}

		resource "axiom_monitor" "test_monitor" {
			depends_on       = [axiom_dataset.test]

			name             = "` + monitorName + `"
			description      = "Monitor for recreate test"
			apl_query        = <<EOT
				['` + datasetName + `']
				| summarize count()
				EOT
			interval_minutes = 5
			operator         = "Above"
			range_minutes    = 5
			threshold        = 1
			alert_on_no_data = false
			notify_by_group  = true
			resolvable       = true
			type             = "Threshold"
		}
	`

	deleteMonitorViaAPI := func(client *ax.Client, monitorName string) func() {
		return func() {
			// Find the monitor by name
			monitors, err := client.Monitors.List(context.Background())
			if err != nil {
				t.Fatalf("failed to list monitors: %v", err)
			}

			var monitorID string
			for _, m := range monitors {
				if m.Name == monitorName {
					monitorID = m.ID
					break
				}
			}

			if monitorID == "" {
				t.Fatalf("monitor with name %s not found", monitorName)
			}

			// Delete the monitor via the Axiom API
			err = client.Monitors.Delete(context.Background(), monitorID)
			if err != nil {
				t.Fatalf("failed to delete monitor via API: %v", err)
			}
		}
	}

	deleteDatasetViaAPI := func(client *ax.Client, datasetName string) func() {
		return func() {
			// Delete the dataset via the Axiom API using the dataset name as the ID
			err := client.Datasets.Delete(context.Background(), datasetName)
			if err != nil {
				t.Fatalf("failed to delete dataset via API: %v", err)
			}
		}
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"axiom": providerserver.NewProtocol6WithError(NewAxiomProvider()),
		},
		CheckDestroy: testAccCheckAxiomResourcesDestroyed(client),
		Steps: []resource.TestStep{
			// Step 1: Create the dataset and monitor
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_monitor.test_monitor", "name", monitorName),
					resource.TestCheckResourceAttr("axiom_monitor.test_monitor", "description", "Monitor for recreate test"),
				),
			},
			// Step 2: Delete the monitor via the Axiom API and reapply
			{
				PreConfig: func() {
					// Delete the monitor via the Axiom API
					deleteMonitorViaAPI(client, monitorName)()
				},
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_monitor.test_monitor", "name", monitorName),
					resource.TestCheckResourceAttr("axiom_monitor.test_monitor", "description", "Monitor for recreate test"),
				),
			},
			// Step 3: Delete the dataset (which will delete the monitor too)
			{
				PreConfig: func() {
					// Delete the monitor via the Axiom API
					deleteDatasetViaAPI(client, datasetName)()
				},
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_dataset.test", "id", datasetName),
					resource.TestCheckResourceAttr("axiom_monitor.test_monitor", "name", monitorName),
					resource.TestCheckResourceAttr("axiom_monitor.test_monitor", "description", "Monitor for recreate test"),
				),
			},
		},
	})
}

func TestAccAxiomResources_capabilities(t *testing.T) {
	client, err := ax.NewClient()
	assert.NoError(t, err)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"axiom": providerserver.NewProtocol6WithError(NewAxiomProvider()),
		},
		CheckDestroy: testAccCheckAxiomResourcesDestroyed(client),
		Steps: []resource.TestStep{
			{
				Config: `
					provider "axiom" {
						api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
						base_url  = "` + os.Getenv("AXIOM_URL") + `"
					}

					resource "axiom_token" "test_token" {
						name        = "test-token-org-capabilities"
						description = "Test token with org capabilities"
						org_capabilities = {
							datasets = []
							api_tokens = []
						}
					}
				`,
				ExpectError: regexp.MustCompile(`(?i)at\s+least\s+one\s+(dataset\s+)?capability\s+must\s+be\s+set`),
			},
			{
				Config: `
					provider "axiom" {
						api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
						base_url  = "` + os.Getenv("AXIOM_URL") + `"
					}

					resource "axiom_token" "test_token" {
						name        = "test-token-dataset-capabilities"
						description = "Test token with dataset capabilities"
						dataset_capabilities = {
							"new-dataset" = {
								query  = []
							}
						}
					}
				`,
				ExpectError: regexp.MustCompile(`(?i)at\s+least\s+one\s+(dataset\s+)?capability\s+must\s+be\s+set`),
			},
		},
	})
}

func TestAccAxiomResources_dataset_retention(t *testing.T) {
	client, err := ax.NewClient()
	assert.NoError(t, err)

	datasetName := "new-dataset-retention-" + uuid.NewString()

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"axiom": providerserver.NewProtocol6WithError(NewAxiomProvider()),
		},
		CheckDestroy: testAccCheckAxiomResourcesDestroyed(client),
		Steps: []resource.TestStep{
			// Step 1: Create the dataset with default retention settings
			{
				Config: `
					provider "axiom" {
						api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
						base_url  = "` + os.Getenv("AXIOM_URL") + `"
					}

					resource "axiom_dataset" "test" {
						name        = "` + datasetName + `"
						description = "A test dataset"
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_dataset.test", "id", datasetName),
					resource.TestCheckResourceAttr("axiom_dataset.test", "description", "A test dataset"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "use_retention_period", "false"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "retention_days", "0"),
				),
			},
			// Step 2: Update the dataset to enable retention period
			{
				Config: `
					provider "axiom" {
						api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
						base_url  = "` + os.Getenv("AXIOM_URL") + `"
					}

					resource "axiom_dataset" "test" {
						name        = "` + datasetName + `"
						use_retention_period = true
						retention_days = 30
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_dataset.test", "id", datasetName),
					resource.TestCheckResourceAttr("axiom_dataset.test", "description", "A test dataset"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "use_retention_period", "true"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "retention_days", "30"),
				),
			},
			// Step 3: Just update the description (should not affect retention period settings)
			{
				Config: `
					provider "axiom" {
						api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
						base_url  = "` + os.Getenv("AXIOM_URL") + `"
					}

					resource "axiom_dataset" "test" {
						name        = "` + datasetName + `"
						description = "Updated description for a test dataset to check retention period settings"
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_dataset.test", "id", datasetName),
					resource.TestCheckResourceAttr("axiom_dataset.test", "description", "Updated description for a test dataset to check retention period settings"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "use_retention_period", "true"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "retention_days", "30"),
				),
			},
			// Step 4: Update the retention period on the dataset to be 0 days (should result in an error as use_retention_period is true)
			{
				Config: `
					provider "axiom" {
						api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
						base_url  = "` + os.Getenv("AXIOM_URL") + `"
					}

					resource "axiom_dataset" "test" {
						name        = "` + datasetName + `"
						retention_days = 0
					}
				`,
				ExpectError: regexp.MustCompile(`Retention\sdays\smust\sbe\sgreater\sthan\s0\swhen\suse_retention_period\sis\strue`),
			},
		},
	})
}

func TestAccAxiomResources_dataset_map_fields(t *testing.T) {
	client, err := ax.NewClient()
	assert.NoError(t, err)

	// Define the dataset name for consistent reference
	datasetName := "new-dataset-mapfields-" + uuid.NewString() // Add a random suffix to avoid conflicts

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"axiom": providerserver.NewProtocol6WithError(NewAxiomProvider()),
		},
		CheckDestroy: testAccCheckAxiomResourcesDestroyed(client),
		Steps: []resource.TestStep{
			// Step 1: Create the dataset with some map-fields
			{
				Config: `
					provider "axiom" {
						api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
						base_url  = "` + os.Getenv("AXIOM_URL") + `"
					}

					resource "axiom_dataset" "test" {
						name        = "` + datasetName + `"
						description = "A test dataset"
						map_fields = ["field1", "field2"]
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_dataset.test", "id", datasetName),
					resource.TestCheckResourceAttr("axiom_dataset.test", "description", "A test dataset"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "map_fields.#", "2"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "map_fields.0", "field1"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "map_fields.1", "field2"),
				),
			},
			// Step 2: Update the dataset to add more map-fields
			{
				Config: `
					provider "axiom" {
						api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
						base_url  = "` + os.Getenv("AXIOM_URL") + `"
					}

					resource "axiom_dataset" "test" {
						name        = "` + datasetName + `"
						map_fields = ["field1", "field2", "field3", "field4"]
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_dataset.test", "id", datasetName),
					resource.TestCheckResourceAttr("axiom_dataset.test", "map_fields.#", "4"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "map_fields.0", "field1"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "map_fields.1", "field2"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "map_fields.2", "field3"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "map_fields.3", "field4"),
				),
			},
			// Step 3: Just update the description (should not affect map-fields)
			{
				Config: `
					provider "axiom" {
						api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
						base_url  = "` + os.Getenv("AXIOM_URL") + `"
					}

					resource "axiom_dataset" "test" {
						name        = "` + datasetName + `"
						description = "Updated description for a test dataset to check map-fields"
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_dataset.test", "id", datasetName),
					resource.TestCheckResourceAttr("axiom_dataset.test", "description", "Updated description for a test dataset to check map-fields"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "map_fields.#", "4"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "map_fields.0", "field1"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "map_fields.1", "field2"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "map_fields.2", "field3"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "map_fields.3", "field4"),
				),
			},
			// Step 4: Try to use an empty map-field name
			{
				Config: `
					provider "axiom" {
						api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
						base_url  = "` + os.Getenv("AXIOM_URL") + `"
					}

					resource "axiom_dataset" "test" {
						name        = "` + datasetName + `"
						map_fields = [""]
					}
				`,
				ExpectError: regexp.MustCompile(`Error:\sInvalid\sAttribute\sValue\sLength`),
			},
			// Step 5: Try to use null as map-fields (should be ignored)
			{
				Config: `
					provider "axiom" {
						api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
						base_url  = "` + os.Getenv("AXIOM_URL") + `"
					}

					resource "axiom_dataset" "test" {
						name        = "` + datasetName + `"
						map_fields = null
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_dataset.test", "id", datasetName),
					resource.TestCheckResourceAttr("axiom_dataset.test", "map_fields.#", "4"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "map_fields.0", "field1"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "map_fields.1", "field2"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "map_fields.2", "field3"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "map_fields.3", "field4"),
				),
			},
			// Step 6: Try to use an invalid map-field name
			{
				Config: `
					provider "axiom" {
						api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
						base_url  = "` + os.Getenv("AXIOM_URL") + `"
					}

					resource "axiom_dataset" "test" {
						name        = "` + datasetName + `"
						map_fields = [" xx "]
					}
				`,
				ExpectError: regexp.MustCompile(`Error:\sInvalid\sAttribute\sValue\sMatch`),
			},
			// Step 7: Try to use duplicate map-field names
			{
				Config: `
					provider "axiom" {
						api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
						base_url  = "` + os.Getenv("AXIOM_URL") + `"
					}

					resource "axiom_dataset" "test" {
						name        = "` + datasetName + `"
						map_fields = ["dupe", "dupe"]
					}
				`,
				ExpectError: regexp.MustCompile(`Error:\sDuplicate\sList\sValue`),
			},
			// Step 8: Update again to remove all map-fields
			{
				Config: `
					provider "axiom" {
						api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
						base_url  = "` + os.Getenv("AXIOM_URL") + `"
					}

					resource "axiom_dataset" "test" {
						name        = "` + datasetName + `"
						map_fields = []
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_dataset.test", "id", datasetName),
					resource.TestCheckResourceAttr("axiom_dataset.test", "map_fields.#", "0"),
				),
			},
		},
	})
}

func TestAccAxiomResources_dataset_map_fields_metrics_kind(t *testing.T) {
	client, err := ax.NewClient()
	assert.NoError(t, err)

	datasetName := "new-dataset-metrics-mapfields-" + uuid.NewString()

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"axiom": providerserver.NewProtocol6WithError(NewAxiomProvider()),
		},
		CheckDestroy: testAccCheckAxiomResourcesDestroyed(client),
		Steps: []resource.TestStep{
			// map-fields are not supported for metrics datasets
			{
				Config: `
					provider "axiom" {
						api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
						base_url  = "` + os.Getenv("AXIOM_URL") + `"
					}

					resource "axiom_dataset" "test" {
						name       = "` + datasetName + `"
						kind       = "otel:metrics:v1"
						map_fields = ["field1"]
					}
				`,
				ExpectError: regexp.MustCompile(`Error:\sInvalid\sAttribute\sCombination`),
			},
			// an empty list matches the dataset, so create succeeds without tainting it
			{
				Config: `
					provider "axiom" {
						api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
						base_url  = "` + os.Getenv("AXIOM_URL") + `"
					}

					resource "axiom_dataset" "test" {
						name       = "` + datasetName + `"
						kind       = "otel:metrics:v1"
						map_fields = []
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_dataset.test", "kind", "otel:metrics:v1"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "map_fields.#", "0"),
				),
			},
			// updating other attributes with an empty list does not touch map-fields
			{
				Config: `
					provider "axiom" {
						api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
						base_url  = "` + os.Getenv("AXIOM_URL") + `"
					}

					resource "axiom_dataset" "test" {
						name        = "` + datasetName + `"
						kind        = "otel:metrics:v1"
						description = "updated"
						map_fields  = []
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_dataset.test", "description", "updated"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "map_fields.#", "0"),
				),
			},
			// omitting map-fields is fine
			{
				Config: `
					provider "axiom" {
						api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
						base_url  = "` + os.Getenv("AXIOM_URL") + `"
					}

					resource "axiom_dataset" "test" {
						name = "` + datasetName + `"
						kind = "otel:metrics:v1"
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_dataset.test", "kind", "otel:metrics:v1"),
					resource.TestCheckResourceAttr("axiom_dataset.test", "map_fields.#", "0"),
				),
			},
		},
	})
}

func TestAccAxiomResources_dataset_map_kind(t *testing.T) {
	client, err := ax.NewClient()
	assert.NoError(t, err)

	resource.Test(t, resource.TestCase{
		PreCheck: func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"axiom": providerserver.NewProtocol6WithError(NewAxiomProvider()),
		},
		CheckDestroy: testAccCheckAxiomResourcesDestroyed(client),
		Steps: []resource.TestStep{
			{
				Config: `
					provider "axiom" {
						api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
						base_url  = "` + os.Getenv("AXIOM_URL") + `"
					}

					resource "axiom_dataset" "test_otel_metrics" {
						name = "test-otel-metrics-` + uuid.NewString() + `"
						kind = "otel:metrics:v1"
						description = "Test OTEL metrics dataset"
					}

					resource "axiom_dataset" "test_otel_traces" {
						name = "test-otel-traces-` + uuid.NewString() + `"
						kind = "otel:traces:v1"
						description = "Test OTEL traces dataset"
					}

					resource "axiom_dataset" "test_otel_logs" {
						name = "test-otel-logs-` + uuid.NewString() + `"
						kind = "otel:logs:v1"
						description = "Test OTEL logs dataset"
					}

					resource "axiom_dataset" "test_default_kind" {
						name = "test-default-kind-` + uuid.NewString() + `"
						description = "Test dataset with default kind"
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					testAccCheckAxiomResourcesExist(client, "axiom_dataset.test_otel_metrics"),
					resource.TestCheckResourceAttr("axiom_dataset.test_otel_metrics", "kind", "otel:metrics:v1"),
					testAccCheckResourcesCreatesCorrectValues(client, "axiom_dataset.test_otel_metrics", "kind", "kind"),

					testAccCheckAxiomResourcesExist(client, "axiom_dataset.test_otel_traces"),
					resource.TestCheckResourceAttr("axiom_dataset.test_otel_traces", "kind", "otel:traces:v1"),
					testAccCheckResourcesCreatesCorrectValues(client, "axiom_dataset.test_otel_traces", "kind", "kind"),

					testAccCheckAxiomResourcesExist(client, "axiom_dataset.test_otel_logs"),
					resource.TestCheckResourceAttr("axiom_dataset.test_otel_logs", "kind", "otel:logs:v1"),
					testAccCheckResourcesCreatesCorrectValues(client, "axiom_dataset.test_otel_logs", "kind", "kind"),

					testAccCheckAxiomResourcesExist(client, "axiom_dataset.test_default_kind"),
					resource.TestCheckResourceAttr("axiom_dataset.test_default_kind", "kind", "axiom:events:v1"),
					testAccCheckResourcesCreatesCorrectValues(client, "axiom_dataset.test_default_kind", "kind", "kind"),
				),
			},
		},
	})
}

func testAccPreCheck(t *testing.T) {
	if os.Getenv("AXIOM_TOKEN") == "" {
		t.Fatalf("AXIOM_TOKEN must be set for acceptance tests")
	}
}

func testAccCheckAxiomResourcesDestroyed(client *ax.Client) func(s *terraform.State) error {
	return func(s *terraform.State) error {
		if client == nil {
			return fmt.Errorf("axiom client is nil")
		}

		for id, resource := range s.RootModule().Resources {
			if strings.HasPrefix(id, "data.") {
				continue
			}
			var err error
			switch resource.Type {
			case "axiom_notifier":
				_, err = client.Notifiers.Get(context.Background(), resource.Primary.ID)
			case "axiom_dataset":
				_, err = client.Datasets.Get(context.Background(), resource.Primary.ID)
			case "axiom_monitor":
				_, err = client.Monitors.Get(context.Background(), resource.Primary.ID)
			case "axiom_token":
				_, err = client.Tokens.Get(context.Background(), resource.Primary.ID)
			case "axiom_virtual_field":
				_, err = client.VirtualFields.Get(context.Background(), resource.Primary.ID)
			case "axiom_role":
				_, err = client.Roles.Get(context.Background(), resource.Primary.ID)
			case "axiom_group":
				_, err = client.Groups.Get(context.Background(), resource.Primary.ID)
			case "axiom_dashboard":
				uid := resource.Primary.Attributes["uid"]
				if uid == "" {
					uid = resource.Primary.ID
				}
				_, err = client.Dashboards.GetRaw(context.Background(), uid)
			default:
				continue
			}
			if err == nil {
				return fmt.Errorf("resource %s still exists after destroy", id)
			}

			datasetErr, ok := err.(ax.HTTPError)
			if !ok {
				return fmt.Errorf("could not assert error for %s as ax.HTTPError: %T", id, err)
			}
			if datasetErr.Status != http.StatusNotFound {
				return fmt.Errorf("http error incorrect for %s GET: %v", id, datasetErr.Status)
			}
		}

		return nil
	}
}

func testAccCheckAxiomResourcesExist(client *ax.Client, resourceName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("resource not found: %s", resourceName)
		}

		var err error
		switch rs.Type {
		case "axiom_notifier":
			_, err = client.Notifiers.Get(context.Background(), rs.Primary.ID)
		case "axiom_dataset":
			_, err = client.Datasets.Get(context.Background(), rs.Primary.ID)
		case "axiom_monitor":
			_, err = client.Monitors.Get(context.Background(), rs.Primary.ID)
		case "axiom_token":
			_, err = client.Tokens.Get(context.Background(), rs.Primary.ID)
		case "axiom_virtual_field":
			_, err = client.VirtualFields.Get(context.Background(), rs.Primary.ID)
		case "axiom_role":
			_, err = client.Roles.Get(context.Background(), rs.Primary.ID)
		case "axiom_group":
			_, err = client.Groups.Get(context.Background(), rs.Primary.ID)
		case "axiom_dashboard":
			uid := rs.Primary.Attributes["uid"]
			if uid == "" {
				uid = rs.Primary.ID
			}
			_, err = client.Dashboards.GetRaw(context.Background(), uid)
		default:
			return fmt.Errorf("unsupported resource type in existence check: %s", rs.Type)
		}

		if err != nil {
			fmt.Println("testAccCheckAxiomResourcesExist", resourceName, err)
		}

		return nil
	}
}

func testAccCheckResourcesCreatesCorrectValues(client *ax.Client, resourceName, tfKey, apiKey string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("resource not found: %s", resourceName)
		}

		var err error
		var actual any
		switch rs.Type {
		case "axiom_notifier":
			actual, err = client.Notifiers.Get(context.Background(), rs.Primary.ID)
		case "axiom_dataset":
			actual, err = client.Datasets.Get(context.Background(), rs.Primary.ID)
		case "axiom_monitor":
			actual, err = client.Monitors.Get(context.Background(), rs.Primary.ID)
		case "axiom_token":
			actual, err = client.Tokens.Get(context.Background(), rs.Primary.ID)
		case "axiom_virtual_field":
			actual, err = client.VirtualFields.Get(context.Background(), rs.Primary.ID)
		}
		if err != nil {
			return fmt.Errorf("error fetching %s from Axiom: %s", rs.Type, err)
		}

		actualJSON, err := json.Marshal(actual)
		if err != nil {
			return fmt.Errorf("error marshaling actual object to JSON: %s", err)
		}

		// Unmarshal JSON into a map for easy comparison
		var actualMap map[string]interface{}
		err = json.Unmarshal(actualJSON, &actualMap)
		if err != nil {
			return fmt.Errorf("error unmarshaling JSON to map: %s", err)
		}

		// Loop through properties to compare them
		stateValue, found := rs.Primary.Attributes[tfKey]
		if !found {
			return fmt.Errorf("property %s not found in Terraform state", tfKey)
		}

		// Use gjson to get the value using the dot notation path
		actualValue := gjson.GetBytes(actualJSON, apiKey)

		if !actualValue.Exists() {
			return fmt.Errorf("property %s not found in API response: %s", apiKey, string(actualJSON))
		}

		if fmt.Sprintf("%v", actualValue) != stateValue {
			return fmt.Errorf("mismatch for %s|%s: expected %s, got %v", tfKey, apiKey, stateValue, actualValue)
		}
		return nil
	}
}

func testAccAxiomMonitorMPLQueryConfig(datasetName, monitorName, mplQuery string) string {
	return `
provider "axiom" {
  api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
  base_url  = "` + os.Getenv("AXIOM_URL") + `"
}

resource "axiom_dataset" "test" {
  name = "` + datasetName + `"
}

resource "axiom_monitor" "test_monitor" {
  depends_on = [axiom_dataset.test]

  name             = "` + monitorName + `"
  mpl_query        = "` + mplQuery + `"
  interval_minutes = 5
  operator         = "Above"
  range_minutes    = 5
  threshold        = 1
  type             = "Threshold"
}
`
}

func testAccAxiomDatasetConfig_basic() string {
	return `
provider "axiom" {
  api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
  base_url  = "` + os.Getenv("AXIOM_URL") + `"
}

resource "axiom_dataset" "test" {
  name        = "terraform-provider-dataset"
  description = "A test dataset"
}

resource "axiom_virtual_field" "test" {
  depends_on = [axiom_dataset.test]
  name        = "VF"
  description = "my virtual field"
  expression = "a * b"
  dataset = axiom_dataset.test.id
}

resource "axiom_dataset" "test_without_description" {
  name = "terraform-provider-dataset-without-description"
}

resource "axiom_notifier" "slack_test" {
  name = "slack_test"
  properties = {
    slack = {
      slack_url = "https://hooks.slack.com/services/EXAMPLE/EXAMPLE/EXAMPLE"
    }
  }
}

resource "axiom_monitor" "test_monitor" {
  depends_on = [axiom_dataset.test, axiom_notifier.slack_test]

  name             = "test monitor"
  description      = "test_monitor updated"
  apl_query        = <<EOT
			['terraform-provider-dataset']
			| summarize count()
			EOT
  interval_minutes = 5
  operator         = "Above"
  range_minutes    = 5
  threshold        = 1
  notifier_ids = [
    axiom_notifier.slack_test.id
  ]
  type			   = "Threshold"
  alert_on_no_data = false
  notify_by_group  = false
}

resource "axiom_monitor" "test_monitor_without_description" {
  depends_on = [axiom_dataset.test, axiom_notifier.slack_test]

  name             = "test monitor without description"
  apl_query        = <<EOT
			['terraform-provider-dataset']
			| summarize count()
			EOT
  interval_minutes = 5
  operator         = "Above"
  range_minutes    = 5
  threshold        = 1
  notifier_ids = [
    axiom_notifier.slack_test.id
  ]
  alert_on_no_data = false
  notify_by_group  = false
  type = "Threshold"
}

resource "axiom_monitor" "test_monitor_match_event" {
  depends_on = [axiom_dataset.test, axiom_notifier.slack_test]

  name             = "test event matching monitor"
  description      = "this is a match event monitor so can't contain summarize"
  apl_query        = <<EOT
			['terraform-provider-dataset']
			EOT
  notifier_ids = [
    axiom_notifier.slack_test.id
  ]
  type = "MatchEvent"
}

resource "axiom_token" "test_token" {
  name        = "test_token"
  description = "test_token"
  expires_at  = "2027-06-29T13:02:54Z"
  dataset_capabilities = {
    "new-dataset" = {
      ingest = ["create"],
      query  = ["read"]
    }
  }
  org_capabilities = {
    api_tokens = ["read"]
  }
}

resource "axiom_token" "test_token_without_description" {
  name        = "test_token_without_description"
  expires_at  = "2027-06-29T13:02:54Z"
  dataset_capabilities = {
    "new-dataset" = {
      ingest = ["create"],
      query  = ["read"]
    }
  }
  org_capabilities = {
    api_tokens = ["read"]
  }
}

resource "axiom_token" "dataset_token" {
  name        = "dataset only token"
  description = "Can only access a single dataset"
  expires_at  = "2027-06-29T13:02:54Z"
  dataset_capabilities = {
    "new-dataset" = {
      ingest = ["create"],
      query  = ["read"]
    }
  }
}
`
}

func TestAccAxiomResources_monitor_metadata(t *testing.T) {
	client, err := ax.NewClient()
	assert.NoError(t, err)

	dataset := "test-monitor-metadata-" + uuid.NewString()[:8]
	config := func(description, metadata string) string {
		return `
			provider "axiom" {
				api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
				base_url  = "` + os.Getenv("AXIOM_URL") + `"
			}

			resource "axiom_dataset" "test" {
				name = "` + dataset + `"
			}

			resource "axiom_monitor" "metadata" {
				depends_on       = [axiom_dataset.test]
				name             = "test metadata monitor"
				description      = "` + description + `"
				apl_query        = "['` + dataset + `'] | summarize count()"
				interval_minutes = 5
				operator         = "Above"
				range_minutes    = 5
				threshold        = 1000
				type             = "Threshold"
				` + metadata + `
			}
		`
	}
	checkAPI := func(want map[string]string) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			m, err := client.Monitors.Get(context.Background(), s.RootModule().Resources["axiom_monitor.metadata"].Primary.ID)
			if err != nil {
				return err
			}
			if fmt.Sprint(m.Metadata) != fmt.Sprint(want) {
				return fmt.Errorf("metadata in Axiom is %v, expected %v", m.Metadata, want)
			}
			return nil
		}
	}

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			skipUnlessMonitorMetadataEnabled(t, client, dataset+"-probe")
		},
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"axiom": providerserver.NewProtocol6WithError(NewAxiomProvider()),
		},
		CheckDestroy: testAccCheckAxiomResourcesDestroyed(client),
		Steps: []resource.TestStep{
			{
				Config: config("first", `metadata = { team = "atlas", runbook = "https://example.com/{{.Name}}" }`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_monitor.metadata", "metadata.team", "atlas"),
					checkAPI(map[string]string{"team": "atlas", "runbook": "https://example.com/{{.Name}}"}),
				),
			},
			{
				// Leaving metadata out keeps the stored values.
				Config: config("second", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_monitor.metadata", "metadata.team", "atlas"),
					checkAPI(map[string]string{"team": "atlas", "runbook": "https://example.com/{{.Name}}"}),
				),
			},
			{
				ResourceName:            "axiom_monitor.metadata",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"labels"},
			},
			{
				// An empty map removes it.
				Config: config("second", `metadata = {}`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_monitor.metadata", "metadata.%", "0"),
					checkAPI(map[string]string{}),
				),
			},
		},
	})
}

// skipUnlessMonitorMetadataEnabled skips the test when the organization has monitor metadata turned off.
func skipUnlessMonitorMetadataEnabled(t *testing.T, client *ax.Client, dataset string) {
	t.Helper()
	ctx := context.Background()

	if _, err := client.Datasets.Create(ctx, ax.DatasetCreateRequest{Name: dataset}); err != nil {
		t.Fatalf("creating probe dataset: %v", err)
	}
	defer func() { _ = client.Datasets.Delete(ctx, dataset) }()

	m, err := client.Monitors.Create(ctx, ax.MonitorCreateRequest{Monitor: ax.Monitor{
		Name:      "metadata probe",
		Type:      ax.MonitorTypeThreshold,
		APLQuery:  "['" + dataset + "'] | summarize count()",
		Operator:  ax.Above,
		Threshold: 1000,
		Interval:  5 * time.Minute,
		Range:     5 * time.Minute,
		Metadata:  map[string]string{"probe": "yes"},
	}})
	if err != nil {
		if strings.Contains(err.Error(), "monitor metadata is not enabled") {
			t.Skip("monitor metadata is not enabled for this organization")
		}
		t.Fatalf("creating probe monitor: %v", err)
	}
	_ = client.Monitors.Delete(ctx, m.ID)
}

// skipUnlessMessageTemplatesEnabled skips the test when the organization has message templates turned off.
func skipUnlessMessageTemplatesEnabled(t *testing.T, client *ax.Client, dataset string) {
	t.Helper()
	ctx := context.Background()

	_, err := client.Datasets.Create(ctx, ax.DatasetCreateRequest{Name: dataset})
	if err != nil {
		t.Fatalf("creating probe dataset: %v", err)
	}
	defer func() { _ = client.Datasets.Delete(ctx, dataset) }()

	m, err := client.Monitors.Create(ctx, ax.MonitorCreateRequest{Monitor: ax.Monitor{
		Name:            "message template probe",
		Type:            ax.MonitorTypeThreshold,
		APLQuery:        "['" + dataset + "'] | summarize count()",
		Operator:        ax.Above,
		Threshold:       1000,
		Interval:        5 * time.Minute,
		Range:           5 * time.Minute,
		MessageTemplate: &ax.MonitorMessageTemplate{Title: "probe"},
	}})
	if err != nil {
		if strings.Contains(err.Error(), "message templates are not enabled") {
			t.Skip("message templates are not enabled for this organization")
		}
		t.Fatalf("creating probe monitor: %v", err)
	}
	_ = client.Monitors.Delete(ctx, m.ID)
}

func TestAccAxiomResources_monitor_message_template(t *testing.T) {
	client, err := ax.NewClient()
	assert.NoError(t, err)

	dataset := "test-monitor-template-" + uuid.NewString()[:8]
	config := func(description, extra string) string {
		return `
			provider "axiom" {
				api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
				base_url  = "` + os.Getenv("AXIOM_URL") + `"
			}

			resource "axiom_dataset" "test" {
				name        = "` + dataset + `"
				description = "A test dataset"
			}

			resource "axiom_monitor" "templated" {
				depends_on       = [axiom_dataset.test]
				name             = "test templated monitor"
				description      = "` + description + `"
				apl_query        = "['` + dataset + `'] | summarize count()"
				interval_minutes = 5
				operator         = "Above"
				range_minutes    = 5
				threshold        = 1000
				type             = "Threshold"
				` + extra + `
			}

			data "axiom_monitor" "read" {
				id = axiom_monitor.templated.id
			}
		`
	}
	withTemplate := `
		create_annotations = true
		message_template = {
			title = "{{.Name}} is {{.Action}}"
			body  = "Value **{{.Value}}** crossed {{.Threshold}}."
		}`
	checkAPI := func(want *ax.MonitorMessageTemplate, wantAnnotations bool) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			m, err := client.Monitors.Get(context.Background(), s.RootModule().Resources["axiom_monitor.templated"].Primary.ID)
			if err != nil {
				return err
			}
			if fmt.Sprint(m.MessageTemplate) != fmt.Sprint(want) {
				return fmt.Errorf("messageTemplate in Axiom is %v, expected %v", m.MessageTemplate, want)
			}
			if m.CreateAnnotations != wantAnnotations {
				return fmt.Errorf("createAnnotations in Axiom is %v, expected %v", m.CreateAnnotations, wantAnnotations)
			}
			return nil
		}
	}
	template := &ax.MonitorMessageTemplate{Title: "{{.Name}} is {{.Action}}", Body: "Value **{{.Value}}** crossed {{.Threshold}}."}

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			skipUnlessMessageTemplatesEnabled(t, client, dataset+"-probe")
		},
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"axiom": providerserver.NewProtocol6WithError(NewAxiomProvider()),
		},
		CheckDestroy: testAccCheckAxiomResourcesDestroyed(client),
		Steps: []resource.TestStep{
			{
				Config: config("first", withTemplate),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("axiom_monitor.templated", "message_template.title", "{{.Name}} is {{.Action}}"),
					resource.TestCheckResourceAttr("axiom_monitor.templated", "create_annotations", "true"),
					resource.TestCheckResourceAttr("axiom_monitor.templated", "slo_id", ""),
					resource.TestCheckResourceAttr("data.axiom_monitor.read", "message_template.body", "Value **{{.Value}}** crossed {{.Threshold}}."),
					resource.TestCheckResourceAttr("data.axiom_monitor.read", "create_annotations", "true"),
					checkAPI(template, true),
				),
			},
			{
				// Another change keeps the template and annotations.
				Config: config("second", withTemplate),
				Check:  checkAPI(template, true),
			},
			{
				ResourceName:      "axiom_monitor.templated",
				ImportState:       true,
				ImportStateVerify: true,
				// Labels are only tracked when configured.
				ImportStateVerifyIgnore: []string{"labels"},
			},
			{
				// A body-only template leaves the title to the default.
				Config: config("second", `message_template = { body = "only a body" }`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("axiom_monitor.templated", "message_template.title"),
					checkAPI(&ax.MonitorMessageTemplate{Body: "only a body"}, false),
				),
			},
			{
				// Removing them from the config removes them in Axiom.
				Config: config("second", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("axiom_monitor.templated", "message_template"),
					resource.TestCheckResourceAttr("axiom_monitor.templated", "create_annotations", "false"),
					checkAPI(nil, false),
				),
			},
		},
	})
}

func TestAccAxiomResources_monitor_empty_message_template(t *testing.T) {
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"axiom": providerserver.NewProtocol6WithError(NewAxiomProvider()),
		},
		Steps: []resource.TestStep{
			{
				Config: `
					provider "axiom" {
						api_token = "` + os.Getenv("AXIOM_TOKEN") + `"
						base_url  = "` + os.Getenv("AXIOM_URL") + `"
					}

					resource "axiom_monitor" "empty_template" {
						name             = "empty template"
						apl_query        = "['x'] | summarize count()"
						interval_minutes = 5
						operator         = "Above"
						range_minutes    = 5
						threshold        = 1
						type             = "Threshold"
						message_template = {}
					}
				`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`message_template.body,message_template.title`),
			},
		},
	})
}
