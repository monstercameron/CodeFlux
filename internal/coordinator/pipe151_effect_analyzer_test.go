package coordinator

import (
	"context"
	"strings"
	"testing"
)

// r151WebFixture reproduces, verbatim in shape, the four declarations the
// rung-151 audit named as effect-analyzer false negatives (PIPE-151n). The
// bodies are copied from the run's own produced source
// (.artifacts/ladder/20260822T215943Z-isolated-rung-15-2030956441 ->
// worktrees/.../web/web.go and store/store.go) rather than invented, so a
// change that satisfies this test satisfies the reported defect and not a
// convenient restatement of it.
const r151WebFixture = `package web

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
)

func decodeJSON(r *http.Request, target any) bool {
	return json.NewDecoder(r.Body).Decode(target) == nil
}

func writeResult(w http.ResponseWriter, status int, result string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(result))
}

func newSessionToken() (string, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes), nil
}
`

// r151StoreFixture is the rung-151 store, reduced to the declarations the
// audit names: Open (a false negative, PIPE-151n) beside Account and
// SessionName (false positives, PIPE-151p) and CreateAccount, whose database
// write must stay visible so the correction is a re-attribution rather than a
// blanket amnesty.
const r151StoreFixture = `package store

import (
	"database/sql"
)

type Store struct {
	db *sql.DB
}

func Open(dsn string) (*Store, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Account(address string) (string, error) {
	var name string
	err := s.db.QueryRow("SELECT name FROM accounts WHERE address = ?", address).Scan(&name)
	return name, err
}

func (s *Store) SessionName(token string) (string, error) {
	var name string
	err := s.db.QueryRow("SELECT name FROM sessions WHERE token = ?", token).Scan(&name)
	return name, err
}

func (s *Store) CreateAccount(address string) error {
	_, err := s.db.Exec("INSERT INTO accounts (address) VALUES (?)", address)
	return err
}

func (s *Store) Rebind(other *sql.DB) {
	s.db = other
}
`

// producedFunctionsByName is the shape every test below reads: the analyzer
// answers per declaration, and each assertion is about one named declaration.
func producedFunctionsByName(t *testing.T, files map[string]string) map[string]producedFunction {
	t.Helper()
	worktree := testedNamesFixture(t, files)
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatalf("reading produced functions: %v", err)
	}
	byName := map[string]producedFunction{}
	for _, function := range functions {
		byName[function.Name] = function
	}
	return byName
}

func namesEffect(effects []string, want string) bool {
	for _, effect := range effects {
		if effect == want {
			return true
		}
	}
	return false
}

// TestPIPE151n_RequestBodyReadIsAnObservedEffect proves the first false
// negative: decodeJSON reads the HTTP request body, which is external input,
// and was classified pure because the read reaches the capability through a
// field of a declared parameter (r.Body) rather than through the parameter
// itself.
func TestPIPE151n_RequestBodyReadIsAnObservedEffect(t *testing.T) {
	byName := producedFunctionsByName(t, map[string]string{
		"go.mod": "module codeflux.test/effects\n\ngo 1.26.0\n",
		"web.go": r151WebFixture,
	})
	decode, found := byName["decodeJSON"]
	if !found {
		t.Fatal("decodeJSON was not read at all")
	}
	if decode.Pure {
		t.Errorf("a function that decodes the HTTP request body was called pure; "+
			"effects = %v", decode.Effects)
	}
	if !namesEffect(decode.Effects, "http.Request.consume") {
		t.Errorf("the request-body read is not named in the observed effects: %v",
			decode.Effects)
	}
}

// TestPIPE151n_ResponseWriteIsAnObservedEffect proves the second false
// negative: writeResult sets headers, sets a status, and writes a body through
// an http.ResponseWriter, which is the program's entire externally visible
// output, and was classified pure.
func TestPIPE151n_ResponseWriteIsAnObservedEffect(t *testing.T) {
	byName := producedFunctionsByName(t, map[string]string{
		"go.mod": "module codeflux.test/effects\n\ngo 1.26.0\n",
		"web.go": r151WebFixture,
	})
	write, found := byName["writeResult"]
	if !found {
		t.Fatal("writeResult was not read at all")
	}
	if write.Pure {
		t.Errorf("a function that writes an HTTP response was called pure; "+
			"effects = %v", write.Effects)
	}
	if !namesEffect(write.Effects, "http.ResponseWriter.emit") {
		t.Errorf("the response write is not named in the observed effects: %v",
			write.Effects)
	}
}

