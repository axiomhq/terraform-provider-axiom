package axiom

import (
	"context"
	"fmt"
	"time"

	"github.com/axiomhq/axiom-go/axiom"
	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/float64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                   = &SLOResource{}
	_ resource.ResourceWithConfigure      = &SLOResource{}
	_ resource.ResourceWithImportState    = &SLOResource{}
	_ resource.ResourceWithModifyPlan     = &SLOResource{}
	_ resource.ResourceWithValidateConfig = &SLOResource{}
)

const (
	sloAlertBudgetRate       = "budget_rate"
	sloAlertBurnRate         = "burn_rate"
	sloAlertSLOFailing       = "slo_failing"
	sloAlertStoppedReporting = "stopped_reporting"
	sloAlertNewGroup         = "new_group"

	sloKindEvent = "event"
	sloKindTime  = "time"
)

func NewSLOResource() resource.Resource { return &SLOResource{} }

type SLOResource struct{ client *axiom.Client }

type SLOResourceModel struct {
	ID              types.String    `tfsdk:"id"`
	Name            types.String    `tfsdk:"name"`
	Description     types.String    `tfsdk:"description"`
	Target          types.Float64   `tfsdk:"target"`
	WindowDays      types.Int64     `tfsdk:"window_days"`
	IntervalMinutes types.Int64     `tfsdk:"interval_minutes"`
	SecondDelay     types.Int64     `tfsdk:"second_delay"`
	BackfillDays    types.Int64     `tfsdk:"backfill_days"`
	Disabled        types.Bool      `tfsdk:"disabled"`
	Labels          types.Set       `tfsdk:"labels"`
	SLI             *sloSLIModel    `tfsdk:"sli"`
	Alerts          []sloAlertModel `tfsdk:"alerts"`
	CreatedAt       types.String    `tfsdk:"created_at"`
	CreatedBy       types.String    `tfsdk:"created_by"`
}

type sloSLIModel struct {
	Kind      types.String       `tfsdk:"kind"`
	Condition *sloConditionModel `tfsdk:"condition"`
	Queries   []sloQueryModel    `tfsdk:"queries"`
}

type sloConditionModel struct {
	Operator  types.String  `tfsdk:"operator"`
	Threshold types.Float64 `tfsdk:"threshold"`
}

type sloQueryModel struct {
	Name      types.String `tfsdk:"name"`
	Query     types.String `tfsdk:"query"`
	QueryType types.String `tfsdk:"query_type"`
}

type sloAlertModel struct {
	ID              types.String  `tfsdk:"id"`
	Type            types.String  `tfsdk:"type"`
	BudgetPercent   types.Float64 `tfsdk:"budget_percent"`
	BurnRate        types.Float64 `tfsdk:"burn_rate"`
	WindowMinutes   types.Int64   `tfsdk:"window_minutes"`
	IntervalMinutes types.Int64   `tfsdk:"interval_minutes"`
	NotifierIDs     types.Set     `tfsdk:"notifier_ids"`

	Name                         types.String `tfsdk:"name"`
	Description                  types.String `tfsdk:"description"`
	Disabled                     types.Bool   `tfsdk:"disabled"`
	AlertOnNoData                types.Bool   `tfsdk:"alert_on_no_data"`
	Resolvable                   types.Bool   `tfsdk:"resolvable"`
	NotifyEveryRun               types.Bool   `tfsdk:"notify_every_run"`
	SkipResolved                 types.Bool   `tfsdk:"skip_resolved"`
	CreateAnnotations            types.Bool   `tfsdk:"create_annotations"`
	TriggerFromNRuns             types.Int64  `tfsdk:"trigger_from_n_runs"`
	TriggerAfterNPositiveResults types.Int64  `tfsdk:"trigger_after_n_positive_results"`
	SecondDelay                  types.Int64  `tfsdk:"second_delay"`
	IncludeChart                 types.Bool   `tfsdk:"include_chart"`
	MessageTitleTemplate         types.String `tfsdk:"message_title_template"`
	MessageBodyTemplate          types.String `tfsdk:"message_body_template"`
	Metadata                     types.Map    `tfsdk:"metadata"`
	DisabledUntil                types.String `tfsdk:"disabled_until"`
	Labels                       types.Set    `tfsdk:"labels"`
}

func (r *SLOResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_slo"
}

func sloAlertObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: map[string]attr.Type{
		"id":               types.StringType,
		"type":             types.StringType,
		"budget_percent":   types.Float64Type,
		"burn_rate":        types.Float64Type,
		"window_minutes":   types.Int64Type,
		"interval_minutes": types.Int64Type,
		"notifier_ids":     types.SetType{ElemType: types.StringType},

		"name":                             types.StringType,
		"description":                      types.StringType,
		"disabled":                         types.BoolType,
		"alert_on_no_data":                 types.BoolType,
		"resolvable":                       types.BoolType,
		"notify_every_run":                 types.BoolType,
		"skip_resolved":                    types.BoolType,
		"create_annotations":               types.BoolType,
		"trigger_from_n_runs":              types.Int64Type,
		"trigger_after_n_positive_results": types.Int64Type,
		"second_delay":                     types.Int64Type,
		"include_chart":                    types.BoolType,
		"message_title_template":           types.StringType,
		"message_body_template":            types.StringType,
		"metadata":                         types.MapType{ElemType: types.StringType},
		"disabled_until":                   types.StringType,
		"labels":                           types.SetType{ElemType: types.StringType},
	}}
}

func (r *SLOResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages an Axiom SLO. The SLO records its SLI on a schedule and owns the monitors behind its alerts. The SLO API is in preview.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "SLO identifier.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the SLO.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"description": schema.StringAttribute{
				Optional: true, Computed: true,
				Default:             stringdefault.StaticString(""),
				MarkdownDescription: "Description of the SLO.",
			},
			"target": schema.Float64Attribute{
				Optional: true, Computed: true,
				Default:             float64default.StaticFloat64(99.9),
				MarkdownDescription: "Share of good events, or of good time for a time-based SLI, the SLO must keep over its window, in percent. Must be above 0 and below 100. Defaults to 99.9.",
				Validators:          []validator.Float64{float64validator.AtLeast(0.000000001), float64validator.AtMost(99.999999999)},
			},
			"window_days": schema.Int64Attribute{
				Optional: true, Computed: true,
				Default:             int64default.StaticInt64(30),
				MarkdownDescription: "Length in days of the rolling window the target is measured over, from 1 to 90. Defaults to 30.",
				Validators:          []validator.Int64{int64validator.Between(1, 90)},
			},
			"interval_minutes": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "How often the SLI is recorded, in minutes. Each run reads the last interval of data. Changing it starts a new recording rule.",
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
			},
			"second_delay": schema.Int64Attribute{
				Optional: true, Computed: true,
				Default:             int64default.StaticInt64(0),
				MarkdownDescription: "Seconds to wait after the end of the interval before recording, to allow for ingestion delay. Defaults to 0.",
				Validators:          []validator.Int64{int64validator.AtLeast(0)},
			},
			"backfill_days": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "Days of history, from 0 to 30, to record when the SLO is created or when an update changes the queries or the interval. The API does not return it, so it is not read back on import.",
				Validators:          []validator.Int64{int64validator.Between(0, 30)},
			},
			"disabled": schema.BoolAttribute{
				Optional: true, Computed: true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Pauses recording when true. Defaults to false.",
			},
			"labels": schema.SetAttribute{
				Optional: true, Computed: true,
				ElementType:         types.StringType,
				PlanModifiers:       []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
				MarkdownDescription: "Set of existing Axiom label IDs assigned to the SLO, up to 500. Omit to leave assignments unchanged; use an empty set to clear all assignments.",
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Time the SLO was created.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_by": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "ID of the user or token that created the SLO.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"sli": schema.SingleNestedAttribute{
				Required:            true,
				MarkdownDescription: "The service level indicator the SLO records. Each run reads one interval of data and stores one row per query.",
				Attributes: map[string]schema.Attribute{
					"kind": schema.StringAttribute{
						Optional: true, Computed: true,
						Default:             stringdefault.StaticString(sloKindEvent),
						MarkdownDescription: "`event` records good and total counts. `time` records one value per run and judges it against `condition`. Defaults to `event`. Changing it recreates the SLO.",
						Validators:          []validator.String{stringvalidator.OneOf(sloKindEvent, sloKindTime)},
						PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
					},
					"condition": schema.SingleNestedAttribute{
						Optional:            true,
						MarkdownDescription: "When the value of a time-based SLI is good, such as `< 800`. Required for `time` SLIs and not allowed for `event` SLIs.",
						Attributes: map[string]schema.Attribute{
							"operator": schema.StringAttribute{
								Required:            true,
								MarkdownDescription: "Comparison operator: `<`, `<=`, `>` or `>=`.",
								Validators:          []validator.String{stringvalidator.OneOf("<", "<=", ">", ">=")},
							},
							"threshold": schema.Float64Attribute{
								Required:            true,
								MarkdownDescription: "Value the SLI is compared against.",
							},
						},
					},
					"queries": schema.ListNestedAttribute{
						Required:            true,
						MarkdownDescription: "One query named `sli`, or two named `good` and `total`. A time-based SLI takes a single `sli` query that returns one numeric column. Otherwise the `sli` query returns numeric `good` and `total` columns. The `good` and `total` queries each return a single value, for MPL by ending in `align using <function>`.",
						Validators:          []validator.List{listvalidator.SizeBetween(1, 2)},
						NestedObject: schema.NestedAttributeObject{
							Attributes: map[string]schema.Attribute{
								"name": schema.StringAttribute{
									Required:            true,
									MarkdownDescription: "Query name, stored as `query_name` on every recorded row: `sli`, `good` or `total`.",
									Validators:          []validator.String{stringvalidator.OneOf("sli", "good", "total")},
								},
								"query": schema.StringAttribute{
									Required:            true,
									MarkdownDescription: "APL or MPL query text.",
									Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
								},
								"query_type": schema.StringAttribute{
									Optional:            true,
									MarkdownDescription: "Language of the query, `apl` or `mpl`. Detected from the query text when omitted.",
									Validators:          []validator.String{stringvalidator.OneOf("apl", "mpl")},
								},
							},
						},
					},
				},
			},
			"alerts": schema.ListNestedAttribute{
				Optional: true, Computed: true,
				Default:             listdefault.StaticValue(types.ListValueMust(sloAlertObjectType(), []attr.Value{})),
				MarkdownDescription: "Alerts on the SLO, up to 20. Each is a monitor the SLO owns. An alert removed from the list is deleted. Changing the `type` of an alert replaces its monitor.",
				Validators:          []validator.List{listvalidator.SizeAtMost(20)},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Computed:            true,
							MarkdownDescription: "ID of the alert's monitor.",
						},
						"type": schema.StringAttribute{
							Required:            true,
							MarkdownDescription: "`budget_rate` fires when `budget_percent` of the error budget is used within `window_minutes`. `burn_rate` fires when the error rate over `window_minutes` is at least `burn_rate` times what the target allows. `slo_failing` fires when the error budget of the SLO window is used up, or, with `window_minutes`, when it would be if the last `window_minutes` repeat. `stopped_reporting` fires when nothing usable was recorded for `window_minutes`. `new_group` fires when a group records its first result, and needs an SLI that groups by one column.",
							Validators: []validator.String{stringvalidator.OneOf(
								sloAlertBudgetRate, sloAlertBurnRate, sloAlertSLOFailing, sloAlertStoppedReporting, sloAlertNewGroup,
							)},
						},
						"budget_percent": schema.Float64Attribute{
							Optional: true, Computed: true,
							Default:             float64default.StaticFloat64(0),
							MarkdownDescription: "Percent of the error budget a `budget_rate` alert fires at, above 0 and up to 100.",
							Validators:          []validator.Float64{float64validator.Between(0, 100)},
						},
						"burn_rate": schema.Float64Attribute{
							Optional: true, Computed: true,
							Default:             float64default.StaticFloat64(0),
							MarkdownDescription: "Multiple of the allowed error rate a `burn_rate` alert fires at. Must be positive.",
							Validators:          []validator.Float64{float64validator.AtLeast(0)},
						},
						"window_minutes": schema.Int64Attribute{
							Optional: true, Computed: true,
							Default:             int64default.StaticInt64(0),
							MarkdownDescription: "Minutes the `budget_rate` and `burn_rate` alerts measure over and the `stopped_reporting` alert waits for. An `slo_failing` alert looks ahead by it, up to the SLO window, and checks only the SLO window when it is 0.",
							Validators:          []validator.Int64{int64validator.AtLeast(0)},
						},
						"interval_minutes": schema.Int64Attribute{
							Required:            true,
							MarkdownDescription: "How often the alert's monitor runs, in minutes.",
							Validators:          []validator.Int64{int64validator.AtLeast(1)},
						},
						"notifier_ids": schema.SetAttribute{
							Optional: true, Computed: true,
							ElementType:         types.StringType,
							Default:             setdefault.StaticValue(types.SetValueMust(types.StringType, []attr.Value{})),
							MarkdownDescription: "Set of notifier IDs the alert's monitor notifies.",
						},
						"name": schema.StringAttribute{
							Optional: true, Computed: true,
							MarkdownDescription: "Name of the alert's monitor. Generated from the SLO name and the alert when left out, in which case it stays unset in state and follows SLO renames. Once set it is kept when removed from the configuration.",
						},
						"description": schema.StringAttribute{
							Optional: true, Computed: true,
							MarkdownDescription: "Description of the alert's monitor. Generated when left out, in which case it stays unset in state. Once set it is kept when removed from the configuration.",
						},
						"disabled": schema.BoolAttribute{
							Optional: true, Computed: true,
							MarkdownDescription: "Pauses the alert. An alert of a disabled SLO is paused whatever this says. When left out, the alert keeps its current value.",
						},
						"alert_on_no_data": schema.BoolAttribute{
							Optional: true, Computed: true,
							MarkdownDescription: "Fires the alert when the SLO recorded no data in the checked time. When left out, the alert keeps its current value, which is false for a new alert.",
						},
						"resolvable": schema.BoolAttribute{
							Optional: true, Computed: true,
							MarkdownDescription: "Lets a person resolve the alert by hand. When left out, the alert keeps its current value, which is false for a new alert.",
						},
						"notify_every_run": schema.BoolAttribute{
							Optional: true, Computed: true,
							MarkdownDescription: "Notifies on every run while the condition holds, instead of only when the state changes. When left out, the alert keeps its current value, which is false for a new alert.",
						},
						"skip_resolved": schema.BoolAttribute{
							Optional: true, Computed: true,
							MarkdownDescription: "Skips the notification that the alert resolved. When left out, the alert keeps its current value, which is false for a new alert.",
						},
						"create_annotations": schema.BoolAttribute{
							Optional: true, Computed: true,
							MarkdownDescription: "Creates annotations when the alert fires and resolves. When left out, the alert keeps its current value, which is false for a new alert.",
						},
						"trigger_from_n_runs": schema.Int64Attribute{
							Optional: true, Computed: true,
							MarkdownDescription: "Number of latest runs the alert looks at to decide to fire, at least 1. Defaults to 1.",
							Validators:          []validator.Int64{int64validator.AtLeast(1)},
						},
						"trigger_after_n_positive_results": schema.Int64Attribute{
							Optional: true, Computed: true,
							MarkdownDescription: "Number of those runs in which the condition must hold for the alert to fire, at least 1 and at most `trigger_from_n_runs`. Defaults to 1.",
							Validators:          []validator.Int64{int64validator.AtLeast(1)},
						},
						"second_delay": schema.Int64Attribute{
							Optional: true, Computed: true,
							MarkdownDescription: "Seconds to wait after the end of the interval before the alert runs, to allow for ingestion delay. Defaults to 0.",
							Validators:          []validator.Int64{int64validator.AtLeast(0)},
						},
						"include_chart": schema.BoolAttribute{
							Optional: true, Computed: true,
							MarkdownDescription: "Attaches a query chart to the alert's notifications. When left out, the alert keeps its current value.",
						},
						"message_title_template": schema.StringAttribute{
							Optional: true, Computed: true,
							MarkdownDescription: "Go template that replaces the title of the alert's notifications. It takes the variables of a monitor's message template, such as `{{.Title}}`, `{{.Name}}`, `{{.Action}}`, `{{.Value}}` and `{{.Threshold}}`. An empty value keeps the default title.",
						},
						"message_body_template": schema.StringAttribute{
							Optional: true, Computed: true,
							MarkdownDescription: "Go template, in Markdown, that replaces the body of the alert's notifications. It takes the same variables as `message_title_template`. An empty value keeps the default body.",
						},
						"metadata": schema.MapAttribute{
							Optional: true, Computed: true,
							ElementType:         types.StringType,
							MarkdownDescription: "Static key-value pairs, up to 20, that the alert's notifications carry, such as team or severity. The same rules as the metadata of a monitor apply. An empty map removes them.",
							Validators:          []validator.Map{mapvalidator.SizeAtMost(20)},
						},
						"disabled_until": schema.StringAttribute{
							Optional: true, Computed: true,
							MarkdownDescription: "Snoozes the alert until this RFC 3339 time. A time that has passed ends the snooze, and the API stops returning it.",
						},
						"labels": schema.SetAttribute{
							Optional: true, Computed: true,
							ElementType:         types.StringType,
							MarkdownDescription: "Set of existing Axiom label IDs assigned to the alert's monitor. When left out, the alert keeps its current labels; an empty set removes them.",
						},
					},
				},
			},
		},
	}
}

