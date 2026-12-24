INSERT INTO receipt_deletion_queue(path)
    SELECT path FROM agent_receipt_uploads WHERE state <> 'attached' AND path IS NOT NULL
    ON CONFLICT (path) DO NOTHING;
DROP TABLE agent_receipt_scans;
DROP TABLE agent_receipt_uploads;
