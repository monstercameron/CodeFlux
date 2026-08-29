-- A promotable epoch whose sealed candidate is superseded before promotion
-- (rung 100 r18: the fold re-integrated under a corrected host rule and
-- produced a fresh candidate hash) returns to reviewing so the fresh
-- candidate can earn its own clearance. Mirrors the domain state machine's
-- promotable -> reviewing transition (CL-20260828-046); everything else in
-- the trigger is unchanged.
DROP TRIGGER repair_epoch_transition_before_update;
CREATE TRIGGER repair_epoch_transition_before_update BEFORE UPDATE ON repair_epochs BEGIN
 SELECT CASE WHEN NOT ((OLD.state='epoch-open' AND NEW.state='patching') OR (OLD.state='patching' AND NEW.state='integrating') OR
   (OLD.state='integrating' AND NEW.state='reviewing') OR (OLD.state='reviewing' AND NEW.state IN ('patching','promotable')) OR
   (OLD.state IN ('epoch-open','patching','integrating','reviewing') AND NEW.state='needs-replan') OR
   (OLD.state='needs-replan' AND NEW.state='patching') OR (OLD.state='promotable' AND NEW.state IN ('promoted','stale-frontier','reviewing')))
   OR OLD.id<>NEW.id OR OLD.project_id<>NEW.project_id OR OLD.task_id<>NEW.task_id OR OLD.run_id<>NEW.run_id OR OLD.graph_id<>NEW.graph_id OR
   OLD.frontier_revision<>NEW.frontier_revision OR OLD.expected_frontier_sha256<>NEW.expected_frontier_sha256 OR OLD.initial_candidate_sha256<>NEW.initial_candidate_sha256 OR
   coalesce(OLD.authority_manifest_id,'')<>coalesce(NEW.authority_manifest_id,'') OR coalesce(OLD.authority_manifest_sha256,'')<>coalesce(NEW.authority_manifest_sha256,'') OR
   coalesce(OLD.must_manifest_sha256,'')<>coalesce(NEW.must_manifest_sha256,'') OR coalesce(OLD.good_manifest_sha256,'')<>coalesce(NEW.good_manifest_sha256,'') OR
   coalesce(OLD.preference_manifest_sha256,'')<>coalesce(NEW.preference_manifest_sha256,'') OR coalesce(OLD.memory_snapshot_sha256,'')<>coalesce(NEW.memory_snapshot_sha256,'') OR
   coalesce(OLD.shape_snapshot_sha256,'')<>coalesce(NEW.shape_snapshot_sha256,'') OR coalesce(OLD.oracle_manifest_sha256,'')<>coalesce(NEW.oracle_manifest_sha256,'') OR
   (coalesce(OLD.final_revision_id,'')<>coalesce(NEW.final_revision_id,'') AND NOT (OLD.state='promotable' AND NEW.state='promoted' AND OLD.final_revision_id IS NULL AND NEW.final_revision_id IS NOT NULL))
   THEN RAISE(ABORT,'invalid repair epoch transition') END;
END;
