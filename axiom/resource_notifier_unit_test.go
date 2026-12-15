package axiom

import (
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
