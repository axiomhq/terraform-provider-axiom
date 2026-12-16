package axiom

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/axiomhq/axiom-go/axiom"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                 = &MonitorResource{}
	_ resource.ResourceWithImportState  = &MonitorResource{}
	_ resource.ResourceWithUpgradeState = &MonitorResource{}
	_ resource.ResourceWithModifyPlan   = &MonitorResource{}
)

// monitorSeverities lists threshold level severities from least to most severe.
var monitorSeverities = []string{
	string(axiom.MonitorSeverityInfo),
	string(axiom.MonitorSeverityWarning),
	string(axiom.MonitorSeverityError),
	string(axiom.MonitorSeverityCritical),
}

var monitorThresholdObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"name":         types.StringType,
	"severity":     types.StringType,
	"value":        types.Float64Type,
	"recovery":     types.Float64Type,
	"notifier_ids": types.ListType{ElemType: types.StringType},
}}

type monitorThresholdModel struct {
	Name        types.String  `tfsdk:"name"`
	Severity    types.String  `tfsdk:"severity"`
	Value       types.Float64 `tfsdk:"value"`
	Recovery    types.Float64 `tfsdk:"recovery"`
	NotifierIDs types.List    `tfsdk:"notifier_ids"`
}

func NewMonitorResource() resource.Resource {
	return &MonitorResource{}
}

// MonitorResource defines the resource implementation.
type MonitorResource struct {
	client *axiom.Client
}

// MonitorResourceModel describes the resource data model.
type MonitorResourceModel struct {
	Labels                       types.Set                    `tfsdk:"labels"`
	Name                         types.String                 `tfsdk:"name"`
	Description                  types.String                 `tfsdk:"description"`
	ID                           types.String                 `tfsdk:"id"`
	AlertOnNoData                types.Bool                   `tfsdk:"alert_on_no_data"`
	NotifyByGroup                types.Bool                   `tfsdk:"notify_by_group"`
	APLQuery                     types.String                 `tfsdk:"apl_query"`
	MPLQuery                     types.String                 `tfsdk:"mpl_query"`
	DisabledUntil                types.String                 `tfsdk:"disabled_until"`
	IntervalMinutes              types.Int64                  `tfsdk:"interval_minutes"`
	NotifierIds                  types.List                   `tfsdk:"notifier_ids"`
	Operator                     types.String                 `tfsdk:"operator"`
	RangeMinutes                 types.Int64                  `tfsdk:"range_minutes"`
	Threshold                    types.Float64                `tfsdk:"threshold"`
	Thresholds                   types.Set                    `tfsdk:"thresholds"`
	Resolvable                   types.Bool                   `tfsdk:"resolvable"`
	Delay                        types.Int64                  `tfsdk:"delay"`
	NotifyEveryRun               types.Bool                   `tfsdk:"notify_every_run"`
	SkipResolved                 types.Bool                   `tfsdk:"skip_resolved"`
	IncludeChart                 types.Bool                   `tfsdk:"include_chart"`
	CreateAnnotations            types.Bool                   `tfsdk:"create_annotations"`
	MessageTemplate              *MonitorMessageTemplateModel `tfsdk:"message_template"`
	SLOID                        types.String                 `tfsdk:"slo_id"`
	Tolerance                    types.Float64                `tfsdk:"tolerance"`
	TriggerFromNRuns             types.Int64                  `tfsdk:"trigger_from_n_runs"`
	TriggerAfterNPositiveResults types.Int64                  `tfsdk:"trigger_after_n_positive_results"`
	CompareDays                  types.Int64                  `tfsdk:"compare_days"`
	Type                         types.String                 `tfsdk:"type"`
	CreatedBy                    types.String                 `tfsdk:"created_by"`
	CreatedAt                    types.String                 `tfsdk:"created_at"`
	Metadata                     types.Map                    `tfsdk:"metadata"`
}

// MonitorMessageTemplateModel describes the message_template attribute.
type MonitorMessageTemplateModel struct {
	Title types.String `tfsdk:"title"`
	Body  types.String `tfsdk:"body"`
}

func (r *MonitorResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_monitor"
}