// TestPIPE151n_CryptographicRandomnessIsAnObservedEffect proves the third
// false negative. math/rand was already an effect package; crypto/rand, whose
// whole purpose is to read an unpredictable external source, was not, so the
// session-token generator read as a deterministic function of no arguments.
func TestPIPE151n_CryptographicRandomnessIsAnObservedEffect(t *testing.T) {
	byName := producedFunctionsByName(t, map[string]string{
		"go.mod": "module codeflux.test/effects\n\ngo 1.26.0\n",
		"web.go": r151WebFixture,
	})
	token, found := byName["newSessionToken"]
	if !found {
		t.Fatal("newSessionToken was not read at all")
	}
	if token.Pure {
		t.Errorf("a function that reads the cryptographic random source was "+
			"called pure; effects = %v", token.Effects)
	}
	if !namesEffect(token.Effects, "crypto/rand.Read") {
		t.Errorf("the random-source read is not named in the observed effects: %v",
			token.Effects)
	}
}

// TestPIPE151n_OpeningADatabaseIsAnObservedEffect proves the fourth false
// negative: store.Open opens a SQLite database and was classified pure because
// database/sql was absent from the effect-package list.
func TestPIPE151n_OpeningADatabaseIsAnObservedEffect(t *testing.T) {
	byName := producedFunctionsByName(t, map[string]string{
		"go.mod":         "module codeflux.test/effects\n\ngo 1.26.0\n",
		"store/store.go": r151StoreFixture,
	})
	open, found := byName["Open"]
	if !found {
		t.Fatal("Open was not read at all")
	}
	if open.Pure {
		t.Errorf("a function that opens a database was called pure; effects = %v",
			open.Effects)
	}
	if !namesEffect(open.Effects, "database/sql.Open") {
		t.Errorf("the database open is not named in the observed effects: %v",
			open.Effects)
	}
}

// TestPIPE151n_ADeterministicEncodingCallIsStillPure is the discrimination
// control for the three additions above. encoding/hex and encoding/json build
// values and reach nothing, so widening the effect vocabulary must not have
// widened it to "any call into any imported package", which is exactly the
// blanket rule PIPE-139 removed.
func TestPIPE151n_ADeterministicEncodingCallIsStillPure(t *testing.T) {
	byName := producedFunctionsByName(t, map[string]string{
		"go.mod": "module codeflux.test/effects\n\ngo 1.26.0\n",
		"lib.go": "package lib\n\nimport (\n\t\"encoding/hex\"\n\t\"encoding/json\"\n)\n\n" +
			"func Encode(value []byte) (string, error) {\n" +
			"\tdocument, err := json.Marshal(value)\n" +
			"\tif err != nil {\n\t\treturn \"\", err\n\t}\n" +
			"\treturn hex.EncodeToString(document), nil\n}\n",
	})
	encode, found := byName["Encode"]
	if !found {
		t.Fatal("Encode was not read at all")
	}
	if !encode.Pure {
		t.Errorf("a function that only marshals and hex-encodes was called "+
			"impure, reaching for: %v", encode.Effects)
	}
}

// TestPIPE151p_AReadOnlyStoreMethodIsNotAReceiverWrite proves the false
// positive. Account and SessionName only query; they were labelled
// receiver.Store.write because observedReceiverAccess read every method call
// rooted at the receiver as a definite mutation of the receiver, which
// conflates "the receiver is a mutable pointer" with "a mutation was
// observed".
func TestPIPE151p_AReadOnlyStoreMethodIsNotAReceiverWrite(t *testing.T) {
	byName := producedFunctionsByName(t, map[string]string{
		"go.mod":         "module codeflux.test/effects\n\ngo 1.26.0\n",
		"store/store.go": r151StoreFixture,
	})
	for _, name := range []string{"Account", "SessionName"} {
		method, found := byName[name]
		if !found {
			t.Fatalf("%s was not read at all", name)
		}
		if method.ReceiverWrites || method.ReceiverWriteUnknown {
			t.Errorf("%s is read-only but reports receiver mutation "+
				"(writes=%v unknown=%v), effects = %v", name,
				method.ReceiverWrites, method.ReceiverWriteUnknown, method.Effects)
		}
		for _, effect := range method.Effects {
			if effect == "receiver.Store.write" || effect == "receiver.Store.write-possible" {
				t.Errorf("%s carries %q, which claims a mutation it does not make; "+
					"effects = %v", name, effect, method.Effects)
			}
		}
	}
}

