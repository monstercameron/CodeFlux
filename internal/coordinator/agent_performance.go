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

const performancePolicyVersion = "performance-evidence-v1"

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

var benchmarkLine = regexp.MustCompile(`(?m)^Benchmark([^/\s]+)/([0-9]+)(?:-[0-9]+)?\s+\d+\s+([0-9.]+)\s+ns/op\s+([0-9.]+)\s+B/op`)

func parsePerformanceBenchmarks(output, packageName string) []benchmarkSample {
	var samples []benchmarkSample
	for _, match := range benchmarkLine.FindAllStringSubmatch(output, -1) {
		size, sizeErr := strconv.Atoi(match[2])
		nanos, nanosErr := strconv.ParseFloat(match[3], 64)
		bytesPerOp, bytesErr := strconv.ParseFloat(match[4], 64)
		if sizeErr == nil && nanosErr == nil && bytesErr == nil && size > 0 {
			samples = append(samples, benchmarkSample{Target: match[1], Package: packageName, Size: size, Nanos: nanos, Bytes: bytesPerOp})
		}
	}
	return samples
}

func scalableAtoms(worktree string, attribution changeAttribution) ([]producedFunction, error) {
	functions, err := attributedFunctions(worktree, attribution)
	if err != nil {
		return nil, err
	}
	scope := attributeDeclarations(functions, attribution)
	var atoms []producedFunction
	for _, function := range functions {
		if isTestScaffolding(function) || !scope.Contains(function.Name) || function.Name == "main" {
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
	return atoms, nil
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
	var missing []string
	for _, atom := range atoms {
		key := filepath.ToSlash(filepath.Dir(atom.File)) + ":" + strings.ToLower(atom.Name)
		if len(coverage[key]) < 4 {
			missing = append(missing, atom.Name)
		}
	}
	sort.Strings(missing)
	return missing, nil
}

// benchmarkSizeCoverage verifies the cheap structural half of the executable
// complexity gate before the model loop ends. Merely naming BenchmarkFoo is
// insufficient: rung 5 produced shallow benchmarks that existed syntactically
// but could not yield the required 1/8/64/512 growth series at finalization.
func benchmarkSizeCoverage(worktree string, files []string) (map[string]map[int]bool, error) {
	required := map[int]bool{1: true, 8: true, 64: true, 512: true}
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
			key := filepath.ToSlash(filepath.Dir(file)) + ":" +
				strings.ToLower(strings.TrimPrefix(function.Name.Name, "Benchmark"))
			seen := map[int]bool{}
			ast.Inspect(function.Body, func(node ast.Node) bool {
				literal, ok := node.(*ast.BasicLit)
				if !ok || literal.Kind != token.INT {
					return true
				}
				value, parseErr := strconv.Atoi(literal.Value)
				if parseErr == nil && required[value] {
					seen[value] = true
				}
				return true
			})
			coverage[key] = seen
		}
	}
	return coverage, nil
}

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

func checkComplexityWithRunner(ctx context.Context, worktree string, attribution changeAttribution, runner verificationStageRunner) stageOutcome {
	atoms, err := scalableAtoms(worktree, attribution)
	if err != nil {
		return broke("the produced source could not be parsed: "+err.Error(), nil)
	}
	labels := map[string]string{}
	bases := map[string]string{}
	for _, atom := range atoms {
		labels[atom.Name] = atom.TimeComplexity
		bases[atom.Name] = atom.ComplexityBasis
	}
	evidence := map[string]any{
		"policy": performancePolicyVersion,
		// Retain scalable_atoms for telemetry readers written against v1;
		// scalable_cores is the accurate name because composed functions are
		// intentionally included.
		"scalable_atoms": len(atoms), "scalable_cores": len(atoms),
		"time_labels": labels, "growth_measured": false,
		"complexity_bases": bases,
		"label_source":     "explicit control structure plus recognized opaque standard-library growth",
		"label_limits":     "recursion and opaque library work require explicit measurement; structural labels alone are not accepted",
	}
	if len(atoms) == 0 {
		evidence["growth_measurement_applicable"] = false
		return held("the run produced no attributed core function with a scalable input domain, so input-growth measurement is not applicable", evidence)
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
	var missing []string
	measurements := map[string]any{}
	for _, atom := range atoms {
		var own []benchmarkSample
		atomPackage := filepath.ToSlash(filepath.Dir(atom.File))
		for _, sample := range samples {
			if sample.Package == atomPackage && strings.EqualFold(sample.Target, atom.Name) {
				own = append(own, sample)
			}
		}
		timeExponent, minimum, maximum, timeFit := benchmarkGrowth(own, func(sample benchmarkSample) float64 { return sample.Nanos })
		spaceExponent, _, _, spaceFit := benchmarkGrowth(own, func(sample benchmarkSample) float64 { return sample.Bytes })
		if len(own) < 12 || minimum == 0 || maximum/minimum < 64 {
			missing = append(missing, atom.Name)
			continue
		}
		structuralExponent := atom.ExpectedTimeExponent
		measurements[atom.Name] = map[string]any{
			"samples": len(own), "minimum_size": minimum, "maximum_size": maximum,
			"measured_time_exponent": timeExponent, "measured_space_exponent": spaceExponent,
			"time_fit_r_squared": timeFit, "space_fit_r_squared": spaceFit,
			"expected_time_exponent":   structuralExponent,
			"expected_time_complexity": atom.TimeComplexity,
			"complexity_basis":         atom.ComplexityBasis,
		}
		if timeExponent > structuralExponent+0.75 {
			return broke(fmt.Sprintf("%s measured time growth %.2f exceeds its structural %s expectation",
				atom.Name, timeExponent, atom.TimeComplexity), map[string]any{"policy": performancePolicyVersion, "measurements": measurements})
		}
	}
	evidence["measurements"] = measurements
	if len(missing) > 0 {
		sort.Strings(missing)
		evidence["missing_or_shallow_benchmarks"] = missing
		return broke("scalable core functions need Benchmark<Name> sub-benchmarks at sizes 1, 8, 64, and 512, repeated three times: "+strings.Join(missing, ", "), evidence)
	}
	evidence["growth_measured"] = true
	return held(fmt.Sprintf("measured time and allocation growth for %d scalable core function(s) across bounded multi-size benchmarks", len(atoms)), evidence)
}