func (r *MonitorResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: 1,
		Attributes: map[string]schema.Attribute{
			"labels": labelsAttribute(),
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Monitor identifier",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Monitor name",
				Required:            true,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Monitor description",
				Optional:            true,
			},
			"alert_on_no_data": schema.BoolAttribute{
				MarkdownDescription: "If the monitor should trigger an alert if there is no data",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
			"notify_by_group": schema.BoolAttribute{
				MarkdownDescription: "If the monitor should track non-time groups separately",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
			"apl_query": schema.StringAttribute{
				MarkdownDescription: "The APL query used inside the monitor (mutually exclusive with mpl_query)",
				Optional:            true,
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(path.Expressions{
						path.MatchRoot("mpl_query"),
					}...),
				},
			},
			"mpl_query": schema.StringAttribute{
				MarkdownDescription: "The MPL query used inside the monitor (mutually exclusive with apl_query)",
				Optional:            true,
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(path.Expressions{
						path.MatchRoot("apl_query"),
					}...),
				},
			},
			"disabled_until": schema.StringAttribute{
				MarkdownDescription: "The time the monitor will be disabled until",
				Optional:            true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$`), "Disabled until is not a valid time format"),
				},
			},
			"interval_minutes": schema.Int64Attribute{
				MarkdownDescription: "How often the monitor should run",
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(1),
			},
			"notifier_ids": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "A list of notifier id's to be used when this monitor triggers",
			},
			"operator": schema.StringAttribute{
				MarkdownDescription: "Operator used in monitor trigger evaluation",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
				Validators: []validator.String{
					stringvalidator.OneOf([]string{
						axiom.Below.String(),
						axiom.BelowOrEqual.String(),
						axiom.Above.String(),
						axiom.AboveOrEqual.String(),
					}...),
				},
			},
			"range_minutes": schema.Int64Attribute{
				MarkdownDescription: "Query time range from now",
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(1),
			},
			"threshold": schema.Float64Attribute{
				MarkdownDescription: "The threshold where the monitor should trigger. " +
					"When `thresholds` is set on a Threshold monitor, this is computed as the value of the most severe level",
				Optional: true,
				// Computed without a default: a default of 0 would differ from
				// the derived value before ModifyPlan sets it, and plan an update.
				Computed: true,
				Validators: []validator.Float64{
					float64validator.ConflictsWith(path.MatchRoot("thresholds")),
				},
			},
			"thresholds": schema.SetNestedAttribute{
				MarkdownDescription: "Named threshold levels of a Threshold or AnomalyDetection monitor, from 1 to 4. " +
					"Names and severities must be unique. On a Threshold monitor, values must be ordered in the operator's direction, " +
					"with the most severe level furthest out. On an AnomalyDetection monitor, values are tolerances in standard deviations, " +
					"greater than 0 and at most 100, that increase with severity, and the operator must be Above or Below. " +
					"Removing `thresholds` removes the levels and leaves `threshold` (0 unless set) as the monitor's only value, " +
					"or `tolerance` on an AnomalyDetection monitor, which must then be set. More than one level requires the threshold levels feature for the organization",
				Optional: true,
				Validators: []validator.Set{
					setvalidator.SizeBetween(1, 4),
				},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							MarkdownDescription: "Level name",
							Required:            true,
							Validators: []validator.String{
								stringvalidator.LengthAtLeast(1),
							},
						},
						"severity": schema.StringAttribute{
							MarkdownDescription: "Level severity. One of `critical`, `error`, `warning` or `info`",
							Required:            true,
							Validators: []validator.String{
								stringvalidator.OneOf(monitorSeverities...),
							},
						},
						"value": schema.Float64Attribute{
							MarkdownDescription: "The value where the level triggers. On an AnomalyDetection monitor, a tolerance in standard deviations",
							Required:            true,
						},
						"recovery": schema.Float64Attribute{
							MarkdownDescription: "The value the query result must cross for the level to resolve. " +
								"Defaults to `value` and must be on the resolving side of it. On an AnomalyDetection monitor, " +
								"a tolerance from 0 to `value`",
							Optional: true,
						},
						"notifier_ids": schema.ListAttribute{
							MarkdownDescription: "Notifiers for this level, which hear about the alert while it is at this level " +
								"or a more severe one. Unset or empty, the level uses the monitor's `notifier_ids`. " +
								"Requires the threshold levels feature for the organization",
							ElementType: types.StringType,
							Optional:    true,
						},
					},
				},
			},
			"resolvable": schema.BoolAttribute{
				MarkdownDescription: "Determines whether the events triggered by the monitor are individually resolvable. " +
					"This has no effect on threshold monitors",
				Optional: true,
				Default:  booldefault.StaticBool(false),
				Computed: true,
			},
			"delay": schema.Int64Attribute{
				MarkdownDescription: "The delay in seconds before the monitor runs (useful for situations where data is batched/delayed)",
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(0),
			},
			"notify_every_run": schema.BoolAttribute{
				MarkdownDescription: "Indicates whether to send notifications on every trigger",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
			"skip_resolved": schema.BoolAttribute{
				MarkdownDescription: "Specifies whether to skip resolved alerts",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
			"include_chart": schema.BoolAttribute{
				MarkdownDescription: "Whether to include a query chart in triggered notifications. " +
					"This only has an effect on threshold monitors",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
			},
			"create_annotations": schema.BoolAttribute{
				MarkdownDescription: "Whether to create an annotation on the monitor's datasets when it triggers and resolves. Annotations are only created when they are enabled for the organization",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
			"message_template": schema.SingleNestedAttribute{
				MarkdownDescription: "Go templates that replace the title and body of the monitor's notifications. " +
					"Omit to use the default messages. Setting a template must be enabled for the organization",
				Optional: true,
				Attributes: map[string]schema.Attribute{
					"title": schema.StringAttribute{
						MarkdownDescription: "Template of the message title, as plain text. Omit to keep the default title",
						Optional:            true,
						Validators: []validator.String{
							stringvalidator.LengthAtLeast(1),
							stringvalidator.AtLeastOneOf(path.MatchRoot("message_template").AtName("body")),
						},
					},
					"body": schema.StringAttribute{
						MarkdownDescription: "Template of the message body, as Markdown. Omit to keep the default body",
						Optional:            true,
						Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
					},
				},
			},
			"slo_id": schema.StringAttribute{
				MarkdownDescription: "ID of the SLO that owns the monitor as one of its alerts. Empty for other monitors",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"created_by": schema.StringAttribute{
				MarkdownDescription: "The ID of the user who created the monitor",
				Computed:            true,
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "The timestamp when the monitor was created",
				Computed:            true,
			},
			"tolerance": schema.Float64Attribute{
				MarkdownDescription: "The tolerance for anomaly detection, in standard deviations. " +
					"When `thresholds` is set on an AnomalyDetection monitor, this is computed as the value of the most severe level",
				Optional: true,
				// Computed without a default, like threshold.
				Computed: true,
				Validators: []validator.Float64{
					float64validator.ConflictsWith(path.MatchRoot("thresholds")),
				},
			},
			"trigger_from_n_runs": schema.Int64Attribute{
				MarkdownDescription: "The number of consecutive check runs that must trigger before triggering an alert",
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(1),
			},
			"trigger_after_n_positive_results": schema.Int64Attribute{
				MarkdownDescription: "The number of positive results needed before triggering",
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(0),
			},
			"compare_days": schema.Int64Attribute{
				MarkdownDescription: "The number of days to compare for anomaly detection",
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(0),
			},
			"metadata": schema.MapAttribute{
				MarkdownDescription: "Key-value pairs that notifications carry, such as team or severity. Custom webhook and message templates read them with `{{index .Metadata \"team\"}}`, and incident.io, PagerDuty, Opsgenie and Jira Service Management alerts include them. " +
					"A value that contains `{{` is a template with the message template variables except `.Metadata`. " +
					"At most 20 keys of 1 to 64 letters, digits, `_`, `.` or `-`, with values of at most 1024 bytes. " +
					"Keys that notifiers set themselves are reserved: `monitor_id`, `monitor_name`, `description`, `labels`, `group`, `groups`, `value`, `level`, `body`, `Labels`, `Group` and keys starting with `group.`. " +
					"Adding or changing metadata must be enabled for the organization. Omit to leave the monitor's metadata unchanged; use an empty map to remove it.",
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "The type of the monitor. Possible values include: 'Threshold', 'AnomalyDetection', 'MatchEvent'",
				Required:            true,
				Validators: []validator.String{
					stringvalidator.OneOf([]string{
						"Threshold",
						"AnomalyDetection",
						"MatchEvent",
					}...),
				},
			},
		},
	}
}

