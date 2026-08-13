-- Distinguish provider inference from trusted, locally recomputable planning
-- derivations. Legacy rows were provider-dispatched under the original schema.
ALTER TABLE planning_phase_turns ADD COLUMN turn_source TEXT NOT NULL DEFAULT 'provider'
    CHECK (turn_source IN ('provider', 'coordinator-derivation'));
ALTER TABLE planning_phase_turns ADD COLUMN derivation_rule_id TEXT;
ALTER TABLE planning_phase_turns ADD COLUMN derivation_rule_version TEXT;

CREATE TRIGGER planning_phase_turn_source_insert_guard
BEFORE INSERT ON planning_phase_turns
WHEN (NEW.turn_source = 'provider' AND (NEW.derivation_rule_id IS NOT NULL OR NEW.derivation_rule_version IS NOT NULL))
  OR (NEW.turn_source = 'coordinator-derivation' AND
      (NEW.model_identifier <> 'codeflux-coordinator'
       OR NEW.producer_provider <> 'deterministic-local'
       OR NEW.derivation_rule_id IS NULL OR NEW.derivation_rule_version IS NULL))
BEGIN
    SELECT RAISE(ABORT, 'planning turn source provenance mismatch');
END;

CREATE TRIGGER planning_phase_turn_source_immutable
BEFORE UPDATE OF turn_source, derivation_rule_id, derivation_rule_version,
                 model_identifier, producer_provider, producer_lineage, producer_rank
ON planning_phase_turns
BEGIN
    SELECT RAISE(ABORT, 'planning turn source provenance is immutable');
END;
