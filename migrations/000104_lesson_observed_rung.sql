-- Smart escalation bypass (operator directive 2026-08-24): a lesson should
-- remember which model rung the failure class that taught it was observed
-- on, so a later run recalling the lesson can jump straight past the rungs
-- already proven insufficient instead of failing its way up. Empty means
-- the observation predates this column or the rung was unknown; the bypass
-- simply does not fire for it.
ALTER TABLE project_lesson_key_observations
    ADD COLUMN observed_rung TEXT NOT NULL DEFAULT ''
    CHECK (length(observed_rung) <= 80);
