-- A NULL choice inherits the supplier's rule. An explicit false always opts out.
ALTER TABLE supplier_resources ADD COLUMN sale_choice jsonb;
CREATE TABLE cl_policy(
 singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton),
 auto_admit boolean NOT NULL DEFAULT false
);
INSERT INTO cl_policy DEFAULT VALUES;

CREATE OR REPLACE FUNCTION queue_supplier_sale() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE inserted bigint;
BEGIN
 IF NEW.sale_choice IS NULL THEN
   INSERT INTO sale_listings(resource_id,owner_id,enabled,models,ratio)
   SELECT NEW.id,NEW.owner_id,true,models,ratio FROM sale_defaults
   WHERE owner_id=NEW.owner_id AND provider=NEW.provider AND enabled
   ON CONFLICT DO NOTHING RETURNING resource_id INTO inserted;
 ELSIF (NEW.sale_choice->>'Enabled')::boolean THEN
   INSERT INTO sale_listings(resource_id,owner_id,enabled,models,ratio)
   VALUES(NEW.id,NEW.owner_id,true,NEW.sale_choice->>'Models',(NEW.sale_choice->>'Ratio')::numeric)
   ON CONFLICT DO NOTHING RETURNING resource_id INTO inserted;
 END IF;
 IF inserted IS NOT NULL AND (SELECT auto_admit FROM cl_policy WHERE singleton) THEN
   UPDATE supplier_resources SET pool_enabled=true WHERE id=NEW.id;
 END IF;
 RETURN NEW;
END $$;