func (r *SLOResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *SLOResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config SLOResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if config.SLI != nil && !config.SLI.Kind.IsUnknown() {
		kind := config.SLI.Kind.ValueString()
		if kind == "" {
			kind = sloKindEvent
		}
		if kind == sloKindTime && config.SLI.Condition == nil {
			resp.Diagnostics.AddAttributeError(path.Root("sli").AtName("condition"), "Missing condition", "A time-based SLI needs a condition.")
		}
		if kind == sloKindEvent && config.SLI.Condition != nil {
			resp.Diagnostics.AddAttributeError(path.Root("sli").AtName("condition"), "Unexpected condition", "An event-based SLI does not take a condition.")
		}
	}
	for i, a := range config.Alerts {
		if a.Type.IsUnknown() || a.Type.IsNull() {
			continue
		}
		p := path.Root("alerts").AtListIndex(i)
		if !a.TriggerFromNRuns.IsNull() && !a.TriggerFromNRuns.IsUnknown() && !a.TriggerAfterNPositiveResults.IsNull() && !a.TriggerAfterNPositiveResults.IsUnknown() &&
			a.TriggerAfterNPositiveResults.ValueInt64() > a.TriggerFromNRuns.ValueInt64() {
			resp.Diagnostics.AddAttributeError(p.AtName("trigger_after_n_positive_results"), "Invalid trigger_after_n_positive_results", "It cannot be more than trigger_from_n_runs.")
		}
		if !a.DisabledUntil.IsNull() && !a.DisabledUntil.IsUnknown() {
			if _, err := time.Parse(time.RFC3339, a.DisabledUntil.ValueString()); err != nil {
				resp.Diagnostics.AddAttributeError(p.AtName("disabled_until"), "Invalid disabled_until", "Use an RFC 3339 time, such as 2030-01-01T00:00:00Z.")
			}
		}
		switch a.Type.ValueString() {
		case sloAlertBudgetRate:
			if !a.BudgetPercent.IsUnknown() && !(a.BudgetPercent.ValueFloat64() > 0 && a.BudgetPercent.ValueFloat64() <= 100) {
				resp.Diagnostics.AddAttributeError(p.AtName("budget_percent"), "Invalid budget_percent", "A budget_rate alert needs a budget_percent above 0 and up to 100.")
			}
			sloRequireWindow(&resp.Diagnostics, p, a)
		case sloAlertBurnRate:
			if !a.BurnRate.IsUnknown() && a.BurnRate.ValueFloat64() <= 0 {
				resp.Diagnostics.AddAttributeError(p.AtName("burn_rate"), "Invalid burn_rate", "A burn_rate alert needs a positive burn_rate.")
			}
			sloRequireWindow(&resp.Diagnostics, p, a)
		case sloAlertStoppedReporting:
			sloRequireWindow(&resp.Diagnostics, p, a)
		}
	}
}

