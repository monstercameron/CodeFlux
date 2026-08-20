-- Persist the FULL exact fingerprint beside its hash, so a resumed run can run
-- the retrieval pre-work gate with the same fingerprint the original run used.
--
-- WHY, measured across eight live rung-144 runs. `RunPreWorkGate` is called
-- from `TaskPreflightService` at TASK START. The ladder resumes an already
-- compiled graph, which re-enters an existing task and never re-runs task
-- preflight, so the gate never runs again: `memory_retrieval_queries` stayed at
-- 1 across all eight runs -- the single query the original run recorded, before
-- any fact existed. Memory could mint validated, discoverable facts and no
-- later attempt could ever see them.
--
-- The gate needs `fingerprint.ExactFingerprint`, and only the schema version
-- and hash were stored. Re-deriving it inside the run would duplicate task
-- preflight's derivation, and a fingerprint that came out even slightly
-- different would silently change what is eligible for a run already in
-- flight -- so the value is stored rather than recomputed.
--
-- ADD COLUMN, not a rebuild: this table has an immutability trigger and no
-- children, and the column is nullable precisely because every existing row was
-- recorded before this column existed. A NULL means "recorded before the value
-- was kept", which a reader must treat as "cannot resume the gate" rather than
-- as an empty fingerprint.
ALTER TABLE task_exact_fingerprint_bindings
    ADD COLUMN fingerprint_json TEXT;

-- The trigger below is the reason the column is added rather than backfilled:
-- the binding is immutable once recorded, so a row written before this
-- migration can never gain its fingerprint value. Those tasks keep the old
-- behaviour (no gate on resume) and every task recorded afterwards gets it.
CREATE TRIGGER task_exact_fingerprint_bindings_value_is_json
BEFORE INSERT ON task_exact_fingerprint_bindings
WHEN NEW.fingerprint_json IS NOT NULL AND NOT json_valid(NEW.fingerprint_json)
BEGIN SELECT RAISE(ABORT, 'a stored exact fingerprint must be valid JSON'); END;
