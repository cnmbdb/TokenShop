-- Retain only a hash of the native task identifier to reconcile async billing.
-- A separate marker differentiates original charges from later adjustments.
ALTER TABLE consignment_receipts ADD COLUMN task_key text NOT NULL DEFAULT '';
ALTER TABLE consignment_receipts ADD COLUMN task_adjustment boolean NOT NULL DEFAULT false;
CREATE INDEX consignment_receipt_task ON consignment_receipts(owner_id,resource_id,channel_id,model,task_key)
 WHERE task_key<>'' AND kind=2 AND NOT task_adjustment AND event_id IS NOT NULL;
