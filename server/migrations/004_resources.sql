CREATE TABLE supplier_resources(
 id bigserial PRIMARY KEY, owner_id bigint NOT NULL REFERENCES suppliers(user_id),
 name text NOT NULL, upstream_id bigint UNIQUE, group_id bigint NOT NULL,
 status text NOT NULL CHECK(status IN ('pending','checking','active','paused','cancelled')),
 state_digest bytea UNIQUE, session_digest bytea, upstream_session text,
 expires timestamptz NOT NULL DEFAULT now()+interval '10 minutes',
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(owner_id,id)
);
CREATE INDEX resources_owner ON supplier_resources(owner_id,id DESC);
CREATE TABLE supplier_earnings(
 event_id text PRIMARY KEY, owner_id bigint NOT NULL,resource_id bigint NOT NULL,
 amount numeric(20,6) NOT NULL, status text NOT NULL CHECK(status IN ('pending','settled')),
 earned_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(owner_id,resource_id) REFERENCES supplier_resources(owner_id,id)
);
CREATE INDEX earnings_owner ON supplier_earnings(owner_id,earned_at DESC);
