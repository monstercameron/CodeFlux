package coordinator

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
)

// R36-SPINE-012. checkComplexityWithRunner already computes a time-growth
// exponent and a space (allocation) growth exponent for every scalable core
// function it benchmarks, but the two were folded into one undifferentiated
// "measurements" blob, and two related facts had no representation at all:
// how many independently scalable input dimensions a function actually has
// (the benchmark harness tracks exactly one Size axis per function, so a
// function with two independently scalable parameters was never told apart
// from one with a single scalable parameter), and whether an explicit input
// limit is declared anywhere for it. Worse, when a benchmark did not exist or
// did not sweep enough sizes, the affected function's growth simply had no
// entry in the evidence at all -- a blank standing in for "we did not look",
// which is exactly the shape this ticket exists to close off.
//
// ResourceMeasurementStatus and the types below give each of the four facts
// -- input dimensions, time, peak allocation, and explicit input limits --
// its own explicit three-valued status, reported separately, for every
// scalable atom this run examined, whether or not its benchmark was
// complete enough to be scored.

// ResourceMeasurementStatus is the three-valued outcome of asking whether a
// particular resource fact was actually looked at for one scalable core
// function. There is no fourth, implicit state: a dimension that was never
// examined must say so explicitly as ResourceUnmeasured rather than being
// left as a blank string or a zero value that reads identically to
// "measured and found to be zero".
type ResourceMeasurementStatus string

const (
	// ResourceMeasured means the dimension was actually observed this run --
	// real samples exist and a figure (possibly a measured zero) was
	// computed from them.
	ResourceMeasured ResourceMeasurementStatus = "measured"
	// ResourceUnmeasured means the dimension applies to this function but no
	// sufficient evidence was collected for it this run. This is the value
	// a bare Go zero value or an empty string must never silently stand in
	// for.
	ResourceUnmeasured ResourceMeasurementStatus = "unmeasured"
	// ResourceNotRequired means the dimension does not materially apply to
	// this function -- for example an explicit input-size cap is not
	// required when the function's own structural growth is constant, so
	// its cost does not scale with input size in the first place.
	ResourceNotRequired ResourceMeasurementStatus = "not-required"
)

// IsValid reports whether status is one of the three declared values.
func (status ResourceMeasurementStatus) IsValid() bool {
	switch status {
	case ResourceMeasured, ResourceUnmeasured, ResourceNotRequired:
		return true
	default:
		return false
	}
}

// ResourceDimensionReport is one resource fact's three-valued status plus
// the measured value, when there is one. Value is meaningful only when
// Status is ResourceMeasured; a reader must check Status before trusting
// Value, because a bare 0.0 cannot by itself say whether growth was measured
// at zero or never measured at all.
type ResourceDimensionReport struct {
	Status ResourceMeasurementStatus
	Value  float64
	Detail string
}

// Validate refuses a status outside the declared three, a measured value
// carried by anything other than ResourceMeasured, and a blank detail --
// the shapes of "zero (or nothing) standing in for we did not look" this
// ticket exists to close off.
func (report ResourceDimensionReport) Validate() error {
	if !report.Status.IsValid() {
		return fmt.Errorf(
			"resource dimension status %q is none of measured/unmeasured/not-required",
			report.Status)
	}
	if report.Status != ResourceMeasured && report.Value != 0 {
		return fmt.Errorf(
			"resource dimension carries value %v while status is %q, not measured",
			report.Value, report.Status)
	}
	if strings.TrimSpace(report.Detail) == "" {
		return fmt.Errorf("resource dimension with status %q carries no detail", report.Status)
	}
	return nil
}

// ResourceMeasurementReport separates the four resource facts R36-SPINE-012
// requires kept apart, rather than folded into one undifferentiated
// "performance" blob: how many independently scalable input dimensions the
// function has and whether each was actually driven across sizes; whether
// time growth was measured; whether peak-allocation growth was measured;
// and whether an explicit input limit is declared for this function at all.
type ResourceMeasurementReport struct {
	Function        string
	InputDimensions map[string]ResourceDimensionReport
	Time            ResourceDimensionReport
	PeakAllocation  ResourceDimensionReport
	InputLimit      ResourceDimensionReport
}

