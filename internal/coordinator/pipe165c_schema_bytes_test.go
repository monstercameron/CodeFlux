package coordinator

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"testing"

	"codeflux.dev/codeflux/internal/providers"
)

// PIPE-165c: the sweep's executable half.
//
// The sweep asked, per structured-output consumer site, whether SchemaFlux's
// schema construction / typed decode / validation helpers can serve without
// weakening anything. The answer at every site was RECORD, for reasons in the
// report and in each site's own doc comment. What that answer needs to stay
// true is a guard, because "we did not adopt schema generation" is invisible
// until somebody does.
//
// Non-negotiable (b) is the guard's subject: the prompt/schema bytes may not
// move. Every planning dispatch stores SchemaSHA256 = textSHA(schema) durably
// (adaptive_planning.go), and two call sites REVALIDATE a stored turn against
// freshly rendered bytes (adaptive_planning.go:75 and :1380) — a turn whose
// schema no longer matches is refused. So a schema generator that produced
// equivalent-but-differently-ordered JSON would not merely change a hash: it
// would invalidate stored planning turns and break resume.
//
// Nothing pinned these builders before this ticket. The sweep found that gap
// and this closes it: each consumer-site schema is hashed, and a change fails
// naming the site and what it costs.

// pipe165cSchemaGoldens is the byte identity of every consumer-site schema.
//
// A failure here is not automatically a defect — a schema may legitimately
// change when the shape a stage asks for changes. What it must never be is
// INCIDENTAL: a re-encode, a key reorder, or a switch to generated schema
// bytes. Updating a golden is a deliberate act that says "this stage now asks
// for something different", and the durable turns rendered under the old bytes
// stop revalidating at that moment.
func pipe165cSchemaGoldens() map[string]string {
	return map[string]string{
		"contractAuthoringSchema":   "001ce4c1e17cc323cf4c41a338d2fc44ae9281da822052b50e16f7bcdabfb6ea",
		"independentReviewSchema":   "b36d2e24064792b7c30779299091ed36309ff2e7484f6b6b5e2c8cd9fee523c1",
		"behaviourSchema":           "bc73944ebcb2ace864e397f40d5bba8b7fcdd6cda6e3c4a6afdf3a14835e85b8",
		"dataModelAuthoringSchema":  "04885ae0ac9123ac8608dc31da1db94bbde73b91b0b5a75b7fa217d7ea7147c6",
		"docCommentAuthoringSchema": "39039fbff470d2838604a9fa4b93456573c4ce68bd32c640526cc7c0500bca9e",
	}
}

// pipe165cSchemas renders every consumer-site schema under fixed inputs, so
// the two that take runtime names are hashed over a stable list rather than
// over whatever a fixture happened to scan.
func pipe165cSchemas() map[string]*providers.StructuredOutputRequirement {
	names := []string{"Amount", "Ledger"}
	return map[string]*providers.StructuredOutputRequirement{
		"contractAuthoringSchema":   contractAuthoringSchema(),
		"independentReviewSchema":   independentReviewSchema(),
		"behaviourSchema":           behaviourSchema(),
		"dataModelAuthoringSchema":  dataModelAuthoringSchema(names),
		"docCommentAuthoringSchema": docCommentAuthoringSchema(names),
	}
}

// TestPIPE165c_EveryConsumerSiteSchemaKeepsItsBytes is non-negotiable (b),
// made executable.
func TestPIPE165c_EveryConsumerSiteSchemaKeepsItsBytes(t *testing.T) {
	goldens := pipe165cSchemaGoldens()
	schemas := pipe165cSchemas()

	sites := make([]string, 0, len(schemas))
	for site := range schemas {
		sites = append(sites, site)
	}
	sort.Strings(sites)

	for _, site := range sites {
		t.Run(site, func(t *testing.T) {
			requirement := schemas[site]
			if requirement == nil {
				t.Fatalf("%s renders no structured-output requirement", site)
			}
			sum := sha256.Sum256(requirement.Schema)
			digest := hex.EncodeToString(sum[:])
			golden, pinned := goldens[site]
			if !pinned {
				t.Fatalf("%s is a consumer-site schema with no golden; add "+
					"it, so an adoption that moves its bytes cannot pass "+
					"unnoticed. Current: %s", site, digest)
			}
			if golden != digest {
				t.Errorf("%s changed its schema bytes.\n  was: %s\n  now: %s\n"+
					"Every planning dispatch stores SchemaSHA256 over these "+
					"bytes and two call sites revalidate stored turns against "+
					"freshly rendered ones, so a turn rendered under the old "+
					"bytes stops resuming. If the shape this stage asks for "+
					"genuinely changed, update the golden deliberately; if "+
					"this came from adopting generated schema bytes, "+
					"PIPE-165c's non-negotiable (b) forbids it.",
					site, golden, digest)
			}
		})
	}
	if len(goldens) != len(schemas) {
		t.Errorf("%d golden(s) for %d consumer-site schema(s): a site was "+
			"added or removed without the sweep revisiting it",
			len(goldens), len(schemas))
	}
}
