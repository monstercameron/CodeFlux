package coordinator

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const performancePolicyVersion = "performance-evidence-v5"

type performanceHotspot struct {
	Function string
	File     string
	Line     int
	Kind     string
	Detail   string
}

// performanceHotspots reports only mechanically recognizable avoidable work.
// Nested loops alone are not a finding: many correct algorithms inherently
// need them. The patterns below move loop-invariant setup or repeated linear
// lookup into a hot loop and have a generally applicable cheaper shape.
func performanceHotspots(worktree string, attribution changeAttribution) ([]performanceHotspot, error) {
	files, err := attributionOrProducedFiles(worktree, attribution)
	if err != nil {
		return nil, err
	}
	fset := token.NewFileSet()
	var findings []performanceHotspot
	for _, file := range files {
		tree, parseErr := parser.ParseFile(fset, filepath.Join(worktree, file), nil, parser.SkipObjectResolution)
		if parseErr != nil {
			return nil, parseErr
		}
		for _, declaration := range tree.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Body == nil || strings.HasPrefix(function.Name.Name, "Test") ||
				strings.HasPrefix(function.Name.Name, "Benchmark") || strings.HasPrefix(function.Name.Name, "Fuzz") {
				continue
			}
			visitor := &hotLoopVisitor{fset: fset, file: file, imports: importMap(tree),
				function: function.Name.Name, findings: &findings}
			ast.Walk(visitor, function.Body)
		}
	}
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].File != findings[j].File {
			return findings[i].File < findings[j].File
		}
		if findings[i].Line != findings[j].Line {
			return findings[i].Line < findings[j].Line
		}
		return findings[i].Kind < findings[j].Kind
	})
	return findings, nil
}

type hotLoopVisitor struct {
	fset           *token.FileSet
	file, function string
	depth          int
	imports        map[string]string
	variants       map[string]bool
	findings       *[]performanceHotspot
}

func (visitor *hotLoopVisitor) Visit(node ast.Node) ast.Visitor {
	if node == nil {
		return nil
	}
	depth := visitor.depth
	variants := make(map[string]bool, len(visitor.variants)+2)
	for name := range visitor.variants {
		variants[name] = true
	}
	switch loop := node.(type) {
	case *ast.ForStmt:
		depth++
		if assignment, ok := loop.Init.(*ast.AssignStmt); ok {
			for _, left := range assignment.Lhs {
				if name, ok := left.(*ast.Ident); ok {
					variants[name.Name] = true
				}
			}
		}
	case *ast.RangeStmt:
		depth++
		for _, expression := range []ast.Expr{loop.Key, loop.Value} {
			if name, ok := expression.(*ast.Ident); ok && name.Name != "_" {
				variants[name.Name] = true
			}
		}
	}
	next := &hotLoopVisitor{fset: visitor.fset, file: visitor.file,
		function: visitor.function, depth: depth, imports: visitor.imports,
		variants: variants, findings: visitor.findings}
	if depth == 0 {
		return next
	}
	call, ok := node.(*ast.CallExpr)
	if !ok {
		return next
	}
	name := selectorCallName(call.Fun, visitor.imports)
	kind, detail := "", ""
	switch {
	case strings.HasPrefix(name, "regexp.Compile") && argumentsInvariant(call.Args, variants, 0):
		kind, detail = "compile-in-loop", "compile the regular expression once outside the loop"
	case (strings.HasPrefix(name, "sort.") || strings.HasPrefix(name, "slices.Sort")) && argumentsInvariant(call.Args, variants, 0):
		kind, detail = "sort-in-loop", "sort once outside the loop or maintain the required order incrementally"
	case name == "slices.Contains" && argumentsInvariant(call.Args, variants, 1):
		kind, detail = "linear-lookup-in-loop", "use a precomputed lookup structure when membership is invariant across iterations"
	}
	if kind != "" {
		*visitor.findings = append(*visitor.findings, performanceHotspot{
			Function: visitor.function, File: visitor.file,
			Line: visitor.fset.Position(call.Pos()).Line, Kind: kind, Detail: detail,
		})
	}
	return next
}

func selectorCallName(expression ast.Expr, imports map[string]string) string {
	switch value := expression.(type) {
	case *ast.Ident:
		return value.Name
	case *ast.SelectorExpr:
		left, ok := value.X.(*ast.Ident)
		if ok {
			packageName := left.Name
			if path := imports[left.Name]; path != "" {
				parts := strings.Split(path, "/")
				packageName = parts[len(parts)-1]
			}
			return packageName + "." + value.Sel.Name
		}
	}
	return ""
}