func sloRequireWindow(diags interface {
	AddAttributeError(path.Path, string, string)
}, p path.Path, a sloAlertModel) {
	if !a.WindowMinutes.IsUnknown() && a.WindowMinutes.ValueInt64() <= 0 {
		diags.AddAttributeError(p.AtName("window_minutes"), "Invalid window_minutes", fmt.Sprintf("A %s alert needs window_minutes above 0.", a.Type.ValueString()))
	}
}

// ModifyPlan gives each planned alert the ID and unconfigured settings of the prior alert it continues.
// Alerts match by identity, not list index, so removing or reordering alerts does not move settings between them.
func (r *SLOResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var state, plan SLOResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	for i, j := range matchSLOAlerts(state.Alerts, plan.Alerts) {
		if j >= 0 {
			plan.Alerts[i] = continueSLOAlert(state.Alerts[j], plan.Alerts[i])
		}
	}
	resp.Diagnostics.Append(resp.Plan.Set(ctx, plan)...)
}

// matchSLOAlerts returns, for each planned alert, the index of the prior alert it continues, or -1 for a new alert.
// An alert continues a prior one of the same type, preferring the same thresholds and window, then the same position.
func matchSLOAlerts(prior, planned []sloAlertModel) []int {
	match := make([]int, len(planned))
	for i := range match {
		match[i] = -1
	}
	used := make([]bool, len(prior))
	sameType := func(p, a sloAlertModel) bool { return p.Type.Equal(a.Type) }
	sameParams := func(p, a sloAlertModel) bool {
		return sameType(p, a) && p.BudgetPercent.Equal(a.BudgetPercent) && p.BurnRate.Equal(a.BurnRate) && p.WindowMinutes.Equal(a.WindowMinutes)
	}
	samePosition := func(fits func(p, a sloAlertModel) bool) {
		for i, a := range planned {
			if match[i] < 0 && i < len(prior) && !used[i] && fits(prior[i], a) {
				match[i], used[i] = i, true
			}
		}
	}
	anyPosition := func(fits func(p, a sloAlertModel) bool) {
		for i, a := range planned {
			if match[i] >= 0 {
				continue
			}
			for j, p := range prior {
				if !used[j] && fits(p, a) {
					match[i], used[j] = j, true
					break
				}
			}
		}
	}
	samePosition(sameParams)
	anyPosition(sameParams)
	samePosition(sameType)
	anyPosition(sameType)
	return match
}