func (r *MonitorResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	client, ok := req.ProviderData.(*axiom.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *http.Client, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)

		return
	}

	r.client = client
}

func (r *MonitorResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan MonitorResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if r.client == nil {
		resp.Diagnostics.AddError("Client Error", "Client is not set")
		return
	}

	monitor, diags := extractMonitorResourceModel(ctx, plan)
	if diags.HasError() {
		resp.Diagnostics.Append(diags...)
		return
	}

	monitor, err := r.client.Monitors.Create(ctx, axiom.MonitorCreateRequest{Monitor: *monitor})
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to create Monitor, got error: %s", err))
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, flattenMonitor(monitor, &plan))...)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(syncLabels(ctx, r.client, "monitor", monitor.ID, &req.Config, plan.Labels, &resp.State)...)
	}
}

func (r *MonitorResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var plan MonitorResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	monitor, err := r.client.Monitors.Get(ctx, plan.ID.ValueString())
	if err != nil {
		if isNotFoundError(err) {
			resp.Diagnostics.AddWarning(
				"Monitor Not Found",
				fmt.Sprintf("Monitor with ID %s does not exist and will be recreated if still defined in the configuration.", plan.ID.ValueString()),
			)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Unable to read Monitor", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, flattenMonitor(monitor, &plan))...)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(syncLabels(ctx, r.client, "monitor", monitor.ID, nil, plan.Labels, &resp.State)...)
	}
}

func (r *MonitorResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan MonitorResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	monitor, diags := extractMonitorResourceModel(ctx, plan)
	if diags.HasError() {
		resp.Diagnostics.Append(diags...)
		return
	}
	// Metadata left out of the config keeps the stored values, even when the plan holds stale state.
	var configMetadata types.Map
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("metadata"), &configMetadata)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if configMetadata.IsNull() {
		monitor.Metadata = nil
	}

	// Removing thresholds from the configuration removes the monitor's named
	// levels, leaving threshold as its only value. That takes an empty list:
	// without one, the API rejects the update when there are several levels.
	var stateThresholds types.Set
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("thresholds"), &stateThresholds)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if plan.Thresholds.IsNull() && len(stateThresholds.Elements()) > 0 {
		monitor.Thresholds = []axiom.MonitorThreshold{}
	}

	monitor, err := r.client.Monitors.Update(ctx, plan.ID.ValueString(), axiom.MonitorUpdateRequest{Monitor: *monitor})
	if err != nil {
		resp.Diagnostics.AddError("failed to update Monitor", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, flattenMonitor(monitor, &plan))...)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(syncLabels(ctx, r.client, "monitor", monitor.ID, &req.Config, plan.Labels, &resp.State)...)
	}
}

