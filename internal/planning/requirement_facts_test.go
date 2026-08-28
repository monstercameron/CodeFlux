package planning

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"testing"
)

func TestSeedRetainsExactStackAndAhoCorasickRequirementFacts(t *testing.T) {
	for _, body := range []string{
		"Read RPN integers and evaluates it with a stack. Print the result.",
		"Build an Aho-Corasick automaton with failure links and scan the text once. Print every occurrence.",
	} {
		sum := sha256.Sum256([]byte(body))
		graph, err := NewSeed(SeedInput{GraphID: "fact-graph", RepositoryRevision: "repo", RequirementRevision: 1,
			RequirementBody: body, RequirementSHA256: hex.EncodeToString(sum[:])})
		if err != nil {
			t.Fatal(err)
		}
		if len(graph.UserRequirementFacts) == 0 {
			t.Fatalf("no facts extracted from %q", body)
		}
		for _, fact := range graph.UserRequirementFacts {
			if fact.Provenance != ClaimRequirementFact || fact.SourceNodeID != "intent-1" {
				t.Fatalf("fact lost USER authority: %#v", fact)
			}
		}
	}
}

func TestSeedRetainsEveryServiceSpecificationClause(t *testing.T) {
	body := "Write a program in the module codeflux.test/workspace. One package is a pure store of notes with versions and must not import net/http. httpapi holds bearer-token authorisation, a limit of three requests per second, gzip, and JSON errors. The command starts the server and shuts it down gracefully."
	sum := sha256.Sum256([]byte(body))
	graph, err := NewSeed(SeedInput{GraphID: "service-fact-graph", RepositoryRevision: "repo", RequirementRevision: 1,
		RequirementBody: body, RequirementSHA256: hex.EncodeToString(sum[:])})
	if err != nil {
		t.Fatal(err)
	}
	for _, clause := range []string{"pure store", "three requests per second", "shuts it down gracefully"} {
		if !slices.ContainsFunc(graph.UserRequirementFacts, func(fact UserRequirementFact) bool {
			return strings.Contains(fact.Statement, clause) && fact.Provenance == ClaimRequirementFact
		}) {
			t.Fatalf("service requirement fact containing %q was omitted: %#v", clause, graph.UserRequirementFacts)
		}
	}
}