// continueSLOAlert returns a with the ID of prior, and prior's value for each setting a leaves unknown because it is not configured.
func continueSLOAlert(prior, a sloAlertModel) sloAlertModel {
	a.ID = prior.ID
	a.Name = stateIfUnknown(a.Name, prior.Name)
	a.Description = stateIfUnknown(a.Description, prior.Description)
	a.Disabled = stateIfUnknown(a.Disabled, prior.Disabled)
	a.AlertOnNoData = stateIfUnknown(a.AlertOnNoData, prior.AlertOnNoData)
	a.Resolvable = stateIfUnknown(a.Resolvable, prior.Resolvable)
	a.NotifyEveryRun = stateIfUnknown(a.NotifyEveryRun, prior.NotifyEveryRun)
	a.SkipResolved = stateIfUnknown(a.SkipResolved, prior.SkipResolved)
	a.CreateAnnotations = stateIfUnknown(a.CreateAnnotations, prior.CreateAnnotations)
	a.TriggerFromNRuns = stateIfUnknown(a.TriggerFromNRuns, prior.TriggerFromNRuns)
	a.TriggerAfterNPositiveResults = stateIfUnknown(a.TriggerAfterNPositiveResults, prior.TriggerAfterNPositiveResults)
	a.SecondDelay = stateIfUnknown(a.SecondDelay, prior.SecondDelay)
	a.IncludeChart = stateIfUnknown(a.IncludeChart, prior.IncludeChart)
	a.MessageTitleTemplate = stateIfUnknown(a.MessageTitleTemplate, prior.MessageTitleTemplate)
	a.MessageBodyTemplate = stateIfUnknown(a.MessageBodyTemplate, prior.MessageBodyTemplate)
	a.Metadata = stateIfUnknown(a.Metadata, prior.Metadata)
	a.DisabledUntil = stateIfUnknown(a.DisabledUntil, prior.DisabledUntil)
	a.Labels = stateIfUnknown(a.Labels, prior.Labels)
	return a
}