func (r *MonitorResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var plan MonitorResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.Monitors.Delete(ctx, plan.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Failed to delete Monitor", err.Error())
		return
	}
}

// ModifyPlan derives the monitor's level value from its most severe level:
// threshold on Threshold monitors and tolerance on AnomalyDetection monitors.
// Otherwise threshold and tolerance are 0 unless set, except that an
// AnomalyDetection monitor needs tolerance.
func (r *MonitorResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}

	var plan MonitorResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The API rejects a type change of a monitor with levels, since a level's
	// value means something else on another type. Removing thresholds in the
	// same change clears the levels first, which the API allows.
	if !req.State.Raw.IsNull() && !plan.Thresholds.IsNull() {
		var state MonitorResourceModel
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if len(state.Thresholds.Elements()) > 0 && !plan.Type.IsUnknown() && plan.Type.ValueString() != state.Type.ValueString() {
			resp.Diagnostics.AddAttributeError(path.Root("type"), "Cannot change the type of a monitor with threshold levels",
				fmt.Sprintf("This %s monitor has threshold levels, whose values mean something else on a %s monitor. "+
					"Remove thresholds in the same change, which clears the levels, and set threshold or tolerance instead.",
					state.Type.ValueString(), plan.Type.ValueString()))
			return
		}
	}

	derived := map[string]types.Float64{}
	if !plan.Thresholds.IsNull() {
		resp.Diagnostics.Append(validateThresholds(plan)...)
		if resp.Diagnostics.HasError() {
			return
		}
		switch {
		case plan.Type.IsUnknown():
			derived["threshold"], derived["tolerance"] = types.Float64Unknown(), types.Float64Unknown()
		case plan.Type.ValueString() == axiom.MonitorTypeAnomalyDetection.String():
			derived["tolerance"] = mostSevereThreshold(plan.Thresholds)
		default:
			derived["threshold"] = mostSevereThreshold(plan.Thresholds)
		}
	}
	for _, name := range []string{"threshold", "tolerance"} {
		value, ok := derived[name]
		if !ok {
			var configured types.Float64
			resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(name), &configured)...)
			if !configured.IsNull() {
				continue
			}
			if name == "tolerance" && plan.Type.ValueString() == axiom.MonitorTypeAnomalyDetection.String() {
				// The API rejects an anomaly monitor without a tolerance.
				resp.Diagnostics.AddAttributeError(path.Root("tolerance"), "Tolerance is required",
					"An AnomalyDetection monitor needs tolerance, or thresholds to derive it from.")
				return
			}
			value = types.Float64Value(0)
		}
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(name), value)...)
	}
}

// thresholdLevel returns the attributes of one thresholds element, or false
// while the element is unknown.
func thresholdLevel(element attr.Value) (name, severity types.String, value, recovery types.Float64, ok bool) {
	obj, isObject := element.(types.Object)
	if !isObject || obj.IsNull() || obj.IsUnknown() {
		return name, severity, value, recovery, false
	}
	attrs := obj.Attributes()
	name, _ = attrs["name"].(types.String)
	severity, _ = attrs["severity"].(types.String)
	value, _ = attrs["value"].(types.Float64)
	recovery, _ = attrs["recovery"].(types.Float64)
	return name, severity, value, recovery, true
}

// mostSevereThreshold returns the value of the most severe level, which the
// API reports as threshold. It is unknown while any level is unknown.
func mostSevereThreshold(thresholds types.Set) types.Float64 {
	if thresholds.IsUnknown() {
		return types.Float64Unknown()
	}
	mostSevere, result := -1, 0.0
	for _, element := range thresholds.Elements() {
		_, severity, value, _, ok := thresholdLevel(element)
		if !ok || severity.IsUnknown() || value.IsUnknown() {
			return types.Float64Unknown()
		}
		if s := slices.Index(monitorSeverities, severity.ValueString()); s > mostSevere {
			mostSevere, result = s, value.ValueFloat64()
		}
	}
	return types.Float64Value(result)
}

