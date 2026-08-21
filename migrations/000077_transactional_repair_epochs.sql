-- Transactional reviewer repair epochs and typed authority ledger (PIPE-145).

DROP INDEX planning_phase_turn_single_live_frontier;
DROP INDEX planning_phase_turn_single_live_repair;
DROP INDEX planning_phase_turn_single_accepted_repair;
CREATE UNIQUE INDEX planning_phase_turn_single_live_frontier
    ON planning_phase_turns(graph_id,predecessor_revision,phase)
    WHERE state IN ('dispatched','responded') AND repair_review_id IS NULL;

CREATE TABLE repair_invariants (
    id TEXT PRIMARY KEY CHECK (length(id) BETWEEN 1 AND 255),
    project_id TEXT NOT NULL REFERENCES projects(id),
    statement_sha256 TEXT NOT NULL CHECK (length(statement_sha256)=64 AND statement_sha256 NOT GLOB '*[^0-9a-f]*'),
    source_revision_sha256 TEXT NOT NULL CHECK (length(source_revision_sha256)=64 AND source_revision_sha256 NOT GLOB '*[^0-9a-f]*'),
    provenance_sha256 TEXT NOT NULL CHECK (length(provenance_sha256)=64 AND provenance_sha256 NOT GLOB '*[^0-9a-f]*'),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    UNIQUE(project_id, statement_sha256)
) STRICT;

CREATE TABLE repair_epochs (
    id TEXT PRIMARY KEY CHECK (length(id) BETWEEN 1 AND 255),
    project_id TEXT NOT NULL REFERENCES projects(id),
    task_id TEXT NOT NULL REFERENCES tasks(id),
    run_id TEXT NOT NULL REFERENCES runs(id),
    graph_id TEXT NOT NULL REFERENCES planning_graphs(id),
    frontier_revision INTEGER NOT NULL CHECK (frontier_revision >= 1),
    expected_frontier_sha256 TEXT NOT NULL CHECK (length(expected_frontier_sha256)=64 AND expected_frontier_sha256 NOT GLOB '*[^0-9a-f]*'),
    initial_candidate_sha256 TEXT NOT NULL CHECK (length(initial_candidate_sha256)=64 AND initial_candidate_sha256 NOT GLOB '*[^0-9a-f]*'),
    authority_manifest_id TEXT REFERENCES repair_authority_manifests(id),
    authority_manifest_sha256 TEXT CHECK(authority_manifest_sha256 IS NULL OR (length(authority_manifest_sha256)=64 AND authority_manifest_sha256 NOT GLOB '*[^0-9a-f]*')),
    must_manifest_sha256 TEXT CHECK(must_manifest_sha256 IS NULL OR length(must_manifest_sha256)=64),
    good_manifest_sha256 TEXT CHECK(good_manifest_sha256 IS NULL OR length(good_manifest_sha256)=64),
    preference_manifest_sha256 TEXT CHECK(preference_manifest_sha256 IS NULL OR length(preference_manifest_sha256)=64),
    memory_snapshot_sha256 TEXT CHECK(memory_snapshot_sha256 IS NULL OR length(memory_snapshot_sha256)=64),
    shape_snapshot_sha256 TEXT CHECK(shape_snapshot_sha256 IS NULL OR length(shape_snapshot_sha256)=64),
    oracle_manifest_sha256 TEXT CHECK(oracle_manifest_sha256 IS NULL OR length(oracle_manifest_sha256)=64),
    final_revision_id TEXT REFERENCES repair_staged_revisions(id),
    state TEXT NOT NULL CHECK (state IN ('epoch-open','patching','integrating','reviewing','promotable','needs-replan','promoted','stale-frontier')),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    updated_at_unix_micros INTEGER NOT NULL CHECK (updated_at_unix_micros >= created_at_unix_micros),
    UNIQUE(graph_id, frontier_revision),
    UNIQUE(id, project_id),
    CHECK((authority_manifest_id IS NULL AND authority_manifest_sha256 IS NULL AND must_manifest_sha256 IS NULL AND good_manifest_sha256 IS NULL AND preference_manifest_sha256 IS NULL AND memory_snapshot_sha256 IS NULL AND shape_snapshot_sha256 IS NULL AND oracle_manifest_sha256 IS NULL) OR
          (authority_manifest_id IS NOT NULL AND authority_manifest_sha256 IS NOT NULL AND must_manifest_sha256 IS NOT NULL AND good_manifest_sha256 IS NOT NULL AND preference_manifest_sha256 IS NOT NULL AND memory_snapshot_sha256 IS NOT NULL AND shape_snapshot_sha256 IS NOT NULL AND oracle_manifest_sha256 IS NOT NULL))
) STRICT;

CREATE TABLE repair_epoch_state_history (
    epoch_id TEXT NOT NULL REFERENCES repair_epochs(id),
    sequence INTEGER NOT NULL CHECK (sequence >= 1),
    from_state TEXT,
    to_state TEXT NOT NULL CHECK (to_state IN ('epoch-open','patching','integrating','reviewing','promotable','needs-replan','promoted','stale-frontier')),
    reason_sha256 TEXT NOT NULL CHECK (length(reason_sha256)=64 AND reason_sha256 NOT GLOB '*[^0-9a-f]*'),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    PRIMARY KEY(epoch_id, sequence),
    CHECK ((sequence=1 AND from_state IS NULL AND to_state='epoch-open') OR
           (sequence>1 AND from_state IN ('epoch-open','patching','integrating','reviewing','promotable','needs-replan')))
) STRICT;

CREATE TABLE repair_authority_items (
    id TEXT PRIMARY KEY CHECK (length(id) BETWEEN 1 AND 255),
    project_id TEXT NOT NULL REFERENCES projects(id),
    invariant_id TEXT REFERENCES repair_invariants(id),
    kind TEXT NOT NULL CHECK (kind IN ('must','good','bad','pref')),
    source TEXT NOT NULL CHECK (source IN ('user','coordinator','repository','validation','reviewer','model')),
    recorded_by TEXT NOT NULL CHECK (recorded_by IN ('user','coordinator','repository','validation','reviewer','model')),
    source_revision_sha256 TEXT NOT NULL CHECK (length(source_revision_sha256)=64 AND source_revision_sha256 NOT GLOB '*[^0-9a-f]*'),
    oracle_sha256 TEXT CHECK (oracle_sha256 IS NULL OR (length(oracle_sha256)=64 AND oracle_sha256 NOT GLOB '*[^0-9a-f]*')),
    authority_sha256 TEXT NOT NULL CHECK (length(authority_sha256)=64 AND authority_sha256 NOT GLOB '*[^0-9a-f]*'),
    provenance_sha256 TEXT NOT NULL CHECK (length(provenance_sha256)=64 AND provenance_sha256 NOT GLOB '*[^0-9a-f]*'),
    status TEXT NOT NULL CHECK (status IN ('provisional','committed','superseded','invalid')),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    updated_at_unix_micros INTEGER NOT NULL CHECK (updated_at_unix_micros >= created_at_unix_micros),
    UNIQUE(project_id, authority_sha256),
    CHECK ((kind='good' AND invariant_id IS NOT NULL) OR (kind<>'good' AND invariant_id IS NULL AND status='committed')),
    CHECK (NOT (recorded_by='model' AND (source IN ('user','coordinator') OR kind IN ('must','good'))))
) STRICT;

CREATE UNIQUE INDEX repair_one_active_good_per_invariant
    ON repair_authority_items(project_id, invariant_id)
    WHERE kind='good' AND status='committed';

CREATE TABLE repair_authority_surfaces (
    authority_item_id TEXT NOT NULL REFERENCES repair_authority_items(id),
    ordinal INTEGER NOT NULL CHECK (ordinal >= 0),
    surface TEXT NOT NULL CHECK (length(surface) BETWEEN 1 AND 4096),
    PRIMARY KEY(authority_item_id, ordinal),
    UNIQUE(authority_item_id, surface)
) STRICT;

CREATE TABLE repair_authority_status_history (
    authority_item_id TEXT NOT NULL REFERENCES repair_authority_items(id),
    sequence INTEGER NOT NULL CHECK (sequence >= 1),
    from_status TEXT,
    to_status TEXT NOT NULL CHECK (to_status IN ('provisional','committed','superseded','invalid')),
    replacement_authority_item_id TEXT REFERENCES repair_authority_items(id),
    evidence_sha256 TEXT CHECK (evidence_sha256 IS NULL OR (length(evidence_sha256)=64 AND evidence_sha256 NOT GLOB '*[^0-9a-f]*')),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    PRIMARY KEY(authority_item_id, sequence),
    CHECK ((to_status='superseded' AND replacement_authority_item_id IS NOT NULL AND evidence_sha256 IS NULL) OR
           (to_status='invalid' AND replacement_authority_item_id IS NULL AND evidence_sha256 IS NOT NULL) OR
           (to_status IN ('provisional','committed') AND replacement_authority_item_id IS NULL AND evidence_sha256 IS NULL))
) STRICT;

CREATE TABLE repair_canonical_authority_bootstraps (
    project_id TEXT NOT NULL REFERENCES projects(id), source_revision_sha256 TEXT NOT NULL CHECK(length(source_revision_sha256)=64),
    statement_sha256 TEXT NOT NULL CHECK(length(statement_sha256)=64), invariant_id TEXT NOT NULL REFERENCES repair_invariants(id),
    authority_item_id TEXT NOT NULL REFERENCES repair_authority_items(id), provenance_sha256 TEXT NOT NULL CHECK(length(provenance_sha256)=64),
    created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0),
    PRIMARY KEY(project_id,source_revision_sha256,statement_sha256), UNIQUE(invariant_id), UNIQUE(authority_item_id)
) STRICT;

