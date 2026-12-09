package axiom

import (
	"context"
	"time"

	"github.com/axiomhq/axiom-go/axiom"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// sloRequestFromModel builds the request body. prior holds the state on update, so an alert whose type changed is sent without its ID.
func sloRequestFromModel(ctx context.Context, plan SLOResourceModel, prior *SLOResourceModel) (axiom.SLO, diag.Diagnostics) {
	var diags diag.Diagnostics
	req := axiom.SLO{
		Name:            plan.Name.ValueString(),
		Description:     plan.Description.ValueString(),
		Target:          plan.Target.ValueFloat64(),
		WindowDays:      plan.WindowDays.ValueInt64(),
		IntervalMinutes: plan.IntervalMinutes.ValueInt64(),
		SecondDelay:     plan.SecondDelay.ValueInt64(),
		Disabled:        plan.Disabled.ValueBool(),
		Alerts:          []axiom.SLOAlert{},
	}
	if !plan.BackfillDays.IsNull() && !plan.BackfillDays.IsUnknown() {
		v := plan.BackfillDays.ValueInt64()
		req.BackfillDays = &v
	}
	if !plan.Labels.IsNull() && !plan.Labels.IsUnknown() {
		ids := []string{}
		diags.Append(plan.Labels.ElementsAs(ctx, &ids, false)...)
		req.LabelIDs = ids
		if req.LabelIDs == nil {
			req.LabelIDs = []string{}
		}
	}
	if plan.SLI != nil {
		req.SLI.Kind = axiom.SLIKind(plan.SLI.Kind.ValueString())
		if c := plan.SLI.Condition; c != nil {
			req.SLI.Condition = &axiom.SLICondition{Operator: axiom.SLIOperator(c.Operator.ValueString()), Threshold: c.Threshold.ValueFloat64()}
		}
		for _, q := range plan.SLI.Queries {
			req.SLI.Queries = append(req.SLI.Queries, axiom.SLIQuery{Name: q.Name.ValueString(), Query: q.Query.ValueString(), QueryType: axiom.SLIQueryType(q.QueryType.ValueString())})
		}
	}
	oldTypes := map[string]string{}
	if prior != nil {
		for _, a := range prior.Alerts {
			oldTypes[a.ID.ValueString()] = a.Type.ValueString()
		}
	}
	for _, a := range plan.Alerts {
		ids := []string{}
		if !a.NotifierIDs.IsNull() && !a.NotifierIDs.IsUnknown() {
			diags.Append(a.NotifierIDs.ElementsAs(ctx, &ids, false)...)
		}
		alert := axiom.SLOAlert{
			Type:            axiom.SLOAlertType(a.Type.ValueString()),
			BudgetPercent:   a.BudgetPercent.ValueFloat64(),
			BurnRate:        a.BurnRate.ValueFloat64(),
			WindowMinutes:   a.WindowMinutes.ValueInt64(),
			IntervalMinutes: a.IntervalMinutes.ValueInt64(),
			NotifierIDs:     ids,
		}
		if id := a.ID.ValueString(); id != "" {
			if old, ok := oldTypes[id]; !ok || old == string(alert.Type) {
				alert.ID = id
			}
		}
		req.Alerts = append(req.Alerts, alert)
	}
	return req, diags
}

// flattenSLO maps a response to state. ref is the plan or prior state and supplies what the API does not return.
func flattenSLO(ctx context.Context, res axiom.SLO, ref *SLOResourceModel) (SLOResourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	m := SLOResourceModel{
		ID:              types.StringValue(res.ID),
		Name:            types.StringValue(res.Name),
		Description:     types.StringValue(res.Description),
		Target:          types.Float64Value(res.Target),
		WindowDays:      types.Int64Value(res.WindowDays),
		IntervalMinutes: types.Int64Value(res.IntervalMinutes),
		SecondDelay:     types.Int64Value(res.SecondDelay),
		BackfillDays:    types.Int64Null(),
		Disabled:        types.BoolValue(res.Disabled),
		CreatedAt:       types.StringValue(res.CreatedAt.Format(time.RFC3339)),
		CreatedBy:       types.StringValue(res.CreatedBy),
	}
	if ref != nil {
		m.BackfillDays = ref.BackfillDays
	}
	ids := res.LabelIDs
	if ids == nil {
		ids = []string{}
	}
	labels, d := types.SetValueFrom(ctx, types.StringType, ids)
	diags.Append(d...)
	m.Labels = labels

	kind := string(res.SLI.Kind)
	if kind == "" {
		kind = sloKindEvent
	}
	sli := &sloSLIModel{Kind: types.StringValue(kind)}
	if c := res.SLI.Condition; c != nil {
		sli.Condition = &sloConditionModel{Operator: types.StringValue(string(c.Operator)), Threshold: types.Float64Value(c.Threshold)}
	}
	for i, q := range res.SLI.Queries {
		text := q.Query
		if text == "" {
			text = q.APL
		}
		queryType := types.StringNull()
		// The API detects the language, so keep it only when the configuration set it.
		if ref != nil && ref.SLI != nil && i < len(ref.SLI.Queries) && !ref.SLI.Queries[i].QueryType.IsNull() && q.QueryType != "" {
			queryType = types.StringValue(string(q.QueryType))
		}
		sli.Queries = append(sli.Queries, sloQueryModel{Name: types.StringValue(q.Name), Query: types.StringValue(text), QueryType: queryType})
	}
	m.SLI = sli

	var prior []sloAlertModel
	if ref != nil {
		prior = ref.Alerts
	}
	m.Alerts = []sloAlertModel{}
	for _, a := range orderSLOAlerts(prior, res.Alerts) {
		notifiers := a.NotifierIDs
		if notifiers == nil {
			notifiers = []string{}
		}
		set, d := types.SetValueFrom(ctx, types.StringType, notifiers)
		diags.Append(d...)
		m.Alerts = append(m.Alerts, sloAlertModel{
			ID:              types.StringValue(a.ID),
			Type:            types.StringValue(string(a.Type)),
			BudgetPercent:   types.Float64Value(a.BudgetPercent),
			BurnRate:        types.Float64Value(a.BurnRate),
			WindowMinutes:   types.Int64Value(a.WindowMinutes),
			IntervalMinutes: types.Int64Value(a.IntervalMinutes),
			NotifierIDs:     set,
		})
	}
	return m, diags
}

// orderSLOAlerts returns got in the order of prior. Alerts match by ID, then new ones fill the unknown slots by type, and leftovers go last.
func orderSLOAlerts(prior []sloAlertModel, got []axiom.SLOAlert) []axiom.SLOAlert {
	out := make([]axiom.SLOAlert, 0, len(got))
	used := make([]bool, len(got))
	slots := make([]int, len(prior))
	for i := range slots {
		slots[i] = -1
	}
	for i, p := range prior {
		if p.ID.IsUnknown() || p.ID.IsNull() || p.ID.ValueString() == "" {
			continue
		}
		for j, g := range got {
			if !used[j] && g.ID == p.ID.ValueString() {
				slots[i], used[j] = j, true
				break
			}
		}
	}
	for i, p := range prior {
		if slots[i] >= 0 {
			continue
		}
		for j, g := range got {
			if !used[j] && string(g.Type) == p.Type.ValueString() {
				slots[i], used[j] = j, true
				break
			}
		}
	}
	for _, j := range slots {
		if j >= 0 {
			out = append(out, got[j])
		}
	}
	for j, g := range got {
		if !used[j] {
			out = append(out, g)
		}
	}
	return out
}