func argumentsInvariant(arguments []ast.Expr, variants map[string]bool, onlyFirst int) bool {
	limit := len(arguments)
	if onlyFirst > 0 && onlyFirst < limit {
		limit = onlyFirst
	}
	for _, argument := range arguments[:limit] {
		variant := false
		ast.Inspect(argument, func(node ast.Node) bool {
			if name, ok := node.(*ast.Ident); ok && variants[name.Name] {
				variant = true
				return false
			}
			return !variant
		})
		if variant {
			return false
		}
	}
	return true
}

// Interface (PIPE-163l).
//
// Population: mechanically demonstrated avoidable work inside a hot loop, on
// lines this run changed. Upstream facts: the same attributed file set every
// other attribution-scoped stage reads. Outputs: held when nothing avoidable
// remains -- which is the honest verdict for an optimiser that correctly made
// no change, not a skip -- or broke naming each demonstrated cost. There is
// no skip path here on purpose: the population is decided by scanning, and an
// empty scan is a held gate rather than an unexamined one.
func checkPerformanceOptimization(worktree string, attribution changeAttribution) stageOutcome {
	findings, err := performanceHotspots(worktree, attribution)
	if err != nil {
		return broke("the produced source could not be examined for avoidable performance costs: "+err.Error(), nil)
	}
	evidence := map[string]any{
		"policy": performancePolicyVersion, "hotspot_count": len(findings),
		"rewritten": false, "decision": "no-change",
	}
	if len(findings) == 0 {
		return held("no mechanically demonstrated avoidable work remains in a hot loop, so optimization correctly made no change", evidence)
	}
	formatted := make([]string, 0, len(findings))
	for _, finding := range findings {
		formatted = append(formatted, fmt.Sprintf("%s:%d %s in %s: %s",
			finding.File, finding.Line, finding.Kind, finding.Function, finding.Detail))
	}
	evidence["hotspots"] = formatted
	evidence["decision"] = "repair-required"
	return broke(fmt.Sprintf("%d mechanically demonstrated avoidable hot-loop cost(s) remain: %s",
		len(findings), strings.Join(formatted, "; ")), evidence)
}

type benchmarkSample struct {
	Target  string
	Package string
	Size    int
	Nanos   float64
	Bytes   float64
}

type performanceBenchmarkRequirement struct {
	Function string
	Sizes    []int
}

// benchmarkLine reads one Go sub-benchmark result line.
//
// THE THROUGHPUT COLUMN IS OPTIONAL AND IT IS WHY THIS EXISTS. A benchmark that
// calls b.SetBytes makes Go print an extra "161.24 MB/s" column between ns/op
// and B/op:
//
//	BenchmarkWrite/1-18   10000999   6.202 ns/op   161.24 MB/s   3 B/op   0 allocs/op
//
// The original pattern required B/op to follow ns/op immediately, so every line
// from such a benchmark failed to parse and the stage reported "no empirical
// samples were parsed; complexity remains unmeasured" -- with the benchmarks
// present, correct, and passing. Measured on rung 144, where that verdict
// blocked non-functional, human-acceptance, and deliver, and left the task
// paused after 65 attempts having produced a program that compiled, tested
// green, and matched its acceptance example.
var benchmarkLine = regexp.MustCompile(`(?m)^Benchmark([^/\s]+)/([^\s]+)\s+\d+\s+([0-9.]+)\s+ns/op\s+(?:[0-9.]+\s+\S+/s\s+)?([0-9.]+)\s+B/op`)

func parsePerformanceBenchmarks(output, packageName string) []benchmarkSample {
	var samples []benchmarkSample
	for _, match := range benchmarkLine.FindAllStringSubmatch(output, -1) {
		size, sizeErr := parseBenchmarkSizeLabel(match[2])
		nanos, nanosErr := strconv.ParseFloat(match[3], 64)
		bytesPerOp, bytesErr := strconv.ParseFloat(match[4], 64)
		if sizeErr == nil && nanosErr == nil && bytesErr == nil && size > 0 {
			samples = append(samples, benchmarkSample{Target: match[1], Package: packageName, Size: size, Nanos: nanos, Bytes: bytesPerOp})
		}
	}
	return samples
}