CREATE TABLE repair_authority_manifests (
    id TEXT PRIMARY KEY CHECK(length(id) BETWEEN 1 AND 255), project_id TEXT NOT NULL REFERENCES projects(id),
    must_sha256 TEXT NOT NULL CHECK(length(must_sha256)=64), good_sha256 TEXT NOT NULL CHECK(length(good_sha256)=64),
    preference_sha256 TEXT NOT NULL CHECK(length(preference_sha256)=64), memory_sha256 TEXT NOT NULL CHECK(length(memory_sha256)=64),
    shape_sha256 TEXT NOT NULL CHECK(length(shape_sha256)=64), oracle_sha256 TEXT NOT NULL CHECK(length(oracle_sha256)=64),
    authority_sha256 TEXT NOT NULL CHECK(length(authority_sha256)=64), source_revision_sha256 TEXT NOT NULL CHECK(length(source_revision_sha256)=64),
    provenance_sha256 TEXT NOT NULL CHECK(length(provenance_sha256)=64), created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0),
    UNIQUE(id,project_id)
) STRICT;
CREATE TABLE repair_authority_manifest_items (
    manifest_id TEXT NOT NULL REFERENCES repair_authority_manifests(id), authority_item_id TEXT NOT NULL REFERENCES repair_authority_items(id),
    authority_sha256 TEXT NOT NULL CHECK(length(authority_sha256)=64), ordinal INTEGER NOT NULL CHECK(ordinal>=0),
    PRIMARY KEY(manifest_id,authority_item_id), UNIQUE(manifest_id,ordinal)
) STRICT;
CREATE TABLE repair_project_authority_heads (
    project_id TEXT PRIMARY KEY REFERENCES projects(id), manifest_id TEXT NOT NULL REFERENCES repair_authority_manifests(id),
    authority_sha256 TEXT NOT NULL CHECK(length(authority_sha256)=64), revision INTEGER NOT NULL CHECK(revision>=1),
    updated_at_unix_micros INTEGER NOT NULL CHECK(updated_at_unix_micros>=0)
) STRICT;

CREATE TABLE repair_canonical_surfaces (
    id TEXT PRIMARY KEY CHECK(length(id) BETWEEN 1 AND 255), project_id TEXT NOT NULL REFERENCES projects(id),
    kind TEXT NOT NULL CHECK(kind IN ('file','package','symbol','type','api','schema','table','column','state','config','dependency','invariant','oracle')),
    revision INTEGER NOT NULL CHECK(revision>=1), canonical_name_sha256 TEXT NOT NULL CHECK(length(canonical_name_sha256)=64),
    content_sha256 TEXT NOT NULL CHECK(length(content_sha256)=64), provenance_sha256 TEXT NOT NULL CHECK(length(provenance_sha256)=64),
    created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0), UNIQUE(project_id,kind,canonical_name_sha256,revision), UNIQUE(id,project_id)
) STRICT;
CREATE TABLE repair_surface_dependencies (
    predecessor_surface_id TEXT NOT NULL REFERENCES repair_canonical_surfaces(id), successor_surface_id TEXT NOT NULL REFERENCES repair_canonical_surfaces(id),
    relation TEXT NOT NULL CHECK(relation IN ('directional','uncertain','shared-invariant')), evidence_sha256 TEXT NOT NULL CHECK(length(evidence_sha256)=64),
    created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0), PRIMARY KEY(predecessor_surface_id,successor_surface_id), CHECK(predecessor_surface_id<>successor_surface_id)
) STRICT;

CREATE TABLE repair_findings (
    id TEXT PRIMARY KEY CHECK (length(id) BETWEEN 1 AND 255),
    epoch_id TEXT NOT NULL REFERENCES repair_epochs(id),
    invariant_id TEXT NOT NULL REFERENCES repair_invariants(id),
    observed_sha256 TEXT NOT NULL CHECK (length(observed_sha256)=64 AND observed_sha256 NOT GLOB '*[^0-9a-f]*'),
    expected_sha256 TEXT NOT NULL CHECK (length(expected_sha256)=64 AND expected_sha256 NOT GLOB '*[^0-9a-f]*'),
    counterexample_sha256 TEXT NOT NULL CHECK (length(counterexample_sha256)=64 AND counterexample_sha256 NOT GLOB '*[^0-9a-f]*'),
    reproducer_sha256 TEXT CHECK (reproducer_sha256 IS NULL OR (length(reproducer_sha256)=64 AND reproducer_sha256 NOT GLOB '*[^0-9a-f]*')),
    regression_oracle_sha256 TEXT NOT NULL CHECK (length(regression_oracle_sha256)=64 AND regression_oracle_sha256 NOT GLOB '*[^0-9a-f]*'),
    provenance_sha256 TEXT NOT NULL CHECK (length(provenance_sha256)=64 AND provenance_sha256 NOT GLOB '*[^0-9a-f]*'),
    recurrence_of_id TEXT REFERENCES repair_findings(id),
    duplicate_of_id TEXT REFERENCES repair_findings(id),
    source_phase_review_id TEXT,
    source_reviewer_finding_id TEXT,
    confidence_millionths INTEGER NOT NULL CHECK(confidence_millionths BETWEEN 1 AND 1000000),
    disposition TEXT NOT NULL CHECK (disposition IN ('open','resolved','staged-closed','committed-closed','superseded','invalid','duplicate','unsupported','accepted-limitation')),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    CHECK(disposition<>'resolved'),
    CHECK((disposition='duplicate' AND duplicate_of_id IS NOT NULL) OR (disposition<>'duplicate' AND duplicate_of_id IS NULL))
) STRICT;
CREATE UNIQUE INDEX repair_findings_source_identity ON repair_findings(epoch_id,source_phase_review_id,source_reviewer_finding_id) WHERE source_phase_review_id IS NOT NULL AND source_reviewer_finding_id IS NOT NULL;

CREATE TABLE repair_finding_dispositions (
    finding_id TEXT NOT NULL REFERENCES repair_findings(id), sequence INTEGER NOT NULL CHECK(sequence>=1),
    from_disposition TEXT, to_disposition TEXT NOT NULL CHECK(to_disposition IN ('open','resolved','staged-closed','committed-closed','superseded','invalid','duplicate','unsupported','accepted-limitation')),
    patch_proposal_id TEXT REFERENCES repair_patch_proposals(id), gate_result_id TEXT,
    evidence_sha256 TEXT NOT NULL CHECK(length(evidence_sha256)=64 AND evidence_sha256 NOT GLOB '*[^0-9a-f]*'),
    created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0), PRIMARY KEY(finding_id,sequence),
    CHECK((sequence=1 AND from_disposition IS NULL) OR (sequence>1 AND ((from_disposition='open' AND to_disposition IN ('resolved','staged-closed','duplicate','unsupported','accepted-limitation','invalid')) OR (from_disposition='staged-closed' AND to_disposition IN ('committed-closed','invalid')))))
) STRICT;

CREATE TABLE repair_finding_authority (
    finding_id TEXT NOT NULL REFERENCES repair_findings(id),
    authority_item_id TEXT NOT NULL REFERENCES repair_authority_items(id),
    PRIMARY KEY(finding_id, authority_item_id)
) STRICT;
CREATE TABLE repair_finding_surfaces (
    finding_id TEXT NOT NULL REFERENCES repair_findings(id), ordinal INTEGER NOT NULL CHECK(ordinal>=0),
    surface TEXT NOT NULL CHECK(length(surface) BETWEEN 1 AND 4096), PRIMARY KEY(finding_id,ordinal), UNIQUE(finding_id,surface)
) STRICT;
CREATE TABLE repair_canonical_finding_surfaces (
    finding_id TEXT NOT NULL REFERENCES repair_findings(id), ordinal INTEGER NOT NULL CHECK(ordinal>=0),
    surface_id TEXT NOT NULL REFERENCES repair_canonical_surfaces(id), PRIMARY KEY(finding_id,ordinal), UNIQUE(finding_id,surface_id)
) STRICT;
CREATE TABLE repair_finding_dependencies (
    predecessor_finding_id TEXT NOT NULL REFERENCES repair_findings(id),
    successor_finding_id TEXT NOT NULL REFERENCES repair_findings(id),
    strength TEXT NOT NULL CHECK(strength IN ('hard','soft')),
    evidence_sha256 TEXT NOT NULL CHECK(length(evidence_sha256)=64 AND evidence_sha256 NOT GLOB '*[^0-9a-f]*'),
    created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0),
    PRIMARY KEY(predecessor_finding_id,successor_finding_id), CHECK(predecessor_finding_id<>successor_finding_id)
) STRICT;