func (r *MonitorResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func (r *MonitorResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	return v0PassthroughUpgraders(ctx, r)
}

func extractMonitorResourceModel(ctx context.Context, plan MonitorResourceModel) (*axiom.Monitor, diag.Diagnostics) {
	notifierIds, diags := typeStringSliceToStringSlice(ctx, plan.NotifierIds.Elements())
	if diags.HasError() {
		return nil, diags
	}

	var thresholds []axiom.MonitorThreshold
	if !plan.Thresholds.IsNull() {
		var levels []monitorThresholdModel
		if diags = plan.Thresholds.ElementsAs(ctx, &levels, false); diags.HasError() {
			return nil, diags
		}
		for _, l := range levels {
			var notifierIDs []string
			if diags = l.NotifierIDs.ElementsAs(ctx, &notifierIDs, false); diags.HasError() {
				return nil, diags
			}
			thresholds = append(thresholds, axiom.MonitorThreshold{
				Name:        l.Name.ValueString(),
				Severity:    axiom.MonitorSeverity(l.Severity.ValueString()),
				Value:       l.Value.ValueFloat64(),
				Recovery:    l.Recovery.ValueFloat64Pointer(),
				NotifierIDs: notifierIDs,
			})
		}
	}

	var disabledUntil time.Time
	if !plan.DisabledUntil.IsNull() {
		var err error
		disabledUntil, err = time.Parse(time.RFC3339, plan.DisabledUntil.ValueString())
		if err != nil {
			diags.AddError("invalid disabled until", plan.DisabledUntil.String())
			diags.AddError("failed to parse disabled until as RFC3339", err.Error())
			return nil, diags
		}
	}

	var operator axiom.Operator
	switch plan.Operator.ValueString() {
	case axiom.Below.String():
		operator = axiom.Below
	case axiom.BelowOrEqual.String():
		operator = axiom.BelowOrEqual
	case axiom.Above.String():
		operator = axiom.Above
	case axiom.AboveOrEqual.String():
		operator = axiom.AboveOrEqual
	}

	var monitorType axiom.MonitorType
	switch plan.Type.ValueString() {
	case "Threshold":
		monitorType = axiom.MonitorTypeThreshold
	case "MatchEvent":
		monitorType = axiom.MonitorTypeMatchEvent
	case "AnomalyDetection":
		monitorType = axiom.MonitorTypeAnomalyDetection
	default:
		diags.AddError(
			"Invalid monitor type",
			fmt.Sprintf("Monitor type must be one of: Threshold, MatchEvent, AnomalyDetection. Got: %s", plan.Type.ValueString()),
		)
		return nil, diags
	}

	if diags = validateMonitor(plan); diags.HasError() {
		return nil, diags
	}

	if t := plan.MessageTemplate; t != nil {
		// Values unknown at plan time skip the schema validators.
		if t.Title.ValueString() == "" && t.Body.ValueString() == "" ||
			!t.Title.IsNull() && t.Title.ValueString() == "" ||
			!t.Body.IsNull() && t.Body.ValueString() == "" {
			diags.AddError("Invalid message_template", "message_template needs a non-empty title or body, and neither may be an empty string")
			return nil, diags
		}
	}

	aplQuery := ""
	if !plan.APLQuery.IsNull() && !plan.APLQuery.IsUnknown() {
		aplQuery = plan.APLQuery.ValueString()
	}

	mplQuery := ""
	if !plan.MPLQuery.IsNull() && !plan.MPLQuery.IsUnknown() {
		mplQuery = plan.MPLQuery.ValueString()
	}

	// A nil map is not sent, so the API keeps the stored metadata.
	var metadata map[string]string
	if !plan.Metadata.IsNull() && !plan.Metadata.IsUnknown() {
		metadata = map[string]string{}
		diags.Append(plan.Metadata.ElementsAs(ctx, &metadata, false)...)
		if diags.HasError() {
			return nil, diags
		}
	}

	return &axiom.Monitor{
		Name:                         plan.Name.ValueString(),
		AlertOnNoData:                plan.AlertOnNoData.ValueBool(),
		NotifyByGroup:                plan.NotifyByGroup.ValueBool(),
		APLQuery:                     aplQuery,
		MPLQuery:                     mplQuery,
		Description:                  plan.Description.ValueString(),
		DisabledUntil:                disabledUntil,
		Interval:                     time.Duration(plan.IntervalMinutes.ValueInt64() * int64(time.Minute)),
		NotifierIDs:                  notifierIds,
		Operator:                     operator,
		Range:                        time.Duration(plan.RangeMinutes.ValueInt64() * int64(time.Minute)),
		Threshold:                    plan.Threshold.ValueFloat64(),
		Resolvable:                   plan.Resolvable.ValueBool(),
		Delay:                        time.Duration(plan.Delay.ValueInt64()) * time.Second,
		NotifyEveryRun:               plan.NotifyEveryRun.ValueBool(),
		SkipResolved:                 plan.SkipResolved.ValueBool(),
		IncludeChart:                 plan.IncludeChart.ValueBool(),
		CreateAnnotations:            plan.CreateAnnotations.ValueBool(),
		MessageTemplate:              extractMessageTemplate(plan.MessageTemplate),
		Tolerance:                    plan.Tolerance.ValueFloat64(),
		TriggerFromNRuns:             plan.TriggerFromNRuns.ValueInt64(),
		TriggerAfterNPositiveResults: plan.TriggerAfterNPositiveResults.ValueInt64(),
		CompareDays:                  plan.CompareDays.ValueInt64(),
		Type:                         monitorType,
		Thresholds:                   thresholds,
		Metadata:                     metadata,
	}, nil
}

// flattenThresholds returns the monitor's named levels. A monitor without
// levels reads back as one unnamed level holding threshold, which stays null
// so that configurations using only threshold have no diff.
//
// The API leaves out a level's empty notifier list, so a level whose prior
// notifier_ids was empty keeps it empty rather than reading back as null.
func flattenThresholds(levels []axiom.MonitorThreshold, prior types.Set) types.Set {
	if len(levels) == 0 || levels[0].Name == "" {
		return types.SetNull(monitorThresholdObjectType)
	}
	emptyNotifiers := map[string]bool{}
	for _, element := range prior.Elements() {
		if obj, ok := element.(types.Object); ok && !obj.IsNull() && !obj.IsUnknown() {
			name, _ := obj.Attributes()["name"].(types.String)
			ids, _ := obj.Attributes()["notifier_ids"].(types.List)
			emptyNotifiers[name.ValueString()] = !ids.IsNull() && !ids.IsUnknown() && len(ids.Elements()) == 0
		}
	}
	elements := make([]attr.Value, 0, len(levels))
	for _, l := range levels {
		notifierIDs := types.ListNull(types.StringType)
		if len(l.NotifierIDs) > 0 || emptyNotifiers[l.Name] {
			ids := make([]attr.Value, 0, len(l.NotifierIDs))
			for _, id := range l.NotifierIDs {
				ids = append(ids, types.StringValue(id))
			}
			notifierIDs = types.ListValueMust(types.StringType, ids)
		}
		elements = append(elements, types.ObjectValueMust(monitorThresholdObjectType.AttrTypes, map[string]attr.Value{
			"name":         types.StringValue(l.Name),
			"severity":     types.StringValue(string(l.Severity)),
			"value":        types.Float64Value(l.Value),
			"recovery":     types.Float64PointerValue(l.Recovery),
			"notifier_ids": notifierIDs,
		}))
	}
	return types.SetValueMust(monitorThresholdObjectType, elements)
}

func flattenMonitor(monitor *axiom.Monitor, currentState *MonitorResourceModel) MonitorResourceModel {
	var disabledUntil types.String
	var description types.String
	var aplQuery types.String
	var mplQuery types.String
	priorThresholds := types.SetNull(monitorThresholdObjectType)
	if currentState != nil {
		priorThresholds = currentState.Thresholds
	}

	if !monitor.DisabledUntil.IsZero() {
		disabledUntil = types.StringValue(monitor.DisabledUntil.Format(time.RFC3339))
	}

	if monitor.Description != "" {
		description = types.StringValue(monitor.Description)
	}

	queryValue := monitor.APLQuery
	queryFromMPL := false
	if queryValue == "" && monitor.MPLQuery != "" {
		queryValue = monitor.MPLQuery
		queryFromMPL = true
	}

	if queryValue == "" && currentState != nil && !currentState.APLQuery.IsNull() && !currentState.APLQuery.IsUnknown() {
		queryValue = currentState.APLQuery.ValueString()
	}

	preserveMPL := currentState != nil && !currentState.MPLQuery.IsNull() && !currentState.MPLQuery.IsUnknown() && currentState.MPLQuery.ValueString() != ""
	if currentState == nil && queryFromMPL {
		preserveMPL = true
	}
	if preserveMPL {
		if queryValue == "" {
			queryValue = currentState.MPLQuery.ValueString()
		}
		mplQuery = types.StringValue(queryValue)
	} else if queryValue != "" {
		aplQuery = types.StringValue(queryValue)
	}

	return MonitorResourceModel{
		Labels:                       types.SetNull(types.StringType),
		ID:                           types.StringValue(monitor.ID),
		Name:                         types.StringValue(monitor.Name),
		Description:                  description,
		AlertOnNoData:                types.BoolValue(monitor.AlertOnNoData),
		NotifyByGroup:                types.BoolValue(monitor.NotifyByGroup),
		APLQuery:                     aplQuery,
		MPLQuery:                     mplQuery,
		DisabledUntil:                disabledUntil,
		IntervalMinutes:              types.Int64Value(int64(monitor.Interval.Minutes())),
		NotifierIds:                  flattenStringSlice(monitor.NotifierIDs),
		Operator:                     types.StringValue(monitor.Operator.String()),
		RangeMinutes:                 types.Int64Value(int64(monitor.Range.Minutes())),
		Threshold:                    types.Float64Value(monitor.Threshold),
		Thresholds:                   flattenThresholds(monitor.Thresholds, priorThresholds),
		Resolvable:                   types.BoolValue(monitor.Resolvable),
		Delay:                        types.Int64Value(int64(monitor.Delay.Seconds())),
		NotifyEveryRun:               types.BoolValue(monitor.NotifyEveryRun),
		SkipResolved:                 types.BoolValue(monitor.SkipResolved),
		IncludeChart:                 types.BoolValue(monitor.IncludeChart),
		CreateAnnotations:            types.BoolValue(monitor.CreateAnnotations),
		MessageTemplate:              flattenMessageTemplate(monitor.MessageTemplate),
		SLOID:                        types.StringValue(monitor.SLOID),
		Tolerance:                    types.Float64Value(monitor.Tolerance),
		TriggerFromNRuns:             types.Int64Value(monitor.TriggerFromNRuns),
		TriggerAfterNPositiveResults: types.Int64Value(monitor.TriggerAfterNPositiveResults),
		CompareDays:                  types.Int64Value(monitor.CompareDays),
		Metadata:                     flattenStringMap(monitor.Metadata),
		Type:                         types.StringValue(monitor.Type.String()),
		CreatedBy:                    types.StringValue(monitor.CreatedBy),
		CreatedAt:                    types.StringValue(monitor.CreatedAt.Format(time.RFC3339)),
	}
}

func extractMessageTemplate(t *MonitorMessageTemplateModel) *axiom.MonitorMessageTemplate {
	if t == nil {
		return nil
	}
	return &axiom.MonitorMessageTemplate{
		Title: t.Title.ValueString(),
		Body:  t.Body.ValueString(),
	}
}

func flattenMessageTemplate(t *axiom.MonitorMessageTemplate) *MonitorMessageTemplateModel {
	if t == nil || (t.Title == "" && t.Body == "") {
		return nil
	}
	m := &MonitorMessageTemplateModel{
		Title: types.StringNull(),
		Body:  types.StringNull(),
	}
	if t.Title != "" {
		m.Title = types.StringValue(t.Title)
	}
	if t.Body != "" {
		m.Body = types.StringValue(t.Body)
	}
	return m
}

func validateMonitor(plan MonitorResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	hasAPLQuery := !plan.APLQuery.IsNull() && !plan.APLQuery.IsUnknown() && plan.APLQuery.ValueString() != ""
	hasMPLQuery := !plan.MPLQuery.IsNull() && !plan.MPLQuery.IsUnknown() && plan.MPLQuery.ValueString() != ""

	if hasAPLQuery == hasMPLQuery {
		diags = append(diags, diag.NewErrorDiagnostic(
			"Exactly one query field is required",
			"Exactly one of apl_query or mpl_query must be configured.",
		))
	}

	diags.Append(validateThresholds(plan)...)

	switch plan.Type.ValueString() {
	case axiom.MonitorTypeThreshold.String():
		if plan.IntervalMinutes.IsNull() {
			diags = append(diags, diag.NewErrorDiagnostic(
				"Interval is required",
				"Interval is required for monitor type threshold",
			))
		}
		if plan.RangeMinutes.IsNull() {
			diags = append(diags, diag.NewErrorDiagnostic(
				"Range is required",
				"Range is required for monitor type threshold",
			))
		}
		if plan.Threshold.IsNull() {
			diags = append(diags, diag.NewErrorDiagnostic(
				"Threshold is required",
				"Threshold is required for monitor type threshold",
			))
		}
		if plan.Operator.IsNull() {
			diags = append(diags, diag.NewErrorDiagnostic(
				"Operator is required",
				"Operator is required for monitor type threshold",
			))
		}
	case axiom.MonitorTypeMatchEvent.String():

	case axiom.MonitorTypeAnomalyDetection.String():
		if plan.IntervalMinutes.IsNull() {
			diags = append(diags, diag.NewErrorDiagnostic(
				"Interval is required",
				"Interval is required for monitor type anomaly detection",
			))
		}
		if plan.RangeMinutes.IsNull() {
			diags = append(diags, diag.NewErrorDiagnostic(
				"Range is required",
				"Range is required for monitor type anomaly detection",
			))
		}
		if plan.CompareDays.IsNull() {
			diags = append(diags, diag.NewErrorDiagnostic(
				"CompareDays is required",
				"CompareDays is required for monitor type anomaly detection",
			))
		}
		if plan.Tolerance.IsNull() {
			diags = append(diags, diag.NewErrorDiagnostic(
				"Tolerance is required",
				"Tolerance is required for monitor type anomaly detection",
			))
		}
		if plan.Operator.IsNull() {
			diags = append(diags, diag.NewErrorDiagnostic(
				"Operator is required",
				"Operator is required for monitor type anomaly detection",
			))
		}
	}
	return diags
}

// validateThresholds checks the thresholds rules the plan can know. On
// Threshold monitors it leaves value ordering and recovery to the API, since
// they depend on the operator. Unknown values are skipped.
func validateThresholds(plan MonitorResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics
	if plan.Thresholds.IsNull() {
		return diags
	}

	anomaly := plan.Type.ValueString() == axiom.MonitorTypeAnomalyDetection.String()
	operators := []string{axiom.Above.String(), axiom.AboveOrEqual.String(), axiom.Below.String(), axiom.BelowOrEqual.String()}
	if anomaly {
		operators = []string{axiom.Above.String(), axiom.Below.String()}
	}
	switch {
	case plan.Type.IsUnknown():
	case plan.Type.ValueString() != axiom.MonitorTypeThreshold.String() && !anomaly:
		diags.AddAttributeError(path.Root("thresholds"), "Invalid thresholds",
			fmt.Sprintf("thresholds are only supported on Threshold and AnomalyDetection monitors, not %s.", plan.Type.ValueString()))
	case !plan.Operator.IsUnknown() && !slices.Contains(operators, plan.Operator.ValueString()):
		diags.AddAttributeError(path.Root("thresholds"), "Invalid thresholds",
			fmt.Sprintf("thresholds on %s monitors need operator %s, got %q.",
				plan.Type.ValueString(), strings.Join(operators, ", "), plan.Operator.ValueString()))
	}

	names, severities := map[string]bool{}, map[string]bool{}
	// tolerances holds anomaly level values by severity, least severe first.
	tolerances := make([]types.Float64, len(monitorSeverities))
	for _, element := range plan.Thresholds.Elements() {
		name, severity, value, recovery, ok := thresholdLevel(element)
		if !ok {
			continue
		}
		if anomaly {
			diags.Append(validateAnomalyLevel(name, value, recovery)...)
			if i := slices.Index(monitorSeverities, severity.ValueString()); i >= 0 && !value.IsUnknown() {
				tolerances[i] = value
			}
		}
		if !name.IsUnknown() {
			if names[name.ValueString()] {
				diags.AddAttributeError(path.Root("thresholds"), "Invalid thresholds",
					fmt.Sprintf("Threshold level name %q is used more than once.", name.ValueString()))
			}
			names[name.ValueString()] = true
		}
		if !severity.IsUnknown() {
			if severities[severity.ValueString()] {
				diags.AddAttributeError(path.Root("thresholds"), "Invalid thresholds",
					fmt.Sprintf("Threshold level severity %q is used more than once.", severity.ValueString()))
			}
			severities[severity.ValueString()] = true
		}
	}
	previous := -1
	for i, value := range tolerances {
		if value.IsNull() {
			continue
		}
		if previous >= 0 && value.ValueFloat64() <= tolerances[previous].ValueFloat64() {
			diags.AddAttributeError(path.Root("thresholds"), "Invalid thresholds",
				fmt.Sprintf("AnomalyDetection level values must increase with severity, but the %s level has %v and the %s level %v.",
					monitorSeverities[previous], tolerances[previous].ValueFloat64(), monitorSeverities[i], value.ValueFloat64()))
		}
		previous = i
	}
	return diags
}

// validateAnomalyLevel checks that an anomaly level's tolerances are in range.
func validateAnomalyLevel(name types.String, value, recovery types.Float64) diag.Diagnostics {
	var diags diag.Diagnostics
	if !value.IsUnknown() && (value.ValueFloat64() <= 0 || value.ValueFloat64() > 100) {
		diags.AddAttributeError(path.Root("thresholds"), "Invalid thresholds",
			fmt.Sprintf("Threshold level %s has value %v; AnomalyDetection values must be greater than 0 and at most 100.",
				name, value.ValueFloat64()))
	}
	if !recovery.IsNull() && !recovery.IsUnknown() && !value.IsUnknown() &&
		(recovery.ValueFloat64() < 0 || recovery.ValueFloat64() > value.ValueFloat64()) {
		diags.AddAttributeError(path.Root("thresholds"), "Invalid thresholds",
			fmt.Sprintf("Threshold level %s has recovery %v; AnomalyDetection recovery must be from 0 to the level's value %v.",
				name, recovery.ValueFloat64(), value.ValueFloat64()))
	}
	return diags
}

// flattenStringMap returns an empty map rather than null, so a configured empty map matches the state.
func flattenStringMap(values map[string]string) types.Map {
	elements := make(map[string]attr.Value, len(values))
	for k, v := range values {
		elements[k] = types.StringValue(v)
	}
	return types.MapValueMust(types.StringType, elements)
}
