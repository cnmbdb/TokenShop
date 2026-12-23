CREATE TABLE sale_defaults(
 owner_id bigint NOT NULL REFERENCES suppliers(user_id),
 provider text NOT NULL,
 enabled boolean NOT NULL,
 models text NOT NULL,
 ratio numeric(8,4) NOT NULL CHECK(ratio BETWEEN 0.01 AND 100),
 PRIMARY KEY(owner_id,provider)
);
CREATE TABLE sale_listings(
 resource_id bigint PRIMARY KEY,
 owner_id bigint NOT NULL,
 enabled boolean NOT NULL,
 models text NOT NULL,
 ratio numeric(8,4) NOT NULL CHECK(ratio BETWEEN 0.01 AND 100),
 applied numeric(8,4),
 phase text NOT NULL DEFAULT 'queued',
 issue text NOT NULL DEFAULT '',
 updated_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(owner_id,resource_id) REFERENCES supplier_resources(owner_id,id)
);
CREATE FUNCTION queue_supplier_sale() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO sale_listings(resource_id,owner_id,enabled,models,ratio)
 SELECT NEW.id,NEW.owner_id,true,models,ratio FROM sale_defaults
 WHERE owner_id=NEW.owner_id AND provider=NEW.provider AND enabled
 ON CONFLICT DO NOTHING;
 RETURN NEW;
END $$;
CREATE TRIGGER supplier_sale_ready AFTER UPDATE OF stage ON supplier_resources
 FOR EACH ROW WHEN (NEW.stage='ready' AND OLD.stage IS DISTINCT FROM 'ready' AND NEW.status='paused')
 EXECUTE FUNCTION queue_supplier_sale();