// TestPIPE151p_AQueryIsStillAnObservedDatabaseRead is the other half of the
// same correction, and the reason it is a re-attribution rather than an
// amnesty: a read-only store method still reaches an external database, so
// dropping the receiver-write label must not drop the effect.
func TestPIPE151p_AQueryIsStillAnObservedDatabaseRead(t *testing.T) {
	byName := producedFunctionsByName(t, map[string]string{
		"go.mod":         "module codeflux.test/effects\n\ngo 1.26.0\n",
		"store/store.go": r151StoreFixture,
	})
	for _, name := range []string{"Account", "SessionName"} {
		method := byName[name]
		if method.Pure {
			t.Errorf("%s queries a database and was called pure; effects = %v",
				name, method.Effects)
		}
		if !namesEffect(method.Effects, "database/sql.DB.QueryRow") {
			t.Errorf("%s does not name its database read: %v", name, method.Effects)
		}
	}
	create := byName["CreateAccount"]
	if !namesEffect(create.Effects, "database/sql.DB.Exec") {
		t.Errorf("CreateAccount does not name its database write: %v", create.Effects)
	}
}

// TestPIPE151p_AssigningAReceiverFieldIsStillAWrite is the control that keeps
// the correction narrow. Rebind assigns through the receiver, which is an
// observed mutation of the receiver itself and must survive unchanged.
func TestPIPE151p_AssigningAReceiverFieldIsStillAWrite(t *testing.T) {
	byName := producedFunctionsByName(t, map[string]string{
		"go.mod":         "module codeflux.test/effects\n\ngo 1.26.0\n",
		"store/store.go": r151StoreFixture,
	})
	rebind, found := byName["Rebind"]
	if !found {
		t.Fatal("Rebind was not read at all")
	}
	if !rebind.ReceiverWrites {
		t.Errorf("an assignment to a receiver field is not reported as a "+
			"receiver write: %+v", rebind)
	}
	if !namesEffect(rebind.Effects, "receiver.Store.write") {
		t.Errorf("Rebind does not name its receiver mutation: %v", rebind.Effects)
	}
}

// r151qProductionMain is a program that only prints. Every capability the
// tests below look for therefore has to come from somewhere other than the
// program, which is the whole point of the separation PIPE-151q asks for.
const r151qProductionMain = `package main

import "fmt"

func main() {
	fmt.Println(sum(1, 2))
}

func sum(a, b int) int { return a + b }
`

// r151qSubprocessTest is the shape the rung-6 artifact actually contains
// (.artifacts/ladder/20260824T155346Z-isolated-rung-6-1005401659 ->
// worktrees/.../cmd/generated/main_test.go): the standard Go idiom for
// covering a main that exits, which re-executes the test binary as a
// subprocess. It is test scaffolding, not a capability the program takes.
const r151qSubprocessTest = `package main

import (
	"os"
	"os/exec"
	"testing"
)

func TestMainFailureProcess(t *testing.T) {
	if os.Getenv("RPN_MAIN_FAILURE_PROCESS") != "1" {
		t.Skip("subprocess only")
	}
	main()
}

func TestMainFailure(t *testing.T) {
	command := exec.Command(os.Args[0], "-test.run=^TestMainFailureProcess$")
	command.Env = append(os.Environ(), "RPN_MAIN_FAILURE_PROCESS=1")
	if err := command.Run(); err != nil {
		t.Fatal(err)
	}
}
`