// parseBenchmarkSizeLabel reads the input size from ordinary Go sub-benchmark
// names. The benchmark contract cares about the numeric series, not whether a
// test author spells it /1, /size=1, /size:1, or /size/1. Go appends the CPU
// count as -N, which is transport metadata rather than part of the input size.
func parseBenchmarkSizeLabel(label string) (int, error) {
	if dash := strings.LastIndex(label, "-"); dash >= 0 {
		if _, err := strconv.Atoi(label[dash+1:]); err == nil {
			label = label[:dash]
		}
	}
	if separator := strings.LastIndexAny(label, "=:/"); separator >= 0 {
		label = label[separator+1:]
	}
	return strconv.Atoi(label)
}

func scalableAtoms(worktree string, attribution changeAttribution) ([]producedFunction, error) {
	functions, err := attributedFunctions(worktree, attribution)
	if err != nil {
		return nil, err
	}
	scope := attributeDeclarations(functions, attribution)
	boundaryCores := map[string]bool{}
	for _, function := range functions {
		if function.CommandBoundary {
			for _, called := range function.Calls {
				boundaryCores[called] = true
			}
		}
	}
	var atoms []producedFunction
	for _, function := range functions {
		if isTestScaffolding(function) || !scope.Contains(function.Name) ||
			function.Name == "main" || (!needsOwnTest(function) &&
			!(function.Pure && boundaryCores[function.Name])) {
			continue
		}
		scalable := false
		for _, parameter := range function.Parameters {
			if strings.Contains(parameter, "[]") ||
				strings.Contains(parameter, "map[") || isScalableInputCapability(parameter) {
				scalable = true
				break
			}
			// A string is a scalable domain only when the implementation visibly
			// traverses it or passes it to recognized opaque linear work. Token
			// dispatch such as operator == "+" is constant-size semantics and
			// does not owe a 512-byte benchmark merely because its type is string.
			if strings.Contains(parameter, "string") && function.ExpectedTimeExponent > 0 {
				scalable = true
				break
			}
			// A numeric bound is a scalable input when the function traverses
			// work in a loop. Rung 3's writeFizzBuzz(io.Writer, int) performs
			// O(n) work but was called non-scalable because the first detector
			// recognized only container lengths. Fixed arithmetic over numbers
			// remains excluded by the loop-depth condition.
			if function.LoopDepth > 0 && scalableNumericParameter(parameter) {
				scalable = true
				break
			}
		}
		if scalable {
			atoms = append(atoms, function)
		}
	}
	// A command boundary that merely composes a scalable pure core should not
	// steal that core's benchmark identity. Measure the semantic core directly;
	// keep the boundary only when it contains the scalable work itself.
	scalableNames := make(map[string]bool, len(atoms))
	for _, atom := range atoms {
		if atom.Pure {
			scalableNames[atom.Name] = true
		}
	}
	filtered := atoms[:0]
	for _, atom := range atoms {
		delegates := false
		if !atom.Pure {
			for _, called := range atom.Calls {
				if scalableNames[called] {
					delegates = true
					break
				}
			}
		}
		if !delegates {
			filtered = append(filtered, atom)
		}
	}
	return filtered, nil
}

// isScalableInputCapability recognizes inputs whose size is hidden behind an
// interface. A function that consumes io.Reader may process one byte or a
// gigabyte even though its signature contains no slice/string parameter.
// Rung 5 previously decoded, aggregated, and sorted an unbounded JSON reader
// inside a molecule and was declared non-scalable solely because the bytes
// arrived through a capability.
func isScalableInputCapability(parameter string) bool {
	parameter = strings.TrimSpace(strings.TrimPrefix(parameter, "..."))
	return parameter == "io.Reader" || strings.HasSuffix(parameter, ".Reader")
}

func scalableNumericParameter(parameter string) bool {
	parameter = strings.TrimSpace(parameter)
	parameter = strings.TrimPrefix(parameter, "...")
	switch parameter {
	case "int", "int16", "int32", "int64", "uint", "uint16", "uint32", "uint64", "uintptr":
		return true
	default:
		return false
	}
}

func missingPerformanceBenchmarkTargets(worktree string, attribution changeAttribution) ([]string, error) {
	requirements, err := missingPerformanceBenchmarkRequirements(worktree, attribution)
	if err != nil {
		return nil, err
	}
	missing := make([]string, 0, len(requirements))
	for _, requirement := range requirements {
		missing = append(missing, requirement.Function)
	}
	return missing, nil
}

