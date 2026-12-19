package provider

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Graham-M/terraform-provider-hevy/internal/hevy"
)

var (
	_ datasource.DataSource              = (*exerciseHistoryDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*exerciseHistoryDataSource)(nil)
)

func NewExerciseHistoryDataSource() datasource.DataSource { return &exerciseHistoryDataSource{} }

type exerciseHistoryDataSource struct{ dataSourceBase }

type exerciseHistoryModel struct {
	ID                 types.String  `tfsdk:"id"`
	ExerciseTemplateID types.String  `tfsdk:"exercise_template_id"`
	StartDate          types.String  `tfsdk:"start_date"`
	EndDate            types.String  `tfsdk:"end_date"`
	Entries            types.List    `tfsdk:"entries"`
	LastTopSetWeightKg types.Float64 `tfsdk:"last_top_set_weight_kg"`
	LastTopSetReps     types.Int64   `tfsdk:"last_top_set_reps"`
	BestE1RMKg         types.Float64 `tfsdk:"best_e1rm_kg"`
	SessionsCount      types.Int64   `tfsdk:"sessions_count"`
}

var historyEntryType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"workout_id":         types.StringType,
	"workout_title":      types.StringType,
	"workout_start_time": types.StringType,
	"workout_end_time":   types.StringType,
	"set_type":           types.StringType,
	"weight_kg":          types.Float64Type,
	"reps":               types.Int64Type,
	"distance_meters":    types.Int64Type,
	"duration_seconds":   types.Int64Type,
	"rpe":                types.Float64Type,
	"custom_metric":      types.Float64Type,
}}

func (*exerciseHistoryDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_exercise_history"
}

func (*exerciseHistoryDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: desc}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "The sets you have logged for one exercise, plus the numbers a progression plan needs. " +
			"Needs a Hevy account with workout history and, for OAuth, the `read-workout` scope.\n\n" +
			"**Definitions.** A *session* is one workout (one `workout_id`). The **top set** is the heaviest `normal` or `failure` set of the most recent session " +
			"that has one (warmup and dropsets are ignored; ties go to the set with more reps), so a latest session of only warmups is skipped. " +
			"`best_e1rm_kg` is the best Epley estimate (`weight * (1 + reps / 30)`; one rep counts as its own max) over every set that is not a warmup, " +
			"in the whole window, using only sets with a weight above 0 and at least 1 rep. With no history, `sessions_count` is 0 and the other computed values are null.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, MarkdownDescription: "The exercise template ID (same as `exercise_template_id`)."},
			"exercise_template_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The exercise template ID, from the `hevy_exercise_template` data source.",
			},
			"start_date": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Only include workouts that started at or after this time. An ISO 8601 date-time such as `2026-01-01T00:00:00Z`, or a date such as `2026-01-01` (start of that day, UTC). " +
					"This is the API's `start_date` parameter (the original design's `since`).",
			},
			"end_date": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Only include workouts that started at or before this time. An ISO 8601 date-time, or a date such as `2026-01-31` (end of that day, UTC).",
			},
			"entries": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "One element per logged set, in the order the Hevy API returned them (the API does not document an order).",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"workout_id":         str("The workout ID."),
					"workout_title":      str("The workout title."),
					"workout_start_time": str("When the workout started (ISO 8601)."),
					"workout_end_time":   str("When the workout ended (ISO 8601)."),
					"set_type":           str("`warmup`, `normal`, `failure` or `dropset`."),
					"weight_kg":          schema.Float64Attribute{Computed: true, MarkdownDescription: "The weight in kilograms (null if none)."},
					"reps":               schema.Int64Attribute{Computed: true, MarkdownDescription: "The repetitions (null if none)."},
					"distance_meters":    schema.Int64Attribute{Computed: true, MarkdownDescription: "The distance in meters (null if none)."},
					"duration_seconds":   schema.Int64Attribute{Computed: true, MarkdownDescription: "The duration in seconds (null if none)."},
					"rpe":                schema.Float64Attribute{Computed: true, MarkdownDescription: "The rating of perceived exertion (null if none)."},
					"custom_metric":      schema.Float64Attribute{Computed: true, MarkdownDescription: "The custom metric, such as steps or floors (null if none)."},
				}},
			},
			"last_top_set_weight_kg": schema.Float64Attribute{Computed: true, MarkdownDescription: "The weight of the top set of the most recent session, in kilograms. Null with no history, or when that set had no weight (bodyweight exercises)."},
			"last_top_set_reps":      schema.Int64Attribute{Computed: true, MarkdownDescription: "The reps of that top set. Null with no history or when it had no reps."},
			"best_e1rm_kg":           schema.Float64Attribute{Computed: true, MarkdownDescription: "The best estimated one-rep max (Epley) in kilograms over the whole window. Null when no set qualifies."},
			"sessions_count":         schema.Int64Attribute{Computed: true, MarkdownDescription: "How many distinct workouts the history covers (0 when there is none)."},
		},
	}
}

// parseHistoryBound reads start_date / end_date: an RFC 3339 date-time, or a
// plain date (start of the day, or with end the last second of it, UTC).
func parseHistoryBound(s string, end bool) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is neither an ISO 8601 date-time (2026-01-31T00:00:00Z) nor a date (2026-01-31)", s)
	}
	if end {
		t = t.Add(24*time.Hour - time.Second)
	}
	return t, nil
}

// historySummary is what the data source derives from the history.
type historySummary struct {
	Sessions     int
	TopSetWeight *float64
	TopSetReps   *int64
	BestE1RM     *float64
}