// TestPIPE151q_ATestOnlySubprocessIsNotAProgramCapability proves the defect.
//
// checkGlobalInvariants reads every produced Go file, _test.go included, so
// the standard subprocess idiom above made a program that only prints report
// that it "starts other processes" -- a claim about the program, sourced
// entirely from its test scaffolding. That is the sentence a reviewer reads to
// decide what the program can do, and it was wrong.
func TestPIPE151q_ATestOnlySubprocessIsNotAProgramCapability(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"main.go":      r151qProductionMain,
		"main_test.go": r151qSubprocessTest,
	})
	outcome := checkGlobalInvariants(worktree, nil)
	if !outcome.Held {
		t.Fatalf("a program that only prints was refused: %s", outcome.Detail)
	}
	if strings.Contains(programCapabilityClause(outcome.Detail), "starts other processes") {
		t.Errorf("a test-only subprocess was reported as a program capability: %q",
			outcome.Detail)
	}
	capabilities, _ := outcome.Evidence["capabilities"].([]string)
	for _, capability := range capabilities {
		if capability == "starts other processes" {
			t.Errorf("the program capability list is polluted by test "+
				"scaffolding: %v", capabilities)
		}
	}
}

// TestPIPE151q_TestOnlyReachIsReportedRatherThanDropped is the other half:
// separating production from test effects must not mean discarding the test
// half. A suite that starts processes is a real fact about the run, and
// silently dropping it would trade one wrong report for a missing one.
func TestPIPE151q_TestOnlyReachIsReportedRatherThanDropped(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"main.go":      r151qProductionMain,
		"main_test.go": r151qSubprocessTest,
	})
	outcome := checkGlobalInvariants(worktree, nil)
	testOnly, present := outcome.Evidence["test_only_capabilities"].([]string)
	if !present {
		t.Fatalf("the test half of the capability analysis is not reported at "+
			"all; evidence keys = %v", sortedEvidenceKeys(outcome.Evidence))
	}
	found := false
	for _, capability := range testOnly {
		if capability == "starts other processes" {
			found = true
		}
	}
	if !found {
		t.Errorf("the suite's subprocess reach was dropped instead of "+
			"separated: %v", testOnly)
	}
}

// TestPIPE151q_ProductionSubprocessIsStillAProgramCapability is the control
// that keeps the separation honest: when the program itself starts a process,
// nothing about this change may hide it.
func TestPIPE151q_ProductionSubprocessIsStillAProgramCapability(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"main.go": "package main\n\nimport \"os/exec\"\n\n" +
			"func main() {\n\t_ = exec.Command(\"git\", \"status\").Run()\n}\n",
		"main_test.go": r151qSubprocessTest,
	})
	outcome := checkGlobalInvariants(worktree, nil)
	if !strings.Contains(programCapabilityClause(outcome.Detail), "starts other processes") {
		t.Errorf("a program that really starts processes no longer reports it: %q",
			outcome.Detail)
	}
	refused := checkGlobalInvariants(worktree, []string{"processes"})
	if refused.Held {
		t.Error("a declared process restriction was not enforced against " +
			"production code")
	}
}

// TestPIPE151q_ADeclaredRestrictionIsNotExceededByTestScaffolding pins the
// consequence that matters most. A restriction is a statement about the
// program; failing a run because its test harness re-executes itself would
// refuse the standard way of covering a main that exits.
func TestPIPE151q_ADeclaredRestrictionIsNotExceededByTestScaffolding(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"main.go":      r151qProductionMain,
		"main_test.go": r151qSubprocessTest,
	})
	outcome := checkGlobalInvariants(worktree, []string{"processes"})
	if !outcome.Held {
		t.Errorf("a test-only subprocess was treated as exceeding a declared "+
			"program restriction: %s", outcome.Detail)
	}
}

// programCapabilityClause is the part of the detail sentence that describes
// the PROGRAM, with the suite's separately reported reach removed.
//
// The assertions above have to distinguish "the program starts other
// processes" from "its tests additionally start other processes", and both
// sentences contain the same phrase. Searching the whole string would let a
// test pass on the wrong clause, which is the mistake PIPE-151q is about.
func programCapabilityClause(detail string) string {
	if index := strings.Index(detail, "; its tests additionally "); index >= 0 {
		return detail[:index]
	}
	return detail
}