// missingPerformanceBenchmarkRequirements keeps the repair instruction and
// the executable verifier on the same complexity-aware size policy. Returning
// only names made the v2 verifier require bounded quadratic/cubic ladders while
// the repair prompt still demanded the old linear 1/8/64/512 ladder.
func missingPerformanceBenchmarkRequirements(worktree string, attribution changeAttribution) ([]performanceBenchmarkRequirement, error) {
	atoms, err := scalableAtoms(worktree, attribution)
	if err != nil {
		return nil, err
	}
	files, err := attributionOrProducedFiles(worktree, attribution)
	if err != nil {
		return nil, err
	}
	coverage, err := benchmarkSizeCoverage(worktree, files)
	if err != nil {
		return nil, err
	}
	var missing []performanceBenchmarkRequirement
	for _, atom := range atoms {
		key := filepath.ToSlash(filepath.Dir(atom.File)) + ":" + strings.ToLower(atom.Name)
		required := benchmarkSizesForExponent(atom.ExpectedTimeExponent)
		if !benchmarkCoversSizes(coverage[key], required) {
			missing = append(missing, performanceBenchmarkRequirement{
				Function: atom.Name,
				Sizes:    append([]int(nil), required...),
			})
		}
	}
	sort.Slice(missing, func(i, j int) bool { return missing[i].Function < missing[j].Function })
	return missing, nil
}

// benchmarkSizesForExponent holds the implied work span roughly bounded while
// retaining four logarithmically separated measurements. Applying a linear
// input ladder to cubic work turns a verification probe into a denial of
// service without adding useful slope evidence.
func benchmarkSizesForExponent(exponent float64) []int {
	switch {
	case exponent > 2.5:
		return []int{1, 2, 4, 8}
	case exponent > 1.5:
		return []int{1, 4, 16, 64}
	default:
		return []int{1, 8, 64, 512}
	}
}

func benchmarkCoversSizes(seen map[int]bool, required []int) bool {
	if len(seen) >= len(required) {
		return true
	}
	for _, size := range required {
		if !seen[size] {
			return false
		}
	}
	return true
}

// benchmarkSizeCoverage verifies the cheap structural half of the executable
// complexity gate before the model loop ends. Merely naming BenchmarkFoo is
// insufficient: rung 5 produced shallow benchmarks that existed syntactically
// but could not yield a multi-size growth series at finalization.
func benchmarkSizeCoverage(worktree string, files []string) (map[string]map[int]bool, error) {
	coverage := map[string]map[int]bool{}
	fileSet := token.NewFileSet()
	for _, file := range files {
		if !strings.HasSuffix(file, "_test.go") {
			continue
		}
		tree, err := parser.ParseFile(fileSet, filepath.Join(worktree, file), nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		for _, declaration := range tree.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Body == nil || !strings.HasPrefix(function.Name.Name, "Benchmark") {
				continue
			}
			sizes := structurallyMeasuredBenchmarkSizes(function.Body, importMap(tree))
			targets := []string{strings.TrimPrefix(function.Name.Name, "Benchmark")}
			targets = append(targets, directlyCalledFunctions(function.Body)...)
			for _, target := range targets {
				key := filepath.ToSlash(filepath.Dir(file)) + ":" + strings.ToLower(target)
				if coverage[key] == nil {
					coverage[key] = map[int]bool{}
				}
				for size := range sizes {
					coverage[key][size] = true
				}
			}
		}
	}
	return coverage, nil
}

// directlyCalledFunctions associates growth evidence with what a benchmark
// actually invokes, not only with the suffix chosen for Benchmark<Name>.
// Selector calls are deliberately excluded: b.Run must never masquerade as a
// benchmark of a local function named run, and resolving method receivers is a
// separate type-aware problem.
func directlyCalledFunctions(body *ast.BlockStmt) []string {
	set := map[string]bool{}
	ast.Inspect(body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		name, ok := call.Fun.(*ast.Ident)
		if ok && name.Name != "len" && name.Name != "cap" && name.Name != "make" &&
			name.Name != "append" && name.Name != "new" && name.Name != "delete" {
			set[name.Name] = true
		}
		return true
	})
	result := make([]string, 0, len(set))
	for name := range set {
		result = append(result, name)
	}
	sort.Strings(result)
	return result
}

func benchmarkAssociations(worktree string, files []string) (map[string]map[string]bool, error) {
	associations := map[string]map[string]bool{}
	fileSet := token.NewFileSet()
	for _, file := range files {
		if !strings.HasSuffix(file, "_test.go") {
			continue
		}
		tree, err := parser.ParseFile(fileSet, filepath.Join(worktree, file), nil,
			parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		for _, declaration := range tree.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Body == nil || !strings.HasPrefix(function.Name.Name, "Benchmark") {
				continue
			}
			key := filepath.ToSlash(filepath.Dir(file)) + ":" +
				strings.ToLower(strings.TrimPrefix(function.Name.Name, "Benchmark"))
			if associations[key] == nil {
				associations[key] = map[string]bool{}
			}
			for _, called := range directlyCalledFunctions(function.Body) {
				associations[key][strings.ToLower(called)] = true
			}
		}
	}
	return associations, nil
}

