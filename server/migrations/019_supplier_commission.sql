-- The supplier's first explicit rate applies to outstanding historical orders;
-- later revisions are effective from the next whole second, not retroactive.
CREATE TABLE supplier_commission_rates (
 id bigserial PRIMARY KEY,
 owner_id bigint NOT NULL REFERENCES suppliers(user_id),
 rate numeric(7,4) NOT NULL CHECK(rate BETWEEN 0 AND 100),
 effective_at timestamptz NOT NULL,
 actor bigint NOT NULL REFERENCES users(id),
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(owner_id,effective_at)
);
CREATE INDEX supplier_commission_owner ON supplier_commission_rates(owner_id,effective_at DESC);
CREATE TABLE consignment_sync (
 resource_id bigint PRIMARY KEY REFERENCES supplier_resources(id),
 cursor_at timestamptz NOT NULL,
 last_attempt timestamptz,
 last_success timestamptz,
 error text NOT NULL DEFAULT ''
);
-- This is a metadata extension to the existing ledger, not a second balance.
CREATE TABLE consignment_receipts (
 source_id text PRIMARY KEY,
 event_id text UNIQUE REFERENCES supplier_earnings(event_id),
 owner_id bigint NOT NULL,
 resource_id bigint NOT NULL,
 channel_id bigint NOT NULL,
 native_id bigint NOT NULL,
 request_id text NOT NULL,
 kind integer NOT NULL CHECK(kind IN (2,6)),
 model text NOT NULL,
 occurred_at timestamptz NOT NULL,
 quota bigint NOT NULL CHECK(quota>=0),
 unit numeric(24,6) NOT NULL CHECK(unit>0),
 gross numeric(20,6) NOT NULL,
 rate numeric(7,4),
 fee numeric(20,6),
 net numeric(20,6),
 issue text NOT NULL DEFAULT '',
 FOREIGN KEY(owner_id,resource_id) REFERENCES supplier_resources(owner_id,id)
);
CREATE INDEX consignment_receipt_owner ON consignment_receipts(owner_id,occurred_at DESC);
UPDATE roles SET permissions=array_append(permissions,'settlement.manage')
WHERE builtin AND (id=2 OR name='New API 管理员') AND NOT ('settlement.manage'=ANY(permissions));