CREATE TABLE repair_groups (
    id TEXT PRIMARY KEY CHECK(length(id) BETWEEN 1 AND 255), epoch_id TEXT NOT NULL REFERENCES repair_epochs(id),
    stable_key_sha256 TEXT NOT NULL CHECK(length(stable_key_sha256)=64), base_candidate_sha256 TEXT NOT NULL CHECK(length(base_candidate_sha256)=64),
    scheduled_read_sha256 TEXT NOT NULL CHECK(length(scheduled_read_sha256)=64), scheduled_write_sha256 TEXT NOT NULL CHECK(length(scheduled_write_sha256)=64),
    forbidden_write_sha256 TEXT NOT NULL CHECK(length(forbidden_write_sha256)=64), patch_budget_sha256 TEXT NOT NULL CHECK(length(patch_budget_sha256)=64),
    provenance_sha256 TEXT NOT NULL CHECK(length(provenance_sha256)=64), state TEXT NOT NULL CHECK(state IN ('pending','ready','running','patched','validating','complete','retryable-failed','needs-replan','blocked')),
    current_attempt_id TEXT REFERENCES repair_group_attempts(id), revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>=1),
    created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0), updated_at_unix_micros INTEGER NOT NULL CHECK(updated_at_unix_micros>=created_at_unix_micros),
    UNIQUE(epoch_id,stable_key_sha256), UNIQUE(id,epoch_id)
) STRICT;
CREATE TABLE repair_batches (
    id TEXT PRIMARY KEY CHECK(length(id) BETWEEN 1 AND 255), epoch_id TEXT NOT NULL REFERENCES repair_epochs(id),
    source_review_id TEXT NOT NULL CHECK(length(source_review_id) BETWEEN 1 AND 255), stable_key_sha256 TEXT NOT NULL CHECK(length(stable_key_sha256)=64),
    base_revision_id TEXT NOT NULL REFERENCES repair_staged_revisions(id), base_candidate_sha256 TEXT NOT NULL CHECK(length(base_candidate_sha256)=64),
    provenance_sha256 TEXT NOT NULL CHECK(length(provenance_sha256)=64), created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0),
    UNIQUE(epoch_id,source_review_id), UNIQUE(epoch_id,stable_key_sha256)
) STRICT;
CREATE TABLE repair_batch_findings (
    batch_id TEXT NOT NULL REFERENCES repair_batches(id), finding_id TEXT NOT NULL REFERENCES repair_findings(id), ordinal INTEGER NOT NULL CHECK(ordinal>=0),
    PRIMARY KEY(batch_id,finding_id), UNIQUE(batch_id,ordinal), UNIQUE(finding_id)
) STRICT;
CREATE TABLE repair_batch_groups (
    batch_id TEXT NOT NULL REFERENCES repair_batches(id), group_id TEXT NOT NULL REFERENCES repair_groups(id), ordinal INTEGER NOT NULL CHECK(ordinal>=0),
    PRIMARY KEY(batch_id,group_id), UNIQUE(batch_id,ordinal), UNIQUE(group_id)
) STRICT;
CREATE TABLE repair_batch_contexts (
    batch_id TEXT PRIMARY KEY REFERENCES repair_batches(id), phase TEXT NOT NULL CHECK(length(phase) BETWEEN 1 AND 64),
    report_sha256 TEXT NOT NULL CHECK(length(report_sha256)=64), report_redacted TEXT NOT NULL CHECK(length(CAST(report_redacted AS BLOB)) BETWEEN 1 AND 262144),
    created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0)
) STRICT;
CREATE TABLE repair_batch_finding_contexts (
    batch_id TEXT NOT NULL REFERENCES repair_batches(id), finding_id TEXT NOT NULL REFERENCES repair_findings(id), ordinal INTEGER NOT NULL CHECK(ordinal>=0),
    artifact_span_sha256 TEXT NOT NULL CHECK(length(artifact_span_sha256)=64), artifact_span_redacted TEXT NOT NULL,
    invariant_sha256 TEXT NOT NULL CHECK(length(invariant_sha256)=64), invariant_redacted TEXT NOT NULL,
    counterexample_sha256 TEXT NOT NULL CHECK(length(counterexample_sha256)=64), counterexample_redacted TEXT NOT NULL,
    regression_sha256 TEXT NOT NULL CHECK(length(regression_sha256)=64), regression_redacted TEXT NOT NULL,
    PRIMARY KEY(batch_id,finding_id), UNIQUE(batch_id,ordinal)
) STRICT;
CREATE TABLE repair_group_findings (
    group_id TEXT NOT NULL REFERENCES repair_groups(id), epoch_id TEXT NOT NULL REFERENCES repair_epochs(id), finding_id TEXT NOT NULL REFERENCES repair_findings(id),
    created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0), PRIMARY KEY(group_id,finding_id), UNIQUE(epoch_id,finding_id)
) STRICT;
CREATE TABLE repair_group_dependencies (
    predecessor_group_id TEXT NOT NULL REFERENCES repair_groups(id), successor_group_id TEXT NOT NULL REFERENCES repair_groups(id),
    strength TEXT NOT NULL CHECK(strength IN ('hard','soft')), relation TEXT NOT NULL CHECK(relation IN ('directional','uncertain','shared-invariant')),
    evidence_sha256 TEXT NOT NULL CHECK(length(evidence_sha256)=64), created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0),
    PRIMARY KEY(predecessor_group_id,successor_group_id), CHECK(predecessor_group_id<>successor_group_id)
) STRICT;
CREATE TABLE repair_group_surfaces (
    group_id TEXT NOT NULL REFERENCES repair_groups(id), surface_id TEXT NOT NULL REFERENCES repair_canonical_surfaces(id), access TEXT NOT NULL CHECK(access IN ('read','write')),
    created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0), PRIMARY KEY(group_id,surface_id,access)
) STRICT;
CREATE TABLE repair_group_state_history (
    group_id TEXT NOT NULL REFERENCES repair_groups(id), sequence INTEGER NOT NULL CHECK(sequence>=1), from_state TEXT,
    to_state TEXT NOT NULL CHECK(to_state IN ('pending','ready','running','patched','validating','complete','retryable-failed','needs-replan','blocked')),
    evidence_sha256 TEXT NOT NULL CHECK(length(evidence_sha256)=64), created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0), PRIMARY KEY(group_id,sequence)
) STRICT;
CREATE TABLE repair_group_attempts (
    id TEXT PRIMARY KEY CHECK(length(id) BETWEEN 1 AND 255), group_id TEXT NOT NULL REFERENCES repair_groups(id), attempt INTEGER NOT NULL CHECK(attempt>=1),
    idempotency_key TEXT NOT NULL CHECK(length(idempotency_key) BETWEEN 1 AND 255), base_candidate_sha256 TEXT NOT NULL CHECK(length(base_candidate_sha256)=64),
    context_sha256 TEXT NOT NULL CHECK(length(context_sha256)=64), authority_manifest_sha256 TEXT NOT NULL CHECK(length(authority_manifest_sha256)=64),
    provenance_sha256 TEXT NOT NULL CHECK(length(provenance_sha256)=64), state TEXT NOT NULL CHECK(state IN ('running','result-persisted','consumed','retryable','failed')),
    result_sha256 TEXT CHECK(result_sha256 IS NULL OR length(result_sha256)=64), failure_sha256 TEXT CHECK(failure_sha256 IS NULL OR length(failure_sha256)=64),
    failure_classification TEXT CHECK(failure_classification IS NULL OR failure_classification IN ('provider','decode','semantic','patch-invalid','patch-incomplete','patch-stale','scope-violation','good-regression','needs-replan','blocked','stale-authority','stale-frontier','oracle-mutation')),
    created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0), updated_at_unix_micros INTEGER NOT NULL CHECK(updated_at_unix_micros>=created_at_unix_micros),
    UNIQUE(group_id,attempt), UNIQUE(group_id,idempotency_key), UNIQUE(id,group_id)
) STRICT;
CREATE TABLE repair_attempt_state_history (
    attempt_id TEXT NOT NULL REFERENCES repair_group_attempts(id), sequence INTEGER NOT NULL CHECK(sequence>=1), from_state TEXT,
    to_state TEXT NOT NULL CHECK(to_state IN ('running','result-persisted','consumed','retryable','failed')), evidence_sha256 TEXT NOT NULL CHECK(length(evidence_sha256)=64),
    created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0), PRIMARY KEY(attempt_id,sequence)
) STRICT;
CREATE TABLE repair_mutation_leases (
    id TEXT PRIMARY KEY CHECK(length(id) BETWEEN 1 AND 255), epoch_id TEXT NOT NULL REFERENCES repair_epochs(id), group_id TEXT NOT NULL REFERENCES repair_groups(id),
    attempt_id TEXT NOT NULL REFERENCES repair_group_attempts(id), surface_manifest_sha256 TEXT NOT NULL CHECK(length(surface_manifest_sha256)=64),
    provenance_sha256 TEXT NOT NULL CHECK(length(provenance_sha256)=64), expires_at_unix_micros INTEGER NOT NULL CHECK(expires_at_unix_micros>=0),
    released_at_unix_micros INTEGER CHECK(released_at_unix_micros>=0), created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0),
    UNIQUE(group_id,attempt_id)
) STRICT;
CREATE TABLE repair_mutation_lease_surfaces (
    lease_id TEXT NOT NULL REFERENCES repair_mutation_leases(id), surface_id TEXT NOT NULL REFERENCES repair_canonical_surfaces(id), access TEXT NOT NULL CHECK(access IN ('read','write')),
    PRIMARY KEY(lease_id,surface_id,access)
) STRICT;
CREATE TABLE repair_mutation_lease_renewals (
    lease_id TEXT NOT NULL REFERENCES repair_mutation_leases(id), sequence INTEGER NOT NULL CHECK(sequence>=1),
    expected_expiry_unix_micros INTEGER NOT NULL, new_expiry_unix_micros INTEGER NOT NULL CHECK(new_expiry_unix_micros>expected_expiry_unix_micros),
    evidence_sha256 TEXT NOT NULL CHECK(length(evidence_sha256)=64), created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0), PRIMARY KEY(lease_id,sequence)
) STRICT;

CREATE TABLE repair_patch_proposals (
    id TEXT PRIMARY KEY CHECK(length(id) BETWEEN 1 AND 255), epoch_id TEXT NOT NULL REFERENCES repair_epochs(id),
    group_id TEXT REFERENCES repair_groups(id), attempt_id TEXT REFERENCES repair_group_attempts(id),
    base_sha256 TEXT NOT NULL CHECK(length(base_sha256)=64 AND base_sha256 NOT GLOB '*[^0-9a-f]*'),
    predicted_reads_sha256 TEXT NOT NULL CHECK(length(predicted_reads_sha256)=64 AND predicted_reads_sha256 NOT GLOB '*[^0-9a-f]*'),
    predicted_writes_sha256 TEXT NOT NULL CHECK(length(predicted_writes_sha256)=64 AND predicted_writes_sha256 NOT GLOB '*[^0-9a-f]*'),
    scheduled_reads_sha256 TEXT CHECK(scheduled_reads_sha256 IS NULL OR length(scheduled_reads_sha256)=64),
    scheduled_writes_sha256 TEXT CHECK(scheduled_writes_sha256 IS NULL OR length(scheduled_writes_sha256)=64),
    observed_reads_sha256 TEXT CHECK(observed_reads_sha256 IS NULL OR length(observed_reads_sha256)=64),
    observed_writes_sha256 TEXT CHECK(observed_writes_sha256 IS NULL OR length(observed_writes_sha256)=64),
    patch_sha256 TEXT NOT NULL CHECK(length(patch_sha256)=64 AND patch_sha256 NOT GLOB '*[^0-9a-f]*'),
    tests_sha256 TEXT NOT NULL CHECK(length(tests_sha256)=64 AND tests_sha256 NOT GLOB '*[^0-9a-f]*'),
    assumptions_sha256 TEXT NOT NULL CHECK(length(assumptions_sha256)=64 AND assumptions_sha256 NOT GLOB '*[^0-9a-f]*'),
    provenance_sha256 TEXT NOT NULL CHECK(length(provenance_sha256)=64 AND provenance_sha256 NOT GLOB '*[^0-9a-f]*'),
    outcome TEXT NOT NULL CHECK(outcome IN ('proposed','applied','invalid','scope-violation','stale','incomplete','regression','conflict')),
    created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0), UNIQUE(epoch_id,patch_sha256)
) STRICT;
CREATE UNIQUE INDEX repair_canonical_patch_attempt_identity ON repair_patch_proposals(epoch_id,group_id,attempt_id) WHERE group_id IS NOT NULL AND attempt_id IS NOT NULL;
CREATE TABLE repair_patch_findings (patch_proposal_id TEXT NOT NULL REFERENCES repair_patch_proposals(id), finding_id TEXT NOT NULL REFERENCES repair_findings(id), PRIMARY KEY(patch_proposal_id,finding_id)) STRICT;

