UPDATE roles SET permissions=array_append(permissions,'pool.manage') WHERE id=2 AND builtin;
ALTER TABLE supplier_resources
 ADD COLUMN pool_enabled boolean NOT NULL DEFAULT false,
 ADD COLUMN health text NOT NULL DEFAULT '待检查',
 ADD COLUMN checked_at timestamptz,
 ADD COLUMN channel_status integer NOT NULL DEFAULT 0,
 ADD COLUMN models text[] NOT NULL DEFAULT '{}',
 ADD COLUMN last_selected timestamptz;
CREATE TABLE dispatches (
 request_id text PRIMARY KEY, buyer bigint NOT NULL REFERENCES users(id),
 resource_id bigint NOT NULL REFERENCES supplier_resources(id),
 model text NOT NULL, channel_id bigint NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(), expires timestamptz NOT NULL,
 released timestamptz
);
CREATE INDEX dispatch_busy ON dispatches(resource_id,expires) WHERE released IS NULL;
CREATE VIEW pool AS
 SELECT r.*,u.enabled AND s.status='approved' AS approved,
 (u.enabled AND s.status='approved' AND r.status='active' AND pool_enabled
 AND health='正常' AND channel_status=1 AND checked_at>now()-interval '90 seconds') AS eligible,
 EXISTS(SELECT FROM dispatches d WHERE d.resource_id=r.id AND d.released IS NULL AND d.expires>now()) AS busy
 FROM supplier_resources r JOIN suppliers s ON s.user_id=r.owner_id JOIN users u ON u.id=r.owner_id
 WHERE automatic AND stage='ready' AND channel_id>0 AND upstream_id>0 AND group_id>0 AND key_id>0;

-- Require a new health check after supplier review or account reactivation.
CREATE FUNCTION invalidate_pool_health() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE owner bigint;
BEGIN
 IF TG_TABLE_NAME='users' THEN owner:=NEW.id; ELSE owner:=NEW.user_id; END IF;
 UPDATE supplier_resources SET checked_at=NULL,health='待检查'
 WHERE owner_id=owner AND automatic AND stage='ready';
 RETURN NEW;
END $$;
CREATE TRIGGER pool_user_gate AFTER UPDATE OF enabled ON users FOR EACH ROW
 WHEN (OLD.enabled IS DISTINCT FROM NEW.enabled) EXECUTE FUNCTION invalidate_pool_health();
CREATE TRIGGER pool_supplier_gate AFTER UPDATE OF status ON suppliers FOR EACH ROW
 WHEN (OLD.status IS DISTINCT FROM NEW.status) EXECUTE FUNCTION invalidate_pool_health();