// r151DomainFixture is the rung-151 domain package, reduced to the two
// declarations PIPE-151s names by name. Both are pure, both are exactly the
// kind of reusable work the registry exists to hold, and both were refused.
const r151DomainFixture = `package domain

import "strings"

type Account struct {
	Address  string
	Verified bool
}

func ValidateName(name string) error {
	if strings.TrimSpace(name) == "" {
		return ErrInvalidName
	}
	return nil
}

func (a Account) LoginAllowed() error {
	if !a.Verified {
		return ErrUnverified
	}
	return nil
}
`

// TestPIPE151s_APureValidatorReturningOnlyAnErrorIsRegistrable proves the
// first half of the ticket: an error return can be a deterministic VALUE.
//
// ValidateName is a total function of its argument that computes one of two
// answers and reports the negative one as a typed error. The registry refused
// it as "an effect with a receipt rather than a value", which reads the Go
// convention for returning a verdict as evidence of an effect. Nothing in it
// reaches outside itself.
func TestPIPE151s_APureValidatorReturningOnlyAnErrorIsRegistrable(t *testing.T) {
	byName := producedFunctionsByName(t, map[string]string{
		"go.mod":           "module codeflux.test/effects\n\ngo 1.26.0\n",
		"domain/domain.go": r151DomainFixture,
	})
	validate, found := byName["ValidateName"]
	if !found {
		t.Fatal("ValidateName was not read at all")
	}
	if !validate.Pure {
		t.Fatalf("the fixture is not the case under test: ValidateName reads as "+
			"impure, reaching for %v", validate.Effects)
	}
	role := classifyDeclaration(validate)
	if !role.Registrable {
		t.Errorf("a pure validator was refused registration: %s", role.Refusal)
	}
}

// TestPIPE151s_AReceiverIsSemanticInput proves the second half. LoginAllowed
// is a function of the account it is called on; the registry refused it as
// taking no arguments, which is true of its parameter list and false of its
// inputs. producedFunction has recorded the receiver as an explicit semantic
// input since PIPE-139 -- the admission rule simply never asked.
func TestPIPE151s_AReceiverIsSemanticInput(t *testing.T) {
	byName := producedFunctionsByName(t, map[string]string{
		"go.mod":           "module codeflux.test/effects\n\ngo 1.26.0\n",
		"domain/domain.go": r151DomainFixture,
	})
	allowed, found := byName["LoginAllowed"]
	if !found {
		t.Fatal("LoginAllowed was not read at all")
	}
	if len(allowed.Parameters) != 0 || allowed.ReceiverType != "Account" {
		t.Fatalf("the fixture is not the case under test: parameters=%v receiver=%q",
			allowed.Parameters, allowed.ReceiverType)
	}
	role := classifyDeclaration(allowed)
	if !role.Registrable {
		t.Errorf("a method whose only input is its receiver was refused: %s",
			role.Refusal)
	}
}

// TestPIPE151s_AnAtomWithNamedEffectsIsRegistrable proves the third: the
// registry must admit explicitly effectful atoms, not only pure value
// functions.
//
// A molecule that reaches outside itself has always been registrable on the
// strength of composing produced work. An atom that reaches outside itself was
// refused outright, so the registry's membership rule depended on whether the
// effectful declaration happened to call a second produced function -- which is
// not a fact about reusability.
func TestPIPE151s_AnAtomWithNamedEffectsIsRegistrable(t *testing.T) {
	byName := producedFunctionsByName(t, map[string]string{
		"go.mod":         "module codeflux.test/effects\n\ngo 1.26.0\n",
		"web.go":         r151WebFixture,
		"store/store.go": r151StoreFixture,
	})
	for _, name := range []string{"decodeJSON", "Account"} {
		function, found := byName[name]
		if !found {
			t.Fatalf("%s was not read at all", name)
		}
		if function.Pure || len(function.Effects) == 0 {
			t.Fatalf("the fixture is not the case under test: %s pure=%t effects=%v",
				name, function.Pure, function.Effects)
		}
		if len(function.Calls) != 0 {
			t.Fatalf("%s composes produced work, so it is a molecule and proves "+
				"nothing about atom admission: %v", name, function.Calls)
		}
		role := classifyDeclaration(function)
		if !role.Registrable {
			t.Errorf("an atom whose effects are named was refused: %s", role.Refusal)
		}
	}
}