// structurallyMeasuredBenchmarkSizes accepts a size ladder only when its loop
// variable both labels the sub-benchmark numerically and shapes the prepared
// workload. Counting every integer literal let a benchmark advertise four
// sizes while executing the same constant input four times.
func structurallyMeasuredBenchmarkSizes(body *ast.BlockStmt, imports map[string]string) map[int]bool {
	seen := map[int]bool{}
	ast.Inspect(body, func(node ast.Node) bool {
		loop, ok := node.(*ast.RangeStmt)
		if !ok {
			return true
		}
		sizeName, ok := loop.Value.(*ast.Ident)
		if !ok || sizeName.Name == "_" {
			return true
		}
		literal, ok := loop.X.(*ast.CompositeLit)
		if !ok {
			return true
		}
		var sizes []int
		for _, element := range literal.Elts {
			integer, ok := element.(*ast.BasicLit)
			if !ok || integer.Kind != token.INT {
				continue
			}
			value, err := strconv.Atoi(integer.Value)
			if err == nil && value > 0 {
				sizes = append(sizes, value)
			}
		}
		if len(sizes) == 0 || !benchmarkRunUsesNumericSize(loop.Body, sizeName.Name, imports) ||
			identifierUses(loop.Body, sizeName.Name) < 2 {
			return true
		}
		for _, size := range sizes {
			seen[size] = true
		}
		return true
	})
	return seen
}

func identifierUses(node ast.Node, name string) int {
	count := 0
	ast.Inspect(node, func(inner ast.Node) bool {
		if identifier, ok := inner.(*ast.Ident); ok && identifier.Name == name {
			count++
		}
		return true
	})
	return count
}

func benchmarkRunUsesNumericSize(body *ast.BlockStmt, sizeName string, imports map[string]string) bool {
	valid := false
	ast.Inspect(body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || selector.Sel.Name != "Run" {
			return true
		}
		labelCall, ok := call.Args[0].(*ast.CallExpr)
		if !ok {
			return true
		}
		labelSelector, ok := labelCall.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		base, ok := labelSelector.X.(*ast.Ident)
		if !ok {
			return true
		}
		path := imports[base.Name]
		switch {
		case path == "strconv" && labelSelector.Sel.Name == "Itoa":
			valid = expressionNames(labelCall.Args, sizeName)
		case path == "fmt" && labelSelector.Sel.Name == "Sprint":
			valid = expressionNames(labelCall.Args, sizeName)
		case path == "fmt" && labelSelector.Sel.Name == "Sprintf" && len(labelCall.Args) >= 2:
			format, literal := labelCall.Args[0].(*ast.BasicLit)
			valid = literal && strings.Contains(format.Value, "%d") &&
				expressionNames(labelCall.Args[1:], sizeName)
		}
		return !valid
	})
	return valid
}

func expressionNames(expressions []ast.Expr, name string) bool {
	for _, expression := range expressions {
		found := false
		ast.Inspect(expression, func(node ast.Node) bool {
			if identifier, ok := node.(*ast.Ident); ok && identifier.Name == name {
				found = true
				return false
			}
			return !found
		})
		if found {
			return true
		}
	}
	return false
}

// complexityGrowthFitFloor is how well the bounded-range samples must fit
// their own log-log regression before the slope is allowed to establish, or
// refute, the static bound. Half the variance explained: loose on purpose,
// because its only job is to refuse noise, never to certify a curve.
const complexityGrowthFitFloor = 0.5