CREATE TABLE repair_staged_revisions (
    id TEXT PRIMARY KEY CHECK(length(id) BETWEEN 1 AND 255), epoch_id TEXT NOT NULL REFERENCES repair_epochs(id),
    sequence INTEGER NOT NULL CHECK(sequence>=1), parent_sha256 TEXT NOT NULL CHECK(length(parent_sha256)=64 AND parent_sha256 NOT GLOB '*[^0-9a-f]*'),
    content_sha256 TEXT NOT NULL CHECK(length(content_sha256)=64 AND content_sha256 NOT GLOB '*[^0-9a-f]*'),
    epoch_root_sha256 TEXT CHECK(epoch_root_sha256 IS NULL OR length(epoch_root_sha256)=64), parent_revision_id TEXT REFERENCES repair_staged_revisions(id),
    revision_kind TEXT CHECK(revision_kind IS NULL OR revision_kind IN ('root','patch','integration')),
    origin_group_id TEXT REFERENCES repair_groups(id), origin_attempt_id TEXT REFERENCES repair_group_attempts(id), canonical_final INTEGER NOT NULL DEFAULT 0 CHECK(canonical_final IN (0,1)),
    patch_proposal_id TEXT REFERENCES repair_patch_proposals(id),
    status TEXT NOT NULL CHECK(status IN ('candidate','integrated','cleared','rejected','promoted')),
    provenance_sha256 TEXT NOT NULL CHECK(length(provenance_sha256)=64 AND provenance_sha256 NOT GLOB '*[^0-9a-f]*'),
    created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0), UNIQUE(epoch_id,sequence), UNIQUE(epoch_id,revision_kind,content_sha256)
) STRICT;

CREATE TABLE repair_stage_integrations (
    id TEXT PRIMARY KEY CHECK(length(id) BETWEEN 1 AND 255), epoch_id TEXT NOT NULL REFERENCES repair_epochs(id), output_revision_id TEXT NOT NULL UNIQUE REFERENCES repair_staged_revisions(id),
    ordering_sha256 TEXT NOT NULL CHECK(length(ordering_sha256)=64), provenance_sha256 TEXT NOT NULL CHECK(length(provenance_sha256)=64),
    created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0)
) STRICT;
CREATE TABLE repair_stage_integration_inputs (
    integration_id TEXT NOT NULL REFERENCES repair_stage_integrations(id), input_revision_id TEXT NOT NULL REFERENCES repair_staged_revisions(id), ordinal INTEGER NOT NULL CHECK(ordinal>=0),
    PRIMARY KEY(integration_id,input_revision_id), UNIQUE(integration_id,ordinal)
) STRICT;
CREATE TABLE repair_group_base_revisions (
    group_id TEXT NOT NULL REFERENCES repair_groups(id), sequence INTEGER NOT NULL CHECK(sequence>=1), base_revision_id TEXT NOT NULL REFERENCES repair_staged_revisions(id),
    candidate_sha256 TEXT NOT NULL CHECK(length(candidate_sha256)=64), provenance_sha256 TEXT NOT NULL CHECK(length(provenance_sha256)=64),
    created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0), PRIMARY KEY(group_id,sequence)
) STRICT;
CREATE TABLE repair_planning_candidate_payloads (
    staged_revision_id TEXT PRIMARY KEY REFERENCES repair_staged_revisions(id), content_sha256 TEXT NOT NULL CHECK(length(content_sha256)=64),
    graph_redacted_json TEXT NOT NULL CHECK(json_valid(graph_redacted_json)), provenance_sha256 TEXT NOT NULL CHECK(length(provenance_sha256)=64),
    created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0)
) STRICT;
CREATE TABLE repair_planning_turn_bindings (
    turn_id TEXT PRIMARY KEY REFERENCES planning_phase_turns(id), epoch_id TEXT NOT NULL REFERENCES repair_epochs(id),
    group_id TEXT NOT NULL REFERENCES repair_groups(id), attempt_id TEXT NOT NULL REFERENCES repair_group_attempts(id),
    base_staged_revision_id TEXT NOT NULL REFERENCES repair_staged_revisions(id), provenance_sha256 TEXT NOT NULL CHECK(length(provenance_sha256)=64),
    created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0), UNIQUE(epoch_id,group_id,attempt_id,turn_id)
) STRICT;
CREATE TABLE repair_planning_turn_outputs (
    turn_id TEXT PRIMARY KEY REFERENCES repair_planning_turn_bindings(turn_id), output_staged_revision_id TEXT NOT NULL REFERENCES repair_staged_revisions(id),
    provenance_sha256 TEXT NOT NULL CHECK(length(provenance_sha256)=64), created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0)
) STRICT;

CREATE TABLE repair_staged_revision_status_history (
    staged_revision_id TEXT NOT NULL REFERENCES repair_staged_revisions(id), sequence INTEGER NOT NULL CHECK(sequence>=1),
    from_status TEXT, to_status TEXT NOT NULL CHECK(to_status IN ('candidate','integrated','cleared','rejected','promoted')),
    gate_result_id TEXT, evidence_sha256 TEXT NOT NULL CHECK(length(evidence_sha256)=64 AND evidence_sha256 NOT GLOB '*[^0-9a-f]*'),
    created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0), PRIMARY KEY(staged_revision_id,sequence),
    CHECK((sequence=1 AND from_status IS NULL AND to_status='candidate') OR
      (sequence>1 AND ((from_status='candidate' AND to_status IN ('integrated','rejected')) OR (from_status='integrated' AND to_status IN ('cleared','rejected')) OR (from_status='cleared' AND to_status='promoted'))))
) STRICT;
CREATE UNIQUE INDEX repair_patch_revision_identity ON repair_staged_revisions(epoch_id,revision_kind,origin_attempt_id,patch_proposal_id) WHERE revision_kind='patch';
CREATE UNIQUE INDEX repair_integration_revision_identity ON repair_staged_revisions(epoch_id,revision_kind,parent_revision_id,content_sha256) WHERE revision_kind='integration';

CREATE TABLE repair_epoch_reviews (
    id TEXT PRIMARY KEY CHECK(length(id) BETWEEN 1 AND 255), epoch_id TEXT NOT NULL REFERENCES repair_epochs(id),
    candidate_sha256 TEXT NOT NULL CHECK(length(candidate_sha256)=64 AND candidate_sha256 NOT GLOB '*[^0-9a-f]*'),
    response_sha256 TEXT NOT NULL CHECK(length(response_sha256)=64 AND response_sha256 NOT GLOB '*[^0-9a-f]*'),
    dimensions_sha256 TEXT NOT NULL CHECK(length(dimensions_sha256)=64 AND dimensions_sha256 NOT GLOB '*[^0-9a-f]*'),
    authority_manifest_sha256 TEXT CHECK(authority_manifest_sha256 IS NULL OR length(authority_manifest_sha256)=64),
    good_manifest_sha256 TEXT CHECK(good_manifest_sha256 IS NULL OR length(good_manifest_sha256)=64),
    reviewer_configuration_sha256 TEXT CHECK(reviewer_configuration_sha256 IS NULL OR length(reviewer_configuration_sha256)=64),
    findings_sha256 TEXT CHECK(findings_sha256 IS NULL OR length(findings_sha256)=64),
    status TEXT NOT NULL CHECK(status IN ('cleared','blocked')), sealed INTEGER NOT NULL CHECK(sealed=1),
    provenance_sha256 TEXT NOT NULL CHECK(length(provenance_sha256)=64 AND provenance_sha256 NOT GLOB '*[^0-9a-f]*'),
    created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0), UNIQUE(epoch_id,candidate_sha256,response_sha256)
) STRICT;
CREATE TABLE repair_epoch_review_payloads (
    review_id TEXT PRIMARY KEY REFERENCES repair_epoch_reviews(id), payload_sha256 TEXT NOT NULL CHECK(length(payload_sha256)=64),
    payload_redacted_json TEXT NOT NULL CHECK(length(CAST(payload_redacted_json AS BLOB)) BETWEEN 2 AND 262144),
    created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0)
) STRICT;

CREATE TABLE repair_gate_results (
    id TEXT PRIMARY KEY CHECK(length(id) BETWEEN 1 AND 255), epoch_id TEXT NOT NULL REFERENCES repair_epochs(id),
    group_id TEXT REFERENCES repair_groups(id), attempt_id TEXT REFERENCES repair_group_attempts(id),
    candidate_sha256 TEXT NOT NULL CHECK(length(candidate_sha256)=64 AND candidate_sha256 NOT GLOB '*[^0-9a-f]*'),
    gate_level INTEGER NOT NULL CHECK(gate_level BETWEEN 0 AND 9), gate_key_sha256 TEXT NOT NULL CHECK(length(gate_key_sha256)=64 AND gate_key_sha256 NOT GLOB '*[^0-9a-f]*'),
    result_sha256 TEXT NOT NULL CHECK(length(result_sha256)=64 AND result_sha256 NOT GLOB '*[^0-9a-f]*'), passed INTEGER NOT NULL CHECK(passed IN (0,1)),
    authority_manifest_sha256 TEXT CHECK(authority_manifest_sha256 IS NULL OR length(authority_manifest_sha256)=64),
    oracle_manifest_sha256 TEXT CHECK(oracle_manifest_sha256 IS NULL OR length(oracle_manifest_sha256)=64),
    validation_environment_sha256 TEXT CHECK(validation_environment_sha256 IS NULL OR length(validation_environment_sha256)=64),
    review_id TEXT REFERENCES repair_epoch_reviews(id),
    created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0), UNIQUE(epoch_id,candidate_sha256,gate_level,gate_key_sha256)
	, CHECK((gate_level=9 AND review_id IS NOT NULL) OR (gate_level<>9 AND review_id IS NULL))
) STRICT;

