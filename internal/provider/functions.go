package provider

import (
	"context"
	"fmt"
	"math"
	"math/big"

	"github.com/hashicorp/terraform-plugin-framework/function"
)

var (
	_ function.Function = (*lbToKgFunction)(nil)
	_ function.Function = (*roundToFunction)(nil)
	_ function.Function = (*e1rmFunction)(nil)
	_ function.Function = (*progressFunction)(nil)
)

// argErr reports a bad argument of the function. Positions are 0-based.
func argErr(pos int64, err error) *function.FuncError {
	return function.NewArgumentFuncError(pos, err.Error())
}

// Numbers cross the function boundary as big.Float: Terraform refuses to
// convert a value such as 45*0.6 (27.000000000000004 as a float64 sum) into a
// float64 parameter, but hands it over fine as a number.

// numArgs reads numeric arguments as float64, rejecting infinities.
func numArgs(ctx context.Context, req function.RunRequest, dst ...*float64) *function.FuncError {
	bigs := make([]*big.Float, len(dst))
	for i := range bigs {
		if err := req.Arguments.GetArgument(ctx, i, &bigs[i]); err != nil {
			return err
		}
	}
	for i, b := range bigs {
		f, _ := b.Float64()
		if math.IsInf(f, 0) || math.IsNaN(f) {
			return function.NewArgumentFuncError(int64(i), "the number is too large")
		}
		*dst[i] = f
	}
	return nil
}

func setNum(ctx context.Context, resp *function.RunResponse, v float64) {
	if math.IsInf(v, 0) || math.IsNaN(v) {
		resp.Error = function.NewFuncError(fmt.Sprintf("the result %v is not a finite number", v))
		return
	}
	resp.Error = function.ConcatFuncErrors(resp.Result.Set(ctx, big.NewFloat(v)))
}

func NewLbToKgFunction() function.Function { return &lbToKgFunction{} }

type lbToKgFunction struct{}

func (*lbToKgFunction) Metadata(_ context.Context, _ function.MetadataRequest, resp *function.MetadataResponse) {
	resp.Name = "lb_to_kg"
}

func (*lbToKgFunction) Definition(_ context.Context, _ function.DefinitionRequest, resp *function.DefinitionResponse) {
	resp.Definition = function.Definition{
		Summary:             "Convert pounds to kilograms",
		MarkdownDescription: "Converts pounds to kilograms (1 lb = 0.45359237 kg). Hevy's API is kilogram-only, so use this to write weights you think of in pounds. Combine with `round_to` for plates: `provider::hevy::round_to(provider::hevy::lb_to_kg(225), 2.5)`. A negative weight is an error.",
		Parameters:          []function.Parameter{function.NumberParameter{Name: "pounds", Description: "A weight in pounds."}},
		Return:              function.NumberReturn{},
	}
}

func (*lbToKgFunction) Run(ctx context.Context, req function.RunRequest, resp *function.RunResponse) {
	var lb float64
	if resp.Error = numArgs(ctx, req, &lb); resp.Error != nil {
		return
	}
	kg, err := lbToKg(lb)
	if err != nil {
		resp.Error = argErr(0, err)
		return
	}
	setNum(ctx, resp, kg)
}

func NewRoundToFunction() function.Function { return &roundToFunction{} }

type roundToFunction struct{}

func (*roundToFunction) Metadata(_ context.Context, _ function.MetadataRequest, resp *function.MetadataResponse) {
	resp.Name = "round_to"
}

func (*roundToFunction) Definition(_ context.Context, _ function.DefinitionRequest, resp *function.DefinitionResponse) {
	resp.Definition = function.Definition{
		Summary:             "Round a weight to the nearest increment",
		MarkdownDescription: "Rounds `weight` to the nearest multiple of `increment`, for example `round_to(101.2, 2.5)` is `100` and `round_to(101.25, 2.5)` is `102.5` (halves round away from zero). The increment must be greater than 0.",
		Parameters: []function.Parameter{
			function.NumberParameter{Name: "weight", Description: "The weight to round."},
			function.NumberParameter{Name: "increment", Description: "The step to round to, such as 2.5 for the smallest plate pair. Must be greater than 0."},
		},
		Return: function.NumberReturn{},
	}
}

func (*roundToFunction) Run(ctx context.Context, req function.RunRequest, resp *function.RunResponse) {
	var w, inc float64
	if resp.Error = numArgs(ctx, req, &w, &inc); resp.Error != nil {
		return
	}
	r, err := roundTo(w, inc)
	if err != nil {
		resp.Error = argErr(1, err)
		return
	}
	setNum(ctx, resp, r)
}

func NewE1rmFunction() function.Function { return &e1rmFunction{} }

type e1rmFunction struct{}

func (*e1rmFunction) Metadata(_ context.Context, _ function.MetadataRequest, resp *function.MetadataResponse) {
	resp.Name = "e1rm"
}

func (*e1rmFunction) Definition(_ context.Context, _ function.DefinitionRequest, resp *function.DefinitionResponse) {
	resp.Definition = function.Definition{
		Summary:             "Estimated one-rep max (Epley)",
		MarkdownDescription: "The Epley estimate of a one-rep max: `weight * (1 + reps / 30)`. One rep is its own max, so `e1rm(100, 1)` is `100`. `reps` must be at least 1 and `weight` must not be negative.",
		Parameters: []function.Parameter{
			function.NumberParameter{Name: "weight", Description: "The weight lifted."},
			function.NumberParameter{Name: "reps", Description: "The repetitions done, at least 1."},
		},
		Return: function.NumberReturn{},
	}
}

func (*e1rmFunction) Run(ctx context.Context, req function.RunRequest, resp *function.RunResponse) {
	var w, reps float64
	if resp.Error = numArgs(ctx, req, &w, &reps); resp.Error != nil {
		return
	}
	r, err := e1rm(w, reps)
	if err != nil {
		pos := int64(0)
		if w >= 0 {
			pos = 1
		}
		resp.Error = argErr(pos, err)
		return
	}
	setNum(ctx, resp, r)
}

func NewProgressFunction() function.Function { return &progressFunction{} }

type progressFunction struct{}

func (*progressFunction) Metadata(_ context.Context, _ function.MetadataRequest, resp *function.MetadataResponse) {
	resp.Name = "progress"
}

func (*progressFunction) Definition(_ context.Context, _ function.DefinitionRequest, resp *function.DefinitionResponse) {
	resp.Definition = function.Definition{
		Summary:             "Linear progression step",
		MarkdownDescription: "Returns `last + step` when `hit` is true and `last` unchanged when it is false: add weight after a successful session, hold otherwise. Pair it with the `hevy_exercise_history` data source: `progress(data.hevy_exercise_history.squat.last_top_set_weight_kg, 2.5, data.hevy_exercise_history.squat.last_top_set_reps >= 5)`. A negative `step` works as a deload.",
		Parameters: []function.Parameter{
			function.NumberParameter{Name: "last", Description: "The weight used last time."},
			function.NumberParameter{Name: "step", Description: "The amount to add when the target was hit."},
			function.BoolParameter{Name: "hit", Description: "Whether the last session hit its target."},
		},
		Return: function.NumberReturn{},
	}
}

func (*progressFunction) Run(ctx context.Context, req function.RunRequest, resp *function.RunResponse) {
	var last, step float64
	if resp.Error = numArgs(ctx, req, &last, &step); resp.Error != nil {
		return
	}
	var hit bool
	if resp.Error = function.ConcatFuncErrors(req.Arguments.GetArgument(ctx, 2, &hit)); resp.Error != nil {
		return
	}
	setNum(ctx, resp, progress(last, step, hit))
}
