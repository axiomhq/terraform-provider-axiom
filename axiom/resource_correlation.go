package axiom

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/axiomhq/axiom-go/axiom"
)

var (
	_ resource.Resource                   = &CorrelationResource{}
	_ resource.ResourceWithConfigure      = &CorrelationResource{}
	_ resource.ResourceWithImportState    = &CorrelationResource{}
	_ resource.ResourceWithValidateConfig = &CorrelationResource{}
)

func NewCorrelationResource() resource.Resource { return &CorrelationResource{} }

type CorrelationResource struct{ client *axiom.Client }

type CorrelationResourceModel struct {
	ID             types.String `tfsdk:"id"`
	Name           types.String `tfsdk:"name"`
	Slug           types.String `tfsdk:"slug"`
	LogsDataset    types.String `tfsdk:"logs_dataset"`
	TracesDataset  types.String `tfsdk:"traces_dataset"`
	MetricsDataset types.String `tfsdk:"metrics_dataset"`
	CreatedAt      types.String `tfsdk:"created_at"`
	UpdatedAt      types.String `tfsdk:"updated_at"`
}

func (r *CorrelationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_correlation"
}

func (r *CorrelationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a correlation between an organization's logs, traces, and metrics datasets. " +
			"The API token needs the dataset read, create, update, and delete permissions. " +
			"A dataset can belong to only one live correlation, and Axiom does not check that the datasets exist.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Correlation identifier, equal to its slug. Use the slug when importing an existing correlation.",
				PlanModifiers:       []planmodifier.String{correlationIDModifier{}},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Display name of the correlation.",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"slug": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Unique slug. Lowercase letters, digits, underscores, and hyphens. Changing it renames the correlation.",
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 255),
					stringvalidator.RegexMatches(regexp.MustCompile(`^[a-z0-9_-]+$`), "Slug must match ^[a-z0-9_-]+$"),
				},
			},
			"logs_dataset": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Logs dataset. Omit it to leave the correlation without a logs dataset. Removing it from configuration deletes the link.",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 80)},
			},
			"traces_dataset": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Traces dataset. Omit it to leave the correlation without a traces dataset. Removing it from configuration deletes the link.",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 80)},
			},
			"metrics_dataset": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Metrics dataset. Omit it to leave the correlation without a metrics dataset. Removing it from configuration deletes the link.",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 80)},
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "RFC3339 timestamp when the correlation was created.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"updated_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "RFC3339 timestamp when the correlation was last replaced.",
				PlanModifiers:       []planmodifier.String{correlationUpdatedAtModifier{}},
			},
		},
	}
}

func (r *CorrelationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*axiom.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Resource Configure Type", fmt.Sprintf("Expected *axiom.Client, got: %T.", req.ProviderData))
		return
	}
	r.client = client
}

func (r *CorrelationResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var data CorrelationResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	logs, traces, metrics := data.LogsDataset, data.TracesDataset, data.MetricsDataset
	if logs.IsUnknown() || traces.IsUnknown() || metrics.IsUnknown() {
		return
	}
	if !datasetConfigured(logs) && !datasetConfigured(traces) && !datasetConfigured(metrics) {
		resp.Diagnostics.AddError("Missing dataset", "Set at least one of logs_dataset, traces_dataset, or metrics_dataset.")
		return
	}
	if datasetsConflict(logs, traces) || datasetsConflict(logs, metrics) || datasetsConflict(traces, metrics) {
		resp.Diagnostics.AddError("Dataset selected more than once", "A correlation cannot list the same dataset twice.")
	}
}

func (r *CorrelationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan CorrelationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.client == nil {
		resp.Diagnostics.AddError("Client Error", "Client is not set")
		return
	}
	created, err := r.client.Correlations.Create(ctx, correlationInput(plan))
	if err != nil {
		resp.Diagnostics.AddError("Unable to create correlation", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, flattenCorrelation(created))...)
}

func (r *CorrelationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state CorrelationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.client == nil {
		resp.Diagnostics.AddError("Client Error", "Client is not set")
		return
	}
	item, err := r.client.Correlations.Get(ctx, correlationID(state))
	if err != nil {
		if isNotFoundError(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Unable to read correlation", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, flattenCorrelation(item))...)
}

func (r *CorrelationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state CorrelationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.client == nil {
		resp.Diagnostics.AddError("Client Error", "Client is not set")
		return
	}
	updated, err := r.client.Correlations.Update(ctx, correlationID(state), correlationInput(plan))
	if err != nil {
		resp.Diagnostics.AddError("Unable to update correlation", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, flattenCorrelation(updated))...)
}

func (r *CorrelationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state CorrelationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.client == nil {
		resp.Diagnostics.AddError("Client Error", "Client is not set")
		return
	}
	if err := r.client.Correlations.Delete(ctx, correlationID(state)); err != nil && !isNotFoundError(err) {
		resp.Diagnostics.AddError("Unable to delete correlation", err.Error())
	}
}

func (r *CorrelationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func correlationID(state CorrelationResourceModel) string {
	if id := state.ID.ValueString(); id != "" {
		return id
	}
	return state.Slug.ValueString()
}

func correlationInput(plan CorrelationResourceModel) *axiom.CorrelationInput {
	return &axiom.CorrelationInput{
		Name:           plan.Name.ValueString(),
		Slug:           plan.Slug.ValueString(),
		LogsDataset:    plan.LogsDataset.ValueString(),
		TracesDataset:  plan.TracesDataset.ValueString(),
		MetricsDataset: plan.MetricsDataset.ValueString(),
	}
}

func flattenCorrelation(item *axiom.Correlation) CorrelationResourceModel {
	return CorrelationResourceModel{
		ID:             types.StringValue(item.Slug),
		Name:           types.StringValue(item.Name),
		Slug:           types.StringValue(item.Slug),
		LogsDataset:    optionalString(item.LogsDataset),
		TracesDataset:  optionalString(item.TracesDataset),
		MetricsDataset: optionalString(item.MetricsDataset),
		CreatedAt:      types.StringValue(item.CreatedAt.UTC().Format(time.RFC3339Nano)),
		UpdatedAt:      types.StringValue(item.UpdatedAt.UTC().Format(time.RFC3339Nano)),
	}
}

func optionalString(value string) types.String {
	if value == "" {
		return types.StringNull()
	}
	return types.StringValue(value)
}

type correlationIDModifier struct{}

func (correlationIDModifier) Description(context.Context) string {
	return "Correlation id is its slug."
}

func (m correlationIDModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (correlationIDModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	var slug types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("slug"), &slug)...)
	if resp.Diagnostics.HasError() || slug.IsNull() || slug.IsUnknown() {
		return
	}
	resp.PlanValue = slug
}

type correlationUpdatedAtModifier struct{}

func (correlationUpdatedAtModifier) Description(context.Context) string {
	return "Keeps the prior update time unless the correlation changes."
}

func (m correlationUpdatedAtModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (correlationUpdatedAtModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() || req.StateValue.IsNull() {
		return
	}
	var plan, state CorrelationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if plan.Name.Equal(state.Name) && plan.Slug.Equal(state.Slug) &&
		plan.LogsDataset.Equal(state.LogsDataset) && plan.TracesDataset.Equal(state.TracesDataset) &&
		plan.MetricsDataset.Equal(state.MetricsDataset) {
		resp.PlanValue = req.StateValue
	}
}

func datasetConfigured(value types.String) bool {
	return !value.IsNull() && value.ValueString() != ""
}

func datasetsConflict(left, right types.String) bool {
	return datasetConfigured(left) && datasetConfigured(right) && left.ValueString() == right.ValueString()
}