// TestPIPE151s_AnUnnamedEffectIsStillRefused is the fail-closed control, and
// it is the line that keeps the widening honest: the registry admits an atom
// whose effects are ESTABLISHED, never one that is merely known not to be
// pure. You cannot declare what you cannot name.
func TestPIPE151s_AnUnnamedEffectIsStillRefused(t *testing.T) {
	unnamed := []producedFunction{
		// Impure with nothing recorded about why: the shape the stored-
		// implementation path produces before any effect is resolved.
		{Name: "reach", File: "main.go", Parameters: []string{"v int"},
			Results: []string{"int"}, Pure: false},
		// The explicit unresolved marker.
		{Name: "call", File: "main.go", Parameters: []string{"v int"},
			Results: []string{"int"}, Pure: false,
			Effects: []string{"unclassified_external_call"}},
		// An unresolved receiver mutation path: possible, not observed, and
		// therefore not a declarable effect.
		{Name: "touch", File: "main.go", Parameters: []string{"v int"},
			Results: []string{"int"}, Pure: false, ReceiverType: "cache",
			ReceiverWriteUnknown: true,
			Effects:              []string{"receiver.cache.write-possible"}},
	}
	for _, function := range unnamed {
		role := classifyDeclaration(function)
		if role.Registrable {
			t.Errorf("%s was admitted with an unestablished effect: %v",
				function.Name, function.Effects)
		}
		if strings.TrimSpace(role.Refusal) == "" {
			t.Errorf("%s was refused with no reason recorded", function.Name)
		}
	}
}

// TestPIPE151s_ADeclarationWithNoInputsAtAllIsStillRefused keeps the receiver
// correction narrow. A package-level function with neither parameters nor a
// receiver still has nothing a later task can apply to its own inputs, and the
// admission rule must keep saying so.
func TestPIPE151s_ADeclarationWithNoInputsAtAllIsStillRefused(t *testing.T) {
	role := classifyDeclaration(producedFunction{
		Name: "version", File: "main.go",
		Results: []string{"string"}, Pure: true,
	})
	if role.Registrable {
		t.Error("a function with no inputs of any kind was admitted")
	}
	if !strings.Contains(role.Refusal, "receiver") {
		t.Errorf("the refusal no longer explains that a receiver would have "+
			"counted: %q", role.Refusal)
	}
}

// r151mDocumentedFixture carries a real, validated schema-v1 atom comment,
// lifted verbatim from the rung-6 artifact's own produced source
// (.artifacts/ladder/20260824T155346Z-isolated-rung-6-1005401659 ->
// worktrees/.../cmd/generated/main.go, the exitCode declaration). A
// hand-written approximation would prove only that the fixture parses.
const r151mDocumentedFixture = `package lib

// exitCode is the declaration identified by this Codeflux contract.
//codeflux:atom
// Codeflux atom documentation (schema v1):
//   Purpose:
//     exitCode takes error and returns int.
//   Use when:
//     a task needs int and has error to give it.
//   Do not use when:
//     the caller needs the work performed rather than computed: this reaches nothing outside its arguments and changes nothing.
//   Semantics:
//     4 decision point(s), so the answer depends on which case the input falls into.
//   Inputs:
//     - argument 1, of type error
//   Outputs:
//     - result 1, of type int
//   Preconditions:
//     - the arguments are of the declared types
//     - nothing further is enforced by the signature; what the body requires beyond that is recorded under failure semantics
//   Postconditions:
//     - result semantics are not established by the signature alone and require atom-specific obligations
//   Effects:
//     - None: it reaches nothing outside its arguments.
//   Failure semantics:
//     - it has no error result; panic paths, invariant violations, and semantic failure remain unproved rather than being treated as impossible.
//   Determinism:
//     deterministic: the same arguments give the same results.
//   Idempotency and retry:
//     safe to retry: calling it twice costs time and changes nothing.
//   Reconciliation and compensation:
//     None: nothing to undo.
//   Security and privacy:
//     None: it handles only what it is given.
//   Dependencies and bindings:
//     None: it composes nothing, which is what makes it an atom.
//   Complexity and limits:
//     structural expectation O(1) from deepest explicit loop nesting; the complexity stage must confirm growth empirically before this becomes performance evidence.
//   Examples:
//     - atom-specific examples are supplied by direct tests when the verification stage establishes them; syntax alone does not invent one
//   Verification:
//     the program containing it compiles, its suite passes, and the acceptance examples for the task that produced it match. Those are properties of the whole command; what this function alone guarantees is whatever its own tests assert.
//   Retrieval concepts:
//     exitCode, error, int, pure, deterministic.
func exitCode(err error) int {
	if err == nil {
		return 0
	}
	return 1
}
`