CREATE TABLE repair_candidate_barriers (
    id TEXT PRIMARY KEY CHECK(length(id) BETWEEN 1 AND 255), epoch_id TEXT NOT NULL UNIQUE REFERENCES repair_epochs(id),
    final_revision_id TEXT NOT NULL REFERENCES repair_staged_revisions(id), candidate_sha256 TEXT NOT NULL CHECK(length(candidate_sha256)=64),
    authority_manifest_sha256 TEXT NOT NULL CHECK(length(authority_manifest_sha256)=64), oracle_manifest_sha256 TEXT NOT NULL CHECK(length(oracle_manifest_sha256)=64),
    validation_environment_sha256 TEXT NOT NULL CHECK(length(validation_environment_sha256)=64), level7_gate_id TEXT NOT NULL REFERENCES repair_gate_results(id),
    level8_gate_id TEXT NOT NULL REFERENCES repair_gate_results(id), sealed_at_unix_micros INTEGER NOT NULL CHECK(sealed_at_unix_micros>=0),
    UNIQUE(epoch_id,candidate_sha256)
) STRICT;

CREATE TABLE repair_promotions (
    id TEXT PRIMARY KEY CHECK(length(id) BETWEEN 1 AND 255), epoch_id TEXT NOT NULL UNIQUE REFERENCES repair_epochs(id),
    expected_frontier_sha256 TEXT NOT NULL CHECK(length(expected_frontier_sha256)=64 AND expected_frontier_sha256 NOT GLOB '*[^0-9a-f]*'),
    candidate_sha256 TEXT NOT NULL CHECK(length(candidate_sha256)=64 AND candidate_sha256 NOT GLOB '*[^0-9a-f]*'),
    final_revision_id TEXT REFERENCES repair_staged_revisions(id), authority_manifest_sha256 TEXT CHECK(authority_manifest_sha256 IS NULL OR length(authority_manifest_sha256)=64),
    sealed_review_id TEXT REFERENCES repair_epoch_reviews(id),
    cleared_review_sha256 TEXT NOT NULL CHECK(length(cleared_review_sha256)=64 AND cleared_review_sha256 NOT GLOB '*[^0-9a-f]*'),
    provenance_sha256 TEXT NOT NULL CHECK(length(provenance_sha256)=64 AND provenance_sha256 NOT GLOB '*[^0-9a-f]*'),
    status TEXT NOT NULL CHECK(status IN ('pending','promoted','conflict')), created_at_unix_micros INTEGER NOT NULL CHECK(created_at_unix_micros>=0)
) STRICT;
CREATE TABLE repair_promotion_turns (
    promotion_id TEXT NOT NULL REFERENCES repair_promotions(id), turn_id TEXT NOT NULL REFERENCES planning_phase_turns(id), ordinal INTEGER NOT NULL CHECK(ordinal>=0),
    PRIMARY KEY(promotion_id,turn_id), UNIQUE(promotion_id,ordinal)
) STRICT;

CREATE TRIGGER repair_epoch_scope_before_insert BEFORE INSERT ON repair_epochs BEGIN
 SELECT CASE WHEN NOT EXISTS (
   SELECT 1 FROM planning_graphs g JOIN tasks t ON t.id=g.task_id JOIN repositories r ON r.id=t.repository_id
   JOIN runs run ON run.id=NEW.run_id AND run.task_id=t.id
   JOIN planning_frontier_revisions f ON f.graph_id=g.id AND f.revision=NEW.frontier_revision
   WHERE g.id=NEW.graph_id AND g.task_id=NEW.task_id AND r.project_id=NEW.project_id
     AND g.current_revision=NEW.frontier_revision AND f.graph_sha256=NEW.expected_frontier_sha256 AND (
       g.state='compiled' OR (NEW.authority_manifest_id IS NOT NULL AND g.state='planning' AND t.state='running' AND run.state IN ('starting','running')
       AND EXISTS(SELECT 1 FROM planning_phase_reviews review JOIN planning_phase_review_seals seal ON seal.review_id=review.id JOIN planning_hostile_reviews finding ON finding.phase_review_id=review.id
         WHERE review.graph_id=g.id AND review.frontier_revision=g.current_revision AND review.status='blocked' AND finding.disposition='confirmed' AND finding.blocks_successors=1
         AND NOT EXISTS(SELECT 1 FROM planning_hostile_review_resolutions resolution WHERE resolution.review_id=finding.id))
       AND NOT EXISTS(SELECT 1 FROM planning_phase_turns live WHERE live.graph_id=g.id AND live.predecessor_revision=g.current_revision AND live.state IN ('dispatched','responded'))))
 ) THEN RAISE(ABORT,'repair epoch frontier mismatch') END;
END;

CREATE TRIGGER repair_authority_scope_before_insert BEFORE INSERT ON repair_authority_items WHEN NEW.invariant_id IS NOT NULL BEGIN
 SELECT CASE WHEN NOT EXISTS(SELECT 1 FROM repair_invariants WHERE id=NEW.invariant_id AND project_id=NEW.project_id)
   THEN RAISE(ABORT,'repair authority project mismatch') END;
END;
CREATE TRIGGER repair_finding_scope_before_insert BEFORE INSERT ON repair_findings BEGIN
 SELECT CASE WHEN NOT EXISTS(SELECT 1 FROM repair_epochs e JOIN repair_invariants i ON i.id=NEW.invariant_id AND i.project_id=e.project_id WHERE e.id=NEW.epoch_id)
   THEN RAISE(ABORT,'repair finding project mismatch') END;
 SELECT CASE WHEN NEW.recurrence_of_id IS NOT NULL AND NOT EXISTS(SELECT 1 FROM repair_findings old JOIN repair_epochs oe ON oe.id=old.epoch_id JOIN repair_epochs ne ON ne.id=NEW.epoch_id WHERE old.id=NEW.recurrence_of_id AND (SELECT d.to_disposition FROM repair_finding_dispositions d WHERE d.finding_id=old.id ORDER BY d.sequence DESC LIMIT 1)<>'open' AND oe.project_id=ne.project_id)
   THEN RAISE(ABORT,'repair finding recurrence mismatch') END;
 SELECT CASE WHEN NEW.duplicate_of_id IS NOT NULL AND NOT EXISTS(SELECT 1 FROM repair_findings old JOIN repair_epochs oe ON oe.id=old.epoch_id JOIN repair_epochs ne ON ne.id=NEW.epoch_id WHERE old.id=NEW.duplicate_of_id AND oe.project_id=ne.project_id)
   THEN RAISE(ABORT,'repair finding duplicate mismatch') END;
END;
CREATE TRIGGER repair_finding_authority_scope_before_insert BEFORE INSERT ON repair_finding_authority BEGIN
 SELECT CASE WHEN NOT EXISTS(SELECT 1 FROM repair_findings f JOIN repair_epochs e ON e.id=f.epoch_id JOIN repair_authority_items a ON a.id=NEW.authority_item_id AND a.project_id=e.project_id WHERE f.id=NEW.finding_id)
   THEN RAISE(ABORT,'repair finding authority project mismatch') END;
END;
CREATE TRIGGER repair_dependency_scope_before_insert BEFORE INSERT ON repair_finding_dependencies BEGIN
 SELECT CASE WHEN NOT EXISTS(SELECT 1 FROM repair_findings p JOIN repair_epochs pe ON pe.id=p.epoch_id JOIN repair_findings s ON s.id=NEW.successor_finding_id JOIN repair_epochs se ON se.id=s.epoch_id WHERE p.id=NEW.predecessor_finding_id AND pe.project_id=se.project_id)
   THEN RAISE(ABORT,'repair dependency project mismatch') END;
END;
CREATE TRIGGER repair_patch_finding_scope_before_insert BEFORE INSERT ON repair_patch_findings BEGIN
 SELECT CASE WHEN NOT EXISTS(SELECT 1 FROM repair_patch_proposals p JOIN repair_findings f ON f.id=NEW.finding_id WHERE p.id=NEW.patch_proposal_id AND p.epoch_id=f.epoch_id)
   THEN RAISE(ABORT,'repair patch finding epoch mismatch') END;
END;
CREATE TRIGGER repair_staged_patch_scope_before_insert BEFORE INSERT ON repair_staged_revisions WHEN NEW.patch_proposal_id IS NOT NULL BEGIN
 SELECT CASE WHEN NOT EXISTS(SELECT 1 FROM repair_patch_proposals p WHERE p.id=NEW.patch_proposal_id AND p.epoch_id=NEW.epoch_id)
   THEN RAISE(ABORT,'repair staged patch epoch mismatch') END;
END;
CREATE TRIGGER repair_finding_disposition_scope_before_insert BEFORE INSERT ON repair_finding_dispositions WHEN NEW.sequence>1 AND NEW.from_disposition='open' BEGIN
 SELECT CASE WHEN NOT EXISTS(SELECT 1 FROM repair_findings f JOIN repair_patch_proposals p ON p.id=NEW.patch_proposal_id AND p.epoch_id=f.epoch_id JOIN repair_patch_findings pf ON pf.patch_proposal_id=p.id AND pf.finding_id=f.id JOIN repair_staged_revisions s ON s.patch_proposal_id=p.id JOIN repair_gate_results g ON g.id=NEW.gate_result_id AND g.epoch_id=f.epoch_id AND g.candidate_sha256=s.content_sha256 WHERE f.id=NEW.finding_id AND g.passed=1 AND g.gate_level=4)
   THEN RAISE(ABORT,'repair finding disposition evidence mismatch') END;