func benchmarkGrowth(samples []benchmarkSample, field func(benchmarkSample) float64) (float64, int, int, float64) {
	bySize := map[int][]float64{}
	for _, sample := range samples {
		bySize[sample.Size] = append(bySize[sample.Size], field(sample))
	}
	var sizes []int
	for size := range bySize {
		sizes = append(sizes, size)
	}
	sort.Ints(sizes)
	if len(sizes) < 2 {
		return 0, 0, 0, 0
	}
	pointsX, pointsY := make([]float64, 0, len(sizes)), make([]float64, 0, len(sizes))
	for _, size := range sizes {
		values := bySize[size]
		sort.Float64s(values)
		median := values[len(values)/2]
		if median <= 0 {
			median = 0.5
		}
		pointsX = append(pointsX, math.Log(float64(size)))
		pointsY = append(pointsY, math.Log(median))
	}
	var meanX, meanY float64
	for i := range pointsX {
		meanX += pointsX[i]
		meanY += pointsY[i]
	}
	meanX /= float64(len(pointsX))
	meanY /= float64(len(pointsY))
	var numerator, denominator float64
	for i := range pointsX {
		numerator += (pointsX[i] - meanX) * (pointsY[i] - meanY)
		denominator += math.Pow(pointsX[i]-meanX, 2)
	}
	if denominator == 0 {
		return 0, sizes[0], sizes[len(sizes)-1], 0
	}
	slope := numerator / denominator
	var residual, total float64
	for i := range pointsX {
		predicted := meanY + slope*(pointsX[i]-meanX)
		residual += math.Pow(pointsY[i]-predicted, 2)
		total += math.Pow(pointsY[i]-meanY, 2)
	}
	rSquared := 1.0
	if total > 0 {
		rSquared = 1 - residual/total
	}
	return slope, sizes[0], sizes[len(sizes)-1], rSquared
}

