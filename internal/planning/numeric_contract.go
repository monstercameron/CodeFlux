package planning

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"slices"
)

// CompileNumericTestGenerator returns the compact, content-addressed proof of
// a deterministic numeric boundary suite. The expanded cases stay host-side;
// model prompts and compiled plans carry only this metadata.
func CompileNumericTestGenerator(contract NumericContract, executionTestUnits []string) (NumericTestGenerator, error) {
	cases, err := CompileNumericContractTests(contract)
	if err != nil {
		return NumericTestGenerator{}, err
	}
	body, _ := json.Marshal(cases)
	sum := sha256.Sum256(body)
	units := append([]string(nil), executionTestUnits...)
	slices.Sort(units)
	units = slices.Compact(units)
	return NumericTestGenerator{
		ID: "generator-" + contract.ID, ContractID: contract.ID,
		Generator: "numeric-cartesian-table-v1", CaseCount: len(cases),
		CasesSHA256: hex.EncodeToString(sum[:]), ExecutionTestUnits: units,
	}, nil
}

type NumericDomain string

const NumericSignedInteger NumericDomain = "signed-integer"

type NumericOverflowPolicy string

const NumericOverflowReject NumericOverflowPolicy = "reject"

type NumericDivisionRounding string

const NumericDivisionTowardZero NumericDivisionRounding = "toward-zero"

// NumericContract is a structured implementation choice. The model may select
// it, but the host owns validation and the complete boundary-test expansion.
type NumericContract struct {
	ID               string                  `json:"id"`
	Domain           NumericDomain           `json:"domain"`
	Bits             uint16                  `json:"bits"`
	Overflow         NumericOverflowPolicy   `json:"overflow"`
	DivisionRounding NumericDivisionRounding `json:"division_rounding"`
	Operators        []string                `json:"operators"`
}

func ValidateNumericContract(contract NumericContract) error {
	if cleanID(contract.ID) == "" || contract.Domain != NumericSignedInteger ||
		!slices.Contains([]uint16{8, 16, 32, 64}, contract.Bits) ||
		contract.Overflow != NumericOverflowReject || len(contract.Operators) == 0 ||
		hasDuplicateStrings(contract.Operators) {
		return errors.New("numeric contract is incomplete or unsupported")
	}
	for _, operator := range contract.Operators {
		if !slices.Contains([]string{"parse", "+", "-", "*", "/"}, operator) {
			return fmt.Errorf("numeric contract has unsupported operator %q", operator)
		}
		if operator == "/" && contract.DivisionRounding != NumericDivisionTowardZero {
			return errors.New("signed division contract must select toward-zero rounding")
		}
	}
	return nil
}

// CompileNumericContractTests deterministically closes the boundary cases
// implied by a selected signed-integer contract. Execution models do not get
// to remember, omit, or restate this list.
func CompileNumericContractTests(contract NumericContract) ([]string, error) {
	if err := ValidateNumericContract(contract); err != nil {
		return nil, err
	}
	one := big.NewInt(1)
	max := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), uint(contract.Bits-1)), one)
	min := new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), uint(contract.Bits-1)))
	aboveMax := new(big.Int).Add(new(big.Int).Set(max), one)
	belowMin := new(big.Int).Sub(new(big.Int).Set(min), one)
	contains := func(operator string) bool { return slices.Contains(contract.Operators, operator) }
	tests := []string{}
	if contains("parse") {
		tests = append(tests,
			fmt.Sprintf("parse %s must succeed", max),
			fmt.Sprintf("parse %s must succeed", min),
			fmt.Sprintf("parse %s must be rejected", aboveMax),
			fmt.Sprintf("parse %s must be rejected", belowMin),
		)
	}
	if contains("+") {
		tests = append(tests,
			fmt.Sprintf("%s + 0 must produce %s", max, max),
			fmt.Sprintf("%s + 1 must be rejected", max),
			fmt.Sprintf("%s + -1 must be rejected", min),
		)
	}
	if contains("-") {
		tests = append(tests,
			fmt.Sprintf("%s - 0 must produce %s", min, min),
			fmt.Sprintf("%s - 1 must be rejected", min),
			fmt.Sprintf("%s - -1 must be rejected", max),
		)
	}
	if contains("*") {
		// The multiplication closure is a Cartesian product, not a remembered
		// list of famous overflows. It covers both operand orientations, all four
		// sign quadrants, identity, and zero at both signed boundaries.
		values := []*big.Int{min, max, big.NewInt(-2), big.NewInt(-1), big.NewInt(0), big.NewInt(1), big.NewInt(2)}
		for _, left := range values {
			for _, right := range values {
				product := new(big.Int).Mul(new(big.Int).Set(left), right)
				if product.Cmp(min) < 0 || product.Cmp(max) > 0 {
					tests = append(tests, fmt.Sprintf("%s * %s must be rejected", left, right))
					continue
				}
				tests = append(tests, fmt.Sprintf("%s * %s must produce %s", left, right, product))
			}
		}
	}
	if contains("/") {
		tests = append(tests,
			"1 / 0 must be rejected",
			fmt.Sprintf("%s / -1 must be rejected", min),
			"-7 / 2 must produce -3",
			"7 / -2 must produce -3",
		)
	}
	slices.Sort(tests)
	return tests, nil
}