END;
CREATE TRIGGER repair_staged_status_scope_before_insert BEFORE INSERT ON repair_staged_revision_status_history WHEN NEW.sequence>1 AND NEW.to_status IN ('integrated','cleared') BEGIN
 SELECT CASE WHEN NOT EXISTS(SELECT 1 FROM repair_staged_revisions s JOIN repair_gate_results g ON g.id=NEW.gate_result_id AND g.epoch_id=s.epoch_id AND g.candidate_sha256=s.content_sha256 WHERE s.id=NEW.staged_revision_id AND g.passed=1 AND ((NEW.from_status='candidate' AND NEW.to_status='integrated' AND g.gate_level=6 AND EXISTS(SELECT 1 FROM repair_gate_results prerequisite WHERE prerequisite.epoch_id=s.epoch_id AND prerequisite.candidate_sha256=s.content_sha256 AND prerequisite.gate_level=5 AND prerequisite.passed=1)) OR (NEW.from_status='integrated' AND NEW.to_status='cleared' AND g.gate_level=8 AND EXISTS(SELECT 1 FROM repair_gate_results prerequisite WHERE prerequisite.epoch_id=s.epoch_id AND prerequisite.candidate_sha256=s.content_sha256 AND prerequisite.gate_level=7 AND prerequisite.passed=1))))
   THEN RAISE(ABORT,'repair staged status evidence mismatch') END;
END;
CREATE TRIGGER repair_gate_review_scope_before_insert BEFORE INSERT ON repair_gate_results WHEN NEW.gate_level=9 BEGIN
 SELECT CASE WHEN NOT EXISTS(SELECT 1 FROM repair_epoch_reviews r WHERE r.id=NEW.review_id AND r.epoch_id=NEW.epoch_id AND r.candidate_sha256=NEW.candidate_sha256 AND r.response_sha256=NEW.result_sha256 AND r.sealed=1 AND ((r.status='cleared' AND NEW.passed=1) OR (r.status='blocked' AND NEW.passed=0)))
   THEN RAISE(ABORT,'repair level-9 review mismatch') END;
END;
CREATE TRIGGER repair_group_finding_scope_before_insert BEFORE INSERT ON repair_group_findings BEGIN
 SELECT CASE WHEN NOT EXISTS(SELECT 1 FROM repair_groups g JOIN repair_findings f ON f.id=NEW.finding_id WHERE g.id=NEW.group_id AND g.epoch_id=NEW.epoch_id AND f.epoch_id=NEW.epoch_id)
   THEN RAISE(ABORT,'repair group finding epoch mismatch') END;
END;
CREATE TRIGGER repair_group_dependency_scope_before_insert BEFORE INSERT ON repair_group_dependencies BEGIN
 SELECT CASE WHEN NOT EXISTS(SELECT 1 FROM repair_groups p JOIN repair_groups s ON s.id=NEW.successor_group_id WHERE p.id=NEW.predecessor_group_id AND p.epoch_id=s.epoch_id)
   THEN RAISE(ABORT,'repair group dependency epoch mismatch') END;
END;
CREATE TRIGGER repair_group_surface_scope_before_insert BEFORE INSERT ON repair_group_surfaces BEGIN
 SELECT CASE WHEN NOT EXISTS(SELECT 1 FROM repair_groups g JOIN repair_epochs e ON e.id=g.epoch_id JOIN repair_canonical_surfaces s ON s.id=NEW.surface_id AND s.project_id=e.project_id WHERE g.id=NEW.group_id)
   THEN RAISE(ABORT,'repair group surface project mismatch') END;
END;
CREATE TRIGGER repair_lease_scope_before_insert BEFORE INSERT ON repair_mutation_leases BEGIN
 SELECT CASE WHEN NOT EXISTS(SELECT 1 FROM repair_groups g JOIN repair_group_attempts a ON a.id=NEW.attempt_id AND a.group_id=g.id WHERE g.id=NEW.group_id AND g.epoch_id=NEW.epoch_id AND a.state='running')
   THEN RAISE(ABORT,'repair lease ownership mismatch') END;
END;
CREATE TRIGGER repair_lease_surface_conflict_before_insert BEFORE INSERT ON repair_mutation_lease_surfaces BEGIN
 SELECT CASE WHEN EXISTS(SELECT 1 FROM repair_mutation_lease_surfaces held_surface JOIN repair_mutation_leases held ON held.id=held_surface.lease_id JOIN repair_mutation_leases requested ON requested.id=NEW.lease_id
   WHERE held.id<>requested.id AND held.epoch_id=requested.epoch_id AND held.released_at_unix_micros IS NULL AND held.expires_at_unix_micros>requested.created_at_unix_micros
     AND held_surface.surface_id=NEW.surface_id AND (held_surface.access='write' OR NEW.access='write'))
   THEN RAISE(ABORT,'repair mutation lease conflict') END;
END;
CREATE TRIGGER repair_lease_update_guard BEFORE UPDATE ON repair_mutation_leases BEGIN
 SELECT CASE WHEN OLD.id<>NEW.id OR OLD.epoch_id<>NEW.epoch_id OR OLD.group_id<>NEW.group_id OR OLD.attempt_id<>NEW.attempt_id OR OLD.surface_manifest_sha256<>NEW.surface_manifest_sha256 OR OLD.provenance_sha256<>NEW.provenance_sha256 OR OLD.created_at_unix_micros<>NEW.created_at_unix_micros OR NOT (
   (OLD.released_at_unix_micros IS NULL AND NEW.released_at_unix_micros IS NULL AND NEW.expires_at_unix_micros>OLD.expires_at_unix_micros) OR
   (OLD.released_at_unix_micros IS NULL AND NEW.released_at_unix_micros IS NOT NULL AND NEW.expires_at_unix_micros=OLD.expires_at_unix_micros))
   THEN RAISE(ABORT,'invalid repair lease transition') END;
END;

CREATE TRIGGER repair_epoch_transition_before_update BEFORE UPDATE ON repair_epochs BEGIN
 SELECT CASE WHEN NOT ((OLD.state='epoch-open' AND NEW.state='patching') OR (OLD.state='patching' AND NEW.state='integrating') OR
   (OLD.state='integrating' AND NEW.state='reviewing') OR (OLD.state='reviewing' AND NEW.state IN ('patching','promotable')) OR
   (OLD.state IN ('epoch-open','patching','integrating','reviewing') AND NEW.state='needs-replan') OR
   (OLD.state='needs-replan' AND NEW.state='patching') OR (OLD.state='promotable' AND NEW.state IN ('promoted','stale-frontier')))
   OR OLD.id<>NEW.id OR OLD.project_id<>NEW.project_id OR OLD.task_id<>NEW.task_id OR OLD.run_id<>NEW.run_id OR OLD.graph_id<>NEW.graph_id OR
   OLD.frontier_revision<>NEW.frontier_revision OR OLD.expected_frontier_sha256<>NEW.expected_frontier_sha256 OR OLD.initial_candidate_sha256<>NEW.initial_candidate_sha256 OR
   coalesce(OLD.authority_manifest_id,'')<>coalesce(NEW.authority_manifest_id,'') OR coalesce(OLD.authority_manifest_sha256,'')<>coalesce(NEW.authority_manifest_sha256,'') OR
   coalesce(OLD.must_manifest_sha256,'')<>coalesce(NEW.must_manifest_sha256,'') OR coalesce(OLD.good_manifest_sha256,'')<>coalesce(NEW.good_manifest_sha256,'') OR
   coalesce(OLD.preference_manifest_sha256,'')<>coalesce(NEW.preference_manifest_sha256,'') OR coalesce(OLD.memory_snapshot_sha256,'')<>coalesce(NEW.memory_snapshot_sha256,'') OR
   coalesce(OLD.shape_snapshot_sha256,'')<>coalesce(NEW.shape_snapshot_sha256,'') OR coalesce(OLD.oracle_manifest_sha256,'')<>coalesce(NEW.oracle_manifest_sha256,'') OR
   (coalesce(OLD.final_revision_id,'')<>coalesce(NEW.final_revision_id,'') AND NOT (OLD.state='promotable' AND NEW.state='promoted' AND OLD.final_revision_id IS NULL AND NEW.final_revision_id IS NOT NULL))
   THEN RAISE(ABORT,'invalid repair epoch transition') END;
END;
CREATE TRIGGER repair_epoch_no_delete BEFORE DELETE ON repair_epochs BEGIN SELECT RAISE(ABORT,'repair epochs are immutable history'); END;

CREATE TRIGGER repair_authority_transition_before_update BEFORE UPDATE ON repair_authority_items BEGIN
 SELECT CASE WHEN OLD.kind<>'good' OR NOT ((OLD.status='provisional' AND NEW.status='committed') OR (OLD.status='committed' AND NEW.status IN ('superseded','invalid')))
   OR OLD.id<>NEW.id OR OLD.project_id<>NEW.project_id OR OLD.invariant_id<>NEW.invariant_id OR OLD.kind<>NEW.kind OR OLD.source<>NEW.source OR OLD.recorded_by<>NEW.recorded_by OR
   OLD.source_revision_sha256<>NEW.source_revision_sha256 OR coalesce(OLD.oracle_sha256,'')<>coalesce(NEW.oracle_sha256,'') OR OLD.authority_sha256<>NEW.authority_sha256 OR OLD.provenance_sha256<>NEW.provenance_sha256
   THEN RAISE(ABORT,'invalid GOOD lifecycle transition') END;
END;
CREATE TRIGGER repair_authority_no_delete BEFORE DELETE ON repair_authority_items BEGIN SELECT RAISE(ABORT,'authority items are immutable history'); END;