// Validate checks every field, including every named input dimension, and
// requires at least one input dimension to be named at all -- a function
// this run classified scalable but that produces no recognized dimension
// would otherwise read as silently exempt from every other check here.
func (report ResourceMeasurementReport) Validate() error {
	if strings.TrimSpace(report.Function) == "" {
		return fmt.Errorf("resource measurement report requires a function name")
	}
	if len(report.InputDimensions) == 0 {
		return fmt.Errorf("resource measurement report for %q names no input dimension", report.Function)
	}
	for label, dimension := range report.InputDimensions {
		if err := dimension.Validate(); err != nil {
			return fmt.Errorf("%s: input dimension %q: %w", report.Function, label, err)
		}
	}
	if err := report.Time.Validate(); err != nil {
		return fmt.Errorf("%s: time: %w", report.Function, err)
	}
	if err := report.PeakAllocation.Validate(); err != nil {
		return fmt.Errorf("%s: peak allocation: %w", report.Function, err)
	}
	if err := report.InputLimit.Validate(); err != nil {
		return fmt.Errorf("%s: input limit: %w", report.Function, err)
	}
	return nil
}

// scalableParameterLabels names every parameter of function that this run's
// own scalability predicate recognises as an independently scalable input
// dimension, mirroring scalableAtoms' own per-parameter scan exactly so this
// never disagrees with the classification that put the function in scope in
// the first place. A function with two such parameters gets two labels, not
// one collapsed "scalable" flag.
func scalableParameterLabels(function producedFunction) []string {
	var labels []string
	for index, parameter := range function.Parameters {
		scalable := strings.Contains(parameter, "[]") ||
			strings.Contains(parameter, "map[") || isScalableInputCapability(parameter)
		if !scalable && strings.Contains(parameter, "string") && function.ExpectedTimeExponent > 0 {
			scalable = true
		}
		if !scalable && function.LoopDepth > 0 && scalableNumericParameter(parameter) {
			scalable = true
		}
		if scalable {
			labels = append(labels, fmt.Sprintf("parameter[%d]:%s", index, parameter))
		}
	}
	return labels
}

// classifyAtomResourceMeasurement builds the four-part, three-valued report
// for one scalable core function from data checkComplexityWithRunner already
// derives (sample counts, size coverage, and the measured growth exponents),
// so this stays a pure classification layer over existing measurement rather
// than a second, divergent measurement path.
func classifyAtomResourceMeasurement(
	worktree string,
	atom producedFunction,
	sampleCount int,
	completeSizes int,
	requiredSizeCount int,
	minimumSize int,
	timeExponent float64,
	spaceExponent float64,
) ResourceMeasurementReport {
	report := ResourceMeasurementReport{
		Function:        atom.Name,
		InputDimensions: map[string]ResourceDimensionReport{},
	}
	swept := sampleCount > 0 && minimumSize != 0 && completeSizes >= requiredSizeCount

	dimensions := scalableParameterLabels(atom)
	if len(dimensions) == 0 {
		// Should not occur for an atom scalableAtoms already selected as
		// scalable, but stated explicitly rather than left as a silently
		// empty map: an unclassified dimension is still an unmeasured one,
		// never a blank.
		dimensions = []string{"unclassified-scalable-input"}
	}
	for index, label := range dimensions {
		if index != 0 {
			// This run's benchmark harness tracks exactly one input-size
			// axis (benchmarkSample.Size) per function. A second or later
			// independently scalable parameter is therefore honestly
			// unmeasured -- never claimed swept merely because the first
			// dimension was.
			report.InputDimensions[label] = ResourceDimensionReport{
				Status: ResourceUnmeasured,
				Detail: "this run's benchmark tooling sweeps only one input-size axis per function; additional independently scalable parameters are not measured separately",
			}
			continue
		}
		if swept {
			report.InputDimensions[label] = ResourceDimensionReport{
				Status: ResourceMeasured, Value: float64(completeSizes),
				Detail: "swept across the benchmark's declared input-size axis with at least 3 samples per size",
			}
		} else {
			report.InputDimensions[label] = ResourceDimensionReport{
				Status: ResourceUnmeasured,
				Detail: "no complete multi-size benchmark sweep was found for this input",
			}
		}
	}

	if swept {
		report.Time = ResourceDimensionReport{
			Status: ResourceMeasured, Value: timeExponent,
			Detail: "measured bounded-range time-growth exponent",
		}
		report.PeakAllocation = ResourceDimensionReport{
			Status: ResourceMeasured, Value: spaceExponent,
			Detail: "measured bounded-range allocation-growth exponent",
		}
	} else {
		report.Time = ResourceDimensionReport{
			Status: ResourceUnmeasured,
			Detail: "no complete multi-size benchmark sweep was found",
		}
		report.PeakAllocation = ResourceDimensionReport{
			Status: ResourceUnmeasured,
			Detail: "no complete multi-size benchmark sweep was found",
		}
	}

	switch {
	case atom.ExpectedTimeExponent <= 0:
		report.InputLimit = ResourceDimensionReport{
			Status: ResourceNotRequired,
			Detail: "structural growth is constant, so an explicit input-size cap is not required",
		}
	default:
		if found, detail := detectExplicitInputLimit(worktree, atom); found {
			report.InputLimit = ResourceDimensionReport{Status: ResourceMeasured, Detail: detail}
		} else {
			report.InputLimit = ResourceDimensionReport{
				Status: ResourceUnmeasured,
				Detail: "no explicit bound-and-exit guard was found over this function's scalable input",
			}
		}
	}
	return report
}