// stateIfUnknown returns prior when the planned value is unknown, as UseStateForUnknown does for a single attribute.
func stateIfUnknown[T interface{ IsUnknown() bool }](planned, prior T) T {
	if planned.IsUnknown() {
		return prior
	}
	return planned
}

func (r *SLOResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan SLOResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, diags := sloRequestFromModel(ctx, plan, nil)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	result, err := r.client.SLOs.Create(ctx, body)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create SLO", err.Error())
		return
	}
	state, diags := flattenSLO(ctx, *result, &plan)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *SLOResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state SLOResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	result, err := r.client.SLOs.Get(ctx, state.ID.ValueString())
	if err != nil {
		if isNotFoundError(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Unable to read SLO", err.Error())
		return
	}
	next, diags := flattenSLO(ctx, *result, &state)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, next)...)
}

func (r *SLOResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state SLOResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, diags := sloRequestFromModel(ctx, plan, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	result, err := r.client.SLOs.Update(ctx, state.ID.ValueString(), body)
	if err != nil {
		resp.Diagnostics.AddError("Unable to update SLO", err.Error())
		return
	}
	next, diags := flattenSLO(ctx, *result, &plan)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, next)...)
}

func (r *SLOResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state SLOResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.SLOs.Delete(ctx, state.ID.ValueString()); err != nil && !isNotFoundError(err) {
		resp.Diagnostics.AddError("Unable to delete SLO", err.Error())
	}
}

func (r *SLOResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
