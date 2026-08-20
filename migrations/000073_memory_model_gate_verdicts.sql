-- MEM-037 / MEM-070: what a model gate said, and what the deterministic path
-- said beside it (Appendix A.5).
--
-- SHADOW MODE IS THE POINT OF THIS TABLE. A gate in shadow runs, records, and
-- changes nothing -- and the only way it ever earns advisory or live mode is
-- for somebody to compare its verdicts against the deterministic result over
-- enough runs to see a rate. Without a place to record both, "shadow first" is
-- an intention rather than a mechanism.
--
-- deterministic_result_sha256 is what makes the comparison possible: the
-- verdict alone says what the model chose, and only the pair says whether the
-- model agreed with what the system would have done anyway.

CREATE TABLE memory_model_gate_verdicts (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id),
    gate_name TEXT NOT NULL CHECK (length(gate_name) BETWEEN 1 AND 64),
    direction TEXT NOT NULL CHECK (direction IN ('subtractive', 'ordering', 'proposal')),
    mode TEXT NOT NULL CHECK (mode IN ('shadow', 'advisory', 'live')),
    model_id TEXT NOT NULL CHECK (length(model_id) BETWEEN 1 AND 128),
    model_version TEXT NOT NULL CHECK (length(model_version) BETWEEN 1 AND 128),
    prompt_template_id TEXT NOT NULL CHECK (length(prompt_template_id) BETWEEN 1 AND 128),
    prompt_template_version TEXT NOT NULL CHECK (length(prompt_template_version) BETWEEN 1 AND 64),
    -- prompt_sha256 catches the case a version number misses: a template edited
    -- without a bump. A verdict that named only the version could not be
    -- replayed against the text that produced it.
    prompt_sha256 TEXT NOT NULL CHECK (
        length(prompt_sha256) = 64 AND prompt_sha256 NOT GLOB '*[^0-9a-f]*'
    ),
    input_sha256 TEXT NOT NULL CHECK (
        length(input_sha256) = 64 AND input_sha256 NOT GLOB '*[^0-9a-f]*'
    ),
    verdict_json TEXT NOT NULL CHECK (json_valid(verdict_json)),
    abstained INTEGER NOT NULL CHECK (abstained IN (0, 1)),
    abstain_reason TEXT CHECK (abstain_reason IS NULL OR length(abstain_reason) BETWEEN 1 AND 2048),
    deterministic_result_sha256 TEXT CHECK (
        deterministic_result_sha256 IS NULL
        OR (length(deterministic_result_sha256) = 64 AND deterministic_result_sha256 NOT GLOB '*[^0-9a-f]*')
    ),
    cost_micros INTEGER NOT NULL CHECK (cost_micros >= 0),
    recorded_at_unix_micros INTEGER NOT NULL CHECK (recorded_at_unix_micros >= 0)
) STRICT;

CREATE INDEX memory_model_gate_verdicts_by_gate
    ON memory_model_gate_verdicts(project_id, gate_name, mode, recorded_at_unix_micros);

-- An abstention names its reason and a decision does not claim one. An
-- abstention nobody explained cannot be told from a gate that is broken.
CREATE TRIGGER memory_model_gate_verdicts_abstain_shape
BEFORE INSERT ON memory_model_gate_verdicts
WHEN (NEW.abstained = 1) != (NEW.abstain_reason IS NOT NULL)
BEGIN SELECT RAISE(ABORT, 'an abstaining model gate names its reason and a deciding one does not'); END;

-- A shadow verdict without the deterministic result beside it records what the
-- model said and nothing to compare it against, which is the one thing shadow
-- mode exists to produce.
CREATE TRIGGER memory_model_gate_verdicts_shadow_needs_comparison
BEFORE INSERT ON memory_model_gate_verdicts
WHEN NEW.mode = 'shadow' AND NEW.deterministic_result_sha256 IS NULL
BEGIN SELECT RAISE(ABORT, 'a shadow verdict must record the deterministic result it is compared against'); END;

CREATE TRIGGER memory_model_gate_verdicts_immutable_update
BEFORE UPDATE ON memory_model_gate_verdicts
BEGIN SELECT RAISE(ABORT, 'memory model gate verdicts are immutable'); END;

CREATE TRIGGER memory_model_gate_verdicts_immutable_delete
BEFORE DELETE ON memory_model_gate_verdicts
BEGIN SELECT RAISE(ABORT, 'memory model gate verdicts are immutable'); END;
