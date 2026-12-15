package axiom

import (
	"errors"
	"fmt"
	"testing"

	ax "github.com/axiomhq/axiom-go/axiom"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	resourceschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/stretchr/testify/require"
)

func TestDataSourceSchemasKeepSensitive(t *testing.T) {
	server := providerserver.NewProtocol6(NewAxiomProvider())()
	schemas, err := server.GetProviderSchema(t.Context(), &tfprotov6.GetProviderSchemaRequest{})
	require.NoError(t, err)
	require.Empty(t, schemas.Diagnostics)

	// Data sources whose schema is derived from the resource of the same name.
	for _, typeName := range []string{
		"axiom_dataset", "axiom_monitor", "axiom_notifier",
		"axiom_token", "axiom_user", "axiom_virtual_field",
	} {
		resourceAttrs := sensitiveByPath("", schemas.ResourceSchemas[typeName].Block.Attributes)
		dataSourceAttrs := sensitiveByPath("", schemas.DataSourceSchemas[typeName].Block.Attributes)
		require.NotEmpty(t, dataSourceAttrs, typeName)
		for path, sensitive := range dataSourceAttrs {
			require.Equal(t, resourceAttrs[path], sensitive, "%s %s", typeName, path)
		}
	}

	notifier := sensitiveByPath("", schemas.DataSourceSchemas["axiom_notifier"].Block.Attributes)
	require.True(t, notifier["properties.custom_webhook.headers"])
	require.False(t, notifier["properties.custom_webhook.url"])
	token := sensitiveByPath("", schemas.DataSourceSchemas["axiom_token"].Block.Attributes)
	require.True(t, token["token"])
	require.False(t, token["name"])
}

func sensitiveByPath(prefix string, attrs []*tfprotov6.SchemaAttribute) map[string]bool {
	result := make(map[string]bool)
	for _, a := range attrs {
		path := prefix + a.Name
		result[path] = a.Sensitive
		if a.NestedType != nil {
			for p, s := range sensitiveByPath(path+".", a.NestedType.Attributes) {
				result[p] = s
			}
		}
	}
	return result
}

func TestConvertAttributeKeepsSensitive(t *testing.T) {
	nested := resourceschema.NestedAttributeObject{Attributes: map[string]resourceschema.Attribute{
		"secret": resourceschema.StringAttribute{Sensitive: true},
	}}
	tests := map[string]resourceschema.Attribute{
		"bool":          resourceschema.BoolAttribute{Sensitive: true},
		"float64":       resourceschema.Float64Attribute{Sensitive: true},
		"int64":         resourceschema.Int64Attribute{Sensitive: true},
		"number":        resourceschema.NumberAttribute{Sensitive: true},
		"string":        resourceschema.StringAttribute{Sensitive: true},
		"map":           resourceschema.MapAttribute{Sensitive: true, ElementType: types.StringType},
		"object":        resourceschema.ObjectAttribute{Sensitive: true},
		"set":           resourceschema.SetAttribute{Sensitive: true, ElementType: types.StringType},
		"list":          resourceschema.ListAttribute{Sensitive: true, ElementType: types.StringType},
		"list nested":   resourceschema.ListNestedAttribute{Sensitive: true, NestedObject: nested},
		"map nested":    resourceschema.MapNestedAttribute{Sensitive: true, NestedObject: nested},
		"set nested":    resourceschema.SetNestedAttribute{Sensitive: true, NestedObject: nested},
		"single nested": resourceschema.SingleNestedAttribute{Sensitive: true, Attributes: nested.Attributes},
	}
	for name, attr := range tests {
		t.Run(name, func(t *testing.T) {
			require.True(t, convertAttribute(attr).IsSensitive())
		})
	}
	require.False(t, convertAttribute(resourceschema.StringAttribute{}).IsSensitive())
}

func TestIsNotFoundError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{
			name: "axiom ErrNotFound",
			err:  ax.ErrNotFound,
			want: true,
		},
		{
			name: "wrapped value HTTPError 404",
			err:  fmt.Errorf("wrapped: %w", ax.HTTPError{Status: 404, Message: "Not Found"}),
			want: true,
		},
		{
			name: "wrapped pointer HTTPError 404",
			err:  fmt.Errorf("wrapped: %w", &ax.HTTPError{Status: 404, Message: "Not Found"}),
			want: true,
		},
		{
			name: "other status",
			err:  ax.HTTPError{Status: 500, Message: "Internal Server Error"},
			want: false,
		},
		{
			name: "generic error",
			err:  errors.New("boom"),
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isNotFoundError(tt.err)
			if got != tt.want {
				t.Fatalf("isNotFoundError() = %v, want %v", got, tt.want)
			}
		})
	}
}
