-- Separate permission for cross-supplier financial and usage read-only reports.
UPDATE roles SET permissions=array_append(permissions,'settlement.read')
WHERE builtin AND (id=2 OR name='New API 管理员') AND NOT ('settlement.read'=ANY(permissions));
CREATE INDEX IF NOT EXISTS supplier_earnings_time_idx ON supplier_earnings(earned_at DESC,event_id);
