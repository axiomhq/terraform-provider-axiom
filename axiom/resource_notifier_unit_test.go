package axiom

import (
	"context"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestNotifierSchemaCredentialsAreSensitive(t *testing.T) {
	var resp resource.SchemaResponse
	NewNotifierResource().Schema(t.Context(), resource.SchemaRequest{}, &resp)

	properties, ok := resp.Schema.Attributes["properties"].(schema.SingleNestedAttribute)
	if !ok {
		t.Fatal("properties is not a single nested attribute")
	}
	for _, tc := range []struct{ notifier, attribute string }{
		{"slack", "slack_url"},
		{"discord", "discord_token"},
		{"discord_webhook", "discord_webhook_url"},
		{"opsgenie", "api_key"},
		{"pagerduty", "routing_key"},
		{"pagerduty", "token"},
		{"custom_webhook", "headers"},
		{"incident_io", "token"},
		{"jira_service_management", "api_key"},
		{"cursor", "token"},
		{"claude_code", "token"},
		{"chatgpt_workspace_agent", "token"},
		{"amp", "webhook_url"},
	} {
		nested, ok := properties.Attributes[tc.notifier].(schema.SingleNestedAttribute)
		if !ok {
			t.Fatalf("%s is not a single nested attribute", tc.notifier)
		}
		attribute, ok := nested.Attributes[tc.attribute]
		if !ok {
			t.Fatalf("%s.%s is missing", tc.notifier, tc.attribute)
		}
		if !attribute.IsSensitive() {
			t.Errorf("%s.%s is not marked sensitive", tc.notifier, tc.attribute)
		}
	}
}

func TestMergeNotifierStatePagerDutyFallback(t *testing.T) {
	source := NotifierResourceModel{
		Properties: &NotifierProperties{
			Pagerduty: &PagerDutyConfig{
				RoutingKey: types.StringValue("plan-routing-key"),
				Token:      types.StringValue("plan-token"),
			},
		},
	}

	remote := NotifierResourceModel{
		Properties: &NotifierProperties{
			Pagerduty: &PagerDutyConfig{
				RoutingKey: types.StringValue(""),
				Token:      types.StringValue(""),
			},
		},
	}

	merged := mergeNotifierState(remote, source)

	if got := merged.Properties.Pagerduty.RoutingKey.ValueString(); got != "plan-routing-key" {
		t.Fatalf("RoutingKey = %q, expected plan-routing-key", got)
	}

	if got := merged.Properties.Pagerduty.Token.ValueString(); got != "plan-token" {
		t.Fatalf("Token = %q, expected plan-token", got)
	}
}

func TestMergeNotifierStatePagerDutyKeepsRemoteValues(t *testing.T) {
	source := NotifierResourceModel{
		Properties: &NotifierProperties{
			Pagerduty: &PagerDutyConfig{
				RoutingKey: types.StringValue("plan-routing-key"),
				Token:      types.StringValue("plan-token"),
			},
		},
	}

	remote := NotifierResourceModel{
		Properties: &NotifierProperties{
			Pagerduty: &PagerDutyConfig{
				RoutingKey: types.StringValue("api-routing-key"),
				Token:      types.StringValue("api-token"),
			},
		},
	}

	merged := mergeNotifierState(remote, source)

	if got := merged.Properties.Pagerduty.RoutingKey.ValueString(); got != "api-routing-key" {
		t.Fatalf("RoutingKey = %q, expected api-routing-key", got)
	}

	if got := merged.Properties.Pagerduty.Token.ValueString(); got != "api-token" {
		t.Fatalf("Token = %q, expected api-token", got)
	}
}

func TestMergeNotifierStateKeepsConfiguredSecretsAxiomEncrypts(t *testing.T) {
	cursor := func(token string) NotifierResourceModel {
		return NotifierResourceModel{Properties: &NotifierProperties{Cursor: &CursorConfig{
			WebhookURL: types.StringValue("https://api2.cursor.sh/automations/webhook/x"),
			Token:      types.StringValue(token),
		}}}
	}

	tests := []struct {
		name, remote, source, want string
	}{
		{"encrypted read keeps the configured token", "encrypted:abc", "plan-token", "plan-token"},
		{"plain read wins", "api-token", "plan-token", "api-token"},
		{"import without a configured token keeps the read", "encrypted:abc", "", "encrypted:abc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			merged := mergeNotifierState(cursor(tt.remote), cursor(tt.source))
			if got := merged.Properties.Cursor.Token.ValueString(); got != tt.want {
				t.Fatalf("Token = %q, expected %q", got, tt.want)
			}
		})
	}

	amp := func(url string) NotifierResourceModel {
		return NotifierResourceModel{Properties: &NotifierProperties{Amp: &AmpConfig{WebhookURL: types.StringValue(url)}}}
	}
	merged := mergeNotifierState(amp("encrypted:xyz"), amp("https://example.com/hook"))
	if got := merged.Properties.Amp.WebhookURL.ValueString(); got != "https://example.com/hook" {
		t.Fatalf("WebhookURL = %q, expected the configured URL", got)
	}
}

func TestNotifierSchemaChannelsMatchExactlyOneOf(t *testing.T) {
	var r NotifierResource
	var resp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)

	properties := resp.Schema.Attributes["properties"].(schema.SingleNestedAttribute)
	var names []string
	for name := range properties.Attributes {
		names = append(names, name)
	}
	slices.Sort(names)
	want := slices.Sorted(slices.Values(notifierChannels))
	if !slices.Equal(names, want) {
		t.Fatalf("properties attributes %v, notifierChannels %v", names, want)
	}
}