func startTime(s hevy.HistorySet) time.Time {
	t, _ := time.Parse(time.RFC3339, s.WorkoutStartTime) // unparseable sorts as the oldest
	return t
}

func sessionKey(s hevy.HistorySet) string {
	if s.WorkoutID != "" {
		return s.WorkoutID
	}
	return s.WorkoutStartTime
}

func valOr0(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

// summarize derives the top set and the best e1RM. The input order does not
// matter.
func summarize(sets []hevy.HistorySet) historySummary {
	type session struct {
		when     time.Time
		eligible []hevy.HistorySet
	}
	sessions := map[string]*session{}
	var out historySummary
	for _, s := range sets {
		k := sessionKey(s)
		ss := sessions[k]
		if ss == nil {
			ss = &session{}
			sessions[k] = ss
		}
		if t := startTime(s); t.After(ss.when) {
			ss.when = t
		}
		switch s.SetType {
		case "", "normal", "failure":
			ss.eligible = append(ss.eligible, s)
		}
		if s.SetType != "warmup" && s.WeightKg != nil && *s.WeightKg > 0 && s.Reps != nil && *s.Reps >= 1 {
			if e, err := e1rm(*s.WeightKg, *s.Reps); err == nil && (out.BestE1RM == nil || e > *out.BestE1RM) {
				out.BestE1RM = &e
			}
		}
	}
	out.Sessions = len(sessions)

	keys := make([]string, 0, len(sessions))
	for k := range sessions {
		keys = append(keys, k)
	}
	// Newest first; ties broken by id so the answer never depends on map order.
	sort.Slice(keys, func(i, j int) bool {
		a, b := sessions[keys[i]], sessions[keys[j]]
		if !a.when.Equal(b.when) {
			return a.when.After(b.when)
		}
		return keys[i] > keys[j]
	})
	for _, k := range keys {
		el := sessions[k].eligible
		if len(el) == 0 {
			continue
		}
		best := el[0]
		for _, s := range el[1:] {
			if w, bw := valOr0(s.WeightKg), valOr0(best.WeightKg); w > bw || (w == bw && valOr0(s.Reps) > valOr0(best.Reps)) {
				best = s
			}
		}
		out.TopSetWeight = best.WeightKg
		if best.Reps != nil {
			r := int64(math.Round(*best.Reps))
			out.TopSetReps = &r
		}
		break
	}
	return out
}

func optInt64(p *float64) types.Int64 {
	if p == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(math.Round(*p)))
}

func optFloat64(p *float64) types.Float64 {
	if p == nil {
		return types.Float64Null()
	}
	return types.Float64Value(*p)
}

func historyEntries(sets []hevy.HistorySet) (types.List, diag.Diagnostics) {
	vals := make([]attr.Value, 0, len(sets))
	for _, s := range sets {
		v, d := types.ObjectValue(historyEntryType.AttrTypes, map[string]attr.Value{
			"workout_id":         types.StringValue(s.WorkoutID),
			"workout_title":      types.StringValue(s.WorkoutTitle),
			"workout_start_time": types.StringValue(s.WorkoutStartTime),
			"workout_end_time":   types.StringValue(s.WorkoutEndTime),
			"set_type":           types.StringValue(s.SetType),
			"weight_kg":          optFloat64(s.WeightKg),
			"reps":               optInt64(s.Reps),
			"distance_meters":    optInt64(s.DistanceMeters),
			"duration_seconds":   optInt64(s.DurationSeconds),
			"rpe":                optFloat64(s.RPE),
			"custom_metric":      optFloat64(s.CustomMetric),
		})
		if d.HasError() {
			return types.ListNull(historyEntryType), d
		}
		vals = append(vals, v)
	}
	return types.ListValue(historyEntryType, vals)
}

func (d *exerciseHistoryDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !d.requireClient(&resp.Diagnostics) {
		return
	}
	var cfg exerciseHistoryModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var start, end time.Time
	var err error
	if !cfg.StartDate.IsNull() && cfg.StartDate.ValueString() != "" {
		if start, err = parseHistoryBound(cfg.StartDate.ValueString(), false); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("start_date"), "Invalid start_date", err.Error())
		}
	}
	if !cfg.EndDate.IsNull() && cfg.EndDate.ValueString() != "" {
		if end, err = parseHistoryBound(cfg.EndDate.ValueString(), true); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("end_date"), "Invalid end_date", err.Error())
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if !start.IsZero() && !end.IsZero() && end.Before(start) {
		resp.Diagnostics.AddError("Empty date window", "end_date is before start_date.")
		return
	}
	id := cfg.ExerciseTemplateID.ValueString()
	sets, err := d.client.ExerciseHistory(ctx, id, start, end)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read exercise history", err.Error())
		return
	}
	entries, diags := historyEntries(sets)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	sum := summarize(sets)
	state := exerciseHistoryModel{
		ID: cfg.ExerciseTemplateID, ExerciseTemplateID: cfg.ExerciseTemplateID, StartDate: cfg.StartDate, EndDate: cfg.EndDate,
		Entries: entries, LastTopSetWeightKg: optFloat64(sum.TopSetWeight), LastTopSetReps: types.Int64Null(),
		BestE1RMKg: optFloat64(sum.BestE1RM), SessionsCount: types.Int64Value(int64(sum.Sessions)),
	}
	if sum.TopSetReps != nil {
		state.LastTopSetReps = types.Int64Value(*sum.TopSetReps)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