// TestPIPE151m_SemanticIdentityIsEstablishedByValidatedDocumentation is the
// discrimination control the rest of PIPE-151m rests on: the analyzer really
// does compute a semantic identity when a declaration carries validated
// schema-v1 documentation, and really does leave it empty otherwise. Without
// this, a test that "nothing has a semantic identity" would pass against an
// analyzer that can never produce one.
func TestPIPE151m_SemanticIdentityIsEstablishedByValidatedDocumentation(t *testing.T) {
	documented := producedFunctionsByName(t, map[string]string{
		"go.mod": "module codeflux.test/identity\n\ngo 1.26.0\n",
		"lib.go": r151mDocumentedFixture,
	})
	if identity := documented["exitCode"].SemanticIdentity; identity == "" {
		t.Fatal("a declaration carrying validated schema-v1 documentation has " +
			"no semantic identity, so this fixture proves nothing")
	}
	plain := producedFunctionsByName(t, map[string]string{
		"go.mod": "module codeflux.test/identity\n\ngo 1.26.0\n",
		"lib.go": "package lib\n\n// exitCode maps an error to a status.\n" +
			"func exitCode(err error) int {\n\tif err == nil {\n\t\treturn 0\n\t}\n" +
			"\treturn 1\n}\n",
	})
	if identity := plain["exitCode"].SemanticIdentity; identity != "" {
		t.Fatalf("an ordinary doc comment produced a semantic identity: %q", identity)
	}
}

// TestPIPE151m_IdentityIsNotClosedWhenNothingCarriesASemanticIdentity is the
// defect.
//
// The rung-151 run reported atom_identity_closed=true while not one produced
// declaration carried a validated semantic identity. The closure was never
// asking: three of its notions -- classifier, schema, registry -- are one
// membership predicate, and "schema" there means "must this carry
// documentation", not "does this HAVE a validated identity". Set membership
// agreeing is a real fact and a different one, and reporting it as identity
// closure is how a run claims a semantic spine it does not have.
func TestPIPE151m_IdentityIsNotClosedWhenNothingCarriesASemanticIdentity(t *testing.T) {
	undocumented := producedFunctionsByName(t, map[string]string{
		"go.mod":           "module codeflux.test/identity\n\ngo 1.26.0\n",
		"domain/domain.go": r151DomainFixture,
	})
	wanted := map[string]producedFunction{}
	verified := map[string]bool{}
	for name, function := range undocumented {
		wanted[name] = function
		verified[name] = true
	}
	structural := computeAtomIdentityClosure(wanted, verified, nil)
	if !structural.Closed() {
		t.Fatalf("the fixture is not the case under test: the membership "+
			"notions already disagree: %s", structural.Detail())
	}
	split := computeAtomIdentitySplit(wanted, verified, nil)
	if split.SemanticIdentityClosed() {
		t.Error("semantic identity was reported closed while no declaration " +
			"carries one")
	}
	if split.Closed() {
		t.Errorf("identity was reported closed on membership agreement alone: %s",
			split.Detail())
	}
	if len(split.SemanticMissing) == 0 {
		t.Error("the declarations owing a semantic identity are not named, so " +
			"the gap is not actionable")
	}
}

