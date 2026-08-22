-- PIPE-148p. Retain a crashed worker's own explanation of why it died.
--
-- worker.Launch wired both stdout and stderr to io.Discard, and nothing
-- downstream captured them: the supervisor recorded an exit code and nothing
-- else. A worker that died by panic, by OOM kill, or by a Go runtime error took
-- its only diagnostic with it, and recovery then classified the crash while the
-- single artifact that would have explained it was already gone.
--
-- That contradicts the recovery rule directly -- a frozen failure retains
-- redacted diagnostics -- and it does so in the case that matters most, because
-- a worker that exits cleanly needs no explanation and a worker that panics is
-- the only one anybody will ever ask about.
--
-- BOUNDED BY SCHEMA, not only by the writer. internal/worker keeps a 16 KiB
-- tail, which is where the real bound lives; this CHECK is the second one, so a
-- future writer that forgets the cap cannot put a gigabyte of a looping
-- process's stderr into the operational database. The two differ deliberately:
-- the column allows a little more than the tail so that the writer's own
-- truncation marker fits without pushing the row over the limit.
--
-- REDACTED BEFORE IT ARRIVES. This is process output, which is exactly the
-- class of text that carries a leaked token or a customer path. It crosses
-- redact.BoundaryLogPersistence in the supervisor before it reaches this
-- column, and the column name says so, so nobody reads a raw value out of here
-- believing it was scrubbed.
--
-- NULL means "not captured", which is different from empty. A worker that
-- exited silently stores the empty string; a lease finished by a code path that
-- never saw the process -- recovery reconciling an orphan, for instance --
-- leaves NULL rather than asserting that the worker said nothing.

ALTER TABLE worker_leases
    ADD COLUMN diagnostics_redacted TEXT
    CHECK (
        diagnostics_redacted IS NULL
        OR length(CAST(diagnostics_redacted AS BLOB)) <= 20480
    );