CREATE TRIGGER repair_group_transition_before_update BEFORE UPDATE ON repair_groups BEGIN
 SELECT CASE WHEN NOT ((OLD.state='pending' AND NEW.state='ready') OR (OLD.state='ready' AND NEW.state='running') OR
   (OLD.state='running' AND NEW.state IN ('patched','retryable-failed','needs-replan','blocked')) OR
   (OLD.state='patched' AND NEW.state IN ('validating','needs-replan')) OR
   (OLD.state='validating' AND NEW.state IN ('complete','retryable-failed','needs-replan','blocked')) OR
   (OLD.state='retryable-failed' AND NEW.state='ready') OR (OLD.state='needs-replan' AND NEW.state='pending'))
   OR OLD.id<>NEW.id OR OLD.epoch_id<>NEW.epoch_id OR OLD.stable_key_sha256<>NEW.stable_key_sha256 OR OLD.base_candidate_sha256<>NEW.base_candidate_sha256 OR
   OLD.scheduled_read_sha256<>NEW.scheduled_read_sha256 OR OLD.scheduled_write_sha256<>NEW.scheduled_write_sha256 OR OLD.forbidden_write_sha256<>NEW.forbidden_write_sha256 OR
   OLD.patch_budget_sha256<>NEW.patch_budget_sha256 OR OLD.provenance_sha256<>NEW.provenance_sha256 OR NEW.revision<>OLD.revision+1
   THEN RAISE(ABORT,'invalid repair group transition') END;
 SELECT CASE WHEN NEW.state='complete' AND ((SELECT count(*) FROM (SELECT 0 level UNION ALL SELECT 1 UNION ALL SELECT 2 UNION ALL SELECT 3 UNION ALL SELECT 4) required
   WHERE NOT EXISTS(SELECT 1 FROM repair_gate_results gate WHERE gate.group_id=NEW.id AND gate.gate_level=required.level AND gate.passed=1))<>0 OR
   EXISTS(SELECT 1 FROM repair_group_findings gf JOIN repair_findings f ON f.id=gf.finding_id WHERE gf.group_id=NEW.id AND
     (SELECT d.to_disposition FROM repair_finding_dispositions d WHERE d.finding_id=f.id ORDER BY d.sequence DESC LIMIT 1) NOT IN ('resolved','staged-closed')))
   THEN RAISE(ABORT,'repair group completion evidence missing') END;
END;
CREATE TRIGGER repair_group_no_delete BEFORE DELETE ON repair_groups BEGIN SELECT RAISE(ABORT,'repair groups are durable'); END;
CREATE TRIGGER repair_batches_no_update BEFORE UPDATE ON repair_batches BEGIN SELECT RAISE(ABORT,'repair batches are immutable'); END;
CREATE TRIGGER repair_batches_no_delete BEFORE DELETE ON repair_batches BEGIN SELECT RAISE(ABORT,'repair batches are immutable'); END;
CREATE TRIGGER repair_batch_findings_no_update BEFORE UPDATE ON repair_batch_findings BEGIN SELECT RAISE(ABORT,'repair batch findings are immutable'); END;
CREATE TRIGGER repair_batch_findings_no_delete BEFORE DELETE ON repair_batch_findings BEGIN SELECT RAISE(ABORT,'repair batch findings are immutable'); END;
CREATE TRIGGER repair_batch_groups_no_update BEFORE UPDATE ON repair_batch_groups BEGIN SELECT RAISE(ABORT,'repair batch groups are immutable'); END;
CREATE TRIGGER repair_batch_groups_no_delete BEFORE DELETE ON repair_batch_groups BEGIN SELECT RAISE(ABORT,'repair batch groups are immutable'); END;
CREATE TRIGGER repair_batch_contexts_no_update BEFORE UPDATE ON repair_batch_contexts BEGIN SELECT RAISE(ABORT,'repair batch context is immutable'); END;
CREATE TRIGGER repair_batch_contexts_no_delete BEFORE DELETE ON repair_batch_contexts BEGIN SELECT RAISE(ABORT,'repair batch context is immutable'); END;
CREATE TRIGGER repair_batch_finding_contexts_no_update BEFORE UPDATE ON repair_batch_finding_contexts BEGIN SELECT RAISE(ABORT,'repair batch finding context is immutable'); END;
CREATE TRIGGER repair_batch_finding_contexts_no_delete BEFORE DELETE ON repair_batch_finding_contexts BEGIN SELECT RAISE(ABORT,'repair batch finding context is immutable'); END;
CREATE TRIGGER repair_attempt_transition_before_update BEFORE UPDATE ON repair_group_attempts BEGIN
 SELECT CASE WHEN NOT ((OLD.state='running' AND NEW.state IN ('result-persisted','retryable','failed')) OR (OLD.state='result-persisted' AND NEW.state='consumed')) OR
   OLD.id<>NEW.id OR OLD.group_id<>NEW.group_id OR OLD.attempt<>NEW.attempt OR OLD.idempotency_key<>NEW.idempotency_key OR OLD.base_candidate_sha256<>NEW.base_candidate_sha256 OR
   OLD.context_sha256<>NEW.context_sha256 OR OLD.authority_manifest_sha256<>NEW.authority_manifest_sha256 OR OLD.provenance_sha256<>NEW.provenance_sha256
   THEN RAISE(ABORT,'invalid repair attempt transition') END;
END;
CREATE TRIGGER repair_attempt_no_delete BEFORE DELETE ON repair_group_attempts BEGIN SELECT RAISE(ABORT,'repair attempts are durable'); END;

CREATE TRIGGER repair_invariants_immutable BEFORE UPDATE ON repair_invariants BEGIN SELECT RAISE(ABORT,'repair invariant is immutable'); END;
CREATE TRIGGER repair_invariants_no_delete BEFORE DELETE ON repair_invariants BEGIN SELECT RAISE(ABORT,'repair invariant is immutable'); END;
CREATE TRIGGER repair_findings_immutable BEFORE UPDATE ON repair_findings BEGIN SELECT RAISE(ABORT,'repair finding is immutable'); END;
CREATE TRIGGER repair_findings_no_delete BEFORE DELETE ON repair_findings BEGIN SELECT RAISE(ABORT,'repair finding is immutable'); END;
CREATE TRIGGER repair_canonical_authority_bootstraps_immutable BEFORE UPDATE ON repair_canonical_authority_bootstraps BEGIN SELECT RAISE(ABORT,'canonical authority bootstrap is immutable'); END;
CREATE TRIGGER repair_canonical_authority_bootstraps_no_delete BEFORE DELETE ON repair_canonical_authority_bootstraps BEGIN SELECT RAISE(ABORT,'canonical authority bootstrap is immutable'); END;
CREATE TRIGGER repair_canonical_finding_surfaces_immutable BEFORE UPDATE ON repair_canonical_finding_surfaces BEGIN SELECT RAISE(ABORT,'repair finding surface is immutable'); END;
CREATE TRIGGER repair_canonical_finding_surfaces_no_delete BEFORE DELETE ON repair_canonical_finding_surfaces BEGIN SELECT RAISE(ABORT,'repair finding surface is immutable'); END;
CREATE TRIGGER repair_planning_candidate_payloads_immutable BEFORE UPDATE ON repair_planning_candidate_payloads BEGIN SELECT RAISE(ABORT,'repair planning candidate payload is immutable'); END;
CREATE TRIGGER repair_planning_candidate_payloads_no_delete BEFORE DELETE ON repair_planning_candidate_payloads BEGIN SELECT RAISE(ABORT,'repair planning candidate payload is immutable'); END;
CREATE TRIGGER repair_planning_turn_bindings_no_update BEFORE UPDATE ON repair_planning_turn_bindings BEGIN SELECT RAISE(ABORT,'repair planning turn binding is immutable'); END;
CREATE TRIGGER repair_planning_turn_bindings_no_delete BEFORE DELETE ON repair_planning_turn_bindings BEGIN SELECT RAISE(ABORT,'repair planning turn binding is immutable'); END;
CREATE TRIGGER repair_planning_turn_outputs_no_update BEFORE UPDATE ON repair_planning_turn_outputs BEGIN SELECT RAISE(ABORT,'repair planning turn output is immutable'); END;
CREATE TRIGGER repair_planning_turn_outputs_no_delete BEFORE DELETE ON repair_planning_turn_outputs BEGIN SELECT RAISE(ABORT,'repair planning turn output is immutable'); END;
CREATE TRIGGER repair_mutation_lease_renewals_immutable BEFORE UPDATE ON repair_mutation_lease_renewals BEGIN SELECT RAISE(ABORT,'repair lease renewal is immutable'); END;
CREATE TRIGGER repair_mutation_lease_renewals_no_delete BEFORE DELETE ON repair_mutation_lease_renewals BEGIN SELECT RAISE(ABORT,'repair lease renewal is immutable'); END;
CREATE TRIGGER repair_group_base_revisions_immutable BEFORE UPDATE ON repair_group_base_revisions BEGIN SELECT RAISE(ABORT,'repair group base revision is immutable'); END;
CREATE TRIGGER repair_group_base_revisions_no_delete BEFORE DELETE ON repair_group_base_revisions BEGIN SELECT RAISE(ABORT,'repair group base revision is immutable'); END;
CREATE TRIGGER repair_patches_immutable BEFORE UPDATE ON repair_patch_proposals BEGIN SELECT RAISE(ABORT,'repair patch is immutable'); END;
CREATE TRIGGER repair_patches_no_delete BEFORE DELETE ON repair_patch_proposals BEGIN SELECT RAISE(ABORT,'repair patch is immutable'); END;
CREATE TRIGGER repair_staged_immutable BEFORE UPDATE ON repair_staged_revisions BEGIN SELECT RAISE(ABORT,'staged revision is immutable'); END;
CREATE TRIGGER repair_staged_no_delete BEFORE DELETE ON repair_staged_revisions BEGIN SELECT RAISE(ABORT,'staged revision is immutable'); END;
CREATE TRIGGER repair_gate_immutable BEFORE UPDATE ON repair_gate_results BEGIN SELECT RAISE(ABORT,'repair gate result is immutable'); END;
CREATE TRIGGER repair_gate_no_delete BEFORE DELETE ON repair_gate_results BEGIN SELECT RAISE(ABORT,'repair gate result is immutable'); END;
CREATE TRIGGER repair_review_immutable BEFORE UPDATE ON repair_epoch_reviews BEGIN SELECT RAISE(ABORT,'repair epoch review is immutable'); END;
CREATE TRIGGER repair_review_no_delete BEFORE DELETE ON repair_epoch_reviews BEGIN SELECT RAISE(ABORT,'repair epoch review is immutable'); END;
CREATE TRIGGER repair_review_payload_no_update BEFORE UPDATE ON repair_epoch_review_payloads BEGIN SELECT RAISE(ABORT,'repair epoch review payload is immutable'); END;
CREATE TRIGGER repair_review_payload_no_delete BEFORE DELETE ON repair_epoch_review_payloads BEGIN SELECT RAISE(ABORT,'repair epoch review payload is immutable'); END;
CREATE TRIGGER repair_promotion_immutable BEFORE UPDATE ON repair_promotions BEGIN SELECT RAISE(ABORT,'repair promotion is immutable'); END;
CREATE TRIGGER repair_promotion_no_delete BEFORE DELETE ON repair_promotions BEGIN SELECT RAISE(ABORT,'repair promotion is immutable'); END;
CREATE TRIGGER repair_promotion_turns_no_update BEFORE UPDATE ON repair_promotion_turns BEGIN SELECT RAISE(ABORT,'repair promotion turns are immutable'); END;
CREATE TRIGGER repair_promotion_turns_no_delete BEFORE DELETE ON repair_promotion_turns BEGIN SELECT RAISE(ABORT,'repair promotion turns are immutable'); END;
CREATE TRIGGER repair_barrier_no_update BEFORE UPDATE ON repair_candidate_barriers BEGIN SELECT RAISE(ABORT,'repair candidate barriers are immutable'); END;
CREATE TRIGGER repair_barrier_no_delete BEFORE DELETE ON repair_candidate_barriers BEGIN SELECT RAISE(ABORT,'repair candidate barriers are immutable'); END;