// TestPIPE151m_IdentityClosesWhenSemanticIdentityIsEstablished is the other
// half: the split must be satisfiable. A declaration that is classified,
// registrable, verified AND carries a validated semantic identity closes it.
func TestPIPE151m_IdentityClosesWhenSemanticIdentityIsEstablished(t *testing.T) {
	documented := producedFunctionsByName(t, map[string]string{
		"go.mod": "module codeflux.test/identity\n\ngo 1.26.0\n",
		"lib.go": r151mDocumentedFixture,
	})
	wanted := map[string]producedFunction{"exitCode": documented["exitCode"]}
	split := computeAtomIdentitySplit(wanted, map[string]bool{"exitCode": true}, nil)
	if !split.SemanticIdentityClosed() {
		t.Errorf("a validated semantic identity did not close the semantic "+
			"notion: %s", split.Detail())
	}
	if !split.Closed() {
		t.Errorf("identity did not close with every notion established: %s",
			split.Detail())
	}
	if split.SemanticEstablished != 1 {
		t.Errorf("established semantic identities = %d, want 1",
			split.SemanticEstablished)
	}
}

// TestPIPE151m_TheFourNotionsAreReportedSeparately pins the split itself. A
// single boolean cannot say which of the four notions is unestablished, and
// "which one" is the only actionable part of the report.
func TestPIPE151m_TheFourNotionsAreReportedSeparately(t *testing.T) {
	undocumented := producedFunctionsByName(t, map[string]string{
		"go.mod":           "module codeflux.test/identity\n\ngo 1.26.0\n",
		"domain/domain.go": r151DomainFixture,
	})
	wanted := map[string]producedFunction{}
	for name, function := range undocumented {
		wanted[name] = function
	}
	// Verification deliberately establishes nothing, so structural agreement
	// and verification must be separable in the report.
	split := computeAtomIdentitySplit(wanted, map[string]bool{}, nil)
	evidence := split.Evidence()
	for _, key := range []string{
		"atom_identity_closed",
		"atom_structural_identity_closed",
		"atom_semantic_identity_closed",
		"atom_semantic_identities_established",
		"atom_semantic_identities_missing",
		"atom_identity_considered",
		"atom_identity_detail",
	} {
		if _, present := evidence[key]; !present {
			t.Errorf("the split does not report %q; keys = %v", key,
				sortedEvidenceKeys(evidence))
		}
	}
	if closed, _ := evidence["atom_identity_closed"].(bool); closed {
		t.Error("identity closed with neither semantic nor verification " +
			"identity established")
	}
}

// TestPIPE151m_TheRecallStageReportsTheSplit is the wiring proof. A split
// nothing reports is a library, not a correction: the rung-151 evidence a
// reviewer reads comes from the recall stage's row, and that row is where
// atom_identity_closed=true was claimed.
func TestPIPE151m_TheRecallStageReportsTheSplit(t *testing.T) {
	execution, scope := recallFixture(t)
	prepared := execution.prepareRecallCandidates(context.Background(), scope)
	if prepared.err != nil {
		t.Fatal(prepared.err)
	}
	// Ordinary doc comments only: registrable declarations that carry no
	// validated semantic identity, which is exactly the rung-151 shape.
	worktree := recallWorktree(t, `package reserve

// Reserve holds an amount against an account.
func Reserve(amount int) (string, error) { return "reservation", nil }
`)
	outcome, _ := execution.recallKnownAtomsWithCandidates(
		context.Background(), scope, worktree, prepared)
	for _, key := range []string{
		"atom_identity_closed",
		"atom_structural_identity_closed",
		"atom_semantic_identity_closed",
		"atom_semantic_identities_missing",
		"atom_registry_identities_admitted",
	} {
		if _, present := outcome.Evidence[key]; !present {
			t.Errorf("the recall row does not report %q", key)
		}
	}
	if closed, _ := outcome.Evidence["atom_identity_closed"].(bool); closed {
		t.Errorf("the recall row still claims identity closure with no "+
			"validated semantic identity: %v", outcome.Evidence["atom_identity_detail"])
	}
	if semantic, _ := outcome.Evidence["atom_semantic_identity_closed"].(bool); semantic {
		t.Error("the recall row claims the semantic notion is closed")
	}
}