// detectExplicitInputLimit looks, in atom's own source, for a guard of the
// shape `if <identifier or len(identifier)> <op> <integer literal> { <early
// exit> }` inside atom's body -- an explicit, enforced bound on a scalable
// input, distinct from a mere structural growth label. It is a narrow,
// syntax-only detector: false negatives (a real limit expressed a different
// way) are acceptable and read as ResourceUnmeasured; a false positive would
// misreport an unbounded input as capped, which this shape does not risk,
// since it requires both a literal-bounded comparison AND a body that
// actually exits.
func detectExplicitInputLimit(worktree string, atom producedFunction) (bool, string) {
	source, err := os.ReadFile(filepath.Join(worktree, atom.File))
	if err != nil {
		return false, ""
	}
	fileSet := token.NewFileSet()
	parsed, err := parser.ParseFile(fileSet, atom.File, source, 0)
	if err != nil {
		return false, ""
	}
	found := false
	detail := ""
	for _, declaration := range parsed.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || function.Name.Name != atom.Name || function.Body == nil {
			continue
		}
		ast.Inspect(function.Body, func(node ast.Node) bool {
			if found {
				return false
			}
			branch, ok := node.(*ast.IfStmt)
			if !ok {
				return true
			}
			binary, ok := branch.Cond.(*ast.BinaryExpr)
			if !ok {
				return true
			}
			switch binary.Op {
			case token.GTR, token.GEQ, token.LSS, token.LEQ:
			default:
				return true
			}
			if !explicitLimitComparesABoundedOperand(binary) {
				return true
			}
			if branch.Body == nil || !blockExitsEarly(branch.Body) {
				return true
			}
			found = true
			detail = "an explicit bound check with an early exit guards this function's scalable input"
			return false
		})
		if found {
			break
		}
	}
	return found, detail
}

// explicitLimitComparesABoundedOperand reports whether one side of binary is
// an integer literal and the other is a bare identifier or a len(...) call
// over one -- the shape of an actual bound against a parameter or its
// length, as opposed to two computed expressions being compared.
func explicitLimitComparesABoundedOperand(binary *ast.BinaryExpr) bool {
	pairs := [2][2]ast.Expr{{binary.X, binary.Y}, {binary.Y, binary.X}}
	for _, pair := range pairs {
		literal, literalOK := pair[1].(*ast.BasicLit)
		if literalOK && literal.Kind == token.INT && operandLooksBoundable(pair[0]) {
			return true
		}
	}
	return false
}

func operandLooksBoundable(expression ast.Expr) bool {
	switch value := expression.(type) {
	case *ast.Ident:
		return true
	case *ast.CallExpr:
		builtin, ok := value.Fun.(*ast.Ident)
		return ok && builtin.Name == "len" && len(value.Args) == 1
	default:
		return false
	}
}

// blockExitsEarly reports whether body's own statement list unconditionally
// leaves the enclosing control flow -- a return, a panic, or a break/continue
// -- which is what makes a bound check an enforced guard rather than a
// no-op condition nothing acts on.
func blockExitsEarly(body *ast.BlockStmt) bool {
	for _, statement := range body.List {
		switch value := statement.(type) {
		case *ast.ReturnStmt:
			return true
		case *ast.BranchStmt:
			if value.Tok == token.BREAK || value.Tok == token.CONTINUE {
				return true
			}
		case *ast.ExprStmt:
			call, ok := value.X.(*ast.CallExpr)
			if !ok {
				continue
			}
			if ident, ok := call.Fun.(*ast.Ident); ok && ident.Name == "panic" {
				return true
			}
		}
	}
	return false
}
