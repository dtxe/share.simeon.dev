ALTER TABLE extraction_attempts
  DROP CONSTRAINT extraction_attempts_run_id_fkey,
  ADD CONSTRAINT extraction_attempts_run_id_fkey
    FOREIGN KEY (run_id) REFERENCES extraction_runs(id) ON DELETE CASCADE;
