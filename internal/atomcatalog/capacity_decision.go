package atomcatalog

// Catalog seeding versus project growth: the recorded capacity decision
// (PIPE-148q, following FE-012).
//
// THE COST, MEASURED RATHER THAN ASSERTED. Every project bootstraps its own
// copy of the control-flow catalog. Identity is content-derived and the scope
// is shared, so the same atoms are COPIED per project rather than shared
// between them. FE-012 priced it at 250 projects: 3,750 duplicate name rows,
// plus a documentation revision each, plus an embedding each.
//
// THE DECISION IS TO ACCEPT THE DUPLICATION FOR THE PROTOTYPE'S LIFETIME, and
// the reason is the deployment model rather than the arithmetic.
//
// Codeflux is local-first, for hobbyists and independent developers -- one
// person, one machine, the repositories they actually work on. That is a
// project count in the tens, where the duplication costs a few hundred rows of
// a SQLite file that already holds planning graphs and event journals orders of
// magnitude larger. The 250-project figure prices a multi-tenant deployment
// this product does not have and is not trying to have.
//
// WHAT TIERING WOULD ACTUALLY COST, which is why it is not the cheaper answer
// it looks like:
//
//   - A universal/project/repository tier needs its own schema, and the
//     migration has to re-home rows whose identity is currently content-derived
//     WITHIN a project scope. Two projects' copies of one entry are the same
//     content and different rows; collapsing them is a data migration with a
//     correctness story, not an ALTER.
//   - Cross-project promotion is structurally impossible today regardless:
//     memory_artifact_revisions.content_repository_id is NOT NULL (migration
//     000025), so a memory artifact belongs to exactly one repository by
//     schema. Tiering the catalog without tiering that leaves the tiering
//     half-done in the place reuse would actually need it.
//   - The retrieval and embedding paths key on the current scope. Changing it
//     is not a localised edit.
//
// So the honest sequence is: accept the duplication now, and revisit it when
// either the deployment model changes or the catalog grows enough that the
// arithmetic stops being negligible. THAT SECOND CONDITION IS ENFORCED rather
// than left to memory -- see TestPIPE148q_TheCapacityDecisionStillHolds, which
// fails if the catalog outgrows the size this decision was made against.
//
// Linked from FE-012, which deferred the tiering, and from PIPE-148q, which
// asked for this decision.

// CapacityDecisionEntryCeiling is the catalog size the PIPE-148q decision was
// priced against.
//
// It is not a limit on what the catalog may contain. It is the number the
// decision's arithmetic assumed, so that growing well past it forces the
// decision to be made again with real numbers rather than inherited by a
// catalog nobody re-priced. Doubling the current size is the trigger: a few
// more entries change nothing, and forty would.
const CapacityDecisionEntryCeiling = 32

// CapacityDecisionProjectsPriced is the project count the decision assumes.
//
// Local-first, single-user: the tens, not the hundreds. If Codeflux ever grows
// a deployment that hosts many projects per database, this assumption is the
// one that breaks first, and it is recorded here so that whoever changes the
// deployment model can find it.
const CapacityDecisionProjectsPriced = 50