CREATE TRIGGER repair_epoch_history_no_update BEFORE UPDATE ON repair_epoch_state_history BEGIN SELECT RAISE(ABORT,'repair epoch history is append-only'); END;
CREATE TRIGGER repair_epoch_history_no_delete BEFORE DELETE ON repair_epoch_state_history BEGIN SELECT RAISE(ABORT,'repair epoch history is append-only'); END;
CREATE TRIGGER repair_authority_surfaces_no_update BEFORE UPDATE ON repair_authority_surfaces BEGIN SELECT RAISE(ABORT,'repair authority surfaces are append-only'); END;
CREATE TRIGGER repair_authority_surfaces_no_delete BEFORE DELETE ON repair_authority_surfaces BEGIN SELECT RAISE(ABORT,'repair authority surfaces are append-only'); END;
CREATE TRIGGER repair_authority_history_no_update BEFORE UPDATE ON repair_authority_status_history BEGIN SELECT RAISE(ABORT,'repair authority history is append-only'); END;
CREATE TRIGGER repair_authority_history_no_delete BEFORE DELETE ON repair_authority_status_history BEGIN SELECT RAISE(ABORT,'repair authority history is append-only'); END;
CREATE TRIGGER repair_finding_authority_no_update BEFORE UPDATE ON repair_finding_authority BEGIN SELECT RAISE(ABORT,'repair finding authority is append-only'); END;
CREATE TRIGGER repair_finding_authority_no_delete BEFORE DELETE ON repair_finding_authority BEGIN SELECT RAISE(ABORT,'repair finding authority is append-only'); END;
CREATE TRIGGER repair_finding_surfaces_no_update BEFORE UPDATE ON repair_finding_surfaces BEGIN SELECT RAISE(ABORT,'repair finding surfaces are append-only'); END;
CREATE TRIGGER repair_finding_surfaces_no_delete BEFORE DELETE ON repair_finding_surfaces BEGIN SELECT RAISE(ABORT,'repair finding surfaces are append-only'); END;
CREATE TRIGGER repair_finding_dependencies_no_update BEFORE UPDATE ON repair_finding_dependencies BEGIN SELECT RAISE(ABORT,'repair finding dependencies are append-only'); END;
CREATE TRIGGER repair_finding_dependencies_no_delete BEFORE DELETE ON repair_finding_dependencies BEGIN SELECT RAISE(ABORT,'repair finding dependencies are append-only'); END;
CREATE TRIGGER repair_patch_findings_no_update BEFORE UPDATE ON repair_patch_findings BEGIN SELECT RAISE(ABORT,'repair patch findings are append-only'); END;
CREATE TRIGGER repair_patch_findings_no_delete BEFORE DELETE ON repair_patch_findings BEGIN SELECT RAISE(ABORT,'repair patch findings are append-only'); END;
CREATE TRIGGER repair_finding_dispositions_no_update BEFORE UPDATE ON repair_finding_dispositions BEGIN SELECT RAISE(ABORT,'repair finding dispositions are append-only'); END;
CREATE TRIGGER repair_finding_dispositions_no_delete BEFORE DELETE ON repair_finding_dispositions BEGIN SELECT RAISE(ABORT,'repair finding dispositions are append-only'); END;
CREATE TRIGGER repair_staged_status_no_update BEFORE UPDATE ON repair_staged_revision_status_history BEGIN SELECT RAISE(ABORT,'repair staged status history is append-only'); END;
CREATE TRIGGER repair_staged_status_no_delete BEFORE DELETE ON repair_staged_revision_status_history BEGIN SELECT RAISE(ABORT,'repair staged status history is append-only'); END;
CREATE TRIGGER repair_manifest_no_update BEFORE UPDATE ON repair_authority_manifests BEGIN SELECT RAISE(ABORT,'repair authority manifests are immutable'); END;
CREATE TRIGGER repair_manifest_no_delete BEFORE DELETE ON repair_authority_manifests BEGIN SELECT RAISE(ABORT,'repair authority manifests are immutable'); END;
CREATE TRIGGER repair_manifest_items_no_update BEFORE UPDATE ON repair_authority_manifest_items BEGIN SELECT RAISE(ABORT,'repair authority manifest items are immutable'); END;
CREATE TRIGGER repair_manifest_items_no_delete BEFORE DELETE ON repair_authority_manifest_items BEGIN SELECT RAISE(ABORT,'repair authority manifest items are immutable'); END;
CREATE TRIGGER repair_surfaces_no_update BEFORE UPDATE ON repair_canonical_surfaces BEGIN SELECT RAISE(ABORT,'repair canonical surfaces are immutable'); END;
CREATE TRIGGER repair_surfaces_no_delete BEFORE DELETE ON repair_canonical_surfaces BEGIN SELECT RAISE(ABORT,'repair canonical surfaces are immutable'); END;
CREATE TRIGGER repair_surface_dependencies_no_update BEFORE UPDATE ON repair_surface_dependencies BEGIN SELECT RAISE(ABORT,'repair surface dependencies are immutable'); END;
CREATE TRIGGER repair_surface_dependencies_no_delete BEFORE DELETE ON repair_surface_dependencies BEGIN SELECT RAISE(ABORT,'repair surface dependencies are immutable'); END;
CREATE TRIGGER repair_group_findings_no_update BEFORE UPDATE ON repair_group_findings BEGIN SELECT RAISE(ABORT,'repair group findings are immutable'); END;
CREATE TRIGGER repair_group_findings_no_delete BEFORE DELETE ON repair_group_findings BEGIN SELECT RAISE(ABORT,'repair group findings are immutable'); END;
CREATE TRIGGER repair_group_dependencies_no_update BEFORE UPDATE ON repair_group_dependencies BEGIN SELECT RAISE(ABORT,'repair group dependencies are immutable'); END;
CREATE TRIGGER repair_group_dependencies_no_delete BEFORE DELETE ON repair_group_dependencies BEGIN SELECT RAISE(ABORT,'repair group dependencies are immutable'); END;
CREATE TRIGGER repair_group_surfaces_no_update BEFORE UPDATE ON repair_group_surfaces BEGIN SELECT RAISE(ABORT,'repair group surfaces are immutable'); END;
CREATE TRIGGER repair_group_surfaces_no_delete BEFORE DELETE ON repair_group_surfaces BEGIN SELECT RAISE(ABORT,'repair group surfaces are immutable'); END;
CREATE TRIGGER repair_group_history_no_update BEFORE UPDATE ON repair_group_state_history BEGIN SELECT RAISE(ABORT,'repair group history is append-only'); END;
CREATE TRIGGER repair_group_history_no_delete BEFORE DELETE ON repair_group_state_history BEGIN SELECT RAISE(ABORT,'repair group history is append-only'); END;
CREATE TRIGGER repair_attempt_history_no_update BEFORE UPDATE ON repair_attempt_state_history BEGIN SELECT RAISE(ABORT,'repair attempt history is append-only'); END;
CREATE TRIGGER repair_attempt_history_no_delete BEFORE DELETE ON repair_attempt_state_history BEGIN SELECT RAISE(ABORT,'repair attempt history is append-only'); END;
CREATE TRIGGER repair_lease_no_delete BEFORE DELETE ON repair_mutation_leases BEGIN SELECT RAISE(ABORT,'repair mutation leases are durable'); END;
CREATE TRIGGER repair_lease_surfaces_no_update BEFORE UPDATE ON repair_mutation_lease_surfaces BEGIN SELECT RAISE(ABORT,'repair lease surfaces are immutable'); END;
CREATE TRIGGER repair_lease_surfaces_no_delete BEFORE DELETE ON repair_mutation_lease_surfaces BEGIN SELECT RAISE(ABORT,'repair lease surfaces are immutable'); END;
CREATE TRIGGER repair_integrations_no_update BEFORE UPDATE ON repair_stage_integrations BEGIN SELECT RAISE(ABORT,'repair integrations are immutable'); END;
CREATE TRIGGER repair_integrations_no_delete BEFORE DELETE ON repair_stage_integrations BEGIN SELECT RAISE(ABORT,'repair integrations are immutable'); END;
CREATE TRIGGER repair_integration_inputs_no_update BEFORE UPDATE ON repair_stage_integration_inputs BEGIN SELECT RAISE(ABORT,'repair integration inputs are immutable'); END;
CREATE TRIGGER repair_integration_inputs_no_delete BEFORE DELETE ON repair_stage_integration_inputs BEGIN SELECT RAISE(ABORT,'repair integration inputs are immutable'); END;