// Interface (PIPE-163l).
//
// Population: scalableAtoms -- attributed cores whose parameters carry a
// genuinely growable domain (a slice or map, a string the body visibly
// traverses, a numeric bound the body loops over). A token dispatcher taking
// a string is deliberately excluded; a constant-size core owes no benchmark.
// Upstream facts: the structural exponent read from loop nesting and
// recognised opaque library work, and a real multi-size benchmark sweep run
// through the mediated boundary.
//
// TWO KINDS OF EVIDENCE, KEPT APART: the static label is a source-backed
// upper-bound hypothesis; the benchmark is a bounded-range observation.
// Neither establishes a complexity claim alone, and the stage says so in
// established_complexity_claim on every path. A slope is allowed to confirm
// or refute the static bound only when its own log-log fit reaches
// complexityGrowthFitFloor: below that the samples support no growth curve,
// and converting them into either verdict is how twenty-one seconds of
// benchmarking a trivial core turned into a claim on rung 6.
// Outputs: broke on a measured exponent that exceeds the structural bound, on
// missing or shallow sweeps, or on a benchmark that could not run; held with
// the claim withheld when the fit is unusable or static and empirical
// evidence materially disagree; held with the claim established only when a
// well-fitted measurement agrees with the static bound.
func checkComplexityWithRunner(ctx context.Context, worktree string, attribution changeAttribution, runner verificationStageRunner) stageOutcome {
	atoms, err := scalableAtoms(worktree, attribution)
	if err != nil {
		return broke("the produced source could not be parsed: "+err.Error(), nil)
	}
	labels := map[string]string{}
	bases := map[string]string{}
	qualifications := map[string]string{}
	for _, atom := range atoms {
		labels[atom.Name] = atom.TimeComplexity
		bases[atom.Name] = atom.ComplexityBasis
		// PIPE-135: per-atom, not only the blanket label_limits sentence
		// below -- a reader of one atom's row should not have to infer
		// whether ITS label happens to be one of the qualified ones.
		qualifications[atom.Name] = atom.ComplexityQualification
	}
	evidence := map[string]any{
		"policy": performancePolicyVersion,
		// Retain scalable_atoms for telemetry readers written against v1;
		// scalable_cores is the accurate name because composed functions are
		// intentionally included.
		"scalable_atoms": len(atoms), "scalable_cores": len(atoms),
		"time_labels": labels, "growth_measured": false,
		"complexity_bases":             bases,
		"complexity_qualifications":    qualifications,
		"label_source":                 "explicit control structure plus recognized opaque standard-library growth",
		"label_limits":                 "recursion and opaque library work require explicit measurement; structural labels alone are not accepted",
		"static_bound_kind":            "source-backed upper-bound hypothesis",
		"empirical_growth_kind":        "bounded-range benchmark observation",
		"established_complexity_claim": "none until static and empirical evidence agree within policy tolerance",
	}
	if len(atoms) == 0 {
		evidence["growth_measurement_applicable"] = false
		return held("the run produced no attributed core function with a scalable input domain, so input-growth measurement is not applicable", evidence)
	}
	files, filesErr := attributionOrProducedFiles(worktree, attribution)
	if filesErr != nil {
		return broke("the produced benchmark files could not be enumerated: "+filesErr.Error(), evidence)
	}
	associations, associationErr := benchmarkAssociations(worktree, files)
	if associationErr != nil {
		return broke("the produced benchmarks could not be parsed: "+associationErr.Error(), evidence)
	}
	packages := map[string]bool{}
	for _, atom := range atoms {
		packages[filepath.ToSlash(filepath.Dir(atom.File))] = true
	}
	packageNames := make([]string, 0, len(packages))
	for name := range packages {
		packageNames = append(packageNames, name)
	}
	sort.Strings(packageNames)
	var samples []benchmarkSample
	for _, packageName := range packageNames {
		argument := "."
		if packageName != "." {
			argument = "./" + packageName
		}
		output, succeeded, timedOut, runErr := runner(ctx, worktree, "atom-complexity",
			[]string{"test", "-run", "^$", "-bench", "^Benchmark", "-benchmem", "-benchtime=50ms", "-count=3", argument}, 45*time.Second)
		if timedOut {
			return broke("performance benchmarks exceeded the 45s process-tree limit in "+packageName, evidence)
		}
		if runErr != nil || !succeeded {
			return broke("performance benchmarks did not execute successfully in "+packageName+": "+strings.TrimSpace(output), evidence)
		}
		samples = append(samples, parsePerformanceBenchmarks(output, packageName)...)
	}
	evidence["benchmark_samples"] = len(samples)
	if len(samples) == 0 {
		files, filesErr := attributionOrProducedFiles(worktree, attribution)
		if filesErr == nil {
			coverage, coverageErr := benchmarkSizeCoverage(worktree, files)
			if coverageErr == nil {
				complete := true
				for _, atom := range atoms {
					key := filepath.ToSlash(filepath.Dir(atom.File)) + ":" + strings.ToLower(atom.Name)
					if !benchmarkCoversSizes(coverage[key], benchmarkSizesForExponent(atom.ExpectedTimeExponent)) {
						complete = false
					}
				}
				if complete {
					evidence["growth_measurement_transport"] = "benchmark output unavailable; structurally valid multi-size benchmark retained"
					evidence["growth_measurement_status"] = "planned-but-not-measured"
					return broke("every scalable core has a bounded multi-size benchmark, but no empirical samples were parsed; complexity remains unmeasured", evidence)
				}
			}
		}
	}
	var missing []string
	measurements := map[string]any{}
	disagreements := make([]string, 0)
	// Cores whose sweep produced no usable growth curve. They are neither
	// agreements nor disagreements; recording them as either would be the
	// defect this list exists to prevent.
	unfitted := make([]string, 0)
	requiredSizes := map[string][]int{}
	// R36-SPINE-012: every scalable atom gets its own three-valued resource
	// report -- input dimensions, time, peak allocation, and explicit input
	// limits, reported separately -- whether or not its benchmark sweep was
	// complete enough to be scored below. A function that ends up in
	// `missing` must not simply have no representation in the evidence at
	// all; its dimensions read as explicitly unmeasured instead.
	resourceReports := map[string]any{}
	for _, atom := range atoms {
		var own []benchmarkSample
		atomPackage := filepath.ToSlash(filepath.Dir(atom.File))
		for _, sample := range samples {
			associationKey := sample.Package + ":" + strings.ToLower(sample.Target)
			if sameBenchmarkPackage(sample.Package, atomPackage) &&
				(strings.EqualFold(sample.Target, atom.Name) ||
					associations[associationKey][strings.ToLower(atom.Name)]) {
				own = append(own, sample)
			}
		}
		timeExponent, minimum, maximum, timeFit := benchmarkGrowth(own, func(sample benchmarkSample) float64 { return sample.Nanos })
		spaceExponent, _, _, spaceFit := benchmarkGrowth(own, func(sample benchmarkSample) float64 { return sample.Bytes })
		required := benchmarkSizesForExponent(atom.ExpectedTimeExponent)
		requiredSizes[atom.Name] = required
		counts := map[int]int{}
		for _, sample := range own {
			counts[sample.Size]++
		}
		completeSizes := 0
		for _, count := range counts {
			if count >= 3 {
				completeSizes++
			}
		}
		resourceReports[atom.Name] = classifyAtomResourceMeasurement(
			worktree, atom, len(own), completeSizes, len(required), minimum,
			timeExponent, spaceExponent)
		if completeSizes < len(required) || minimum == 0 {
			missing = append(missing, atom.Name)
			continue
		}
		structuralExponent := atom.ExpectedTimeExponent
		measurements[atom.Name] = map[string]any{
			"samples": len(own), "minimum_size": minimum, "maximum_size": maximum,
			"measured_time_exponent": timeExponent, "measured_space_exponent": spaceExponent,
			"time_fit_r_squared": timeFit, "space_fit_r_squared": spaceFit,
			"expected_time_exponent":         structuralExponent,
			"expected_time_complexity":       atom.TimeComplexity,
			"complexity_basis":               atom.ComplexityBasis,
			"static_upper_bound_hypothesis":  atom.TimeComplexity,
			"empirical_bounded_range_growth": timeExponent,
		}
		// A SLOPE THROUGH POINTS THAT FIT NOTHING IS NOT A MEASUREMENT.
		// benchmarkGrowth already returns the goodness of fit of its own
		// log-log regression, and until now nothing read it: a sweep whose
		// timings carry no relationship to input size still produced an
		// exponent, and that exponent was compared against the structural one
		// as though it meant something. Both directions cost real runs. Above
		// the bound it fails a correct program on a regression through noise;
		// below it, or near it, the stage records that static and empirical
		// evidence AGREE -- while its own policy line says the claim is none
		// until they agree within tolerance, and agreement with noise is not
		// agreement.
		//
		// Fifty milliseconds per sample on a trivial core is exactly the
		// regime that produces this: rung 6 spent twenty-one seconds
		// benchmarking a calculator, and what came back could not support
		// either verdict. The floor is deliberately loose -- half the
		// variance explained -- because this is not being used to establish a
		// bound, only to refuse to convert noise into one, and it can only
		// ever withhold a verdict this stage would otherwise have reached.
		if timeFit < complexityGrowthFitFloor {
			unfitted = append(unfitted, fmt.Sprintf(
				"%s measured %.2f with fit %.2f over sizes %d..%d",
				atom.Name, timeExponent, timeFit, minimum, maximum))
			continue
		}
		if timeExponent > structuralExponent+0.75 {
			return broke(fmt.Sprintf("%s measured time growth %.2f exceeds its structural %s expectation",
				atom.Name, timeExponent, atom.TimeComplexity), map[string]any{
				"policy": performancePolicyVersion, "measurements": measurements,
				"resource_measurement_reports": resourceReports,
			})
		}
		if structuralExponent-timeExponent > 0.75 {
			disagreements = append(disagreements, fmt.Sprintf(
				"%s measured %.2f over the bounded range versus static exponent %.2f (%s)",
				atom.Name, timeExponent, structuralExponent, atom.TimeComplexity))
		}
	}
	evidence["measurements"] = measurements
	evidence["resource_measurement_reports"] = resourceReports
	evidence["required_sizes"] = requiredSizes
	if len(missing) > 0 {
		sort.Strings(missing)
		evidence["missing_or_shallow_benchmarks"] = missing
		return broke("scalable core functions need four exponent-bounded Benchmark<Name> sizes repeated three times: "+strings.Join(missing, ", "), evidence)
	}
	evidence["growth_measured"] = true
	evidence["static_empirical_disagreements"] = disagreements
	evidence["growth_fit_floor"] = complexityGrowthFitFloor
	evidence["unfitted_growth_measurements"] = unfitted
	if len(unfitted) > 0 && len(disagreements) == 0 {
		evidence["established_complexity_claim"] = "withheld: the bounded-range samples do not fit a growth curve closely enough to establish or refute the static bound"
		evidence["complexity_advisory"] = "re-measure over a wider size range, or accept the static upper-bound hypothesis as unconfirmed; a slope through unfitted points is not evidence either way"
		return held(fmt.Sprintf(
			"measured %d scalable core function(s); %d sweep(s) produced no "+
				"usable growth fit and establish nothing about the static "+
				"bound: %s",
			len(atoms), len(unfitted), strings.Join(unfitted, "; ")), evidence)
	}
	if len(disagreements) > 0 {
		evidence["established_complexity_claim"] = "withheld: static upper bound and bounded-range empirical scaling materially disagree"
		evidence["complexity_advisory"] = "inspect the cited source bound and benchmark domain before establishing a complexity claim"
		return held(fmt.Sprintf(
			"measured bounded-range growth for %d scalable core function(s); %d static/empirical disagreement(s) remain explicit advisories",
			len(atoms), len(disagreements)), evidence)
	}
	evidence["established_complexity_claim"] = "static upper-bound hypothesis is consistent with bounded-range empirical scaling"
	return held(fmt.Sprintf("measured time and allocation growth for %d scalable core function(s) across bounded multi-size benchmarks", len(atoms)), evidence)
}

func sameBenchmarkPackage(sample, source string) bool {
	sample = filepath.ToSlash(strings.TrimSpace(sample))
	source = filepath.ToSlash(strings.TrimSpace(source))
	return sample == source || (source == "." && (sample == "" || sample == "."))
}
