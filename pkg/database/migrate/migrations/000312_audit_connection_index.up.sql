-- The audit events view filters by connection (#3069) and lists the
-- connections present, which needs an index leading with the column.
--
-- ON ONLY creates the index on the partitioned table and on none of its
-- existing partitions, so this takes no time however large they are and holds
-- no write. The audit store then builds each partition's index concurrently
-- and attaches it (pkg/audit/postgres/connectionindex.go); a partition created
-- from here on gets its own with the partition. Building it here would hold
-- every audit write for the build, and a write that waits is dropped.
CREATE INDEX IF NOT EXISTS idx_audit_logs_connection ON ONLY audit_logs (connection, timestamp);
